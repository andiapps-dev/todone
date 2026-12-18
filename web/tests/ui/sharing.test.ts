// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
});

describe('connection codes', () => {
  const token = (id: number, label: string, used: string | null = null) => ({ id, label, createdAt: '2026-11-01T12:00:00Z', lastUsedAt: used });

  it('are made, shown once with the address, and copied', async () => {
    ui = await boot({ hash: '#/connect' });
    const written: string[] = [];
    vi.stubGlobal('navigator', { ...navigator, clipboard: { writeText: async (t: string) => void written.push(t) } });
    ui.server.on('/api/tokens', (_b, method) =>
      method === 'POST' ? { status: 201, json: { token: 'tdn_secret123', item: token(1, 'Chrome') } } : { json: { tokens: [token(1, 'Chrome')] } },
    );
    expect(ui.$('.token-box')).toBeNull();
    await ui.click(ui.find('.connect button[type="submit"]', 'Create'));
    expect(ui.$('code.token')!.textContent).toBe('tdn_secret123');
    expect(ui.$('.token-box')!.textContent).toContain('shown only once');
    expect(ui.$('.token-list')!.textContent).toContain('Chrome');
    await ui.clickText('.token-actions .btn', 'Copy code');
    expect(written).toEqual(['tdn_secret123']);
    expect(ui.find('.token-actions .btn', 'Copied')).not.toBeNull();
    await ui.clickText('.token-actions .btn', 'Copy address');
    expect(written[1]).toBe(location.origin);
  });

  it('cannot be made without a name', async () => {
    ui = await boot({ hash: '#/connect' });
    await ui.type(ui.$('input[aria-label="Name for the connection code"]'), '   ');
    expect(ui.find('.connect button[type="submit"]', 'Create')!.hasAttribute('disabled')).toBe(true);
  });

  it('lists what exists, and deleting asks first', async () => {
    ui = await boot();
    ui.server.on('/api/tokens', () => ({ json: { tokens: [token(1, 'Laptop', '2026-11-10T09:00:00Z'), token(2, 'Phone')] } }));
    ui.server.on('/api/tokens/', (_b, method) => (method === 'DELETE' ? { status: 204 } : undefined));
    await ui.go('#/connect');
    expect(ui.$$('.token-list li')).toHaveLength(2);
    expect(ui.$$('.token-list li')[1].textContent).toContain('used never');
    vi.stubGlobal('confirm', () => false);
    await ui.click(ui.$$('.token-list .danger')[0]);
    expect(ui.server.calls.some((c) => c.method === 'DELETE')).toBe(false);
    vi.stubGlobal('confirm', () => true);
    await ui.click(ui.$$('.token-list .danger')[0]);
    expect(ui.server.calls.find((c) => c.method === 'DELETE')!.path).toBe('/api/tokens/1');
  });

  it('show the reason when the server refuses', async () => {
    ui = await boot({ hash: '#/connect' });
    ui.server.on('/api/tokens', (_b, method) => (method === 'POST' ? { status: 400, json: { error: 'You can have at most 10 connection codes.' } } : undefined));
    await ui.click(ui.find('.connect button[type="submit"]', 'Create'));
    expect(ui.$('[role="alert"]')!.textContent).toContain('at most 10');
    expect(ui.$('.token-box')).toBeNull();
  });

  it('show the reason when they cannot be loaded', async () => {
    ui = await boot();
    ui.server.on('/api/tokens', () => ({ status: 400, json: { error: 'nope' } }));
    await ui.go('#/connect');
    expect(ui.$('[role="alert"]')!.textContent).toContain('nope');
  });
});

describe('sharing a list', () => {
  const stamp = '0000000000001-0000-srv';
  const me = () => ui.app.user!;
  const person = (userId: string, username: string, displayName: string, role = 'editor') => ({ userId, username, displayName, role });

  /** The server says there is a shared list. `role` is mine; `owner` is whoever owns it. */
  async function sharedList(role: 'owner' | 'editor' | 'viewer', members: ReturnType<typeof person>[]) {
    ui = await boot();
    const id = '11111111-1111-4111-8111-111111111111';
    const owner = role === 'owner' ? person(me().id, me().username, me().displayName, 'owner') : person('u-owner', 'olga', 'Olga', 'owner');
    ui.server.on('/api/sync/pull', () => ({
      json: {
        lists: [{ id, owner, role, version: 1, members }],
        entities: [{ type: 'list', id, listId: id, fields: { name: { value: 'Shared list', stamp } }, rev: 1 }],
        removed: [],
      },
    }));
    await ui.app.engine!.sync();
    await ui.settle();
    await ui.go(`#/l/${id}`);
    await ui.click(ui.$('button[aria-label="List options"]'));
    await ui.clickText('[role="menuitem"]', 'people');
    return id;
  }

  it('shows the owner and members, and an owner can change access or remove someone', async () => {
    const id = await sharedList('owner', [person('u-kim', 'kim', 'Kim')]);
    const section = ui.$('section[aria-label="People on this list"]')!;
    expect(section.textContent).toContain('(you)');
    expect(section.textContent).toContain('Kim');
    ui.server.on(`/api/lists/${id}/members/`, () => ({ status: 204 }));
    const select = ui.$<HTMLSelectElement>('select[aria-label="Access for Kim"]')!;
    select.value = 'viewer';
    select.dispatchEvent(new Event('change', { bubbles: true }));
    await ui.settle(8);
    expect(ui.server.calls.find((c) => c.method === 'PUT' && c.path.includes('/members/'))!).toMatchObject({ path: `/api/lists/${id}/members/kim`, body: { role: 'viewer' } });
    vi.stubGlobal('confirm', () => true);
    const remove = ui.$('button[aria-label="Remove Kim"]')!; // a bin, not the ✕ that closes things
    expect(remove.querySelector('svg.icon')).not.toBeNull();
    expect(remove.textContent!.trim()).toBe('');
    await ui.click(ui.$('button[aria-label="Remove Kim"]'));
    await ui.settle(8);
    expect(ui.server.calls.find((c) => c.method === 'DELETE')!.path).toBe(`/api/lists/${id}/members/u-kim`);
    expect(ui.$('.toast')!.textContent).toContain('Removed Kim');
  });

  it('does not remove anyone when the owner says no', async () => {
    await sharedList('owner', [person('u-kim', 'kim', 'Kim')]);
    vi.stubGlobal('confirm', () => false);
    await ui.click(ui.$('button[aria-label="Remove Kim"]'));
    expect(ui.server.calls.some((c) => c.method === 'DELETE')).toBe(false);
  });

  it('shares with a person by username, cleaning up what was typed', async () => {
    const id = await sharedList('owner', []);
    ui.server.on(`/api/lists/${id}/members/`, () => ({ status: 204 }));
    await ui.type(ui.$('input[aria-label="Username to share with"]'), '  @Lee ');
    const role = ui.$<HTMLSelectElement>('select[aria-label="Access level"]')!;
    role.value = 'viewer';
    role.dispatchEvent(new Event('change', { bubbles: true }));
    ui.$<HTMLInputElement>('input[aria-label="Username to share with"]')!.form!.requestSubmit();
    await ui.settle(8);
    expect(ui.server.calls.find((c) => c.method === 'PUT' && c.path.includes('/members/'))).toMatchObject({ path: `/api/lists/${id}/members/lee`, body: { role: 'viewer' } });
    expect(ui.$('.toast')!.textContent).toContain('Shared with lee');
  });

  it('suggests people as you type, leaving out those already on the list', async () => {
    await sharedList('owner', [person('u-kim', 'kim', 'Kim')]);
    ui.server.on('/api/people', () => ({
      json: { people: [person('u-kim', 'kim', 'Kim'), person('u-lee', 'lee', 'Lee Smith')] },
    }));
    const input = ui.$<HTMLInputElement>('input[aria-label="Username to share with"]')!;
    input.dispatchEvent(new FocusEvent('focus'));
    await ui.type(input, 'l');
    await new Promise((r) => setTimeout(r, 300));
    await ui.settle();
    const options = ui.$$('[role="listbox"] [role="option"]');
    expect(options.map((o) => o.textContent!.replace(/\s+/g, ' ').trim())).toEqual(['Lee Smith @lee']);
    await ui.click(options[0].querySelector('button'));
    expect(input.value).toBe('lee');
    expect(ui.$('[role="listbox"]')).toBeNull();
  });

  it('explains each way sharing can go wrong', async () => {
    const id = await sharedList('owner', []);
    const tryShare = async (reply: { status: number; json: unknown }, who = 'ghost') => {
      ui.server.on(`/api/lists/${id}/members/`, () => reply);
      await ui.type(ui.$('input[aria-label="Username to share with"]'), who);
      ui.$<HTMLInputElement>('input[aria-label="Username to share with"]')!.form!.requestSubmit();
      await ui.settle(8);
      return ui.$('[role="alert"]')!.textContent!;
    };
    expect(await tryShare({ status: 404, json: { error: 'no such user (they need to sign in to ToDone once first)' } })).toContain('No one called "ghost"');
    expect(await tryShare({ status: 404, json: { error: 'not found' } })).toContain("isn't on the server yet");
    expect(await tryShare({ status: 403, json: { error: 'forbidden' } })).toContain('Only the owner');
    expect(await tryShare({ status: 400, json: { error: 'the owner is already a collaborator' } })).toContain('already a collaborator');
  });

  it('a member sees who is on the list but cannot change it, and can leave', async () => {
    const id = await sharedList('editor', [person(me().id, me().username, me().displayName, 'editor')]);
    expect(ui.$('select[aria-label^="Access for"]')).toBeNull();
    expect(ui.$('input[aria-label="Username to share with"]')).toBeNull();
    expect(ui.$('.people .badge')).not.toBeNull();
    ui.server.on(`/api/lists/${id}/members/`, () => ({ status: 204 }));
    vi.stubGlobal('confirm', () => false);
    await ui.clickText('.btn.danger', 'Leave this list');
    expect(ui.server.calls.some((c) => c.method === 'DELETE')).toBe(false);
    vi.stubGlobal('confirm', () => true);
    await ui.clickText('.btn.danger', 'Leave this list');
    await ui.settle(8);
    expect(ui.server.calls.find((c) => c.method === 'DELETE')!.path).toBe(`/api/lists/${id}/members/${me().id}`);
    expect(location.hash).toBe('#/');
    expect(ui.$('.toast')!.textContent).toContain('You left the list');
  });

  it('a viewer sees the list read-only', async () => {
    await sharedList('viewer', [person(me().id, me().username, me().displayName, 'viewer')]);
    await ui.key(document.body, 'Escape');
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
    await ui.settle();
    expect(ui.$('input[aria-label="New task"]')).toBeNull(); // no add bar
    expect(ui.$('.badge')!.textContent).toContain('viewer');
  });
});
