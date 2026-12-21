// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
});

describe('connection codes and keys', () => {
  const token = (id: number, label: string, used: string | null = null) => ({ id, label, scopes: ['capture'], prefix: 'tdn_abcd1234', createdAt: '2026-11-01T12:00:00Z', lastUsedAt: used, lastUsedFrom: '', lastUsedAgent: '', lists: null as string[] | null });

  it('are made, shown once with the address, and copied', async () => {
    ui = await boot({ hash: '#/connect' });
    const written: string[] = [];
    vi.stubGlobal('navigator', { ...navigator, clipboard: { writeText: async (t: string) => void written.push(t) } });
    ui.server.on('/api/v1/keys', (_b, method) =>
      method === 'POST' ? { status: 201, json: { token: 'tdn_secret123', item: token(1, 'Chrome') } } : { json: { tokens: [token(1, 'Chrome')] } },
    );
    expect(ui.$('.token-box')).toBeNull();
    await ui.click(ui.find('.connect button[type="submit"]', 'Create access key'));
    expect(ui.server.calls.find((c) => c.method === 'POST' && c.path === '/api/v1/keys')!.body).toEqual({ label: 'Browser extension', scopes: ['capture'] });
    expect(ui.$('code.token')!.textContent).toBe('tdn_secret123');
    expect(ui.$('.token-box')!.textContent).toContain('shown only once');
    expect(ui.$('.token-list')!.textContent).toContain('Chrome');
    await ui.clickText('.token-actions .btn', 'Copy key');
    expect(written).toEqual(['tdn_secret123']);
    expect(ui.find('.token-actions .btn', 'Copied')).not.toBeNull();
    await ui.clickText('.token-actions .btn', 'Copy server address');
    expect(written[1]).toBe(location.origin);
  });

  it('for scripts are made with the access chosen, with a first call to copy, and say what each can do', async () => {
    ui = await boot({ hash: '#/connect' });
    const written: string[] = [];
    vi.stubGlobal('navigator', { ...navigator, clipboard: { writeText: async (t: string) => void written.push(t) } });
    ui.server.on('/api/v1/keys', (_b, method) =>
      method === 'POST' ? { status: 201, json: { token: 'tdn_x', item: { ...token(1, 'Script'), scopes: ['write'] } } } : { json: { tokens: [{ ...token(1, 'Script'), scopes: ['write'] }, token(2, 'Chrome')] } },
    );
    expect(ui.$('input[aria-label="Name for the key"]')).toBeNull(); // the extension tab asks for nothing but a click
    await ui.clickText('.tabs .tab', 'API');
    const radios = ui.$$('input[name="access"]') as HTMLInputElement[];
    expect(radios.map((r) => r.value)).toEqual(['read', 'write']);
    expect(radios[0].checked).toBe(true); // the safer one is the default
    await ui.click(radios[1]);
    await ui.type(ui.$('input[aria-label="Name for the key"]'), 'Backup script');
    await ui.click(ui.find('.connect button[type="submit"]', 'Create access key'));
    expect(ui.server.calls.find((c) => c.method === 'POST' && c.path === '/api/v1/keys')!.body).toEqual({ label: 'Backup script', scopes: ['write'] });
    await ui.clickText('.token-actions .btn', 'Copy example request');
    expect(written[0]).toBe(`curl -H "Authorization: Bearer tdn_x" ${location.origin}/api/v1/lists`);
    const rows = ui.$$('.token-list li').map((li) => li.textContent!);
    expect(rows[0]).toContain('Read and write');
    expect(rows[0]).toContain('tdn_abcd1234…');
    expect(rows[1]).toContain('Save links and tasks');
  });

  it('for the voice app are made in one click, and the new code is gone when you switch tabs', async () => {
    ui = await boot({ hash: '#/connect' });
    ui.server.on('/api/v1/keys', (_b, method) => (method === 'POST' ? { status: 201, json: { token: 'tdn_v', item: token(1, 'Android app') } } : { json: { tokens: [] } }));
    await ui.clickText('.tabs .tab', 'Android app');
    expect(ui.$('.connect')!.textContent).not.toContain('chrome://extensions');
    await ui.click(ui.find('.connect button[type="submit"]', 'Create access key'));
    expect(ui.server.calls.find((c) => c.method === 'POST' && c.path === '/api/v1/keys')!.body).toEqual({ label: 'Android voice app', scopes: ['capture'] });
    expect(ui.$('.token-box')!.textContent).toContain('the voice app');
    await ui.clickText('.tabs .tab', 'Extension');
    expect(ui.$('.token-box')).toBeNull();
  });

  it('say so when there are none, and refuse an eleventh rather than ask the server', async () => {
    ui = await boot({ hash: '#/connect' });
    ui.server.on('/api/v1/keys', () => ({ json: { tokens: [] } }));
    await ui.go('#/connect');
    expect(ui.$$('.connect-panel')[1].textContent).toContain('No access keys yet.');
    expect(ui.find('.connect button[type="submit"]', 'Create access key')!.hasAttribute('disabled')).toBe(false);
    ui.server.on('/api/v1/keys', () => ({ json: { tokens: [1, 2, 3, 4, 5, 6, 7, 8, 9, 10].map((i) => token(i, `Key ${i}`)) } }));
    await ui.go('#/settings');
    await ui.go('#/connect');
    expect(ui.find('.connect button[type="submit"]', 'Create access key')!.hasAttribute('disabled')).toBe(true);
    expect(ui.$('.connect')!.textContent).toContain('Revoke one to create another.');
  });

  it('say where a key was last used, and list what happened to the keys', async () => {
    ui = await boot();
    const used = { ...token(1, 'Backup', '2026-11-10T09:00:00Z'), scopes: ['read'], lastUsedFrom: '203.0.113.7', lastUsedAgent: 'backup-cron/1.2' };
    ui.server.on('/api/v1/keys/events', () => ({
      json: {
        events: [
          { id: 3, event: 'first_used', keyId: 1, keyLabel: 'Backup', keyPrefix: 'tdn_abcd1234', scopes: ['read'], from: '203.0.113.7', agent: 'backup-cron/1.2', at: '2026-11-10T09:00:00Z' },
          { id: 2, event: 'deleted', keyId: 9, keyLabel: 'Old', keyPrefix: 'tdn_zzzz', scopes: ['write'], from: '', agent: '', at: '2026-11-09T09:00:00Z' },
          { id: 1, event: 'created', keyId: 1, keyLabel: 'Backup', keyPrefix: 'tdn_abcd1234', scopes: ['read'], from: '10.0.0.2', agent: '', at: '2026-11-01T12:00:00Z' },
          { id: 0, event: 'revoked_by_admin', keyId: 5, keyLabel: 'Gone', keyPrefix: 'tdn_q', scopes: ['capture'], from: '', agent: '', at: '2026-10-01T12:00:00Z' },
        ],
      },
    }));
    ui.server.on('/api/v1/keys', () => ({ json: { tokens: [used, token(2, 'Phone')] } }));
    await ui.go('#/connect');
    const rows = ui.$$('.connect-panel')[1].querySelectorAll('.token-list')[0].textContent!;
    expect(rows).toContain('(from 203.0.113.7 · backup-cron/1.2)');
    expect(ui.$$('.token-list')[0].querySelectorAll('li')[1].textContent).not.toContain('from');
    const history = ui.$('.key-history')!;
    expect(history.querySelector('summary')!.textContent).toBe('Key activity');
    const lines = [...history.querySelectorAll('.event-list li')].map((li) => li.textContent!);
    expect(lines).toHaveLength(4);
    expect(lines[0]).toContain('First used “Backup” (Read only)');
    expect(lines[0]).toContain('from 203.0.113.7 · backup-cron/1.2');
    expect(lines[1]).toContain('Revoked “Old” (Read and write)');
    expect(lines[2]).toContain('Created “Backup”');
    expect(lines[3]).toContain('Ended by an administrator: “Gone”');
  });

  it('show no activity section when there is none, or when it cannot be loaded', async () => {
    ui = await boot();
    ui.server.on('/api/v1/keys/events', () => ({ status: 500, json: { error: 'boom' } }));
    ui.server.on('/api/v1/keys', () => ({ json: { tokens: [token(1, 'Laptop')] } }));
    await ui.go('#/connect');
    expect(ui.$$('.token-list li')).toHaveLength(1); // the keys still show
    expect(ui.$('.key-history')).toBeNull();
    expect(ui.$('[role="alert"]')).toBeNull(); // and the failed history is not an error on the page
  });

  it('read as two panels with each part set apart: what to do, then the key, and Revoke for removal', async () => {
    ui = await boot({ hash: '#/connect' });
    ui.server.on('/api/v1/keys', () => ({ json: { tokens: [token(1, 'Laptop')] } }));
    await ui.go('#/settings');
    await ui.go('#/connect');
    expect(ui.$$('.connect-panel h2').map((h) => h.textContent)).toEqual(['Browser extension', 'Access keys']);
    expect(ui.$$('.connect-panel .connect-rule').length).toBeGreaterThanOrEqual(2);
    expect(ui.$$('.connect-sub').map((h) => h.textContent)).toEqual(['Installation', 'Create an access key', 'Updating']);
    expect(ui.$('.token-list .danger')!.textContent).toBe('Revoke');
    await ui.clickText('.tabs .tab', 'API');
    expect(ui.$('.connect-facts')!.textContent).toContain(`${location.origin}/api/v1`);
    expect(ui.$('.connect-facts')!.textContent).toContain('Bearer');
  });

  it('link to the API description, which lists every call', async () => {
    ui = await boot({ hash: '#/connect' });
    await ui.clickText('.tabs .tab', 'API');
    const docs = ui.$('.connect a[href="/api/docs"]')!;
    expect(docs.textContent).toContain('Interactive API reference');
    expect(docs.getAttribute('rel')).toContain('noopener');
    const link = ui.$('.connect a[href="/api/v1/openapi.json"]')!;
    expect(link.textContent).toContain('OpenAPI');
    expect(link.getAttribute('rel')).toContain('noopener');
    expect(ui.$('.connect')!.textContent).toContain(`${location.origin}/api/v1`);
  });

  it('cannot be made without a name', async () => {
    ui = await boot({ hash: '#/connect' });
    await ui.clickText('.tabs .tab', 'API');
    await ui.type(ui.$('input[aria-label="Name for the key"]'), '   ');
    expect(ui.find('.connect button[type="submit"]', 'Create access key')!.hasAttribute('disabled')).toBe(true);
  });

  it('lists what exists, and deleting asks first', async () => {
    ui = await boot();
    ui.server.on('/api/v1/keys', () => ({ json: { tokens: [token(1, 'Laptop', '2026-11-10T09:00:00Z'), token(2, 'Phone')] } }));
    ui.server.on('/api/v1/keys/', (_b, method) => (method === 'DELETE' ? { status: 204 } : undefined));
    await ui.go('#/connect');
    expect(ui.$$('.token-list li')).toHaveLength(2);
    expect(ui.$$('.token-list li')[1].textContent).toContain('last used never');
    vi.stubGlobal('confirm', () => false);
    await ui.click(ui.$$('.token-list .danger')[0]);
    expect(ui.server.calls.some((c) => c.method === 'DELETE')).toBe(false);
    vi.stubGlobal('confirm', () => true);
    await ui.click(ui.$$('.token-list .danger')[0]);
    expect(ui.server.calls.find((c) => c.method === 'DELETE')!.path).toBe('/api/v1/keys/1');
  });

  it('show the reason when the server refuses', async () => {
    ui = await boot({ hash: '#/connect' });
    ui.server.on('/api/v1/keys', (_b, method) => (method === 'POST' ? { status: 400, json: { error: 'You can have at most 10 keys.' } } : undefined));
    await ui.click(ui.find('.connect button[type="submit"]', 'Create access key'));
    expect(ui.$('[role="alert"]')!.textContent).toContain('at most 10');
    expect(ui.$('.token-box')).toBeNull();
  });

  it('show the reason when they cannot be loaded', async () => {
    ui = await boot();
    ui.server.on('/api/v1/keys', () => ({ status: 400, json: { error: 'nope' } }));
    await ui.go('#/connect');
    expect(ui.$('[role="alert"]')!.textContent).toContain('nope');
  });

  it('can be limited to chosen lists, which the key list then names', async () => {
    ui = await boot({ hash: '#/connect' });
    ui.server.on('/api/v1/lists', () => ({ json: { lists: [{ id: 'l1', name: 'Home' }, { id: 'l2', name: 'Work' }] } }));
    ui.server.on('/api/v1/keys', (_b, method) =>
      method === 'POST'
        ? { status: 201, json: { token: 'tdn_l', item: { ...token(1, 'Narrow'), scopes: ['read'], lists: ['l2'] } } }
        : { json: { tokens: [{ ...token(1, 'Narrow'), scopes: ['read'], lists: ['l2'] }, { ...token(2, 'Gone'), lists: ['zz'] }] } },
    );
    await ui.go('#/settings');
    await ui.go('#/connect');
    await ui.clickText('.tabs .tab', 'API');
    expect(ui.$$('.pick-lists li')).toHaveLength(0);
    await ui.click(ui.$('input[aria-label="Only the lists I choose"]'));
    expect(ui.$$('.pick-lists li').map((li) => li.textContent!.trim())).toEqual(['Home', 'Work']);
    await ui.type(ui.$('input[aria-label="Name for the key"]'), 'Narrow');
    expect(ui.find('.connect button[type="submit"]', 'Create access key')!.hasAttribute('disabled')).toBe(true); // none ticked yet
    await ui.click(ui.$$('.pick-lists input')[1]);
    await ui.click(ui.find('.connect button[type="submit"]', 'Create access key'));
    expect(ui.server.calls.find((c) => c.method === 'POST' && c.path === '/api/v1/keys')!.body).toEqual({ label: 'Narrow', scopes: ['read'], lists: ['l2'] });
    const rows = ui.$$('.token-list li').map((li) => li.textContent!);
    expect(rows[0]).toContain('Work');
    expect(rows[1]).toContain('1 removed');
    await ui.click(ui.$('input[aria-label="All lists"]'));
    expect(ui.$$('.pick-lists li')).toHaveLength(0);
  });

  it('can be renamed, and have their secret replaced after asking, showing the new one once', async () => {
    ui = await boot({ hash: '#/connect' });
    vi.stubGlobal('prompt', vi.fn(() => '  Better name '));
    const sure = vi.fn(() => true);
    vi.stubGlobal('confirm', sure);
    ui.server.on('/api/v1/keys/1', () => ({ json: { ...token(1, 'Better name') } }));
    ui.server.on('/api/v1/keys/1/rotate', () => ({ json: { token: 'tdn_rotated', item: { ...token(1, 'Better name'), scopes: ['read'] } } }));
    ui.server.on('/api/v1/keys', () => ({ json: { tokens: [{ ...token(1, 'Old name'), scopes: ['read'] }] } }));
    await ui.go('#/settings');
    await ui.go('#/connect');
    await ui.clickText('.token-list .link-btn', 'Rename');
    expect(ui.server.calls.find((c) => c.method === 'PATCH' && c.path === '/api/v1/keys/1')!.body).toEqual({ label: 'Better name' });
    await ui.clickText('.token-list .link-btn', 'Replace secret');
    expect(sure).toHaveBeenCalled();
    expect(ui.server.calls.some((c) => c.method === 'POST' && c.path === '/api/v1/keys/1/rotate')).toBe(true);
    expect(ui.$('code.token')!.textContent).toBe('tdn_rotated');
  });

  it('are left alone when the person cancels a rename, or declines to replace the secret', async () => {
    ui = await boot({ hash: '#/connect' });
    vi.stubGlobal('prompt', vi.fn(() => null));
    vi.stubGlobal('confirm', vi.fn(() => false));
    ui.server.on('/api/v1/keys', () => ({ json: { tokens: [token(1, 'Keep')] } }));
    await ui.go('#/settings');
    await ui.go('#/connect');
    await ui.clickText('.token-list .link-btn', 'Rename');
    await ui.clickText('.token-list .link-btn', 'Replace secret');
    expect(ui.server.calls.some((c) => c.method === 'PATCH' || c.path.endsWith('/rotate'))).toBe(false);
  });

  it('show an error when a rename or a replacement fails', async () => {
    ui = await boot({ hash: '#/connect' });
    vi.stubGlobal('prompt', vi.fn(() => 'New'));
    vi.stubGlobal('confirm', vi.fn(() => true));
    ui.server.on('/api/v1/keys/1', () => ({ status: 500, json: { error: { code: 'internal', message: 'boom rename' } } }));
    ui.server.on('/api/v1/keys/1/rotate', () => ({ status: 500, json: { error: { code: 'internal', message: 'boom rotate' } } }));
    ui.server.on('/api/v1/keys', () => ({ json: { tokens: [token(1, 'Key')] } }));
    await ui.go('#/settings');
    await ui.go('#/connect');
    await ui.clickText('.token-list .link-btn', 'Rename');
    expect(ui.$('.share-error')!.textContent).toContain('server error 500');
    await ui.clickText('.token-list .link-btn', 'Replace secret');
    expect(ui.$('.share-error')!.textContent).toContain('server error 500');
  });
});

describe('sharing a list', () => {
  const stamp = '0000000000001-0000-srv';
  const me = () => ui.app.user!;
  const person = (userId: string, username: string, displayName: string, role = 'editor') => ({ userId, username, displayName, role });

  /** The server says there is a shared list. `role` is mine; `owner` is whoever owns it. */
  async function sharedList(role: 'owner' | 'editor' | 'viewer', membersOrFn: ReturnType<typeof person>[] | (() => ReturnType<typeof person>[])) {
    ui = await boot();
    // Given as a function when the members include me, who is only known once the app is running.
    const members = typeof membersOrFn === 'function' ? membersOrFn() : membersOrFn;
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
    const id = await sharedList('editor', () => [person(me().id, me().username, me().displayName, 'editor')]);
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
    await sharedList('viewer', () => [person(me().id, me().username, me().displayName, 'viewer')]);
    await ui.key(document.body, 'Escape');
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
    await ui.settle();
    expect(ui.$('input[aria-label="New task"]')).toBeNull(); // no add bar
    expect(ui.$('.badge')!.textContent).toContain('viewer');
  });
});
