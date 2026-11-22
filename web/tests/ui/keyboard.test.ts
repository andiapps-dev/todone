// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { setUsingKeyboard } from '../../src/lib/focusmode';
import { boot } from './harness';

vi.setConfig({ testTimeout: 20_000 });

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  setUsingKeyboard(false);
  vi.unstubAllGlobals();
});

/** Press a key on an element, as a keyboard does (it bubbles, so the page's handlers and the keyboard tracker see it). */
async function press(target: Element | null, key: string, o: { shiftKey?: boolean } = {}): Promise<KeyboardEvent> {
  const ev = new KeyboardEvent('keydown', { key, bubbles: true, cancelable: true, ...o });
  (target ?? document.body).dispatchEvent(ev);
  await ui.settle();
  return ev;
}
const rows = () => ui.$$('ul.tasks > li.task');
const row = (title: string) => rows().find((r) => r.querySelector('.title')?.textContent === title)!;
const main = (title: string) => row(title).querySelector<HTMLElement>('.task-main')!;
const focused = () => document.activeElement as HTMLElement | null;
const focusedTitle = () => focused()?.closest('li.task')?.querySelector('.title')?.textContent ?? null;
const titles = () => rows().map((r) => r.querySelector('.title')!.textContent!.trim());
const live = () => ui.$('[role="status"].sr-only')!.textContent!.replace(/​/g, '');

/** A list "Chores" with the given tasks in reading order, opened. */
async function chores(...names: string[]) {
  ui = await boot();
  await ui.add('New list name', 'Chores');
  for (const n of [...names].reverse()) await ui.add('New task', n);
  return ui;
}

/** Party > (Day of > Cake), Before;  Other. Opened at the top of the list. */
async function plan() {
  ui = await boot();
  const e = ui.app.engine!;
  const list = e.createList('Plans');
  const add = (title: string, parent: string | null = null) => e.addTask(list, title, { parent, index: -1 })!;
  const party = add('Party');
  const dayOf = add('Day of', party);
  const cake = add('Cake', dayOf);
  const before = add('Before', party);
  const other = add('Other');
  await ui.go(`#/l/${list}`);
  return { e, list, party, dayOf, cake, before, other };
}

describe('moving between tasks', () => {
  it('goes down and up with the arrows and j and k, and to the ends with Home and End', async () => {
    await chores('A', 'B', 'C');
    main('A').focus();
    await press(main('A'), 'ArrowDown');
    expect(focusedTitle()).toBe('B');
    await press(main('B'), 'j');
    expect(focusedTitle()).toBe('C');
    await press(main('C'), 'ArrowUp');
    expect(focusedTitle()).toBe('B');
    await press(main('B'), 'k');
    expect(focusedTitle()).toBe('A');
    await press(main('A'), 'End');
    expect(focusedTitle()).toBe('C');
    await press(main('C'), 'Home');
    expect(focusedTitle()).toBe('A');
  });

  it('stays on the first task going up, and goes from the last task down into the add bar', async () => {
    await chores('A', 'B');
    await press(main('A'), 'ArrowUp');
    expect(focusedTitle()).toBe('A');
    await press(main('B'), 'ArrowDown');
    expect(focused()).toBe(ui.$('form.composer input'));
  });

  it('works from the checkbox inside a row as well as from its title', async () => {
    await chores('A', 'B');
    const box = row('A').querySelector<HTMLElement>('input.check')!;
    box.focus();
    await press(box, 'ArrowDown');
    expect(focusedTitle()).toBe('B');
  });

  it('shows which task you are on', async () => {
    await chores('A');
    expect(ui.$('li.task')).not.toBeNull();
    const css = (await import('node:fs')).readFileSync('src/app.css', 'utf8');
    expect(css).toMatch(/li\.task:has\(:focus-visible\)\s*\{[^}]*background/);
    expect(css).toMatch(/\.task-main:focus-visible\s*\{[^}]*outline-offset/);
  });
});

describe('acting on the task you are on', () => {
  it('x ticks and unticks, says so for a screen reader, and keeps the focus on the task', async () => {
    await chores('A', 'B');
    main('B').focus();
    await press(main('B'), 'x');
    expect(row('B').classList.contains('done')).toBe(true);
    expect(live()).toBe('B: done');
    expect(focusedTitle()).toBe('B');
    await press(main('B'), 'x');
    expect(row('B').classList.contains('done')).toBe(false);
    expect(live()).toBe('B: not done');
  });

  it('s stars and unstars', async () => {
    await chores('A');
    await press(main('A'), 's');
    expect(row('A').querySelector('.star-btn.on')).not.toBeNull();
    expect(live()).toBe('A: important');
    await press(main('A'), 's');
    expect(row('A').querySelector('.star-btn.on')).toBeNull();
  });

  it('e opens the details, and closing them puts the focus back on the task', async () => {
    await chores('A', 'B');
    main('B').focus();
    await press(main('B'), 'e');
    expect(ui.$<HTMLInputElement>('.sheet .sheet-title')!.value).toBe('B');
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
    await ui.settle();
    expect(ui.$('.sheet')).toBeNull();
    expect(focusedTitle()).toBe('B');
  });

  it('m opens the task\'s menu (dates, move, duplicate)', async () => {
    await chores('A');
    await press(main('A'), 'm');
    expect(ui.$('.actions-title')!.textContent).toBe('A');
  });

  it('Delete deletes it with an Undo, and moves the focus to a neighbour, not to nowhere', async () => {
    await chores('A', 'B', 'C');
    await press(main('B'), 'Delete');
    expect(titles()).toEqual(['A', 'C']);
    expect(ui.$('.toast')!.textContent).toContain('Deleted “B”');
    expect(focusedTitle()).toBe('C');
    await ui.click(ui.$('.toast .link'));
    expect(titles()).toEqual(['A', 'B', 'C']);
  });

  it('deleting the only task leaves the focus in the add bar', async () => {
    await chores('A');
    await press(main('A'), 'Delete');
    expect(titles()).toEqual([]);
    expect(focused()).toBe(ui.$('form.composer input'));
  });

  it('does nothing the person is not allowed to do: a delete or a tick on a list they can only view', async () => {
    ui = await boot({ user: { id: 'bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbb09', username: 'sam', displayName: 'Sam' } });
    const OLGA = 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa1';
    const LIST = '11111111-1111-4111-8111-1111111111f9';
    const stamp = '0000000000001-0000-srv';
    const f = (o: Record<string, unknown>) => Object.fromEntries(Object.entries(o).map(([k, v]) => [k, { value: v, stamp, by: OLGA }]));
    ui.server.on('/api/sync/pull', () => ({
      json: {
        lists: [{ id: LIST, owner: { userId: OLGA, username: 'olga', displayName: 'Olga', role: 'owner' }, role: 'viewer', version: 2, members: [] }],
        entities: [
          { type: 'list', id: LIST, listId: LIST, fields: f({ name: 'Family' }), rev: 1 },
          { type: 'task', id: '22222222-2222-4222-8222-222222222290', listId: LIST, rev: 2, fields: f({ list_id: LIST, parent_id: null, title: 'Milk', position: 'V1' }) },
        ],
        removed: [],
      },
    }));
    await ui.app.engine!.sync();
    await ui.settle();
    await ui.go(`#/l/${LIST}`);
    expect(ui.app.engine!.canEdit(LIST)).toBe(false);
    for (const k of ['x', 's', 'Delete']) await press(main('Milk'), k);
    expect(row('Milk').classList.contains('done')).toBe(false);
    expect(ui.app.engine!.task('22222222-2222-4222-8222-222222222290')!.deleted).toBe(false);
    await press(main('Milk'), 'm'); // the menu is for editing: they get the details instead
    expect(ui.$('.sheet')).not.toBeNull();
  });

  it('ignores the keys while picking several, and while typing in the add bar', async () => {
    await chores('A', 'B');
    ui.app.startSelect(ui.app.engine!.tasks(ui.app.engine!.listIds()[0], null)[0].id);
    await ui.settle();
    await press(main('A'), 'Delete');
    expect(titles()).toEqual(['A', 'B']);
    ui.app.endSelect();
    await ui.settle();
    const bar = ui.$<HTMLInputElement>('form.composer input')!;
    bar.focus();
    for (const k of ['x', 's', 'j', 'e', 'm']) await press(bar, k);
    expect(focused()).toBe(bar);
    expect(rows().some((r) => r.classList.contains('done'))).toBe(false);
  });
});

describe('going in and up', () => {
  it('→ goes into a task, and the focus lands on its first subtask', async () => {
    const t = await plan();
    main('Party').focus();
    await press(main('Party'), 'ArrowRight');
    expect(location.hash).toBe(`#/l/${t.list}/z/${t.party}`);
    expect(ui.$('.zoom-title')!.textContent).toBe('Party');
    await ui.settle();
    expect(focusedTitle()).toBe('Day of');
  });

  it('a task with nothing under it opens onto the add bar, ready to type', async () => {
    const t = await plan();
    main('Other').focus();
    await press(main('Other'), 'ArrowRight');
    expect(location.hash).toBe(`#/l/${t.list}/z/${t.other}`);
    await ui.settle();
    expect(focused()).toBe(ui.$('form.composer input'));
  });

  it('← and Backspace go up a level, with the focus back on the task you came out of', async () => {
    const t = await plan();
    await ui.go(`#/l/${t.list}/z/${t.party}`);
    main('Day of').focus();
    await press(main('Day of'), 'ArrowRight');
    expect(ui.$('.zoom-title')!.textContent).toBe('Day of');
    await press(main('Cake'), 'ArrowLeft');
    expect(location.hash).toBe(`#/l/${t.list}/z/${t.party}`);
    await ui.settle();
    expect(focusedTitle()).toBe('Day of'); // where you were
    await press(main('Day of'), 'Backspace');
    expect(location.hash).toBe(`#/l/${t.list}`);
    await ui.settle();
    expect(focusedTitle()).toBe('Party');
  });

  it('← at the top of the list does nothing (it is not a way to the lists)', async () => {
    const t = await plan();
    await press(main('Party'), 'ArrowLeft');
    expect(location.hash).toBe(`#/l/${t.list}`);
  });

  it('Enter on a task still goes in (a button\'s own behaviour)', async () => {
    const t = await plan();
    await ui.click(main('Party'));
    expect(location.hash).toBe(`#/l/${t.list}/z/${t.party}`);
  });
});

describe('Escape backs out one step', () => {
  const esc = async () => {
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true }));
    await ui.settle();
  };

  it('goes up a level when nothing else is open, and stops at the top of the list', async () => {
    const t = await plan();
    await ui.go(`#/l/${t.list}/z/${t.dayOf}`);
    await esc();
    expect(location.hash).toBe(`#/l/${t.list}/z/${t.party}`);
    await esc();
    expect(location.hash).toBe(`#/l/${t.list}`);
    await esc();
    expect(location.hash).toBe(`#/l/${t.list}`); // already at the top
  });

  it('closes a sheet first, and only the sheet', async () => {
    const t = await plan();
    await ui.go(`#/l/${t.list}/z/${t.party}`);
    await ui.click(ui.$('.zoom-details'));
    expect(ui.$('.sheet')).not.toBeNull();
    await esc();
    expect(ui.$('.sheet')).toBeNull();
    expect(location.hash).toBe(`#/l/${t.list}/z/${t.party}`); // still on the same page
  });

  it('closes a menu first, and only the menu', async () => {
    const t = await plan();
    await ui.go(`#/l/${t.list}/z/${t.party}`);
    await ui.click(ui.$('button[aria-label="List options"]'));
    expect(ui.$('[role="menu"]')).not.toBeNull();
    await esc();
    expect(ui.$('[role="menu"]')).toBeNull();
    expect(location.hash).toBe(`#/l/${t.list}/z/${t.party}`);
  });

  it('ends picking several first, and only that', async () => {
    const t = await plan();
    await ui.go(`#/l/${t.list}/z/${t.party}`);
    ui.app.startSelect(t.dayOf);
    await ui.settle();
    await esc();
    expect(ui.app.selecting).toBe(false);
    expect(location.hash).toBe(`#/l/${t.list}/z/${t.party}`);
  });

  it('in the add bar leaves it for the first task instead of going up', async () => {
    const t = await plan();
    await ui.go(`#/l/${t.list}/z/${t.party}`);
    const bar = ui.$<HTMLInputElement>('form.composer input')!;
    bar.focus();
    await press(bar, 'Escape');
    expect(location.hash).toBe(`#/l/${t.list}/z/${t.party}`);
    expect(focusedTitle()).toBe('Day of');
  });
});

describe('reordering from the keyboard', () => {
  it('Shift+↓ and Shift+↑ move the task, keep the focus on it, and say where it went', async () => {
    await chores('A', 'B', 'C');
    main('A').focus();
    await press(main('A'), 'ArrowDown', { shiftKey: true });
    expect(titles()).toEqual(['B', 'A', 'C']);
    expect(focusedTitle()).toBe('A');
    expect(live()).toBe('A: moved down, now 2 of 3');
    await press(main('A'), 'ArrowDown', { shiftKey: true });
    expect(titles()).toEqual(['B', 'C', 'A']);
    await press(main('A'), 'ArrowDown', { shiftKey: true }); // already last
    expect(titles()).toEqual(['B', 'C', 'A']);
    await press(main('A'), 'ArrowUp', { shiftKey: true });
    expect(titles()).toEqual(['B', 'A', 'C']);
    expect(live()).toBe('A: moved up, now 2 of 3');
  });

  it('cannot move the first one up, and the order is kept for everyone (it is a real change)', async () => {
    await chores('A', 'B');
    await press(main('A'), 'ArrowUp', { shiftKey: true });
    expect(titles()).toEqual(['A', 'B']);
    await press(main('A'), 'ArrowDown', { shiftKey: true });
    await ui.app.engine!.sync();
    expect(ui.app.engine!.status.pending).toBe(0);
    expect(ui.app.engine!.tasks(ui.app.engine!.listIds()[0], null).map((t) => t.title)).toEqual(['B', 'A']);
  });

  it('works one level down too, among that task\'s own subtasks', async () => {
    const t = await plan();
    await ui.go(`#/l/${t.list}/z/${t.party}`);
    await press(main('Day of'), 'ArrowDown', { shiftKey: true });
    expect(titles()).toEqual(['Before', 'Day of']);
    expect(t.e.tasks(t.list, t.party, 'manual').map((x) => x.title)).toEqual(['Before', 'Day of']);
  });

  it('does nothing in a sorted list, or while done tasks are hidden, where a position would mean the wrong place', async () => {
    await chores('B', 'A', 'C');
    const id = ui.app.engine!.listIds()[0];
    const manual = () => ui.app.engine!.tasks(id, null, 'manual').map((t) => t.title);
    expect(manual()).toEqual(['B', 'A', 'C']);
    await ui.click(ui.$('button[aria-label="List options"]'));
    await ui.clickText('[role="menuitemradio"]', 'A → Z');
    const shown = titles();
    expect(shown).toEqual(['A', 'B', 'C']);
    await press(main('B'), 'ArrowDown', { shiftKey: true }); // would put B last in your own order, if it were allowed
    expect(titles()).toEqual(shown);
    expect(manual()).toEqual(['B', 'A', 'C']); // and the order underneath was not touched either
    await ui.click(ui.$('button[aria-label="List options"]'));
    await ui.clickText('[role="menuitemradio"]', 'My order');
    await press(main('B'), 'x');
    await ui.click(ui.$('button[aria-label="List options"]'));
    await ui.clickText('[role="menuitem"]', 'Hide done');
    const hidden = titles();
    expect(hidden).toEqual(['A', 'C']);
    await press(main('C'), 'ArrowUp', { shiftKey: true }); // would put C first in your own order, if it were allowed
    expect(titles()).toEqual(hidden);
    expect(manual()).toEqual(['B', 'A', 'C']);
  });
});

describe('where the focus goes, and where it does not', () => {
  it('goes into the list when a person on the keyboard opens one, and onto the first task', async () => {
    ui = await boot();
    await ui.add('New list name', 'Chores');
    await ui.add('New task', 'A');
    await ui.go('#/');
    const card = ui.$<HTMLElement>('a.list-card')!;
    card.focus();
    await press(card, 'Tab'); // a key press: the person is on the keyboard
    await ui.go(card.getAttribute('href')!);
    await ui.settle();
    expect(focusedTitle()).toBe('A');
  });

  it('is left alone for someone using a finger or a mouse', async () => {
    const t = await plan();
    window.dispatchEvent(new Event('pointerdown')); // a tap
    expect(document.activeElement === document.body || !document.activeElement?.closest('li.task')).toBe(true);
    await ui.click(main('Party'));
    expect(location.hash).toBe(`#/l/${t.list}/z/${t.party}`);
    await ui.settle();
    expect(focusedTitle()).toBeNull(); // nothing was moved for them
  });

  it('does not take the focus from a sheet or the add bar that already has it', async () => {
    const t = await plan();
    const bar = ui.$<HTMLInputElement>('form.composer input')!;
    bar.focus();
    await press(bar, 'Tab');
    await ui.go(`#/l/${t.list}/z/${t.party}`);
    await ui.settle();
    expect(focused()?.closest('form.composer') ?? null).not.toBeNull();
  });
});

describe('the lists screen', () => {
  async function lists() {
    ui = await boot();
    for (const n of ['One', 'Two']) await ui.add('New list name', n), await ui.go('#/');
    await ui.settle();
  }

  it('moves between the cards with the arrows or j and k, and from the last one down into the add bar', async () => {
    await lists();
    const cards = ui.$$<HTMLElement>('a.view-card, a.review-card, a.list-card');
    expect(cards.length).toBeGreaterThanOrEqual(5);
    cards[0].focus();
    await press(cards[0], 'ArrowDown');
    expect(focused()).toBe(cards[1]);
    await press(cards[1], 'j');
    expect(focused()).toBe(cards[2]);
    await press(cards[2], 'k');
    expect(focused()).toBe(cards[1]);
    await press(cards[1], 'End');
    expect(focused()).toBe(cards[cards.length - 1]);
    await press(cards[cards.length - 1], 'ArrowDown');
    expect(focused()).toBe(ui.$('form.composer input'));
    await press(cards[0], 'Home');
    expect(focused()).toBe(cards[0]);
  });

  it('copes with a key that comes from the window itself rather than from any element', async () => {
    await lists();
    const errors: unknown[] = [];
    const catcher = (e: ErrorEvent) => errors.push(e.error);
    window.addEventListener('error', catcher);
    for (const key of ['ArrowDown', 'j', 'Escape', 'x']) window.dispatchEvent(new KeyboardEvent('keydown', { key, bubbles: true, cancelable: true }));
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowDown', bubbles: true }));
    await ui.settle();
    window.removeEventListener('error', catcher);
    expect(errors).toEqual([]);
  });

  it('leaves the keys alone when typing, and with a modifier', async () => {
    await lists();
    const bar = ui.$<HTMLInputElement>('form.composer input')!;
    bar.focus();
    await press(bar, 'j');
    expect(focused()).toBe(bar);
    const card = ui.$<HTMLElement>('a.list-card')!;
    card.focus();
    const ev = new KeyboardEvent('keydown', { key: 'ArrowDown', ctrlKey: true, bubbles: true, cancelable: true });
    card.dispatchEvent(ev);
    expect(ev.defaultPrevented).toBe(false);
  });
});

describe('the help sheet', () => {
  it('lists the keys for a task as well as the page keys', async () => {
    await chores('A');
    await press(document.body, '?');
    const text = ui.$('.sheet')!.textContent!;
    expect(text).toContain('Keyboard shortcuts');
    for (const w of ['Move between tasks', 'Go up a level', 'Tick or untick', 'Move the task up or down', 'Close what is open, or go up a level']) expect(text, w).toContain(w);
  });
});
