// A task whose subtasks are all done is done, however that came about: not only by ticking the last one, but by
// deleting or moving away the open one, or by "Check all".
import 'fake-indexeddb/auto';
import { afterEach, describe, expect, it } from 'vitest';
import { Api } from '../src/lib/api';
import { Engine } from '../src/lib/engine';
import { moveTasks } from '../src/lib/moves';

let e: Engine;
let n = 0;
afterEach(() => e?.close());

/** Party (done under it already) with one open subtask, and a second list. */
async function party() {
  const api = new Api({ base: 'http://x.test', fetch: () => Promise.reject(new TypeError('offline')) });
  e = await Engine.open({ api, dbName: `parents-${n++}-${Date.now()}`, userId: 'u' });
  const list = e.createList('Plans');
  const other = e.createList('Other');
  const parent = e.addTask(list, 'Day After Party')!;
  const done = e.addTask(list, 'done one', { parent })!;
  const open = e.addTask(list, 'open one', { parent })!;
  e.complete(done, true, '2026-11-30');
  expect(isDone(parent)).toBe(false);
  return { list, other, parent, done, open };
}
const isDone = (id: string): boolean => e.task(id)!.completed;
const titles = (list: string, parent: string | null) => e.tasks(list, parent, 'manual').map((t) => t.title).sort();

type Party = Awaited<ReturnType<typeof party>>;
const ways: [string, (t: Party) => { also: string[]; undo: () => void }][] = [
  ['deleting the open one', (t) => ((u) => ({ also: u.also, undo: u }))(e.deleteTask(t.open))],
  ['deleting it with several picked', (t) => ((u) => ({ also: u.also, undo: u }))(e.deleteMany([t.open]))],
  ['moving it to the top of the list', (t) => e.moveUnder(t.open, null)],
  ['moving it to another list', (t) => e.moveTask(t.open, t.other)],
  ['checking all under the task', (t) => ((u) => ({ also: u.also, undo: u }))(e.setAllSubtasks(t.parent, true))],
];

describe('finishing a parent when nothing under it is left to do', () => {
  it.each(ways)('happens after %s, and one Undo reverses both', async (_name, act) => {
    const t = await party();
    const r = act(t);
    expect(isDone(t.parent)).toBe(true);
    expect(r.also).toEqual(['Day After Party']);
    r.undo();
    expect(isDone(t.parent)).toBe(false);
    expect(titles(t.list, t.parent)).toEqual(['done one', 'open one']);
    expect(isDone(t.open)).toBe(false);
    expect(titles(t.other, null)).toEqual([]);
  });

  it('goes on up the levels', async () => {
    const t = await party();
    const top = e.addTask(t.list, 'Party')!;
    const moved = e.moveUnder(t.parent, top).id;
    const open = e.tasks(t.list, moved).find((s) => !s.completed)!.id;
    const undo = e.deleteTask(open);
    expect([isDone(moved), isDone(top)]).toEqual([true, true]);
    expect(undo.also).toEqual(['Day After Party', 'Party']);
    undo();
    expect([isDone(moved), isDone(top)]).toEqual([false, false]);
  });

  it('leaves a task with nothing left under it open', async () => {
    const t = await party();
    expect(e.deleteMany([t.done, t.open]).also).toEqual([]);
    expect(isDone(t.parent)).toBe(false);
  });

  it('is judged after all of a move, not part way through it', async () => {
    const t = await party();
    const r = moveTasks(e, [t.done, t.open], t.other)!; // moved last-first: the open one leaves before the done one
    expect(isDone(t.parent)).toBe(false);
    expect(r.message).toBe('Moved 2 tasks to Other');
    r.undo();
    const one = moveTasks(e, [e.tasks(t.list, t.parent).find((s) => !s.completed)!.id], t.other)!;
    expect(isDone(t.parent)).toBe(true);
    expect(one.message).toBe('Moved to Other. “Day After Party” also done');
    one.undo();
    expect(isDone(t.parent)).toBe(false);
  });

  it('does not happen while something under it is still open', async () => {
    const t = await party();
    const second = e.addTask(t.list, 'second open', { parent: t.parent })!;
    expect(e.deleteTask(second).also).toEqual([]);
    expect(isDone(t.parent)).toBe(false);
  });

  it('does not move a repeating task on to its next date', async () => {
    const t = await party();
    e.setDue(t.parent, '2026-12-01');
    e.setRepeat(t.parent, 'weekly');
    e.deleteTask(t.open);
    expect(e.task(t.parent)).toMatchObject({ completed: false, due: '2026-12-01' });
  });

  it('leaves a copy’s original alone', async () => {
    const t = await party();
    e.duplicate(t.open);
    expect(isDone(t.parent)).toBe(false);
  });
});
