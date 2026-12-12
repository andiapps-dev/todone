// Engine tests. The first group needs nothing (the engine works offline); the
// second runs the real engine against the real Go API and Postgres (see
// ../test-web.sh, which starts them and sets TODONE_TEST_BASE / TODONE_TEST_USERS).
import 'fake-indexeddb/auto';
import { afterEach, describe, expect, it } from 'vitest';
import { Api, NetworkError } from '../src/lib/api';
import { Db } from '../src/lib/db';
import { Engine, SCHEMA_EPOCH, startLive } from '../src/lib/engine';
import { MAX_TASK_DEPTH } from '../src/lib/schema';
import { listPrefId } from '../src/lib/uuid5';

let n = 0;
const live: Engine[] = [];
const dbName = () => `test-${process.pid}-${Date.now()}-${n++}`;

const BASE = process.env.TODONE_TEST_BASE ?? '';
const USERS: Record<string, { id: string; token: string }> = process.env.TODONE_TEST_USERS ? JSON.parse(process.env.TODONE_TEST_USERS) : {};

interface Device {
  e: Engine;
  api: Api;
  net: { offline: boolean };
  db: string;
}

async function device(user?: string, db = dbName(), nowMs?: () => number): Promise<Device> {
  const net = { offline: !user };
  const headers: Record<string, string> = user ? { Cookie: `todone_session=${USERS[user].token}` } : {};
  const api = new Api({
    base: BASE || 'http://127.0.0.1:1',
    headers,
    fetch: (...a) => (net.offline ? Promise.reject(new TypeError('offline')) : fetch(...a)),
  });
  const e = await Engine.open({ api, dbName: db, nowMs, userId: user ? USERS[user].id : 'offline-test-user' });
  live.push(e);
  return { e, api, net, db };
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

const today = '2026-11-19';

describe('list settings (no server needed)', () => {
  it('default to nothing special, and can be changed one setting at a time', async () => {
    const { e } = await device();
    const list = e.createList('L');
    expect(e.prefs(list)).toEqual({ pinned: false, archived: false, addBottom: false, pins: [], sort: 'manual', color: '', icon: '', groupByCategory: true, noneAfter: 0 });
    e.setPrefs(list, { pinned: true });
    e.setPrefs(list, { color: 'blue', icon: '🎁' });
    expect(e.prefs(list)).toMatchObject({ pinned: true, color: 'blue', icon: '🎁', archived: false });
    e.setPrefs(list, { pinned: false });
    expect(e.prefs(list).pinned).toBe(false);
    expect(e.prefs(list).color).toBe('blue'); // untouched
    expect(() => e.setPrefs('00000000-0000-4000-8000-000000000000', { pinned: true })).toThrow();
  });
});

describe('an app older than the server (no server needed)', () => {
  const LIST = '11111111-1111-4111-8111-111111111111';
  const TASK = '22222222-2222-4222-8222-222222222222';
  const info = (version: number) => ({ id: LIST, owner: { userId: 'u', username: 'sam', displayName: 'Sam', role: 'owner' }, role: 'owner' as const, version, members: [] });
  const st = (v: unknown) => ({ value: v, stamp: '0000000000001-0000-srv' });

  /** An Api whose server returns `pull` and records the cursors every pull sent. */
  function fakeServer(pull: unknown) {
    const sent: Record<string, number>[] = [];
    const api = new Api({
      base: 'http://x',
      fetch: async (url, init) => {
        const u = String(url);
        const body = init?.body ? JSON.parse(String(init.body)) : {};
        if (u.endsWith('/api/sync/pull')) {
          sent.push(body.cursors);
          return new Response(JSON.stringify(pull), { status: 200 });
        }
        return new Response(JSON.stringify({ results: [] }), { status: 200 });
      },
    });
    return { api, sent };
  }

  it('keeps a task that carries a field this version has never heard of (minus that field), and ignores unknown kinds of data', async () => {
    const pull = {
      lists: [info(3)],
      removed: [],
      entities: [
        { type: 'task', id: TASK, listId: LIST, rev: 3, fields: { list_id: st(LIST), parent_id: st(null), title: st('Watch this'), position: st('V'), brand_new_field: st('???') } },
        { type: 'hologram', id: '33333333-3333-4333-8333-333333333333', listId: LIST, rev: 3, fields: { x: st(1) } },
      ],
    };
    const { api } = fakeServer(pull);
    const e = await Engine.open({ api, dbName: dbName(), userId: 'u' });
    live.push(e);
    await e.sync();
    expect(e.task(TASK)?.title).toBe('Watch this');
    expect(e.rejections).toEqual([]);
  });

  it('after an update that adds fields, re-fetches every list once from the start, then goes back to incremental', async () => {
    const name = dbName();
    // A device last built under an older data model, with a bookmark at version 5.
    const db = await Db.open(name);
    await db.write({ putLists: [info(5)], meta: { cursors: { [LIST]: 5 }, epoch: SCHEMA_EPOCH - 1 } });
    db.close();

    const first = fakeServer({ lists: [info(5)], entities: [], removed: [] });
    const e1 = await Engine.open({ api: first.api, dbName: name, userId: 'u' });
    live.push(e1);
    await e1.sync();
    expect(first.sent[0]).toEqual({ [LIST]: 0 }); // from the start, not from 5
    e1.close();

    const second = fakeServer({ lists: [info(5)], entities: [], removed: [] });
    const e2 = await Engine.open({ api: second.api, dbName: name, userId: 'u' });
    live.push(e2);
    await e2.sync();
    expect(second.sent[0]).toEqual({ [LIST]: 5 }); // done once: incremental again
  });

  it('a brand new device does not start with a pointless re-fetch of lists it does not have', async () => {
    const { api, sent } = fakeServer({ lists: [], entities: [], removed: [] });
    const e = await Engine.open({ api, dbName: dbName(), userId: 'u' });
    live.push(e);
    await e.sync();
    expect(sent[0]).toEqual({});
  });
});

describe('saved links (no server needed)', () => {
  it('a saved link goes to the top with its address and summary, and survives a reload', async () => {
    const db = dbName();
    const { e } = await device(undefined, db);
    const list = e.createList('Watch later');
    e.addTask(list, 'Older');
    const id = e.addTask(list, 'A great video', { index: 0, url: 'https://example.com/v?id=1', description: 'Why it is great' })!;
    expect(e.tasks(list, null).map((t) => t.title)).toEqual(['A great video', 'Older']);
    expect(e.task(id)).toMatchObject({ url: 'https://example.com/v?id=1', description: 'Why it is great' });
    await e.flush();
    e.close();
    const again = await device(undefined, db);
    expect(again.e.task(id)?.url).toBe('https://example.com/v?id=1');
  });

  it('knows a link is already saved, ignoring the #fragment, per list, and not once deleted', async () => {
    const { e } = await device();
    const a = e.createList('A');
    const b = e.createList('B');
    const id = e.addTask(a, 'One', { url: 'https://example.com/page' })!;
    expect(e.taskWithUrl(a, 'https://example.com/page#section')?.id).toBe(id);
    expect(e.taskWithUrl(b, 'https://example.com/page')).toBeUndefined(); // another list: fine to save again
    expect(e.taskWithUrl(a, 'https://example.com/other')).toBeUndefined();
    e.deleteTask(id);
    expect(e.taskWithUrl(a, 'https://example.com/page')).toBeUndefined();
  });

  it('a link can be removed from a task again, and tasks without one say so', async () => {
    const { e } = await device();
    const list = e.createList('L');
    const id = e.addTask(list, 'x', { url: 'https://example.com/' })!;
    e.setUrl(id, null);
    expect(e.task(id)?.url).toBeNull();
    expect(e.task(e.addTask(list, 'plain')!)?.url).toBeNull();
  });

});

describe('adding and clearing in bulk (no server needed)', () => {
  it('adds many tasks in the order given, as a block at the top, and undoes them', async () => {
    const { e } = await device();
    const list = e.createList('L');
    e.addTask(list, 'Existing');
    const ids = e.addMany(list, ['Milk', 'Eggs', 'Bread']);
    expect(ids).toHaveLength(3);
    expect(e.tasks(list, null, 'manual').map((t) => t.title)).toEqual(['Milk', 'Eggs', 'Bread', 'Existing']);
    const undo = e.deleteMany(ids);
    expect(e.tasks(list, null, 'manual').map((t) => t.title)).toEqual(['Existing']);
    undo();
    expect(e.tasks(list, null, 'manual').map((t) => t.title)).toEqual(['Milk', 'Eggs', 'Bread', 'Existing']);
  });

  it('adds several subtasks under one task', async () => {
    const { e } = await device();
    const list = e.createList('L');
    const p = e.addTask(list, 'Trip')!;
    e.addMany(list, ['Passport', 'Tickets'], { parent: p });
    expect(e.tasks(list, p, 'manual').map((t) => t.title)).toEqual(['Passport', 'Tickets']);
  });

  it('clears finished tasks (with undo) and unticks everything for reuse', async () => {
    const { e } = await device();
    const list = e.createList('L');
    const [a, b, c] = e.addMany(list, ['A', 'B', 'C']);
    const sub = e.addTask(list, 'a-sub', { parent: a })!;
    e.setCompleted(a, true);
    e.setCompleted(sub, true);
    e.setCompleted(b, true);
    expect(e.finishedCount(list)).toBe(2);

    const cleared = e.clearFinished(list);
    expect(cleared.count).toBe(2);
    expect(e.tasks(list, null, 'manual').map((t) => t.title)).toEqual(['C']);
    cleared.undo();
    expect(e.tasks(list, null, 'manual').map((t) => t.title)).toEqual(['A', 'B', 'C']);
    expect(e.task(a)!.completed).toBe(true); // undo restores them as they were

    const un = e.uncheckAll(list);
    expect(un.count).toBe(3); // A, B and A's subtask
    expect(e.task(a)!.completed || e.task(b)!.completed || e.task(sub)!.completed).toBe(false);
    expect(e.finishedCount(list)).toBe(0);
    un.undo();
    expect([e.task(a)!.completed, e.task(b)!.completed, e.task(sub)!.completed, e.task(c)!.completed]).toEqual([true, true, true, false]);
    expect(e.uncheckAll(list).count).toBe(3);
    expect(e.uncheckAll(list).count).toBe(0); // nothing left to untick
  });
});

describe('moving a task to another list (no server needed)', () => {
  it('moves a task with its subtasks, details and own reminders, and undoes it', async () => {
    const { e } = await device();
    const a = e.createList('Groceries');
    const b = e.createList('Costco');
    e.addTask(b, 'Already here');
    const t = e.addTask(a, 'Party supplies')!;
    e.setDescription(t, 'for Sat');
    e.setDue(t, '2026-12-24');
    const s1 = e.addTask(a, 'Balloons', { parent: t, index: -1 })!;
    e.addTask(a, 'Cups', { parent: t, index: -1 });
    e.setCompleted(s1, true);
    e.addReminder(t, '2026-12-23T09:00:00Z', 'weekly', [1, 3]);
    e.addReminder(s1, '2026-12-22T09:00:00Z');

    expect(e.moveTargets(a)).toEqual([b]);
    const { id, undo } = e.moveTask(t, b);

    expect(e.tasks(a, null, 'manual')).toEqual([]); // gone from the old list
    expect(e.tasks(b, null, 'manual').map((x) => x.title)).toEqual(['Party supplies', 'Already here']); // at the top of the new one
    const moved = e.task(id)!;
    expect(moved).toMatchObject({ listId: b, description: 'for Sat', due: '2026-12-24', completed: false });
    expect(e.tasks(b, id, 'manual').map((x) => [x.title, x.completed])).toEqual([['Balloons', true], ['Cups', false]]);
    expect(e.reminderEntries(id).map((r) => [r.at, r.repeat, r.days])).toEqual([['2026-12-23T09:00:00Z', 'weekly', [1, 3]]]);
    const movedSub = e.tasks(b, id, 'manual')[0];
    expect(e.reminderAt(movedSub.id)).toBe('2026-12-22T09:00:00Z');
    expect(e.reminderAt(t)).toBeNull(); // none left on the old copy
    expect(e.reminders()).toHaveLength(1); // the task's own; the finished subtask's is not listed, and none is doubled

    undo();
    expect(e.tasks(a, null, 'manual').map((x) => x.title)).toEqual(['Party supplies']);
    expect(e.tasks(a, t, 'manual')).toHaveLength(2);
    expect(e.reminderAt(t)).toBe('2026-12-23T09:00:00Z');
    expect(e.tasks(b, null, 'manual').map((x) => x.title)).toEqual(['Already here']);
    expect(e.reminders()).toHaveLength(1);
  });

  it('keeps everything about the task: its link, star and repeat come along', async () => {
    const { e } = await device();
    const a = e.createList('Look at later');
    const b = e.createList('Tech projects');
    const t = e.addTask(a, 'www.reddit.com', { url: 'https://www.reddit.com/r/selfhosted/comments/abc/post/' })!;
    e.setImportant(t, true);
    e.setDescription(t, 'a note');
    e.setDue(t, '2026-12-24');
    e.setRepeat(t, 'weekly', 2, [2, 4], '2026-12-01');
    const before = e.task(t)!;
    const { id } = e.moveTask(t, b);
    const after = e.task(id)!;
    // Every field of the task survives except the ones that are about where it lives.
    const where = ['id', 'listId', 'position', 'parentId'];
    const keep = (x: object) => Object.fromEntries(Object.entries(x).filter(([k]) => !where.includes(k)));
    expect(keep(after)).toEqual(keep(before));
    expect(after.url).toBe('https://www.reddit.com/r/selfhosted/comments/abc/post/');
    expect(after.important).toBe(true);
    expect(after.repeatDays).toEqual([2, 4]);
  });

  it('refuses what cannot be moved', async () => {
    const { e } = await device();
    const a = e.createList('A');
    const b = e.createList('B');
    const t = e.addTask(a, 'T')!;
    const sub = e.addTask(a, 'S', { parent: t })!;
    expect(() => e.moveTask(t, a)).toThrow(/already/); // the same list and place
    expect(() => e.moveTask(t, b, sub)).toThrow(/not available/); // a task in another list is not a place in b
    expect(() => e.moveTask(t, '00000000-0000-4000-8000-000000000000')).toThrow();
    expect(e.moveTask(sub, a).id).toBeTruthy(); // within its own list a subtask can come up to the top level
  });
});

describe('advanced reminders (no server needed)', () => {
  const NOW = Date.parse('2026-12-01T12:00:00Z');

  it('lets a task have several reminders, each removable on its own', async () => {
    const { e } = await device();
    const list = e.createList('L');
    const t = e.addTask(list, 'Pack')!;
    const a = e.addReminder(t, '2026-12-01T15:00:00Z');
    e.addReminder(t, '2026-12-02T09:00:00Z');
    e.addReminder(t, '2026-12-03T09:00:00Z', 'weekly');
    expect(e.reminderEntries(t).map((r) => r.at)).toEqual(['2026-12-01T15:00:00Z', '2026-12-02T09:00:00Z', '2026-12-03T09:00:00Z']);
    expect(e.reminderEntries(t)[2].repeat).toBe('weekly');
    expect(e.reminderCount(t)).toBe(3);
    expect(e.reminderAt(t)).toBe('2026-12-01T15:00:00Z');
    e.removeReminder(a);
    expect(e.reminderCount(t)).toBe(2);
    expect(e.reminders()).toHaveLength(2);
    e.setReminder(t, null); // the simple form clears them all
    expect(e.reminderCount(t)).toBe(0);
  });

  it('stores the chosen weekdays or days of the month on a repeating reminder', async () => {
    const { e } = await device();
    const list = e.createList('L');
    const t = e.addTask(list, 'Gym')!;
    e.addReminder(t, '2026-12-02T09:00:00Z', 'weekly', [5, 1, 3, 1]);
    e.addReminder(t, '2026-12-03T09:00:00Z', 'monthly', [15, -1, 1]);
    e.addReminder(t, '2026-12-04T09:00:00Z', 'daily', [1, 2]); // days mean nothing for a daily reminder
    const byRepeat = Object.fromEntries(e.reminderEntries(t).map((r) => [r.repeat, r.days]));
    expect(byRepeat.weekly).toEqual([1, 3, 5]);
    expect(byRepeat.monthly).toEqual([-1, 1, 15]);
    expect(byRepeat.daily).toEqual([]); // days mean nothing for a daily reminder, so none are kept
  });

  it('a repeating reminder follows the person\'s zone by default and can be tied to one', async () => {
    const { e } = await device();
    const list = e.createList('L');
    const t = e.addTask(list, 'Pills')!;
    const at = '2026-12-02T14:00:00Z';
    const wall = (() => { const d = new Date(at), p = (n: number) => String(n).padStart(2, '0'); return `${p(d.getHours())}:${p(d.getMinutes())}`; })();
    const zone = Intl.DateTimeFormat().resolvedOptions().timeZone;

    const f = e.addReminder(t, at, 'daily'); // follows by default
    const fixed = e.addReminder(t, at, 'daily', [], 'fixed');
    const once = e.addReminder(t, at); // a one-off is an exact moment: no zone fields
    const byId = Object.fromEntries(e.reminderEntries(t).map((r) => [r.id, r]));
    expect(byId[f]).toMatchObject({ repeat: 'daily', tzMode: 'follow', tz: zone });
    expect(byId[fixed]).toMatchObject({ repeat: 'daily', tzMode: 'fixed', tz: zone });
    expect(byId[once]).toMatchObject({ repeat: '', tzMode: '', tz: '' });
    // The clock time a following reminder means is stored outright, as are its days.
    const w = e.addReminder(t, at, 'weekly'); // no days chosen: the weekday of the time is named explicitly
    const m = e.addReminder(t, at, 'monthly');
    const d = new Date(at);
    const rows = Object.fromEntries(e.reminderEntries(t).map((r) => [r.id, r]));
    expect(rows[w].days).toEqual([d.getDay()]);
    expect(rows[m].days).toEqual([d.getDate()]);
    const stored = (id: string) => (e as unknown as { rows: Map<string, { fields: Record<string, { value: unknown }> }> }).rows.get(`reminder/${id}`)!.fields;
    expect(stored(f).wall.value).toBe(wall);
    expect(stored(fixed).wall).toBeUndefined();
  });

  it('editing a reminder\'s time records the zone it was edited in (and the clock time, if it follows)', async () => {
    const { e } = await device();
    const list = e.createList('L');
    const t = e.addTask(list, 'Pills')!;
    const f = e.addReminder(t, '2026-12-02T14:00:00Z', 'daily');
    const stored = (id: string) => (e as unknown as { rows: Map<string, { fields: Record<string, { value: unknown }> }> }).rows.get(`reminder/${id}`)!.fields;
    e.updateReminder(f, { at: '2026-12-03T20:30:00Z' });
    const d = new Date('2026-12-03T20:30:00Z'), p = (n: number) => String(n).padStart(2, '0');
    expect(stored(f).wall.value).toBe(`${p(d.getHours())}:${p(d.getMinutes())}`);
    expect(stored(f).tz.value).toBe(Intl.DateTimeFormat().resolvedOptions().timeZone);
  });

  it('acknowledging a due reminder stops it counting, without finishing the task', async () => {
    const { e } = await device();
    const list = e.createList('L');
    const t = e.addTask(list, 'Call')!;
    const id = e.addReminder(t, '2026-12-01T09:00:00Z');
    expect(e.dueCount(NOW)).toBe(1);
    e.acknowledge(id, '2026-12-01T09:00:00Z');
    expect(e.dueCount(NOW)).toBe(0);
    expect(e.reminders()).toEqual([]);
    expect(e.task(t)!.completed).toBe(false);
    expect(e.reminderAt(t)).toBeNull();
    // Moving it to a new time makes it count again: only that occurrence was seen.
    e.updateReminder(id, { at: '2026-12-01T10:00:00Z' });
    expect(e.dueCount(NOW)).toBe(1);
  });

  it('snoozing a one-off moves it; snoozing a repeating one keeps its schedule and adds a one-off', async () => {
    const { e } = await device();
    const list = e.createList('L');
    const t = e.addTask(list, 'Pills')!;
    const once = e.addReminder(t, '2026-12-01T09:00:00Z');
    e.snooze(once, '2026-12-01T09:00:00Z', '2026-12-01T12:10:00Z');
    expect(e.reminderEntries(t)).toHaveLength(1);
    expect(e.reminderEntries(t)[0].at).toBe('2026-12-01T12:10:00Z');

    const daily = e.addReminder(t, '2026-12-02T09:00:00Z', 'daily');
    e.snooze(daily, '2026-12-02T09:00:00Z', '2026-12-02T09:10:00Z');
    const entries = e.reminderEntries(t);
    expect(entries).toHaveLength(3);
    expect(entries.find((r) => r.id === daily)!.at).toBe('2026-12-02T09:00:00Z'); // the series did not move
    expect(entries.find((r) => r.id === daily)!.ackedFor).toBe('2026-12-02T09:00:00Z');
    expect(entries.filter((r) => r.repeat === '')).toHaveLength(2);
  });

  it('shows a repeating reminder\'s missed occurrence until it is acknowledged, next to the next one', async () => {
    const { e } = await device();
    const list = e.createList('L');
    const t = e.addTask(list, 'Pills')!;
    const id = e.addReminder(t, '2026-12-02T09:00:00Z', 'daily');
    // The server moved it on after announcing the 1 December occurrence.
    e.overwrite('reminder', id, 'last_due', '2026-12-01T09:00:00Z');
    const items = e.reminders();
    expect(items.map((r) => [r.at, r.missed])).toEqual([['2026-12-01T09:00:00Z', true], ['2026-12-02T09:00:00Z', false]]);
    expect(e.dueCount(NOW)).toBe(1);
    e.acknowledge(id, '2026-12-01T09:00:00Z');
    expect(e.reminders().map((r) => r.at)).toEqual(['2026-12-02T09:00:00Z']);
  });
});

describe('reminders (no server needed)', () => {
  it('sets, lists, orders and clears this person\'s reminders, offline', async () => {
    const { e } = await device();
    const list = e.createList('L');
    const a = e.addTask(list, 'Pay bill')!;
    const b = e.addTask(list, 'Call mom')!;
    const c = e.addTask(list, 'Buy milk')!;
    const now = Date.parse('2026-12-01T12:00:00Z');

    expect(e.reminderAt(a)).toBeNull();
    e.setReminder(a, '2026-12-01T15:00:00Z'); // later today
    e.setReminder(b, '2026-12-01T09:00:00Z'); // already due
    e.setReminder(c, '2026-12-03T09:00:00Z');
    expect(e.reminders().map((r) => r.task.title)).toEqual(['Call mom', 'Pay bill', 'Buy milk']); // soonest first
    expect(e.dueCount(now)).toBe(1);
    expect(e.reminders()[0].listName).toBe('L');

    e.setReminder(b, '2026-12-05T09:00:00Z'); // moving it
    expect(e.dueCount(now)).toBe(0);
    e.setReminder(c, null); // clearing it
    expect(e.reminderAt(c)).toBeNull();
    expect(e.reminders().map((r) => r.task.title)).toEqual(['Pay bill', 'Call mom']);

    e.setCompleted(a, true); // a finished task no longer reminds
    e.deleteTask(b); // nor does a deleted one
    expect(e.reminders()).toEqual([]);
  });

  it('uses one reminder per task however many times it is changed', async () => {
    const { e } = await device();
    const list = e.createList('L');
    const t = e.addTask(list, 'x')!;
    e.setReminder(t, '2026-12-01T09:00:00Z');
    e.setReminder(t, '2026-12-02T09:00:00Z');
    e.setReminder(t, null);
    e.setReminder(t, '2026-12-03T09:00:00Z');
    expect(e.reminders()).toHaveLength(1);
    expect(e.reminders()[0].at).toBe('2026-12-03T09:00:00Z');
  });

  it('refuses to clear a reminder that was never set, and unknown tasks', async () => {
    const { e } = await device();
    const list = e.createList('L');
    const t = e.addTask(list, 'x')!;
    const before = e.status.pending;
    e.setReminder(t, null);
    expect(e.status.pending).toBe(before); // nothing to clear: no change queued
    expect(() => e.setReminder('no-such-task', '2026-12-01T09:00:00Z')).toThrow(/unknown task/);
  });
});

describe('works with no server at all', () => {
  it('lists, tasks and subtasks, ordering and statistics', async () => {
    const { e } = await device();
    const list = e.createList('Groceries');
    const shop = e.addTask(list, 'Shoprite')!;
    const costco = e.addTask(list, 'Costco')!;
    const milk = e.addTask(list, 'Milk', { parent: shop })!;
    e.addTask(list, 'Eggs', { parent: shop });
    e.addTask(list, 'Paper towels', { parent: costco });

    expect(e.listIds()).toEqual([list]);
    expect(e.tasks(list, null).map((t) => t.title)).toEqual(['Costco', 'Shoprite']); // newest first at the top level
    expect(e.tasks(list, shop).map((t) => t.title)).toEqual(['Eggs', 'Milk']); // and under a task
    expect(e.stats(list, today)).toMatchObject({ tasks: 2, tasksDone: 0, tasksLeft: 2, subtasks: 3, subtasksDone: 0, percent: 0 });

    e.setCompleted(milk, true);
    e.setCompleted(costco, true);
    e.setDue(shop, '2026-11-01'); // overdue
    expect(e.stats(list, today)).toMatchObject({ tasks: 2, tasksDone: 1, tasksLeft: 1, subtasksDone: 1, overdue: 1, percent: 50 });
    e.setCompleted(shop, true); // completing a parent does not touch its subtasks
    expect(e.task(milk)!.completed).toBe(true);
    expect(e.tasks(list, shop).filter((t) => !t.completed)).toHaveLength(1);
  });

  it('lets tasks nest to the limit and no deeper', async () => {
    const { e } = await device();
    const list = e.createList('L');
    let parent: string | null = null;
    const ids: string[] = [];
    for (let depth = 1; depth <= MAX_TASK_DEPTH; depth++) {
      const id: string = e.addTask(list, `level ${depth}`, { parent })!;
      expect(e.depth(id)).toBe(depth);
      ids.push(id);
      parent = id;
    }
    expect(() => e.addTask(list, 'too deep', { parent: ids[ids.length - 1] })).toThrow(new RegExp(`at most ${MAX_TASK_DEPTH} levels`));
    // Siblings at the deepest level and a second branch are fine: the limit is depth, not a count.
    expect(e.addTask(list, 'sibling', { parent: ids[ids.length - 2] })).not.toBeNull();
    expect(e.addTask(list, 'new branch')).not.toBeNull();
    expect(() => e.addTask(list, 'x', { parent: '00000000-0000-4000-8000-000000000000' })).toThrow(/unknown task/);
  });

  it('keeps manual order separate from the sort views', async () => {
    const { e } = await device();
    const list = e.createList('L');
    const b = e.addTask(list, 'banana')!;
    const a = e.addTask(list, 'Apple')!;
    const c = e.addTask(list, 'cherry')!;
    e.setDue(c, '2026-12-01');
    e.setDue(a, '2026-12-05');
    e.setCompleted(b, true);

    expect(e.tasks(list, null, 'manual').map((t) => t.title)).toEqual(['cherry', 'Apple', 'banana']); // newest first
    expect(e.tasks(list, null, 'alpha').map((t) => t.title)).toEqual(['Apple', 'banana', 'cherry']);
    expect(e.tasks(list, null, 'due').map((t) => t.title)).toEqual(['cherry', 'Apple', 'banana']);
    expect(e.tasks(list, null, 'status').map((t) => t.title)).toEqual(['cherry', 'Apple', 'banana']); // open ones in manual order, done last

    e.reorder(b, 0);
    expect(e.tasks(list, null, 'manual').map((t) => t.title)).toEqual(['banana', 'cherry', 'Apple']);
    e.setSortMode(list, 'alpha'); // a view: the manual order underneath is untouched
    expect(e.tasks(list, null).map((t) => t.title)).toEqual(['Apple', 'banana', 'cherry']);
    expect(e.tasks(list, null, 'manual').map((t) => t.title)).toEqual(['banana', 'cherry', 'Apple']);
  });

  it('bulk check/uncheck affects only that task\'s subtasks, and undo restores them', async () => {
    const { e } = await device();
    const list = e.createList('L');
    const t1 = e.addTask(list, 'T1')!;
    const t2 = e.addTask(list, 'T2')!;
    const a = e.addTask(list, 'a', { parent: t1 })!;
    const b = e.addTask(list, 'b', { parent: t1 })!;
    const other = e.addTask(list, 'other', { parent: t2 })!;
    e.setCompleted(a, true); // mixed state to restore

    const undo = e.setAllSubtasks(t1, true);
    expect([a, b].map((id) => e.task(id)!.completed)).toEqual([true, true]);
    expect(e.task(other)!.completed).toBe(false);
    expect(e.task(t1)!.completed).toBe(true); // everything under it is done, so it is too

    undo();
    expect([a, b].map((id) => e.task(id)!.completed)).toEqual([true, false]);
    expect(e.task(t1)!.completed).toBe(false);
    e.setAllSubtasks(t1, false)();
    expect(e.task(a)!.completed).toBe(true);
  });

  it('survives a restart with every unsent edit intact', async () => {
    const d1 = await device();
    const list = d1.e.createList('Offline list');
    const t = d1.e.addTask(list, 'Written offline')!;
    d1.e.setTitle(t, 'Edited offline');
    await d1.e.flush();
    expect(d1.e.status.pending).toBe(3);
    d1.e.close();

    const d2 = await device(undefined, d1.db); // same IndexedDB, new process
    expect(d2.e.listIds()).toEqual([list]);
    expect(d2.e.task(t)!.title).toBe('Edited offline');
    expect(d2.e.status.pending).toBe(3);
    // The restored clock cannot reissue a stamp it already used.
    const before = d2.e.clock.high;
    d2.e.setTitle(t, 'After restart');
    expect(d2.e.clock.high > before).toBe(true);
  });

  it('reports offline and keeps the outbox when it cannot reach the server', async () => {
    const { e } = await device();
    e.createList('L');
    await e.sync();
    expect(e.status.state).toBe('offline');
    expect(e.status.pending).toBe(1);
  });

  it('refuses edits to a list it can only read', async () => {
    const { e } = await device();
    const list = e.createList('L');
    // Simulate being demoted: the role comes from the server's list info.
    (e as unknown as { lists: Map<string, { role: string }> }).lists.get(list)!.role = 'viewer';
    expect(() => e.addTask(list, 'nope')).toThrow(/read-only/);
  });
});

describe('categories (no server needed)', () => {
  it('are made, renamed, recoloured and deleted, in their own order, with names unique per list', async () => {
    const { e } = await device();
    const list = e.createList('L');
    const a = e.createCategory(list, 'Produce');
    const b = e.createCategory(list, ' Dairy ');
    expect(e.categories(list).map((c) => c.name)).toEqual(['Produce', 'Dairy']);
    expect(e.category(a)!.color).not.toBe(e.category(b)!.color); // each takes the next colour not in use
    expect(() => e.createCategory(list, 'produce')).toThrow(/already has/);
    expect(() => e.createCategory(list, '   ')).toThrow(/needs a name/);
    expect(() => e.createCategory(list, 'x'.repeat(61))).toThrow(/at most 60/);
    e.renameCategory(b, 'Milk');
    e.recolourCategory(b, 'rose');
    expect(e.category(b)).toMatchObject({ name: 'Milk', color: 'rose' });
    expect(() => e.renameCategory(b, 'PRODUCE')).toThrow(/already has/);
    expect(() => e.recolourCategory(b, 'mauve')).toThrow(/colour/);
    e.recolourCategory(b, 'green'); // the list colours are all there
    expect(e.category(b)!.color).toBe('green');
    const other = e.createList('M');
    expect(e.createCategory(other, 'Produce')).toBeTruthy(); // each list has its own set
    const { undo } = e.deleteCategory(a);
    expect(e.categories(list).map((c) => c.name)).toEqual(['Milk']);
    undo();
    expect(e.categories(list).map((c) => c.name)).toEqual(['Produce', 'Milk']);
  });

  it('can be put anywhere among the sections by dragging, including "No category", which is a personal choice', async () => {
    const { e } = await device();
    const list = e.createList('L');
    const [a, b, c] = ['A', 'B', 'C'].map((n) => e.createCategory(list, n));
    const order = () => {
      const keys: string[] = e.categories(list).map((x) => x.name);
      keys.splice(e.prefs(list).noneAfter, 0, '-');
      return keys.join('');
    };
    expect(order()).toBe('-ABC');
    e.placeCategoryRow(list, 'none', 3); // No category last
    expect(order()).toBe('ABC-');
    e.placeCategoryRow(list, 'none', 1); // and back between A and B
    expect(order()).toBe('A-BC');
    e.placeCategoryRow(list, c, 0); // C first: No category keeps its neighbours, so it is now after two
    expect(order()).toBe('CA-B');
    e.placeCategoryRow(list, a, 0);
    expect(order()).toBe('AC-B');
    e.placeCategoryRow(list, a, 0); // already there: nothing changes
    expect(order()).toBe('AC-B');
    e.placeCategoryRow(list, b, 99); // past the end is the end
    expect(order()).toBe('AC-B');
    e.placeCategoryRow(list, b, 0);
    expect(order()).toBe('BAC-');
    expect(() => e.placeCategoryRow(list, '00000000-0000-4000-8000-000000000000', 0)).toThrow(/not there/);
    // The categories' own order is shared; only the place of No category is personal.
    expect(e.categories(list).map((x) => x.name).join('')).toBe('BAC');
    expect(e.prefs(list).noneAfter).toBe(3);
  });

  it('move up and down one place at a time, which is the order the sections take', async () => {
    const { e } = await device();
    const list = e.createList('L');
    const [a, b, c] = ['A', 'B', 'C'].map((n) => e.createCategory(list, n));
    const order = () => e.categories(list).map((x) => x.name).join('');
    expect(e.moveCategory(c, -1)).toBe(1);
    expect(order()).toBe('ACB');
    expect(e.moveCategory(c, -1)).toBe(0);
    expect(order()).toBe('CAB');
    expect(e.moveCategory(c, -1)).toBeNull(); // already first
    expect(e.moveCategory(a, 1)).toBe(2);
    expect(order()).toBe('CBA');
    expect(e.moveCategory(a, 1)).toBeNull(); // already last
    expect(e.moveCategory(b, 1)).toBe(2);
    expect(order()).toBe('CAB');
    (e as unknown as { lists: Map<string, { role: string }> }).lists.get(list)!.role = 'viewer';
    expect(() => e.moveCategory(a, -1)).toThrow(/read-only/);
  });

  it('allow at most 30 live categories in a list', async () => {
    const { e } = await device();
    const list = e.createList('L');
    for (let i = 0; i < 30; i++) e.createCategory(list, `c${i}`);
    expect(() => e.createCategory(list, 'one more')).toThrow(/at most 30/);
    e.deleteCategory(e.categories(list)[0].id);
    expect(e.createCategory(list, 'one more')).toBeTruthy();
  });

  it('file tasks, with Undo; a deleted category leaves its tasks with none until Undo', async () => {
    const { e } = await device();
    const list = e.createList('L');
    const cat = e.createCategory(list, 'Produce');
    const t1 = e.addTask(list, 'apples')!;
    const t2 = e.addTask(list, 'pears')!;
    const r = e.setCategory([t1, t2], cat);
    expect(r.count).toBe(2);
    expect(e.categoryOf(e.task(t1)!)!.id).toBe(cat);
    expect(e.setCategory([t1], cat).count).toBe(0); // already there
    expect(e.categoryUse(list).get(cat)).toBe(2);
    r.undo();
    expect(e.categoryOf(e.task(t1)!)).toBeUndefined();
    e.setCategory([t1], cat);
    const del = e.deleteCategory(cat);
    expect(del.count).toBe(1);
    expect(e.categoryOf(e.task(t1)!)).toBeUndefined();
    del.undo();
    expect(e.categoryOf(e.task(t1)!)!.id).toBe(cat);
    e.setCategory([t1], null);
    expect(e.categoryOf(e.task(t1)!)).toBeUndefined();
    expect(() => e.setCategory([t1], 'nope')).toThrow(/not available/);
    const other = e.createList('M');
    const t3 = e.addTask(other, 'x')!;
    expect(() => e.setCategory([t1, t3], cat)).toThrow(/different lists/);
  });

  it('are copied with a duplicated list, and refused on a list that is read-only', async () => {
    const { e } = await device();
    const list = e.createList('L');
    const cat = e.createCategory(list, 'Produce', 'teal');
    const t = e.addTask(list, 'apples')!;
    e.setCategory([t], cat);
    const copy = e.duplicateList(list, 'L copy');
    expect(e.categories(copy)).toMatchObject([{ name: 'Produce', color: 'teal' }]);
    const copied = e.tasks(copy, null)[0];
    expect(e.categoryOf(copied)!.name).toBe('Produce');
    expect(e.categoryOf(copied)!.id).not.toBe(cat);
    (e as unknown as { lists: Map<string, { role: string }> }).lists.get(list)!.role = 'viewer';
    expect(() => e.createCategory(list, 'More')).toThrow(/read-only/);
    expect(() => e.setCategory([t], null)).toThrow(/read-only/);
  });

  it('a list with two categories of the same name (made on two devices) can still be duplicated', async () => {
    const { e } = await device();
    const list = e.createList('L');
    const a = e.createCategory(list, 'Produce', 'teal');
    // the second one, as another device would have made it
    const ex = e as unknown as { commit(c: unknown[], l: string): void; mk(t: string, id: string, kv: [string, unknown][]): unknown };
    const b = crypto.randomUUID();
    ex.commit([ex.mk('category', b, [['list_id', list], ['name', 'produce'], ['color', 'rose'], ['position', 'zz']])], list);
    const t1 = e.addTask(list, 'apples')!;
    const t2 = e.addTask(list, 'pears')!;
    e.setCategory([t1], a);
    e.setCategory([t2], b);
    const copy = e.duplicateList(list, 'L copy');
    expect(e.categories(copy)).toHaveLength(1);
    const tasks = e.tasks(copy, null);
    expect(tasks).toHaveLength(2);
    expect(new Set(tasks.map((t) => e.categoryOf(t)?.id)).size).toBe(1);
  });

  it('the group-by-category setting is on until turned off, and the data kind needs epoch 5 or later', async () => {
    const { e } = await device();
    const list = e.createList('L');
    expect(e.prefs(list).groupByCategory).toBe(true);
    e.setPrefs(list, { groupByCategory: false });
    expect(e.prefs(list).groupByCategory).toBe(false);
    expect(SCHEMA_EPOCH).toBeGreaterThanOrEqual(5);
  });
});

const live_ = BASE ? describe : describe.skip;

live_('against the real server', () => {
  it('syncs offline-created work, including edits to a task created in the same session', async () => {
    const a = await device('sam');
    a.net.offline = true;
    const list = a.e.createList('Groceries');
    const t = a.e.addTask(list, 'Milk')!;
    a.e.setTitle(t, 'Oat milk'); // create + edit in ONE push
    a.e.setCompleted(t, true);
    await a.e.sync();
    expect(a.e.status.state).toBe('offline');
    expect(a.e.status.pending).toBe(4);

    a.net.offline = false;
    await a.e.sync();
    expect(a.e.status).toMatchObject({ state: 'idle', pending: 0 });
    expect(a.e.rejections).toEqual([]);

    // A second device of the same user receives it all.
    const b = await device('sam');
    await b.e.sync();
    expect(b.e.listIds()).toEqual([list]);
    expect(b.e.task(t)).toMatchObject({ title: 'Oat milk', completed: true });
  });

  it('a retried push (response lost) does not duplicate or change anything', async () => {
    const a = await device('sam');
    const list = a.e.createList('L');
    a.e.addTask(list, 'one');
    // Lose the response of the first push: the server applied it, the client doesn't know.
    const real = a.api.raw.bind(a.api);
    let lost = false;
    a.api.raw = async (path, init) => {
      const res = await real(path, init);
      if (!lost && path === '/api/sync/push') {
        lost = true;
        throw new TypeError('connection reset');
      }
      return res;
    };
    await a.e.sync();
    expect(a.e.status.state).toBe('offline');
    expect(a.e.status.pending).toBe(2);
    await a.e.sync();
    expect(a.e.status).toMatchObject({ state: 'idle', pending: 0 });
    const b = await device('sam');
    await b.e.sync();
    expect(b.e.tasks(list, null)).toHaveLength(1);
  });

  it('shares a list: viewers read, editors write, unsharing removes it', async () => {
    const sam = await device('sam');
    const kim = await device('kim');
    const list = sam.e.createList('Family');
    const t = sam.e.addTask(list, 'Milk')!;
    await sam.e.sync();

    await kim.e.sync();
    expect(kim.e.listIds()).toEqual([]); // private by default

    await sam.api.share(list, 'kim', 'viewer');
    await kim.e.sync();
    expect(kim.e.listIds()).toEqual([list]);
    expect(kim.e.role(list)).toBe('viewer');
    expect(() => kim.e.setCompleted(t, true)).toThrow(/read-only/);

    await sam.api.share(list, 'kim', 'editor');
    await kim.e.sync();
    kim.e.setCompleted(t, true);
    kim.e.addTask(list, 'Eggs');
    await kim.e.sync();
    await sam.e.sync();
    expect(sam.e.task(t)!.completed).toBe(true);
    expect(sam.e.tasks(list, null).map((x) => x.title)).toEqual(['Eggs', 'Milk']); // Kim's new task is on top

    await sam.api.unshare(list, USERS.kim.id);
    await kim.e.sync();
    expect(kim.e.listIds()).toEqual([]);
    expect(kim.e.tasks(list, null)).toEqual([]); // local copy is gone
  });

  it('two devices editing the same field offline converge and the loser is told', async () => {
    const a = await device('sam');
    const b = await device('sam');
    const list = a.e.createList('L');
    const t = a.e.addTask(list, 'Dinner')!;
    await a.e.sync();
    await b.e.sync();

    a.net.offline = b.net.offline = true;
    a.e.setTitle(t, 'Pizza');
    b.e.setTitle(t, 'Tacos');
    a.net.offline = b.net.offline = false;
    await a.e.sync();
    await b.e.sync();
    await a.e.sync();
    await b.e.sync();

    expect(a.e.task(t)!.title).toBe(b.e.task(t)!.title); // converged
    expect(['Pizza', 'Tacos']).toContain(a.e.task(t)!.title);
    const inbox = await a.api.conflicts();
    expect(inbox.filter((c) => c.field === 'title')).toHaveLength(1); // the losing edit is kept for its author
  });

  it('"use mine" puts the losing value back, and both devices end on it', async () => {
    const a = await device('sam');
    const b = await device('sam');
    const list = a.e.createList('L');
    const t = a.e.addTask(list, 'Dinner')!;
    await a.e.sync();
    await b.e.sync();

    a.net.offline = b.net.offline = true;
    a.e.setTitle(t, 'Pizza');
    b.e.setTitle(t, 'Tacos');
    a.net.offline = b.net.offline = false;
    for (const d of [a, b, a, b]) await d.e.sync();

    const winner = a.e.task(t)!.title;
    expect(b.e.task(t)!.title).toBe(winner);
    const loserDevice = winner === 'Pizza' ? b : a; // the device whose edit was replaced
    const mine = winner === 'Pizza' ? 'Tacos' : 'Pizza';
    const inbox = await loserDevice.api.conflicts();
    const c = inbox.find((x) => x.entityId === t && x.field === 'title')!;
    expect(c).toBeDefined();
    expect(JSON.parse(c.yourValue)).toBe(mine);
    expect(loserDevice.e.entityLabel('task', t)).toBe(winner); // shown by the value that stayed

    loserDevice.e.overwrite('task', t, 'title', JSON.parse(c.yourValue)); // "Use mine"
    await loserDevice.api.dismissConflict(c.id);
    for (const d of [loserDevice, loserDevice === a ? b : a, loserDevice]) await d.e.sync();

    expect(a.e.task(t)!.title).toBe(mine);
    expect(b.e.task(t)!.title).toBe(mine);
    // (scoped to this task: other tests leave their own conflicts in the same user's inbox)
    expect((await loserDevice.api.conflicts()).filter((x) => x.entityId === t)).toEqual([]);
  });

  it('refuses to overwrite where the person can no longer edit', async () => {
    const sam = await device('sam');
    const kim = await device('kim');
    const list = sam.e.createList('Shared');
    const t = sam.e.addTask(list, 'Milk')!;
    await sam.e.sync();
    await sam.api.share(list, 'kim', 'viewer');
    await kim.e.sync();
    expect(() => kim.e.overwrite('task', t, 'title', 'Mine')).toThrow(/no longer change/);
    expect(() => kim.e.overwrite('task', 'does-not-exist', 'title', 'x')).toThrow(/no longer available/);
  });

  it('rebuilds a list after the server refuses an edit, keeping unsent edits', async () => {
    const sam = await device('sam');
    const kim = await device('kim');
    const list = sam.e.createList('Shared');
    const t = sam.e.addTask(list, 'Milk')!;
    await sam.e.sync();
    await sam.api.share(list, 'kim', 'editor');
    await kim.e.sync();

    kim.net.offline = true;
    kim.e.setCompleted(t, true); // allowed when made...
    const extra = kim.e.addTask(list, 'Added offline')!;
    await sam.api.share(list, 'kim', 'viewer'); // ...but kim is demoted meanwhile
    kim.net.offline = false;
    await kim.e.sync();
    await kim.e.sync();

    expect(kim.e.rejections.length).toBeGreaterThan(0);
    expect(kim.e.role(list)).toBe('viewer');
    expect(kim.e.task(t)!.completed).toBe(false); // the refused edit is gone, matching the server
    expect(kim.e.task(extra)).toBeUndefined();
    expect(kim.e.status.pending).toBe(0);
    const server = await device('sam');
    await server.e.sync();
    expect(server.e.tasks(list, null).map((x) => x.title)).toEqual(['Milk']);
  });

  it('reminders are personal: they sync to my other device, never to the person I share with', async () => {
    const sam = await device('sam');
    const samPhone = await device('sam');
    const kim = await device('kim');
    const list = sam.e.createList('Shared');
    const t = sam.e.addTask(list, 'Milk')!;
    await sam.e.sync();
    await sam.api.share(list, 'kim', 'viewer'); // even a view-only member may remind themselves
    await kim.e.sync();

    sam.e.setReminder(t, '2026-12-01T15:00:00Z');
    kim.e.setReminder(t, '2026-12-02T08:00:00Z');
    await sam.e.sync();
    await kim.e.sync();
    await samPhone.e.sync();

    expect(samPhone.e.reminderAt(t)).toBe('2026-12-01T15:00:00Z'); // my other device has it
    expect(sam.e.reminderAt(t)).toBe('2026-12-01T15:00:00Z'); // and my own is not Kim's
    expect(kim.e.reminderAt(t)).toBe('2026-12-02T08:00:00Z');
    expect(kim.e.reminders()).toHaveLength(1);
    expect(sam.e.reminders()).toHaveLength(1);
  });

  it('pinned and archived are personal; the look is the owner\'s and everyone sees it', async () => {
    const sam = await device('sam');
    const samPhone = await device('sam');
    const kim = await device('kim');
    const list = sam.e.createList('Shared');
    await sam.e.sync();
    await sam.api.share(list, 'kim', 'viewer'); // even a view-only member keeps their own pin and archive
    await kim.e.sync();

    sam.e.setPrefs(list, { pinned: true, color: 'red', icon: '🛒' });
    kim.e.setPrefs(list, { archived: true });
    await sam.e.sync();
    await kim.e.sync();
    await samPhone.e.sync();

    const look = { color: 'red', icon: '🛒' };
    expect(samPhone.e.prefs(list)).toMatchObject({ pinned: true, archived: false, ...look }); // the owner's other device
    expect(kim.e.prefs(list)).toMatchObject({ archived: true, pinned: false, ...look }); // Kim: her own pin/archive, Sam's look
    expect(sam.e.status.pending).toBe(0);
    expect(kim.e.status.pending).toBe(0); // the server accepted a viewer's own settings
  });

  it('where new tasks go is each person\'s own, and the same on their other devices', async () => {
    const sam = await device('sam');
    const samPhone = await device('sam');
    const kim = await device('kim');
    const list = sam.e.createList('Packing');
    await sam.e.sync();
    await sam.api.share(list, 'kim', 'editor');
    await kim.e.sync();

    sam.e.setPrefs(list, { addBottom: true });
    await sam.e.sync();
    await kim.e.sync();
    await samPhone.e.sync();
    expect(samPhone.e.prefs(list).addBottom).toBe(true);
    expect(kim.e.prefs(list).addBottom).toBe(false);
    expect(sam.e.status.pending).toBe(0); // the server accepted it

    samPhone.e.setPrefs(list, { addBottom: false });
    await samPhone.e.sync();
    await sam.e.sync();
    expect(sam.e.prefs(list).addBottom).toBe(false);
  });

  it('has a setting changed a moment ago on the server before something is said, even mid-sync', async () => {
    const sam = await device('sam');
    const list = sam.e.createList(`Trip ${Date.now()}`);
    sam.e.addTask(list, 'Passport');
    await sam.e.sync();

    const running = sam.e.sync(); // already under way when the button is tapped
    sam.e.setPrefs(list, { addBottom: true });
    await sam.e.sendPending();
    await running;
    expect(sam.e.status.pending).toBe(0);
    const said = await sam.api.say({ text: 'add socks', defaultList: sam.e.listName(list) });
    expect(said.message).toContain('to the bottom of');
    expect(said.listId).toBe(list);
    const fresh = await device('sam'); // read it back as a device that has just opened would
    await fresh.e.sync();
    expect(fresh.e.tasks(list, null).map((t) => t.title)).toEqual(['Passport', 'socks']);
  });

  it('does not hold a sentence up for ever when there is no connection to send changes over', async () => {
    const sam = await device('sam');
    const list = sam.e.createList('Offline');
    await sam.e.sync();
    sam.net.offline = true;
    sam.e.setPrefs(list, { addBottom: true });
    await sam.e.sendPending(); // returns, with the change still waiting
    expect(sam.e.status.pending).toBeGreaterThan(0);
  });

  // Asked for: a sort should be the same on all of a person's devices, and on a shared list stay their own.
  describe('how a list is sorted', () => {
    async function trio() {
      const sam = await device('sam');
      const phone = await device('sam');
      const kim = await device('kim');
      const list = sam.e.createList(`Sorted ${Date.now()}-${n++}`);
      sam.e.addTask(list, 'banana');
      sam.e.addTask(list, 'cherry');
      sam.e.addTask(list, 'apple');
      await sam.e.sync();
      await sam.api.share(list, 'kim', 'viewer'); // someone who can only look may still sort
      await phone.e.sync();
      await kim.e.sync();
      return { sam, phone, kim, list };
    }
    const titles = (d: Device, list: string) => d.e.tasks(list, null).map((t) => t.title);
    /** A sort as 1.13 kept it: in this device's own storage, not with the account. Returns the app reopened on it. */
    async function chosenBefore(d: Device, list: string, mode: string): Promise<Device> {
      await (d.e as unknown as { enqueue(w: unknown): Promise<void> }).enqueue({ meta: { view: { [list]: mode } } });
      d.e.stop();
      d.e.close();
      return device('sam', d.db);
    }

    it('follows the person to their other devices, and is nobody else\'s', async () => {
      const t = await trio();
      t.sam.e.setSortMode(t.list, 'alpha');
      await t.sam.e.sync();
      await t.phone.e.sync();
      await t.kim.e.sync();
      expect(t.phone.e.sortMode(t.list)).toBe('alpha');
      expect(titles(t.phone, t.list)).toEqual(['apple', 'banana', 'cherry']);
      expect(t.kim.e.sortMode(t.list)).toBe('manual');
      t.kim.e.setSortMode(t.list, 'due');
      await t.kim.e.sync();
      await t.sam.e.sync();
      expect([t.sam.e.sortMode(t.list), t.kim.e.sortMode(t.list)]).toEqual(['alpha', 'due']);
      expect(t.kim.e.status.pending).toBe(0);

      t.phone.e.setSortMode(t.list, 'manual'); // and back again, from the other device
      await t.phone.e.sync();
      await t.sam.e.sync();
      expect(titles(t.sam, t.list)).toEqual(['apple', 'cherry', 'banana']);
    });

    it('keeps a sort chosen before, handing it to the account for the other devices', async () => {
      const t = await trio();
      const upgraded = await chosenBefore(t.sam, t.list, 'alpha');
      expect(upgraded.e.sortMode(t.list)).toBe('alpha'); // still sorted before anything is heard from the server
      await upgraded.e.sync();
      await upgraded.e.sync();
      await t.phone.e.sync();
      expect(t.phone.e.sortMode(t.list)).toBe('alpha');
      expect(upgraded.e.status.pending).toBe(0);
    });

    it('does not overwrite what another device already gave the account', async () => {
      const t = await trio();
      t.phone.e.setSortMode(t.list, 'status');
      await t.phone.e.sync();
      const later = await chosenBefore(t.sam, t.list, 'alpha');
      await later.e.sync();
      await later.e.sync();
      expect(later.e.sortMode(t.list)).toBe('status');
      await t.phone.e.sync();
      expect(t.phone.e.sortMode(t.list)).toBe('status');
    });

    it('does not count a device left on My order as a choice', async () => {
      const t = await trio();
      const plain = await chosenBefore(t.sam, t.list, 'manual');
      await plain.e.sync();
      await plain.e.sync();
      const other = await chosenBefore(t.phone, t.list, 'alpha');
      await other.e.sync();
      await other.e.sync();
      expect(other.e.sortMode(t.list)).toBe('alpha');
    });
  });

  it('shortcuts are each person\'s own and follow them to their other devices', async () => {
    const sam = await device('sam');
    const samPhone = await device('sam');
    const kim = await device('kim');
    const list = sam.e.createList('Shortcut groceries');
    const shop = sam.e.addTask(list, 'Shoprite')!;
    await sam.e.sync();
    await sam.api.share(list, 'kim', 'viewer'); // someone who can only look may still keep a shortcut
    await kim.e.sync();

    sam.e.setTaskPinned(shop, true);
    await sam.e.sync();
    await samPhone.e.sync();
    await kim.e.sync();
    expect(samPhone.e.pinnedTasks().map((p) => p.title)).toEqual(['Shoprite']);
    expect(kim.e.pinnedTasks()).toEqual([]);
    kim.e.setTaskPinned(shop, true);
    await kim.e.sync();
    expect(kim.e.status.pending).toBe(0);
    expect(kim.e.pinnedTasks()).toHaveLength(1);
    expect(sam.e.status.pending).toBe(0);
  });

  it('only the owner can change the look, and a change reaches everyone', async () => {
    const sam = await device('sam');
    const kim = await device('kim');
    const lee = await device('lee');
    const list = sam.e.createList('Shared');
    await sam.e.sync();
    await sam.api.share(list, 'kim', 'editor');
    await sam.api.share(list, 'lee', 'viewer');
    await kim.e.sync();
    await lee.e.sync();
    for (const who of [kim, lee]) {
      for (const change of [{ color: 'blue' }, { icon: '🏠' }] as const) {
        expect(() => who.e.setPrefs(list, change), `${JSON.stringify(change)}`).toThrow(/Only the list's owner/);
      }
    }
    expect(kim.e.prefs(list).color).toBe('');
    sam.e.setPrefs(list, { color: 'teal', icon: '🎁' });
    await sam.e.sync();
    await kim.e.sync();
    await lee.e.sync();
    expect(kim.e.prefs(list)).toMatchObject({ color: 'teal', icon: '🎁' });
    expect(lee.e.prefs(list)).toMatchObject({ color: 'teal', icon: '🎁' });
    sam.e.setPrefs(list, { color: '' }); // clearing it is a choice too, and also shared
    await sam.e.sync();
    await kim.e.sync();
    expect(kim.e.prefs(list)).toMatchObject({ color: '', icon: '🎁' });
  });

  it('the look an owner set before it was shared is copied onto the list, once', async () => {
    const sam = await device('sam');
    const kim = await device('kim');
    const list = sam.e.createList('Old');
    await sam.e.sync();
    await sam.api.share(list, 'kim', 'editor');
    await kim.e.sync();

    // The old way: the look lived in Sam's own settings, and Kim's own settings had a color too.
    const raw = (e: typeof sam.e, userId: string, fields: [string, unknown][]) => {
      const x = e as unknown as { commit: (c: unknown[], l: string) => void; mk: (t: string, id: string, kv: [string, unknown][]) => unknown };
      x.commit([x.mk('listpref', listPrefId(userId, list), [['list_id', list], ...fields])], list);
    };
    raw(sam.e, USERS.sam.id, [['color', 'red'], ['icon', '🛒'], ['done_mode', 'bottom']]);
    raw(kim.e, USERS.kim.id, [['color', 'green']]);
    expect(sam.e.prefs(list)).toMatchObject({ color: 'red', icon: '🛒' }); // the owner still sees theirs at once
    await sam.e.sync();
    await sam.e.sync(); // the copy is made after a sync and sent by the next
    await kim.e.sync();
    expect(kim.e.prefs(list)).toMatchObject({ color: 'red', icon: '🛒' }); // Kim sees Sam's, not her own old green

    // A look chosen since is never overwritten by the old settings, and nothing is copied again.
    sam.e.setPrefs(list, { color: 'blue' });
    await sam.e.sync();
    await sam.e.sync();
    await kim.e.sync();
    expect(kim.e.prefs(list).color).toBe('blue');
    expect(sam.e.status.pending).toBe(0);
  });

  it('shows who last changed and who completed a task, and a recent-activity list', async () => {
    const sam = await device('sam');
    const kim = await device('kim');
    const list = sam.e.createList('Shared');
    const t = sam.e.addTask(list, 'Milk')!;
    await sam.e.sync();
    await sam.api.share(list, 'kim', 'editor');
    await kim.e.sync();
    expect(kim.e.taskWho(t)?.changedBy).toBeTruthy();
    expect(kim.e.taskWho(t)?.changedBy).not.toBe('You'); // Sam made it

    kim.e.setCompleted(t, true);
    expect(kim.e.taskWho(t)?.completedBy).toBe('You'); // own unsent edit, before any sync
    await kim.e.sync();
    await sam.e.sync();
    const w = sam.e.taskWho(t)!;
    expect(w.completedBy).not.toBe('You'); // Sam sees that someone else did it, by name
    expect(w.completedBy).toBe(sam.e.personName(USERS.kim.id));
    expect(w.changedBy).toBe(w.completedBy);
    expect(sam.e.activity(list).map((x) => x.kind)).toEqual(expect.arrayContaining(['added', 'completed']));
    expect(sam.e.activity(list)[0].who).toBe(w.completedBy);
  });

  it('due dates and reminders on a subtask sync to another device and show everywhere they should', async () => {
    const a = await device('sam');
    const b = await device('sam');
    const list = a.e.createList('Groceries');
    const parent = a.e.addTask(list, 'Costco trip')!;
    const sub = a.e.addTask(list, 'Butter', { parent })!;
    a.e.setDue(sub, '2020-01-02'); // long past
    a.e.addReminder(sub, '2020-01-02T09:00:00Z');
    await a.e.sync();
    await b.e.sync();

    expect(b.e.task(sub)).toMatchObject({ due: '2020-01-02', parentId: parent });
    expect(b.e.reminderAt(sub)).toBe('2020-01-02T09:00:00Z');
    // It is listed as due, with the task it belongs to...
    const item = b.e.reminders().find((r) => r.task.id === sub)!;
    expect(item).toMatchObject({ path: 'Costco trip', listName: 'Groceries' });
    expect(b.e.dueCount(Date.parse('2026-12-01T00:00:00Z'))).toBe(1);
    // ...and as overdue, and findable in search.
    const idx = b.e.searchIndex().find((i) => i.id === sub)!;
    expect(idx).toMatchObject({ due: '2020-01-02', path: 'Costco trip' });

    // Finishing the subtask clears it from the reminders, and the change reaches the other device.
    a.e.setCompleted(sub, true);
    await a.e.sync();
    await b.e.sync();
    expect(b.e.reminders().find((r) => r.task.id === sub)).toBeUndefined();
  });

  it('a moved task reaches other devices in the new list, and a view-only list is not a target', async () => {
    const sam = await device('sam');
    const phone = await device('sam');
    const kim = await device('kim');
    const a = sam.e.createList('Home');
    const b = sam.e.createList('Shared');
    const t = sam.e.addTask(a, 'Fix tap')!;
    sam.e.addTask(a, 'washer', { parent: t });
    await sam.e.sync();
    await sam.api.share(b, 'kim', 'viewer');
    await kim.e.sync();
    expect(kim.e.canEdit(b)).toBe(false);
    expect(kim.e.moveTargets(a)).not.toContain(b); // a view-only list is never offered as a destination

    const { id } = sam.e.moveTask(t, b);
    await sam.e.sync();
    await phone.e.sync();
    await kim.e.sync();
    expect(sam.e.status.pending).toBe(0); // the server accepted every part of the move
    expect(phone.e.tasks(a, null, 'manual')).toEqual([]);
    expect(phone.e.tasks(b, null, 'manual').map((x) => x.title)).toEqual(['Fix tap']);
    expect(phone.e.tasks(b, id, 'manual').map((x) => x.title)).toEqual(['washer']);
    expect(kim.e.tasks(b, null, 'manual').map((x) => x.title)).toEqual(['Fix tap']); // the person it is shared with sees it
  });

  it('keeps the outbox and reports signed-out when the session has expired', async () => {
    const a = await device('sam');
    const bad = new Api({ base: BASE, headers: { Cookie: 'todone_session=expired' } });
    const e = await Engine.open({ api: bad, dbName: dbName() });
    live.push(e);
    e.createList('L');
    await e.sync();
    expect(e.status.state).toBe('signedOut');
    expect(e.status.pending).toBe(1); // nothing is lost
    void a;
  });

  it('manual order made on one device appears on another', async () => {
    const a = await device('sam');
    const b = await device('sam');
    const list = a.e.createList('L');
    const x = a.e.addTask(list, 'x')!;
    const y = a.e.addTask(list, 'y')!;
    const z = a.e.addTask(list, 'z')!;
    await a.e.sync();
    await b.e.sync();
    expect(a.e.tasks(list, null).map((t) => t.title)).toEqual(['z', 'y', 'x']); // newest first
    a.e.reorder(x, 0);
    await a.e.sync();
    await b.e.sync();
    expect(b.e.tasks(list, null).map((t) => t.title)).toEqual(['x', 'z', 'y']);
    void y;
  });

  it('is nudged by the live stream when another device changes something', async () => {
    const a = await device('sam');
    const b = await device('sam');
    const list = a.e.createList('L');
    await a.e.sync();
    await b.e.sync();

    let nudges = 0;
    const stop = startLive(b.api, () => nudges++);
    await new Promise((r) => setTimeout(r, 500));
    const before = nudges;
    a.e.addTask(list, 'new');
    await a.e.sync();
    const deadline = Date.now() + 4000;
    while (nudges === before && Date.now() < deadline) await new Promise((r) => setTimeout(r, 50));
    stop();
    expect(nudges).toBeGreaterThan(before);
  });

  it('syncs by itself shortly after a local change (once started), in one batch for a burst', async () => {
    const a = await device('sam');
    a.e.start({ live: false, intervalMs: 3_600_000 });
    await new Promise((r) => setTimeout(r, 300)); // the start-up sync
    const list = a.e.createList('Auto');
    a.e.addTask(list, 'one');
    a.e.addTask(list, 'two');
    a.e.addTask(list, 'three');
    expect(a.e.status.pending).toBe(4);
    const deadline = Date.now() + 5000;
    // The queue empties a moment before the status returns to idle (the pull after the push is still
    // running), so wait for both; checking only the count was a race that a busy machine lost.
    while ((a.e.status.pending > 0 || a.e.status.state !== 'idle') && Date.now() < deadline) await new Promise((r) => setTimeout(r, 50));
    expect(a.e.status).toMatchObject({ state: 'idle', pending: 0 });
    const b = await device('sam');
    await b.e.sync();
    expect(b.e.tasks(list, null).map((t) => t.title)).toEqual(['three', 'two', 'one']); // newest first
  });

  it('an offline-first edit never needs the network to appear in the UI', async () => {
    const a = await device('sam');
    a.net.offline = true;
    const list = a.e.createList('L');
    let notified = 0;
    a.e.subscribe(() => notified++);
    const t = a.e.addTask(list, 'instant')!;
    expect(a.e.task(t)!.title).toBe('instant'); // visible synchronously, before any persistence or sync
    expect(notified).toBeGreaterThan(0);
    expect(NetworkError).toBeDefined();
  });
});
