import 'fake-indexeddb/auto';
import { afterEach, describe, expect, it } from 'vitest';
import { Api } from '../src/lib/api';
import { Engine } from '../src/lib/engine';
import { daysLeft, leftText } from '../src/lib/trash';

let n = 0;
const live: Engine[] = [];
async function offline(): Promise<Engine> {
  const api = new Api({ base: 'http://127.0.0.1:1', fetch: () => Promise.reject(new TypeError('offline')) });
  const e = await Engine.open({ api, dbName: `trash-${process.pid}-${Date.now()}-${n++}`, userId: 'u' });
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

const DAY = 86_400_000;
const titles = (e: Engine, now = Date.now()) => e.trash(now).map((i) => i.title).sort();

function plan(e: Engine) {
  const list = e.createList('Home');
  const add = (title: string, parent: string | null = null) => e.addTask(list, title, { parent, index: -1 })!;
  const party = add('Party');
  const cake = add('Cake', party);
  const candles = add('Candles', cake);
  const garage = add('Garage');
  return { list, party, cake, candles, garage };
}

describe('what a person deletes goes to the Trash', () => {
  it('lists a deleted task with its list, how many subtasks come back, and puts it back on Restore', async () => {
    const e = await offline();
    const t = plan(e);
    expect(e.trash(Date.now())).toEqual([]);
    e.deleteTask(t.party);
    const [item] = e.trash(Date.now());
    expect(item).toMatchObject({ kind: 'task', id: t.party, title: 'Party', listId: t.list, listName: 'Home', subtasks: 2 });
    expect(item.deletedMs).toBeGreaterThan(Date.now() - 5000);
    e.restoreFromTrash(item);
    expect(e.trash(Date.now())).toEqual([]);
    expect(e.task(t.party)!.deleted).toBe(false);
    // The marker is cleared too, so a later silent delete (a move) of the same task is not listed.
    const row = (e as unknown as { rows: Map<string, { fields: Record<string, { value: unknown }> }> }).rows.get(`task/${t.party}`)!;
    expect(row.fields['trashed'].value).toBe(false);
  });

  it('lists a subtask deleted on its own, but not what is under a deleted parent separately', async () => {
    const e = await offline();
    const t = plan(e);
    e.deleteTask(t.candles);
    expect(titles(e)).toEqual(['Candles']);
    e.deleteTask(t.party); // now Candles' grandparent is gone too
    expect(titles(e)).toEqual(['Party']);
    e.restoreFromTrash(e.trash(Date.now())[0]);
    expect(titles(e)).toEqual(['Candles']); // coming back, the earlier separate deletion shows again
  });

  it('lists a deleted list (not its tasks), and only to its owner', async () => {
    const e = await offline();
    const t = plan(e);
    e.deleteTask(t.garage);
    e.deleteList(t.list);
    const items = e.trash(Date.now());
    expect(items.map((i) => [i.kind, i.title])).toEqual([['list', 'Home']]);
    expect(items[0].subtasks).toBe(3); // Party, Cake, Candles are still live in it
    e.restoreFromTrash(items[0]);
    expect(titles(e)).toEqual(['Garage']);
  });

  it('lists what Clear done and select-and-delete removed', async () => {
    const e = await offline();
    const t = plan(e);
    e.setCompleted(t.garage, true);
    e.clearFinished(t.list);
    expect(titles(e)).toEqual(['Garage']);
    e.deleteMany([t.party]);
    expect(titles(e)).toEqual(['Garage', 'Party']);
  });

  it('does not list what the app itself took away: a move, or the Undo of an import', async () => {
    const e = await offline();
    const t = plan(e);
    const { id } = e.moveUnder(t.garage, t.party);
    expect(e.trash(Date.now())).toEqual([]); // the old copy was deleted silently
    const undo = e.deleteMany([id], false);
    expect(e.trash(Date.now())).toEqual([]);
    undo();
  });

  it('is newest first, and forgets what is more than 30 days old', async () => {
    const e = await offline();
    const t = plan(e);
    e.deleteTask(t.garage);
    await new Promise((r) => setTimeout(r, 5));
    e.deleteTask(t.party);
    expect(e.trash(Date.now()).map((i) => i.title)).toEqual(['Party', 'Garage']);
    expect(titles(e, Date.now() + 29 * DAY)).toEqual(['Garage', 'Party']);
    expect(titles(e, Date.now() + 31 * DAY)).toEqual([]);
  });

  it('does not list a task the server already emptied (a stub with no title)', async () => {
    const e = await offline();
    const t = plan(e);
    e.deleteTask(t.garage);
    const row = (e as unknown as { rows: Map<string, { fields: Record<string, unknown> }> }).rows.get(`task/${t.garage}`);
    if (!row) throw new Error('no row');
    delete row.fields['title'];
    expect(e.trash(Date.now())).toEqual([]);
  });
});

describe('bringing something back under a task that was finished meanwhile', () => {
  it('reopens that task, and Undo finishes it again and puts the task back in the Trash', async () => {
    const e = await offline();
    const t = plan(e);
    e.deleteTask(t.candles);
    e.setCompleted(t.cake, true);
    e.setCompleted(t.party, true);
    const { undo } = e.restoreFromTrash(e.trash(Date.now())[0]);
    expect(e.task(t.cake)!.completed).toBe(false);
    expect(e.task(t.party)!.completed).toBe(false);
    undo();
    expect(e.task(t.cake)!.completed).toBe(true);
    expect(e.task(t.party)!.completed).toBe(true);
    expect(titles(e)).toEqual(['Candles']);
  });

  it('leaves finished parents alone when what comes back is itself finished', async () => {
    const e = await offline();
    const t = plan(e);
    e.setCompleted(t.candles, true);
    e.deleteTask(t.candles);
    e.setCompleted(t.cake, true);
    e.restoreFromTrash(e.trash(Date.now())[0]);
    expect(e.task(t.cake)!.completed).toBe(true);
  });
});

describe('how long is left', () => {
  it('counts whole days down from 30 and says so in words', () => {
    const now = Date.parse('2026-12-01T12:00:00Z');
    expect(daysLeft(now, now)).toBe(30);
    expect(daysLeft(now + 5000, now)).toBe(30); // a clock that has not ticked since the delete

    expect(daysLeft(now - 29 * DAY, now)).toBe(1);
    expect(daysLeft(now - 40 * DAY, now)).toBe(0);
    expect(leftText(now - 2 * DAY, now)).toBe('Removed for good in 28 days');
    expect(leftText(now - 29.5 * DAY, now)).toBe('Removed for good tomorrow');
    expect(leftText(now - 31 * DAY, now)).toBe('Removed for good today');
  });
});

describe('emptying what has been in the Trash too long, on this device', () => {
  type Rows = Map<string, { type: string; id: string; fields: Record<string, { value: unknown; stamp: string }> }>;
  const rowsOf = (e: Engine) => (e as unknown as { rows: Rows }).rows;
  const empty = (e: Engine) => (e as unknown as { emptyExpiredTrash(): void }).emptyExpiredTrash();
  /** Pretend the delete happened `days` ago by moving the engine's clock forward instead. */
  async function later(days: number): Promise<Engine> {
    const api = new Api({ base: 'http://127.0.0.1:1', fetch: () => Promise.reject(new TypeError('offline')) });
    let now = Date.now();
    const e = await Engine.open({ api, dbName: `trash-late-${process.pid}-${Date.now()}-${n++}`, userId: 'u', nowMs: () => now });
    live.push(e);
    (e as unknown as { __advance: (d: number) => void }).__advance = (d) => (now += d * DAY);
    void days;
    return e;
  }

  it('drops the title, notes and the rest once 30 days are up, and keeps the delete', async () => {
    const e = await later(0);
    const t = plan(e);
    e.setDescription?.(t.garage, 'secret notes');
    e.deleteTask(t.garage);
    e.deleteTask(t.party);
    empty(e);
    expect(rowsOf(e).get(`task/${t.garage}`)!.fields['title']).toBeDefined(); // not yet
    (e as unknown as { __advance: (d: number) => void }).__advance(31);
    empty(e);
    for (const id of [t.garage, t.party]) {
      const f = rowsOf(e).get(`task/${id}`)!.fields;
      expect(Object.keys(f).sort(), id).toEqual(['deleted', 'list_id', 'parent_id', 'trashed'].filter((k) => k in f).sort());
      expect(f['deleted'].value).toBe(true);
      expect(f['title']).toBeUndefined();
    }
    expect(e.task(t.garage)!.deleted).toBe(true);
    expect(e.trash(Date.now() + 31 * DAY)).toEqual([]);
    expect(e.task(t.cake)!.title).toBe('Cake'); // what was not in the Trash is untouched
  });

  it('takes everything in a list with it when the list has been in the Trash that long', async () => {
    const e = await later(0);
    const t = plan(e);
    e.deleteList(t.list);
    (e as unknown as { __advance: (d: number) => void }).__advance(31);
    empty(e);
    for (const id of [t.party, t.cake, t.candles, t.garage]) {
      const f = rowsOf(e).get(`task/${id}`)!.fields;
      expect(f['title'], id).toBeUndefined();
      expect(f['deleted'].value, id).toBe(true);
    }
    expect(rowsOf(e).get(`list/${t.list}`)!.fields['name']).toBeUndefined();
  });

  it('empties a category’s name with its list, and leaves other lists’ categories alone', async () => {
    const e = await later(0);
    const t = plan(e);
    const mine = e.createCategory(t.list, 'Medical');
    const other = e.createList('Elsewhere');
    const kept = e.createCategory(other, 'Keep me');
    e.deleteList(t.list);
    (e as unknown as { __advance: (d: number) => void }).__advance(31);
    empty(e);
    const f = rowsOf(e).get(`category/${mine}`)!.fields;
    expect(f['name']).toBeUndefined();
    expect(f['deleted'].value).toBe(true);
    expect(rowsOf(e).get(`category/${kept}`)!.fields['name'].value).toBe('Keep me');
  });

  it('does nothing to a task that was moved (deleted but not trashed) however old it is', async () => {
    const e = await later(0);
    const t = plan(e);
    const { id } = e.moveUnder(t.garage, t.party);
    (e as unknown as { __advance: (d: number) => void }).__advance(90);
    empty(e);
    expect(rowsOf(e).get(`task/${t.garage}`)!.fields['title']).toBeDefined();
    expect(e.task(id)!.title).toBe('Garage');
  });
});
