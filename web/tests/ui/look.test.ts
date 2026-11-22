// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
});

const stamp = '0000000000001-0000-srv';
const OLGA = 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa1';
// The fake browser database outlives a test, so every test gets its own person and list.
let run = 0;
let ME = '';
let LIST = '';
beforeEach(() => {
  run++;
  const tail = String(run).padStart(2, '0');
  ME = `aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaa${tail}`;
  LIST = `11111111-1111-4111-8111-11111111${tail}f1`;
});

/** Olga's list "Family", already given a look by her, shared with me. */
async function sharedWithMe(role: 'viewer' | 'editor') {
  ui = await boot({ user: { id: ME, username: 'sam', displayName: 'Me' } });
  const f = (o: Record<string, unknown>) => Object.fromEntries(Object.entries(o).map(([k, v]) => [k, { value: v, stamp, by: OLGA }]));
  ui.server.on('/api/sync/pull', () => ({
    json: {
      lists: [{ id: LIST, owner: { userId: OLGA, username: 'olga', displayName: 'Olga', role: 'owner' }, role, version: 1, members: [{ userId: ME, username: 'sam', displayName: 'Me', role }] }],
      entities: [{ type: 'list', id: LIST, listId: LIST, fields: f({ name: 'Family', color: 'blue', icon: '🎁', done_mode: 'bottom', hide_done_subtasks: true }), rev: 1 }],
      removed: [],
    },
  }));
  await ui.app.engine!.sync();
  await ui.settle();
  return ui.app.engine!;
}
const openLook = async () => {
  await ui.go(`#/l/${LIST}`);
  await ui.click(ui.$('button[aria-label="List options"]'));
  await ui.clickText('[role="menuitem"]', 'List appearance');
};

describe('a list someone else owns', () => {
  it('shows their color and icon to me, on the home page and in the sidebar', async () => {
    await sharedWithMe('editor');
    await ui.go('#/');
    const card = ui.$('a.list-card')!;
    expect(card.getAttribute('data-color')).toBe('blue');
    expect(card.textContent).toContain('🎁');
    expect(ui.$('.sidebar a[data-color="blue"]')).not.toBeNull();
    expect(ui.$('.sidebar a[data-color="blue"]')!.textContent).toContain('🎁');
  });

  it('shows what they chose, and ignores the done-task settings lists used to carry', async () => {
    const e = await sharedWithMe('editor');
    expect(e.prefs(LIST)).toMatchObject({ color: 'blue', icon: '🎁' });
  });

  for (const role of ['editor', 'viewer'] as const) {
    it(`cannot be restyled by a ${role}: the appearance screen is read-only and says who set it`, async () => {
      await sharedWithMe(role);
      await openLook();
      expect(ui.$('.look-note')!.textContent).toContain('Set by Olga');
      const controls = ui.$$<HTMLButtonElement>('.swatch, .icon-pick');
      expect(controls.length).toBeGreaterThan(10);
      expect(controls.every((b) => b.disabled)).toBe(true);
      expect(ui.$('.look input[type="checkbox"], .look .mode')).toBeNull(); // nothing about done tasks to choose any more
      // What Olga chose is shown as chosen.
      expect(ui.$('[aria-label="List color"] [aria-checked="true"]')!.getAttribute('data-color')).toBe('blue');
      expect(ui.$('[aria-label="List icon"] [aria-checked="true"]')!.textContent).toBe('🎁');
    });
  }
});

describe('a list I own', () => {
  it('can be restyled, says everyone sees it, and the choice is saved on the list', async () => {
    ui = await boot();
    await ui.add('New list name', 'Mine');
    const e = ui.app.engine!;
    const id = e.listIds()[0];
    await ui.click(ui.$('button[aria-label="List options"]'));
    await ui.clickText('[role="menuitem"]', 'List appearance');
    expect(ui.$('.look-note')).toBeNull();
    expect(ui.$('.look')!.textContent).toContain('Everyone on this list sees the same');
    expect(ui.$$<HTMLButtonElement>('.swatch').every((b) => !b.disabled)).toBe(true);
    await ui.click(ui.$('.swatch[data-color="purple"]'));
    expect(e.prefs(id).color).toBe('purple');
    await ui.click(ui.$$('.icon-pick').find((b) => b.textContent === '🐶')!);
    expect(e.prefs(id).icon).toBe('🐶');
    // It went on the list itself (so others see it), not into a personal setting.
    await e.sync();
    const sent = ui.server.calls.filter((c) => c.path === '/api/sync/push').flatMap((c) => ((c.body as { changes: { type: string; fields: Record<string, unknown> }[] }).changes ?? []));
    expect(sent.some((c) => c.type === 'list' && 'color' in c.fields)).toBe(true);
    expect(sent.some((c) => c.type === 'listpref' && 'color' in c.fields)).toBe(false);
  });
});
