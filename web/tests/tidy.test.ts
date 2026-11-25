import 'fake-indexeddb/auto';
import { afterEach, describe, expect, it } from 'vitest';
import { Api } from '../src/lib/api';
import { Engine } from '../src/lib/engine';
import { loadHideDone, saveHideDone } from '../src/lib/hidedone';

let n = 0;
const live: Engine[] = [];
async function offline(): Promise<Engine> {
  const api = new Api({ base: 'http://127.0.0.1:1', fetch: () => Promise.reject(new TypeError('offline')) });
  const e = await Engine.open({ api, dbName: `tidy-${process.pid}-${Date.now()}-${n++}`, userId: 'u' });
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

const order = (e: Engine, list: string, parent: string | null = null) => e.tasks(list, parent, 'manual').map((t) => t.title);

/** A list of the given titles, with those named in `done` ticked. */
async function list(titles: string[], done: string[] = []) {
  const e = await offline();
  const id = e.createList('L');
  const ids = Object.fromEntries(titles.map((t) => [t, e.addTask(id, t, { index: -1 })!])); // appended, so the list reads in order
  for (const d of done) e.setCompleted(ids[d], true);
  return { e, id, ids };
}

describe('moving done tasks to the bottom', () => {
  it('puts every finished task after the unfinished ones, keeping each group in its own order', async () => {
    const { e, id } = await list(['A', 'B', 'C', 'D', 'E'], ['A', 'C']);
    expect(e.moveDoneToBottom(id).count).toBe(2);
    expect(order(e, id)).toEqual(['B', 'D', 'E', 'A', 'C']);
  });

  it('leaves finished tasks that are already at the bottom where they are', async () => {
    const { e, id } = await list(['A', 'B', 'C', 'D'], ['A', 'D']);
    expect(e.moveDoneToBottom(id).count).toBe(1); // only A had an unfinished task after it
    expect(order(e, id)).toEqual(['B', 'C', 'D', 'A']);
  });

  it('does nothing when there is nothing to move, and says so', async () => {
    for (const done of [[], ['C'], ['B', 'C'], ['A', 'B', 'C']]) {
      const { e, id } = await list(['A', 'B', 'C'], done);
      const before = order(e, id);
      const r = e.moveDoneToBottom(id);
      // all done, or none, or already last: nothing moves (all done has no unfinished task to go after)
      expect(r.count, JSON.stringify(done)).toBe(0);
      expect(order(e, id)).toEqual(before);
      r.undo(); // and its undo is harmless
      expect(order(e, id)).toEqual(before);
    }
  });

  it('can be undone, putting each back exactly where it was', async () => {
    const { e, id } = await list(['A', 'B', 'C', 'D'], ['A', 'C']);
    const before = e.tasks(id, null, 'manual').map((t) => [t.title, t.position]);
    const r = e.moveDoneToBottom(id);
    expect(order(e, id)).toEqual(['B', 'D', 'A', 'C']);
    r.undo();
    expect(e.tasks(id, null, 'manual').map((t) => [t.title, t.position])).toEqual(before);
  });

  it('works on the subtasks of one task, and not on anything else', async () => {
    const e = await offline();
    const id = e.createList('L');
    const party = e.addTask(id, 'Party', { index: -1 })!;
    const a = e.addTask(id, 'A', { parent: party, index: -1 })!;
    e.addTask(id, 'B', { parent: party, index: -1 });
    const top = e.addTask(id, 'Top', { index: -1 })!;
    e.setCompleted(a, true);
    e.setCompleted(party, true); // the parent itself is done too: it is a different level
    expect(e.moveDoneToBottom(id, party).count).toBe(1);
    expect(order(e, id, party)).toEqual(['B', 'A']);
    expect(order(e, id)).toEqual(['Party', 'Top']); // the top level did not change, though Party is done and Top is not
    expect(e.task(top)!.completed).toBe(false);
  });

  it('is refused on a list you cannot edit, like every other change', async () => {
    const { e } = await list(['A']);
    expect(() => e.moveDoneToBottom('00000000-0000-4000-8000-000000000000')).toThrow();
  });

  it('knows whether anything would move (what the menu asks)', async () => {
    expect((await list(['A', 'B'], ['A'])).e.hasDoneAbove((await list([])).id)).toBe(false); // other list: false
    const x = await list(['A', 'B', 'C'], ['A']);
    expect(x.e.hasDoneAbove(x.id)).toBe(true);
    x.e.moveDoneToBottom(x.id);
    expect(x.e.hasDoneAbove(x.id)).toBe(false);
    const none = await list(['A', 'B']);
    expect(none.e.hasDoneAbove(none.id)).toBe(false);
    const all = await list(['A', 'B'], ['A', 'B']);
    expect(all.e.hasDoneAbove(all.id)).toBe(false);
  });
});

describe('clearing and unchecking at one level', () => {
  it('counts and clears only the finished tasks directly in that level, with what is under them', async () => {
    const e = await offline();
    const id = e.createList('L');
    const party = e.addTask(id, 'Party')!;
    const cake = e.addTask(id, 'Cake', { parent: party, index: -1 })!;
    const icing = e.addTask(id, 'Icing', { parent: cake, index: -1 })!;
    e.addTask(id, 'Balloons', { parent: party, index: -1 });
    const top = e.addTask(id, 'Top')!;
    e.setCompleted(cake, true);
    e.setCompleted(top, true);
    expect(e.finishedCount(id)).toBe(1); // the top level: Top
    expect(e.finishedCount(id, party)).toBe(1); // under Party: Cake
    const r = e.clearFinished(id, party);
    expect(r.count).toBe(1);
    expect(order(e, id, party)).toEqual(['Balloons']);
    expect(e.isVisible(icing)).toBe(false); // it went with Cake
    expect(e.task(top)!.deleted).toBe(false);
    r.undo();
    expect(order(e, id, party)).toEqual(['Cake', 'Balloons']);
    expect(e.isVisible(icing)).toBe(true);
  });

  it('unchecks a task and everything under it when given that task, and the whole list otherwise', async () => {
    const e = await offline();
    const id = e.createList('L');
    const party = e.addTask(id, 'Party')!;
    const cake = e.addTask(id, 'Cake', { parent: party, index: -1 })!;
    const other = e.addTask(id, 'Other')!;
    for (const t of [party, cake, other]) e.setCompleted(t, true);
    const r = e.uncheckAll(id, party);
    expect(r.count).toBe(2); // Party itself and Cake
    expect([party, cake, other].map((t) => e.task(t)!.completed)).toEqual([false, false, true]);
    r.undo();
    expect([party, cake, other].map((t) => e.task(t)!.completed)).toEqual([true, true, true]);
    expect(e.uncheckAll(id).count).toBe(3); // no level: everything in the list
  });

  it('says it did nothing when there is nothing to uncheck', async () => {
    const { e, id } = await list(['A', 'B']);
    expect(e.uncheckAll(id).count).toBe(0);
    expect(e.clearFinished(id).count).toBe(0);
  });
});

describe('remembering that done tasks are hidden, on this device', () => {
  const store = () => {
    const m = new Map<string, string>();
    return { getItem: (k: string) => m.get(k) ?? null, setItem: (k: string, v: string) => void m.set(k, v), removeItem: (k: string) => void m.delete(k), m };
  };

  it('is off until turned on, per list, and turning it off forgets it', () => {
    const s = store();
    expect(loadHideDone('a', s)).toBe(false);
    saveHideDone('a', true, s);
    expect(loadHideDone('a', s)).toBe(true);
    expect(loadHideDone('b', s)).toBe(false); // another list is its own
    saveHideDone('a', false, s);
    expect(loadHideDone('a', s)).toBe(false);
    expect(s.m.size).toBe(0); // nothing left behind
  });

  it('survives storage that is missing or refuses', () => {
    const broken = {
      getItem: () => {
        throw new Error('blocked');
      },
      setItem: () => {
        throw new Error('full');
      },
      removeItem: () => {
        throw new Error('blocked');
      },
    };
    expect(loadHideDone('a', broken)).toBe(false);
    expect(() => saveHideDone('a', true, broken)).not.toThrow();
    expect(() => saveHideDone('a', false, broken)).not.toThrow();
    expect(loadHideDone('a', undefined)).toBe(false);
    expect(() => saveHideDone('a', true, undefined)).not.toThrow();
  });
});
