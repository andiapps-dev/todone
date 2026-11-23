import 'fake-indexeddb/auto';
import { afterEach, describe, expect, it } from 'vitest';
import { Api } from '../src/lib/api';
import { Engine } from '../src/lib/engine';
import type { SearchItem } from '../src/lib/search';
import { doneTodayItems, localDay } from '../src/lib/views';

let n = 0;
const live: Engine[] = [];
const DAY = 86_400_000;
/** An engine whose clock can be moved, so "yesterday" is a thing that can happen. */
async function offline(): Promise<{ e: Engine; advance: (d: number) => void }> {
  const api = new Api({ base: 'http://127.0.0.1:1', fetch: () => Promise.reject(new TypeError('offline')) });
  let now = Date.now();
  const e = await Engine.open({ api, dbName: `done-${process.pid}-${Date.now()}-${n++}`, userId: 'me', nowMs: () => now });
  live.push(e);
  return { e, advance: (d) => (now += d * DAY) };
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
const today = () => localDay(Date.now());
const done = (e: Engine) => doneTodayItems(e.searchIndex(), today());

describe('what the engine knows about when a task was finished', () => {
  it('reads it from the stamp on completed: when, who, and that it was me', async () => {
    const { e } = await offline();
    const list = e.createList('Home');
    const a = e.addTask(list, 'Dishes')!;
    e.addTask(list, 'Laundry');
    expect(done(e)).toEqual([]);
    e.setCompleted(a, true);
    const [it] = done(e);
    expect(it).toMatchObject({ id: a, title: 'Dishes', doneBy: 'You', doneByMe: true });
    expect(Math.abs(it.doneMs! - Date.now())).toBeLessThan(5000);
    expect(it.repeated).toBeUndefined();
  });

  it('forgets it when the task is unticked (only the latest tick is known)', async () => {
    const { e } = await offline();
    const list = e.createList('Home');
    const a = e.addTask(list, 'Dishes')!;
    e.setCompleted(a, true);
    e.setCompleted(a, false);
    expect(done(e)).toEqual([]);
  });

  it('counts subtasks as tasks of their own, with their list and path for context', async () => {
    const { e } = await offline();
    const list = e.createList('Home');
    const p = e.addTask(list, 'Party')!;
    const s = e.addTask(list, 'Cake', { parent: p })!;
    e.setCompleted(s, true);
    const [it] = done(e);
    expect(it).toMatchObject({ id: s, listName: 'Home', path: 'Party' });
  });

  it('is only today: what was finished yesterday is not here, and tomorrow it is yesterday', async () => {
    const { e, advance } = await offline();
    const list = e.createList('Home');
    const a = e.addTask(list, 'Dishes')!;
    e.setCompleted(a, true);
    expect(done(e).map((x) => x.title)).toEqual(['Dishes']);
    advance(1);
    expect(doneTodayItems(e.searchIndex(), localDay(Date.now() + DAY))).toEqual([]);
  });

  it('counts a repeating task that was ticked today, which is open again, and says so', async () => {
    const { e } = await offline();
    const list = e.createList('Home');
    const t = e.addTask(list, 'Water plants', { due: today() })!;
    e.setRepeat(t, 'daily', 1, [], today());
    e.complete(t, true, today());
    expect(e.task(t)!.completed).toBe(false); // open again for next time
    const [it] = done(e);
    expect(it).toMatchObject({ id: t, repeated: true, doneByMe: true });
  });

  it('leaves out lists the person archived', async () => {
    const { e } = await offline();
    const list = e.createList('Home');
    const a = e.addTask(list, 'Dishes')!;
    e.setCompleted(a, true);
    e.setPrefs(list, { archived: true });
    expect(done(e)).toEqual([]);
  });
});

describe('the rule itself', () => {
  const item = (o: Partial<SearchItem>): SearchItem => ({ id: 'x', listId: 'l', listName: 'L', title: 'T', description: '', completed: true, due: null, parentId: null, path: '', shared: false, archived: false, ...o });

  it('is newest first, and "just me" keeps only what I finished', () => {
    const t = Date.now();
    const items = [
      item({ id: 'a', title: 'A', doneMs: t - 3000, doneByMe: true }),
      item({ id: 'b', title: 'B', doneMs: t - 1000, doneByMe: false, doneBy: 'Sam' }),
      item({ id: 'c', title: 'C', doneMs: t - 2000, doneByMe: true }),
      item({ id: 'd', title: 'D' }), // finished, but no stamp to date it by
    ];
    expect(doneTodayItems(items, localDay(t)).map((i) => i.id)).toEqual(['b', 'c', 'a']);
    expect(doneTodayItems(items, localDay(t), true).map((i) => i.id)).toEqual(['c', 'a']);
  });
});
