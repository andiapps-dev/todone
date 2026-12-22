import 'fake-indexeddb/auto';
import { afterEach, describe, expect, it } from 'vitest';
import { CACHE_HOURS, FileStore, type PendingFile } from '../src/lib/files';

let n = 0;
const open: FileStore[] = [];
let clock = 1_000_000_000_000;
const HOUR = 3_600_000;

async function store(): Promise<FileStore> {
  const s = await FileStore.open(`files-${process.pid}-${n++}`, () => clock);
  open.push(s);
  return s;
}
afterEach(() => {
  for (const s of open.splice(0)) s.close();
});

const blob = (size: number) => new Blob([new Uint8Array(size)]);
const sha = (c: string) => c.repeat(64);

describe('files waiting to upload', () => {
  it('are kept, listed oldest first, and removed once sent', async () => {
    const s = await store();
    const f = (id: string, at: string): PendingFile => ({ id, taskId: 't', listId: 'l', name: id, mime: 'image/png', size: 3, sha: sha('a'), addedAt: at, blob: blob(3), thumb: null });
    await s.addPending(f('b', '2026-12-22T10:00:01Z'));
    await s.addPending(f('a', '2026-12-22T10:00:00Z'));
    await s.addPending(f('c', '2026-12-22T10:00:01Z'));
    expect((await s.allPending()).map((p) => p.id)).toEqual(['a', 'b', 'c']);
    await s.removePending('b');
    expect((await s.allPending()).map((p) => p.id)).toEqual(['a', 'c']);
    expect((await s.allPending())[0].blob.size).toBe(3);
  });
});

describe('the cache of files that have been opened', () => {
  it('returns what was put, the file and its thumbnail apart, and nothing for what is not there', async () => {
    const s = await store();
    expect(await s.get(sha('a'))).toBeNull();
    await s.put(sha('a'), blob(10));
    await s.put(sha('a'), blob(2), true);
    expect((await s.get(sha('a')))!.size).toBe(10);
    expect((await s.get(sha('a'), true))!.size).toBe(2);
    expect(await s.has(sha('a'))).toBe(true);
    expect(await s.has(sha('b'))).toBe(false);
    expect(await s.cached()).toEqual({ files: 2, bytes: 12 });
  });

  it('forgets a file a day after it was last looked at, and not before', async () => {
    const s = await store();
    await s.put(sha('a'), blob(1));
    clock += (CACHE_HOURS - 1) * HOUR;
    expect(await s.sweep()).toBe(0);
    clock += 2 * HOUR; // 25 hours since it was put
    expect(await s.sweep()).toBe(1);
    expect(await s.has(sha('a'))).toBe(false);
  });

  it('counts opening it, or touching it, as looking at it: another day from then', async () => {
    const s = await store();
    await s.put(sha('a'), blob(1));
    await s.put(sha('b'), blob(1));
    await s.put(sha('c'), blob(1));
    clock += 20 * HOUR;
    await s.get(sha('a')); // opened
    await s.touch(sha('b')); // its task was opened
    clock += 20 * HOUR; // 40 hours since they were put, 20 since a and b were looked at
    expect(await s.sweep()).toBe(1);
    expect([await s.has(sha('a')), await s.has(sha('b')), await s.has(sha('c'))]).toEqual([true, true, false]);
    await s.touch(sha('nothing')); // touching what is not there is fine
  });

  it('drops the least recently looked at first when there is too much, even inside the day', async () => {
    const s = await store();
    await s.put(sha('a'), blob(40));
    clock += 1000;
    await s.put(sha('b'), blob(40));
    clock += 1000;
    await s.put(sha('c'), blob(40));
    clock += 1000;
    await s.get(sha('a')); // a is now the newest
    expect(await s.sweep(CACHE_HOURS, 100)).toBe(1); // 120 bytes over a limit of 100: b, the oldest, goes
    expect([await s.has(sha('a')), await s.has(sha('b')), await s.has(sha('c'))]).toEqual([true, false, true]);
    expect(await s.sweep(CACHE_HOURS, 100)).toBe(0); // and it fits now
    expect(await s.sweep(CACHE_HOURS, 0)).toBe(2); // a limit of nothing empties it
  });

  it('keeps what is on one device apart from what is on another', async () => {
    const a = await store();
    const b = await store();
    await a.put(sha('a'), blob(1));
    expect(await b.has(sha('a'))).toBe(false);
  });
});
