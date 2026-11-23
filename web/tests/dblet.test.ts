import 'fake-indexeddb/auto';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { withTimeout } from '../src/app.svelte';
import { Api } from '../src/lib/api';
import { Db } from '../src/lib/db';
import { Engine } from '../src/lib/engine';

// Signing out in one window deletes the device's local database. Another window that still holds it open must let go,
// or the delete waits for ever and the next load of the app queues up behind it ("Loading…" for good).

let n = 0;
const name = () => `dblet-${process.pid}-${Date.now()}-${n++}`;
const open: { close(): void }[] = [];
afterEach(() => {
  for (const o of open.splice(0)) {
    try {
      o.close();
    } catch {
      /* already closed */
    }
  }
  vi.useRealTimers();
});

/** Delete a database as another window does, and report whether the delete finished or was left waiting. */
function remove(db: string, waitMs = 1500): Promise<'deleted' | 'waiting'> {
  return new Promise((resolve) => {
    const t = setTimeout(() => resolve('waiting'), waitMs);
    const req = indexedDB.deleteDatabase(db);
    req.onsuccess = () => {
      clearTimeout(t);
      resolve('deleted');
    };
    req.onerror = () => {
      clearTimeout(t);
      resolve('waiting');
    };
  });
}

describe('a window that still has the database open', () => {
  it('lets go when another window deletes it, so the delete finishes, and says so once', async () => {
    const db = name();
    const d = await Db.open(db);
    open.push(d);
    const told = vi.fn();
    d.onRemoved = told;
    expect(await remove(db)).toBe('deleted');
    expect(told).toHaveBeenCalledTimes(1);
  });

  it('lets the next open succeed straight after the delete (the load that used to sit on Loading)', async () => {
    const db = name();
    open.push(await Db.open(db));
    expect(await remove(db)).toBe('deleted');
    const again = await Promise.race([Db.open(db), new Promise<'stuck'>((r) => setTimeout(() => r('stuck'), 1500))]);
    expect(again).not.toBe('stuck');
    open.push(again as Db);
    expect(((await (again as Db).load()).rows)).toEqual([]); // a fresh, empty copy
  });

  it('tells the engine, which stops and reports it so the app can start over', async () => {
    const api = new Api({ base: 'http://127.0.0.1:1', fetch: () => Promise.reject(new TypeError('offline')) });
    const db = name();
    const e = await Engine.open({ api, dbName: db, userId: 'u' });
    open.push(e as unknown as { close(): void });
    const told = vi.fn();
    e.onDatabaseRemoved = told;
    e.createList('Mine');
    await e.flush();
    expect(await remove(db)).toBe('deleted');
    expect(told).toHaveBeenCalledTimes(1);
    // It has stopped: nothing it does afterwards can reach the deleted database or wake a sync.
    expect(() => e.stop()).not.toThrow();
  });

  it('is only told once however many times the browser asks', async () => {
    const db = name();
    const d = await Db.open(db);
    open.push(d);
    const told = vi.fn();
    d.onRemoved = told;
    expect(await remove(db)).toBe('deleted');
    expect(await remove(db)).toBe('deleted'); // nothing left to delete: still fine
    expect(told).toHaveBeenCalledTimes(1);
  });

  it('does not disturb a window that is simply using the database', async () => {
    const db = name();
    const d = await Db.open(db);
    open.push(d);
    const told = vi.fn();
    d.onRemoved = told;
    await d.write({ meta: { clock: { high: 'x' } } });
    expect((await d.load()).meta.clock).toEqual({ high: 'x' });
    expect(told).not.toHaveBeenCalled();
  });
});

describe('a wait that must not last for ever', () => {
  it('gives the answer when it comes in time, and the failure when it does not', async () => {
    vi.useFakeTimers();
    const ok = withTimeout(Promise.resolve(7), 1000, 'too slow');
    await expect(ok).resolves.toBe(7);
    const slow = new Promise<number>(() => {}); // never settles, like a database that never opens
    const guarded = withTimeout(slow, 1000, 'too slow');
    const caught = guarded.catch((e: Error) => e.message);
    await vi.advanceTimersByTimeAsync(1001);
    expect(await caught).toBe('too slow');
  });

  it('passes a real failure through unchanged, and stops its clock', async () => {
    vi.useFakeTimers();
    await expect(withTimeout(Promise.reject(new Error('real problem')), 1000, 'too slow')).rejects.toThrow('real problem');
    expect(vi.getTimerCount()).toBe(0);
    await expect(withTimeout(Promise.resolve(1), 1000, 'too slow')).resolves.toBe(1);
    expect(vi.getTimerCount()).toBe(0);
  });
});
