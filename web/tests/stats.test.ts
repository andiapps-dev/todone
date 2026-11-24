import { describe, expect, it } from 'vitest';
import { browserStorage, measureAppFiles, computeStats, formatBytes, stampMs, type StatList, type StatTask, type StatsInput } from '../src/lib/stats';

const NOW = Date.UTC(2026, 10, 21, 12);
const DAY = 86_400_000;
const TODAY = '2026-11-21';

const list = (id: string, o: Partial<StatList> = {}): StatList => ({ id, name: id, role: 'owner', others: 0, archived: false, deleted: false, ...o });
const task = (listId: string, o: Partial<StatTask> = {}): StatTask => ({
  listId, parentId: null, visible: true, deleted: false, completed: false, important: false, due: null, repeating: false,
  assigned: false, hasLink: false, hasNotes: false, depth: 1, createdMs: NOW - 100 * DAY, completedMs: 0, ...o,
});
const input = (lists: StatList[], tasks: StatTask[], o: Partial<StatsInput> = {}): StatsInput => ({
  lists, tasks, reminders: 0, rowCounts: {}, rowBytes: 0, listBytes: {}, pending: 0, ...o,
});
const run = (i: StatsInput) => computeStats(i, NOW, TODAY);

describe('counting lists', () => {
  it('tells yours, shared by you, shared with you, archived and deleted apart', () => {
    const s = run(input([
      list('a'), list('b', { others: 2 }), list('c', { role: 'editor' }), list('d', { role: 'viewer' }), list('e', { archived: true }), list('x', { deleted: true }),
    ], []));
    expect(s.lists).toEqual({ total: 5, mine: 3, sharedWithMe: 2, sharedByMe: 1, archived: 1, inTrash: 1 });
  });
});

describe('counting tasks', () => {
  it('counts what you can see, and keeps deleted ones apart', () => {
    const s = run(input([list('a')], [
      task('a'), task('a', { completed: true }), task('a', { parentId: 'p', depth: 3 }),
      task('a', { deleted: true, visible: false }), task('a', { visible: false }), // hidden under a deleted parent
    ]));
    expect(s.tasks).toMatchObject({ total: 3, open: 2, done: 1, subtasks: 1, deepest: 3, inTrash: 1 });
  });

  it('ignores tasks of a deleted list', () => {
    const s = run(input([list('a'), list('x', { deleted: true })], [task('a'), task('x'), task('x', { deleted: true, visible: false })]));
    expect(s.tasks).toMatchObject({ total: 1, inTrash: 0 });
  });

  it('counts dates, flags and attachments only on what is still to do (repeats, links and notes on all)', () => {
    const s = run(input([list('a')], [
      task('a', { due: '2026-11-20', important: true, assigned: true }),
      task('a', { due: TODAY }),
      task('a', { due: '2026-12-01', completed: true, important: true, assigned: true }),
      task('a', { repeating: true, hasLink: true, hasNotes: true }),
      task('a', { repeating: true, completed: true, hasLink: true }),
    ], { reminders: 4 }));
    expect(s.tasks).toMatchObject({ overdue: 1, dueToday: 1, withDue: 2, important: 1, assigned: 1, repeating: 2, withLink: 2, withNotes: 1, reminders: 4 });
  });

  it('is all zeros for nothing at all', () => {
    const s = run(input([], []));
    expect(s.tasks.total).toBe(0);
    expect(s.activity).toMatchObject({ percentDone: 0, oldestOpenDays: null, busiest: null, addedWeek: 0 });
    expect(s.perList).toEqual([]);
  });
});

describe('activity', () => {
  it('counts what was added and finished in the last 7 and 30 days', () => {
    const s = run(input([list('a')], [
      task('a', { createdMs: NOW - 2 * DAY }),
      task('a', { createdMs: NOW - 20 * DAY, completed: true, completedMs: NOW - 3 * DAY }),
      task('a', { createdMs: NOW - 40 * DAY, completed: true, completedMs: NOW - 25 * DAY }),
      task('a', { createdMs: 0, completed: true, completedMs: 0 }), // no stamp: never counted as recent
    ]));
    expect(s.activity).toMatchObject({ addedWeek: 1, addedMonth: 2, doneWeek: 1, doneMonth: 2 });
  });

  it('gives the percent done, the oldest open task and the busiest list', () => {
    const s = run(input([list('a', { name: 'Home' }), list('b', { name: 'Work' })], [
      task('a', { createdMs: NOW - 10 * DAY }), task('a', { createdMs: NOW - 500 * DAY, completed: true }),
      task('b', { createdMs: NOW - 5 * DAY }), task('b'), task('b'),
    ]));
    expect(s.activity.percentDone).toBe(20);
    expect(s.activity.oldestOpenDays).toBe(100); // the default fixture age; the done one is not counted
    expect(s.activity.busiest).toEqual({ name: 'Work', open: 3 });
  });

  it('names no busiest list when nothing is left to do', () => {
    expect(run(input([list('a')], [task('a', { completed: true })])).activity.busiest).toBeNull();
  });
});

describe('storage figures', () => {
  it('orders lists by size, then name, and adds up the records', () => {
    const s = run(input([list('a', { name: 'Zed' }), list('b', { name: 'Big' }), list('c', { name: 'Abe' })], [task('a'), task('b', { completed: true })], {
      listBytes: { a: 10, b: 5000 }, rowCounts: { task: 7, list: 2 }, rowBytes: 5010, pending: 3,
    }));
    expect(s.perList.map((l) => l.name)).toEqual(['Big', 'Zed', 'Abe']);
    expect(s.perList[0]).toMatchObject({ open: 0, done: 1, bytes: 5000 });
    expect(s.data).toEqual({ rows: 9, rowCounts: { task: 7, list: 2 }, bytes: 5010, pending: 3 });
  });

  it('writes sizes in plain units', () => {
    expect(formatBytes(0)).toBe('0 B');
    expect(formatBytes(1023)).toBe('1023 B');
    expect(formatBytes(1536)).toBe('1.5 KB');
    expect(formatBytes(5 * 1024 * 1024)).toBe('5 MB');
    expect(formatBytes(250 * 1024 * 1024)).toBe('250 MB');
    expect(formatBytes(3 * 1024 ** 3)).toBe('3 GB');
    expect(formatBytes(-1)).toBe('–');
    expect(formatBytes(NaN)).toBe('–');
  });

  it('reads the time out of a stamp, and shrugs at a bad one', () => {
    expect(stampMs('0000000000064-0000-srv')).toBe(100);
    expect(stampMs(undefined)).toBe(0);
    expect(stampMs('nonsense')).toBe(0);
  });

  it('asks the browser, and copes with it saying nothing or refusing', async () => {
    const was = Object.getOwnPropertyDescriptor(globalThis, 'navigator');
    const set = (v: unknown) => Object.defineProperty(globalThis, 'navigator', { value: v, configurable: true });
    try {
      set({ storage: { estimate: async () => ({ usage: 10, quota: 100, usageDetails: { indexedDB: 6, caches: 4 } }), persisted: async () => true } });
      expect(await browserStorage()).toEqual({ usage: 10, quota: 100, database: 6, files: 4, appFiles: null, persistent: true });
      set({});
      expect(await browserStorage()).toEqual({ usage: null, quota: null, database: null, files: null, appFiles: null, persistent: null });
      set({ storage: { estimate: async () => { throw new Error('no'); } } });
      expect((await browserStorage()).usage).toBeNull();
    } finally {
      if (was) Object.defineProperty(globalThis, 'navigator', was);
    }
  });

  it('measures the offline app files from the cache itself, not from the browser\'s figure', async () => {
    const was = Object.getOwnPropertyDescriptor(globalThis, 'caches');
    const body = (n: number) => ({ arrayBuffer: async () => new ArrayBuffer(n) });
    const fake = (entries: Record<string, Record<string, number>>) => ({
      keys: async () => Object.keys(entries),
      open: async (name: string) => ({
        keys: async () => Object.keys(entries[name]),
        match: async (req: string) => body(entries[name][req]),
      }),
    });
    const set = (v: unknown) => Object.defineProperty(globalThis, 'caches', { value: v, configurable: true });
    try {
      set(fake({ 'todone-shell-abc': { '/': 1000, '/a.js': 3000 } }));
      expect(await measureAppFiles()).toBe(4000);
      // several shells (an old one not yet cleared) all count; caches that are not ours do not
      set(fake({ 'todone-shell-old': { '/': 500 }, 'todone-shell-new': { '/': 1000 }, 'something-else': { '/': 99999 } }));
      expect(await measureAppFiles()).toBe(1500);
      set(fake({ 'something-else': { '/': 1 } }));
      expect(await measureAppFiles()).toBeNull(); // none of ours
      set({ keys: async () => { throw new Error('no'); } });
      expect(await measureAppFiles()).toBeNull(); // refused
      set(undefined);
      expect(await measureAppFiles()).toBeNull(); // no Cache Storage here
    } finally {
      if (was) Object.defineProperty(globalThis, 'caches', was);
      else delete (globalThis as { caches?: unknown }).caches;
    }
  });
});
