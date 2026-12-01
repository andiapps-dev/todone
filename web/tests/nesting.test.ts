import 'fake-indexeddb/auto';
import { afterEach, describe, expect, it } from 'vitest';
import { Api } from '../src/lib/api';
import { Engine } from '../src/lib/engine';
import { MAX_TASK_DEPTH } from '../src/lib/schema';

let n = 0;
const live: Engine[] = [];

async function offline(): Promise<Engine> {
  const api = new Api({ base: 'http://127.0.0.1:1', fetch: () => Promise.reject(new TypeError('offline')) });
  const e = await Engine.open({ api, dbName: `nest-${process.pid}-${Date.now()}-${n++}`, userId: 'u' });
  live.push(e);
  return e;
}
afterEach(() => {
  for (const e of live.splice(0)) {
    e.stop();
    try {
      e.close();
    } catch {
      /* already closed */
    }
  }
});

/**
 * Party
 *   Day of
 *     At home
 *       Pies
 *       Napkins
 *     At place
 *   Before
 * Other
 */
function party(e: Engine) {
  const list = e.createList('Plans');
  // Subtasks are appended so the tree below reads in order.
  const add = (title: string, parent: string | null = null) => e.addTask(list, title, parent ? { parent, index: -1 } : {})!;
  const partyT = add('Party');
  const dayOf = add('Day of', partyT);
  const atHome = add('At home', dayOf);
  const pies = add('Pies', atHome);
  const napkins = add('Napkins', atHome);
  const atPlace = add('At place', dayOf);
  const before = add('Before', partyT);
  const other = add('Other');
  return { list, partyT, dayOf, atHome, pies, napkins, atPlace, before, other };
}

describe('how deep a task sits', () => {
  it('counts from 1 for a task in the list itself', async () => {
    const e = await offline();
    const t = party(e);
    expect([t.partyT, t.dayOf, t.atHome, t.pies].map((id) => e.depth(id))).toEqual([1, 2, 3, 4]);
    expect(e.depth('00000000-0000-4000-8000-000000000000')).toBe(0);
    expect(MAX_TASK_DEPTH).toBe(10);
  });

  it('names the tasks above, outermost first, as a path', async () => {
    const e = await offline();
    const t = party(e);
    expect(e.ancestors(t.pies).map((a) => a.title)).toEqual(['Party', 'Day of', 'At home']);
    expect(e.pathOf(t.pies)).toBe('Party › Day of › At home');
    expect(e.pathOf(t.dayOf)).toBe('Party');
    expect(e.pathOf(t.partyT)).toBe('');
    expect(e.ancestors('00000000-0000-4000-8000-000000000000')).toEqual([]);
  });

  it('lists everything under a task at every level, parents first, in list order', async () => {
    const e = await offline();
    const t = party(e);
    expect(e.descendants(t.partyT).map((d) => d.title)).toEqual(['Day of', 'At home', 'Pies', 'Napkins', 'At place', 'Before']);
    expect(e.descendants(t.atHome).map((d) => d.title)).toEqual(['Pies', 'Napkins']);
    expect(e.descendants(t.pies)).toEqual([]);
    expect(e.descendants('00000000-0000-4000-8000-000000000000')).toEqual([]);
  });

  it('keeps each level in its own order, including after a reorder', async () => {
    const e = await offline();
    const t = party(e);
    e.reorder(t.napkins, 0);
    expect(e.tasks(t.list, t.atHome).map((x) => x.title)).toEqual(['Napkins', 'Pies']);
    expect(e.descendants(t.partyT).map((d) => d.title)).toEqual(['Day of', 'At home', 'Napkins', 'Pies', 'At place', 'Before']);
  });

  it('sorts each level on its own (A to Z here, not My order)', async () => {
    const e = await offline();
    const t = party(e);
    expect(e.tasks(t.list, t.dayOf, 'alpha').map((x) => x.title)).toEqual(['At home', 'At place']);
    expect(e.tasks(t.list, null, 'alpha').map((x) => x.title)).toEqual(['Other', 'Party']);
  });
});

describe('what is done, counting every level', () => {
  it('reports progress over everything nested, not only the first level', async () => {
    const e = await offline();
    const t = party(e);
    expect(e.progress(t.partyT)).toEqual({ done: 0, total: 6 });
    e.setCompleted(t.pies, true);
    e.setCompleted(t.before, true);
    expect(e.progress(t.partyT)).toEqual({ done: 2, total: 6 });
    expect(e.progress(t.atHome)).toEqual({ done: 1, total: 2 });
    expect(e.progress(t.pies)).toEqual({ done: 0, total: 0 });
  });

  it('list counts include every level and every overdue task', async () => {
    const e = await offline();
    const t = party(e);
    e.setDue(t.pies, '2020-01-01'); // overdue, four levels down
    e.setCompleted(t.napkins, true);
    const s = e.stats(t.list, '2026-11-21');
    expect(s).toMatchObject({ tasks: 2, tasksLeft: 2, subtasks: 6, subtasksDone: 1, overdue: 1 });
  });

  it('Check all reaches every level below a task and Undo puts each back as it was', async () => {
    const e = await offline();
    const t = party(e);
    e.setCompleted(t.napkins, true); // already done: left alone, and still done after Undo
    const undo = e.setAllSubtasks(t.partyT, true);
    expect(e.descendants(t.partyT).every((d) => d.completed)).toBe(true);
    expect(e.task(t.partyT)!.completed).toBe(true); // everything under it is done, so it is too
    expect(e.task(t.other)!.completed).toBe(false); // and a sibling task is untouched
    undo();
    expect(e.descendants(t.partyT).filter((d) => d.completed).map((d) => d.title)).toEqual(['Napkins']);
    e.setAllSubtasks(t.atHome, true); // a branch on its own
    expect(e.progress(t.atHome)).toEqual({ done: 2, total: 2 });
    expect(e.progress(t.partyT).done).toBe(3); // Napkins, At home, and the task over it
  });

  it('Uncheck all in a list clears every level', async () => {
    const e = await offline();
    const t = party(e);
    for (const id of [t.partyT, t.pies, t.atPlace, t.other]) e.setCompleted(id, true);
    const { count, undo } = e.uncheckAll(t.list);
    expect(count).toBe(4);
    expect(e.stats(t.list, '2026-11-21').subtasksDone).toBe(0);
    undo();
    expect(e.stats(t.list, '2026-11-21')).toMatchObject({ tasksDone: 2, subtasksDone: 2 });
  });
});

describe('deleting something with things under it', () => {
  it('hides everything beneath, from the list, from search and from the counts, and restoring brings it all back', async () => {
    const e = await offline();
    const t = party(e);
    e.deleteTask(t.dayOf);
    expect(e.tasks(t.list, t.partyT).map((x) => x.title)).toEqual(['Before']);
    expect(e.isVisible(t.pies)).toBe(false);
    expect(e.isVisible(t.before)).toBe(true);
    const titles = e.searchIndex().map((i) => i.title);
    expect(titles).toEqual(expect.arrayContaining(['Party', 'Before', 'Other']));
    expect(titles).not.toEqual(expect.arrayContaining(['Pies']));
    expect(e.stats(t.list, '2026-11-21')).toMatchObject({ tasks: 2, subtasks: 1 });
    e.restoreTask(t.dayOf);
    expect(e.isVisible(t.pies)).toBe(true);
    expect(e.searchIndex().map((i) => i.title)).toContain('Pies');
    expect(e.stats(t.list, '2026-11-21')).toMatchObject({ tasks: 2, subtasks: 6 });
  });

  it('a reminder on something hidden does not show as due, and returns with it', async () => {
    const e = await offline();
    const t = party(e);
    e.addReminder(t.pies, new Date(Date.now() - 60_000).toISOString());
    expect(e.reminders()).toHaveLength(1);
    expect(e.reminders()[0].path).toBe('Party › Day of › At home');
    e.deleteTask(t.partyT); // the very top: everything four levels down goes with it
    expect(e.reminders()).toHaveLength(0);
    expect(e.dueCount()).toBe(0);
    e.restoreTask(t.partyT);
    expect(e.reminders()).toHaveLength(1);
  });

  it('search and Today show the path of a nested task, and match on it', async () => {
    const e = await offline();
    const t = party(e);
    const item = e.searchIndex().find((i) => i.id === t.pies)!;
    expect(item.path).toBe('Party › Day of › At home');
    expect(item.parentId).toBe(t.atHome);
    expect(e.searchIndex().find((i) => i.id === t.partyT)!.path).toBe('');
  });
});

describe('moving a task takes everything under it', () => {
  it('copies every level with the same shape, completed state and own reminders, and Undo puts it all back', async () => {
    const e = await offline();
    const t = party(e);
    const dest = e.createList('Elsewhere');
    e.setCompleted(t.pies, true);
    e.setDue(t.atPlace, '2031-05-04');
    e.addReminder(t.napkins, '2031-05-04T09:00:00.000Z');
    const { id: moved, undo } = e.moveTask(t.partyT, dest);

    expect(e.tasks(t.list, null).map((x) => x.title)).toEqual(['Other']);
    expect(e.tasks(dest, null).map((x) => x.title)).toEqual(['Party']);
    const tree = e.descendants(moved);
    expect(tree.map((d) => [d.title, e.depth(d.id)])).toEqual([['Day of', 2], ['At home', 3], ['Pies', 4], ['Napkins', 4], ['At place', 3], ['Before', 2]]);
    expect(tree.find((d) => d.title === 'Pies')!.completed).toBe(true);
    expect(tree.find((d) => d.title === 'At place')!.due).toBe('2031-05-04');
    const napkins = tree.find((d) => d.title === 'Napkins')!;
    expect(e.reminderAt(napkins.id)).not.toBeNull();
    expect(e.stats(t.list, '2026-11-21').subtasks).toBe(0);

    undo();
    expect(e.tasks(dest, null)).toEqual([]);
    expect(e.descendants(t.partyT)).toHaveLength(6);
    expect(e.reminderAt(t.napkins)).not.toBeNull();
  });

  it('a subtask can be moved to another list too, on its own', async () => {
    const e = await offline();
    const t = party(e);
    const dest = e.createList('Elsewhere');
    const { id } = e.moveTask(t.atHome, dest);
    expect(e.task(id)).toMatchObject({ listId: dest, parentId: null });
    expect(e.task(t.atHome)!.deleted).toBe(true);
  });

  it('moves under a task in the other list, with its subtasks, and refuses a place that is too deep', async () => {
    const e = await offline();
    const t = party(e);
    const dest = e.createList('Tech Consulting');
    const cap = e.addTask(dest, 'CapitalEdge', { index: -1 })!;
    const src = e.createList('Source');
    const one = e.addTask(src, 'Quote', { index: -1 })!;
    e.addTask(src, 'Rates', { parent: one });
    expect(e.moveToListTargets(one, dest).map((x) => x.title)).toEqual(['CapitalEdge']);
    const { id, undo } = e.moveTask(one, dest, cap);
    expect(e.task(id)).toMatchObject({ listId: dest, parentId: cap });
    expect(e.descendants(id)).toHaveLength(1);
    undo();
    expect(e.tasks(dest, cap, 'manual')).toEqual([]);
    // A big branch (this one is several levels deep) leaves no room under a task that is already a few levels down.
    let deep = cap;
    for (let i = 0; i < MAX_TASK_DEPTH - 1; i++) deep = e.addTask(dest, `L${i}`, { parent: deep })!;
    expect(e.moveToListTargets(t.partyT, dest).map((x) => x.id)).not.toContain(deep);
    expect(() => e.moveTask(t.partyT, dest, deep)).toThrow(/levels deep/);
  });
});

describe('nested import', () => {
  it('adds an outline of any depth up to the limit, with done marks, and undoes it as one', async () => {
    const e = await offline();
    const list = e.createList('Plans');
    const ids = e.addOutline(list, [
      { title: 'Prep', done: false, children: [{ title: 'Day of', done: true, children: [{ title: 'At home', done: false, children: [{ title: 'Pies', done: true, children: [] }] }] }] },
      { title: 'After', done: false, children: [] },
    ]);
    expect(ids).toHaveLength(5);
    expect(e.tasks(list, null).map((x) => x.title)).toEqual(['Prep', 'After']);
    const prep = e.tasks(list, null).find((x) => x.title === 'Prep')!; // the block keeps the order it was given, at the top
    const pies = [...e.descendants(prep.id)].find((d) => d.title === 'Pies')!;
    expect([e.depth(pies.id), pies.completed]).toEqual([4, true]);
    e.deleteMany(ids)();
    expect(e.tasks(list, null)).toHaveLength(2);
    e.deleteMany(ids);
    expect(e.tasks(list, null)).toHaveLength(0);
  });
});
