// @vitest-environment jsdom
// Every action the list's ⋯ menu offers, in every situation: each role, each level of a list, and the states that add
// or remove items. menu-inventory.before.json is the record taken from the flat menu before it was split into pages;
// everything in it must still be reachable, as many times over, so nothing is lost when the menu is rearranged.
import { describe, expect, it, vi } from 'vitest';
import { boot } from './harness';
import { saveHideDone } from '../../src/lib/hidedone';
import before from './menu-inventory.before.json';

vi.setConfig({ testTimeout: 600_000 });
const was = before as Record<string, string[]>;
/** Renamed since the record was taken. */
const NOW: Record<string, string> = { 'Copy list': 'Copy as text', 'Recent activity': 'List activity' };
/** Inside a task these act on that task, and are in its quick actions (“Task actions…”). */
const OF_THE_TASK = new Set(['Mark done', 'Mark not done', 'Mark as important', 'Remove from Important', 'Keep on top', 'Stop keeping on top', 'Move…', 'Duplicate', 'Pin as shortcut', 'Remove shortcut', 'Delete']);

const count = (items: string[]) => items.reduce((n, x) => n.set(x, (n.get(x) ?? 0) + 1), new Map<string, number>());
/** What was offered before and cannot be reached now. */
function lost(old: string[], now: string[]): string[] {
  const menu = count(now.filter((x) => !x.startsWith('task: ')));
  const task = count(now.filter((x) => x.startsWith('task: ')).map((x) => x.slice(6).replace(/ \(\d+ set\)$/, '')));
  return [...count(old.map((x) => NOW[x] ?? x))].filter(([x, n]) => ((OF_THE_TASK.has(x) ? task : menu).get(x) ?? 0) < n).map(([x]) => x);
}

const LIST = '11111111-1111-4111-8111-1111111111aa';
const OLGA = 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa';
const ED = 'bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb';
const stamp = '0000000000001-0000-srv';
const T = (n: number) => `22222222-2222-4222-8222-${String(n).padStart(12, '0')}`;
const CAT = '33333333-3333-4333-8333-333333333333';
type Role = 'owner' | 'editor' | 'helper' | 'viewer';
const VARIANTS = ['plain', 'shared', 'cats', 'hidden', 'sorted', 'nodone', 'pinned', 'archived', 'mealie', 'flagged', 'single'] as const;
const LEVELS = ['root', 'sub', 'leaf', 'donesub'] as const;

type UI = Awaited<ReturnType<typeof boot>>;

async function make(role: Role, variant: string): Promise<UI> {
  const ui: UI = await boot(variant === 'mealie' ? { setup: (s) => s.on('/api/me', () => ({ json: { id: '00000000-0000-4000-8000-00000000abcd', username: 'sam', displayName: 'Sam', mealie: true } })) } : {});
  const me = ui.app.user!;
  const person = (userId: string, username: string, r: string) => ({ userId, username, displayName: username, role: r });
  const solo = role === 'owner' && variant !== 'shared';
  const owner = role === 'owner' ? person(me.id, me.username, 'owner') : person(OLGA, 'olga', 'owner');
  const members = solo ? [] : role === 'owner' ? [person(ED, 'ed', 'editor')] : [person(me.id, me.username, role), person(ED, 'ed', 'editor')];
  const f = (v: unknown) => ({ value: v, stamp });
  const flagged = variant === 'flagged';
  const task = (n: number, title: string, position: string, extra: Record<string, unknown> = {}) => ({
    type: 'task',
    id: T(n),
    listId: LIST,
    rev: 2,
    fields: Object.fromEntries(Object.entries({ list_id: LIST, parent_id: null, title, position, completed: false, ...(flagged ? { important: true, on_top: true } : {}), ...extra }).map(([k, v]) => [k, f(v)])),
  });
  const done = variant !== 'nodone';
  const entities =
    variant === 'single'
      ? [task(1, 'Only', 'A')]
      : [
          // done above open, at both levels, so "Move done to bottom" applies
          task(1, 'Done first', 'A', { completed: done }),
          task(2, 'Open', 'B'),
          task(3, 'Sub', 'C'),
          task(4, 'sub done', 'A', { parent_id: T(3), completed: done }),
          task(5, 'sub open', 'B', { parent_id: T(3) }),
          task(6, 'sub open 2', 'C', { parent_id: T(3) }),
          task(7, 'Leaf', 'D'),
          task(8, 'Donesub', 'E', { completed: done }),
          task(9, 'under done', 'A', { parent_id: T(8), completed: done }),
        ];
  const cats = variant === 'cats' ? [{ type: 'category', id: CAT, listId: LIST, rev: 2, fields: { list_id: f(LIST), name: f('Aisle'), color: f('red'), position: f('A') } }] : [];
  ui.server.on('/api/sync/pull', () => ({ json: { lists: [{ id: LIST, owner, role, version: 1, members }], entities: [{ type: 'list', id: LIST, listId: LIST, fields: { name: f('Chores') }, rev: 1 }, ...cats, ...entities], removed: [] } }));
  await ui.app.engine!.sync();
  await ui.settle();
  const e = ui.app.engine!;
  if (variant === 'sorted') e.setSortMode(LIST, 'alpha');
  if (variant === 'pinned') e.setPrefs(LIST, { pinned: true });
  if (variant === 'archived') e.setPrefs(LIST, { archived: true });
  if (variant === 'hidden') saveHideDone(LIST, true);
  if (flagged) e.setTaskPinned(T(3), true);
  await ui.settle();
  return ui;
}

const label = (el: Element) => el.textContent!.replace(/[✓›]/g, '').replace(/\s+/g, ' ').trim();

async function collect(ui: UI): Promise<string[]> {
  const found: string[] = [];
  await ui.click(ui.$('button[aria-label="List options"]'));
  // Folds that open in place (the flat menu had these).
  for (let i = 0; i < 6; i++) {
    const closed = ui.$('.menu-sub-head[aria-expanded="false"]');
    if (!closed) break;
    await ui.click(closed);
  }
  const items = () => ui.$$<HTMLElement>('.menu [role^="menuitem"]').filter((b) => !b.closest('[hidden]'));
  // Pages that replace one another: walk every one of them.
  const walk = async (): Promise<void> => {
    const here = items();
    for (const b of here) {
      if (b.dataset.page || b.classList.contains('menu-sub-head') || 'back' in b.dataset || 'actions' in b.dataset) continue;
      found.push(label(b) + (b.getAttribute('aria-checked') === 'true' ? ' [on]' : ''));
    }
    for (const page of here.map((b) => b.dataset.page).filter(Boolean)) {
      await ui.click(items().find((b) => b.dataset.page === page)!);
      await walk();
      await ui.click(ui.$('.menu [data-back]'));
    }
  };
  await walk();
  const actions = ui.$('.menu [data-actions]');
  if (actions) {
    await ui.click(actions);
    for (const b of ui.$$('.action-list button')) found.push('task: ' + label(b));
    await ui.click(ui.$('button[aria-label="Close"]'));
  } else await ui.click(ui.$('button[aria-label="List options"]'));
  return found.sort();
}

describe('the list menu inventory', () => {
  for (const role of ['owner', 'editor', 'helper', 'viewer'] as Role[]) {
    it(`for the ${role}`, async () => {
      for (const variant of VARIANTS) {
        const ui = await make(role, variant);
        for (const level of LEVELS) {
          if (variant === 'single' && level !== 'root') continue;
          const zoom = { root: '', sub: T(3), leaf: T(7), donesub: T(8) }[level];
          await ui.go('#/');
          await ui.go(`#/l/${LIST}${zoom ? `/z/${zoom}` : ''}`);
          const at = `${role} ${variant} ${level}`;
          expect(was[at], at).toBeDefined();
          expect(lost(was[at], await collect(ui)), at).toEqual([]);
        }
        ui.close();
        vi.unstubAllGlobals();
      }
    });
  }
});
