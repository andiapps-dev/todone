// @vitest-environment jsdom
// "Select tasks" in a list's ⋯ menu, what "Select all" then picks, the x key on a task with a ring, and "Uncheck
// all" under a finished task.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
  localStorage.clear();
});

async function shop() {
  ui = await boot();
  const e = ui.app.engine!;
  const list = e.createList('Shop');
  const trip = e.addTask(list, 'Trip')!;
  const pack = e.addTask(list, 'Pack', { parent: trip })!;
  const book = e.addTask(list, 'Book', { parent: trip })!;
  const milk = e.addTask(list, 'Milk')!;
  const eggs = e.addTask(list, 'Eggs')!;
  await ui.go(`#/l/${list}`);
  return { e, list, trip, pack, book, milk, eggs };
}
const items = async () => {
  await ui.click(ui.$('button[aria-label="List options"]'));
  return ui.$$('[role="menuitem"]').map((b) => b.textContent!.trim());
};
const choose = async () => {
  await ui.click(ui.$('button[aria-label="List options"]'));
  await ui.clickText('[role="menuitem"]', 'Select tasks');
};
const selectAll = () => ui.clickText('.select-bar button', 'Select all');
const picked = () => ui.app.selected.map((id) => ui.app.engine!.task(id)!.title).sort();
const press = async (title: string, key: string) => {
  const row = ui.$$('li.task').find((li) => li.querySelector(':scope > .task-line .title')?.textContent?.trim() === title)!;
  row.querySelector<HTMLElement>('.task-main')!.dispatchEvent(new KeyboardEvent('keydown', { key, bubbles: true, cancelable: true }));
  await ui.settle();
};

describe('Select tasks in the list menu', () => {
  it('starts with nothing picked, and Select all then picks the level on screen', async () => {
    await shop();
    await choose();
    expect(ui.$('.select-bar .count')!.textContent).toBe('Pick tasks');
    await selectAll();
    expect(picked()).toEqual(['Eggs', 'Milk', 'Trip']);
  });

  it('inside a task picks its subtasks', async () => {
    const t = await shop();
    await ui.go(`#/l/${t.list}/z/${t.trip}`);
    await choose();
    await selectAll();
    expect(picked()).toEqual(['Book', 'Pack']);
  });

  it('leaves done tasks that are hidden alone', async () => {
    const t = await shop();
    t.e.complete(t.milk, true, '2026-11-30');
    await ui.settle();
    await ui.click(ui.$('button[aria-label="List options"]'));
    await ui.clickText('[role="menuitem"]', 'Hide done');
    await choose();
    await selectAll();
    expect(picked()).toEqual(['Eggs', 'Trip']);
  });

  it('is not offered with only one task, or while already picking', async () => {
    const t = await shop();
    await choose();
    expect(await items()).not.toContain('Select tasks');
    ui.app.endSelect();
    t.e.deleteMany([t.milk, t.eggs]);
    await ui.go('#/');
    await ui.go(`#/l/${t.list}`);
    expect(await items()).not.toContain('Select tasks');
  });
});

describe('the x key on a list page', () => {
  it('does not tick a task that shows a ring', async () => {
    const t = await shop();
    await press('Trip', 'x');
    expect([t.trip, t.pack, t.book].map((id) => t.e.task(id)!.completed)).toEqual([false, false, false]);
  });

  it('still ticks and unticks one with a checkbox', async () => {
    const t = await shop();
    await press('Milk', 'x');
    expect(t.e.task(t.milk)!.completed).toBe(true);
    await press('Milk', 'x');
    expect(t.e.task(t.milk)!.completed).toBe(false);
  });
});

describe('Uncheck all under a finished task', () => {
  it('reopens it and what is above, says so, and Undo puts everything back', async () => {
    const t = await shop();
    const socks = t.e.addTask(t.list, 'Socks', { parent: t.pack })!;
    t.e.complete(t.trip, true, '2026-11-30');
    await ui.go(`#/l/${t.list}/z/${t.pack}`);
    await ui.click(ui.$('button[aria-label="List options"]'));
    await ui.clickText('[role="menuitem"]', 'Uncheck all');
    const done = () => [socks, t.pack, t.trip, t.book].map((id) => t.e.task(id)!.completed);
    expect(done()).toEqual([false, false, false, true]); // Book is beside it, not above: still done
    expect(ui.$('.toast')!.textContent).toContain('“Trip” reopened');
    await ui.click(ui.$('.toast .link'));
    expect(done()).toEqual([true, true, true, true]);
  });
});

describe('Select all in a list filtered to my tasks', () => {
  it('skips a parent that is showing only as the way to one of mine', async () => {
    const ME = 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa1';
    const OLGA = 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa2';
    const LIST = '11111111-1111-4111-8111-1111111111e5';
    const id = (n: number) => `22222222-2222-4222-8222-2222222222e${n}`;
    ui = await boot({ user: { id: ME, username: 'sam', displayName: 'Sam' } });
    const stamp = '0000000000001-0000-srv';
    const person = (userId: string, name: string, role: string) => ({ userId, username: name.toLowerCase(), displayName: name, role });
    const task = (n: number, title: string, f: Record<string, unknown> = {}) => ({
      type: 'task',
      id: id(n),
      listId: LIST,
      rev: 2,
      fields: Object.fromEntries(Object.entries({ list_id: LIST, parent_id: null, title, position: `V${n}`, ...f }).map(([k, v]) => [k, { value: v, stamp }])),
    });
    ui.server.on('/api/sync/pull', () => ({
      json: {
        lists: [{ id: LIST, owner: person(OLGA, 'Olga', 'owner'), role: 'editor', version: 1, members: [person(ME, 'Sam', 'editor')] }],
        entities: [
          { type: 'list', id: LIST, listId: LIST, fields: { name: { value: 'Chores', stamp } }, rev: 1 },
          task(1, 'Kitchen'), // nobody's, with one of mine under it
          task(2, 'Dishes', { parent_id: id(1), assignee: ME }),
          task(3, 'Laundry', { assignee: ME }),
          task(4, 'Bins', { assignee: ME }),
        ],
        removed: [],
      },
    }));
    await ui.app.engine!.sync();
    await ui.settle();
    await ui.go(`#/l/${LIST}`);
    await ui.click(ui.find('.seg > button', 'Me'));
    expect(ui.text()).toContain('Kitchen');
    await choose();
    await selectAll();
    expect(picked()).toEqual(['Bins', 'Laundry']);
  });
});
