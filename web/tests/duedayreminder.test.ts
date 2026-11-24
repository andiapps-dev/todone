import 'fake-indexeddb/auto';
import { afterEach, describe, expect, it } from 'vitest';
import { Api } from '../src/lib/api';
import { describeCompletion } from '../src/lib/completion';
import { Engine } from '../src/lib/engine';
import { dueAt } from '../src/lib/when';

// "On the due day": a reminder that fires on the task's due date at a clock time, and follows that date.

let n = 0;
const live: Engine[] = [];
const apis: Api[] = [];
async function offline(): Promise<{ e: Engine; api: Api }> {
  const api = new Api({ base: 'http://127.0.0.1:1', fetch: () => Promise.reject(new TypeError('offline')) });
  const e = await Engine.open({ api, dbName: `dueday-${process.pid}-${Date.now()}-${n++}`, userId: 'u' });
  live.push(e);
  apis.push(api);
  return { e, api };
}
afterEach(() => {
  for (const e of live.splice(0)) {
    e.stop();
    try {
      e.close();
    } catch {
      /* closed */
    }
  }
});

const TODAY = '2026-11-23';
/** A server stamp a little newer than anything this device has written. */
const newer = () => `${(Date.now() + 60_000).toString(16).padStart(13, '0')}-0000-srv`;
const at = (day: string, clock: string) => dueAt(day, clock)!;

function setup(e: Engine, opts: { due?: string | null; repeat?: 'weekly' | 'daily' | ''; days?: number[] } = {}) {
  const list = e.createList('Home');
  const due = opts.due === undefined ? TODAY : opts.due;
  const t = e.addTask(list, 'Take out garbage', { due, repeat: opts.repeat || undefined, repeatEvery: 1, repeatDays: opts.days })!;
  return { list, t };
}
const only = (e: Engine, t: string) => e.reminderEntries(t)[0];

describe('dueAt', () => {
  it('is a clock time on a calendar day in this device zone', () => {
    const d = new Date(at('2026-11-30', '07:05'));
    expect([d.getFullYear(), d.getMonth() + 1, d.getDate(), d.getHours(), d.getMinutes()]).toEqual([2026, 11, 30, 7, 5]);
  });
  it('keeps the clock time across a daylight saving change', () => {
    for (const day of ['2026-03-07', '2026-03-08', '2026-03-09', '2026-11-01', '2026-11-02', '2026-10-25', '2026-03-29']) {
      expect(new Date(at(day, '07:00')).getHours()).toBe(7);
    }
  });
  it('is null for a bad day or time', () => {
    expect(dueAt('', '07:00')).toBeNull();
    expect(dueAt('2026-11-23', '7am')).toBeNull();
    expect(dueAt('23/11/2026', '07:00')).toBeNull();
  });
});

describe('adding one', () => {
  it('fires on the due date at the clock time, and says it follows the date', async () => {
    const { e } = await offline();
    const { t } = setup(e, { due: '2026-11-30' });
    const id = e.addDueReminder(t, '07:00');
    const r = e.reminderEntries(t).find((x) => x.id === id)!;
    expect(r.onDue).toBe('07:00');
    expect(r.at).toBe(at('2026-11-30', '07:00'));
    expect(r.repeat).toBe('');
    expect(e.reminderAt(t)).toBe(at('2026-11-30', '07:00'));
    expect(e.reminderCount(t)).toBe(1);
  });
  it('needs a due date, and a real time', async () => {
    const { e } = await offline();
    const { t } = setup(e, { due: null });
    expect(() => e.addDueReminder(t, '07:00')).toThrow(/due date/);
    e.setDue(t, TODAY);
    expect(() => e.addDueReminder(t, 'morning')).toThrow(/bad time/);
    expect(e.reminderEntries(t)).toHaveLength(0);
  });
  it('can be added more than once, at different times, and each follows the date', async () => {
    const { e } = await offline();
    const { t } = setup(e, { due: '2026-11-30' });
    e.addDueReminder(t, '07:00');
    e.addDueReminder(t, '18:30');
    e.setDue(t, '2026-12-02');
    expect(e.reminderEntries(t).map((r) => r.at)).toEqual([at('2026-12-02', '07:00'), at('2026-12-02', '18:30')]);
  });
});

describe('when the due date changes', () => {
  it('the reminder moves with it', async () => {
    const { e } = await offline();
    const { t } = setup(e, { due: '2026-11-30' });
    e.addDueReminder(t, '07:00');
    e.setDue(t, '2026-12-05');
    expect(only(e, t).at).toBe(at('2026-12-05', '07:00'));
    expect(only(e, t).onDue).toBe('07:00');
  });
  it('clearing the date leaves it waiting, not firing, and a new date brings it back', async () => {
    const { e } = await offline();
    const { t } = setup(e, { due: '2026-11-30' });
    e.addDueReminder(t, '07:00');
    e.setDue(t, null);
    expect(only(e, t).at).toBeNull();
    expect(only(e, t).onDue).toBe('07:00');
    expect(e.reminderAt(t)).toBeNull();
    expect(e.reminderCount(t)).toBe(0);
    expect(e.reminders()).toHaveLength(0); // nothing for the Reminders screen, and nothing for the server to fire
    e.setDue(t, '2026-12-01');
    expect(only(e, t).at).toBe(at('2026-12-01', '07:00'));
    expect(e.reminderCount(t)).toBe(1);
  });
  it('setting the same date again writes nothing more', async () => {
    const { e } = await offline();
    const { t } = setup(e, { due: '2026-11-30' });
    const rid = e.addDueReminder(t, '07:00');
    const before = JSON.stringify(e.reminderEntries(t));
    e.setDue(t, '2026-11-30');
    expect(JSON.stringify(e.reminderEntries(t))).toBe(before);
    expect(e.reminderEntries(t).map((r) => r.id)).toEqual([rid]);
  });
  it('an ordinary reminder is not touched by a date change', async () => {
    const { e } = await offline();
    const { t } = setup(e, { due: '2026-11-30' });
    const when = at('2026-11-29', '20:00');
    e.addReminder(t, when);
    e.setDue(t, '2026-12-05');
    expect(only(e, t).at).toBe(when);
  });
  it('a removed one stays removed', async () => {
    const { e } = await offline();
    const { t } = setup(e, { due: '2026-11-30' });
    const rid = e.addDueReminder(t, '07:00');
    e.removeReminder(rid);
    e.setDue(t, '2026-12-05');
    expect(e.reminderEntries(t)).toHaveLength(0);
  });
  it('giving a repeat to a task with no date (it gets today) brings the waiting reminder to life', async () => {
    const { e } = await offline();
    const { t } = setup(e, { due: '2026-11-30' });
    e.addDueReminder(t, '07:00');
    e.setDue(t, null);
    e.setRepeat(t, 'daily', 1, [], TODAY);
    expect(only(e, t).at).toBe(at(TODAY, '07:00'));
  });
  it('an unknown task is refused', async () => {
    const { e } = await offline();
    expect(() => e.setDue('nope', TODAY)).toThrow(/unknown/);
  });
});

describe('ticking a repeating task', () => {
  it('a "due day" reminder goes to the new date at the same time, and the sheet says so', async () => {
    const { e } = await offline();
    const { t } = setup(e, { due: TODAY, repeat: 'weekly', days: [1] });
    e.addDueReminder(t, '07:00');
    const r = e.complete(t, true, TODAY);
    expect(r.next).toBe('2026-11-30');
    expect(only(e, t).at).toBe(at('2026-11-30', '07:00'));
    expect(r.remindersMoved).toBe(1);
    expect(describeCompletion(r, TODAY)).toBe('Done. Next: Nov 30 · reminder moved');
  });
  it('one-off and "due day" reminders both move, a repeating reminder does not, and the count is right', async () => {
    const { e } = await offline();
    const { t } = setup(e, { due: TODAY, repeat: 'weekly', days: [1] });
    e.addDueReminder(t, '07:00');
    const oneOff = e.addReminder(t, at(TODAY, '19:00'));
    const own = e.addReminder(t, at(TODAY, '12:00'), 'daily');
    const r = e.complete(t, true, TODAY);
    const get = (id: string) => e.reminderEntries(t).find((x) => x.id === id)!.at;
    expect(get(oneOff)).toBe(at('2026-11-30', '19:00'));
    expect(get(own)).toBe(at(TODAY, '12:00'));
    expect(r.remindersMoved).toBe(2);
    expect(describeCompletion(r, TODAY)).toBe('Done. Next: Nov 30 · reminders moved');
  });
  it('Undo puts every reminder and the date back', async () => {
    const { e } = await offline();
    const { t } = setup(e, { due: TODAY, repeat: 'weekly', days: [1] });
    const due = e.addDueReminder(t, '07:00');
    const oneOff = e.addReminder(t, at(TODAY, '19:00'));
    e.complete(t, true, TODAY).undo();
    expect(e.task(t)!.due).toBe(TODAY);
    const get = (id: string) => e.reminderEntries(t).find((x) => x.id === id)!.at;
    expect(get(due)).toBe(at(TODAY, '07:00'));
    expect(get(oneOff)).toBe(at(TODAY, '19:00'));
  });
  it('a task that is ticked late (overdue) still lands the reminder on the new date, not the old offset', async () => {
    const { e } = await offline();
    const { t } = setup(e, { due: '2026-11-16', repeat: 'weekly', days: [1] });
    e.addDueReminder(t, '07:00');
    const r = e.complete(t, true, TODAY); // a week late
    expect(r.next).toBe('2026-11-30');
    expect(only(e, t).at).toBe(at('2026-11-30', '07:00'));
  });
  it('a task without a repeat is simply finished and its reminders are left alone', async () => {
    const { e } = await offline();
    const { t } = setup(e, { due: TODAY });
    e.addDueReminder(t, '07:00');
    const r = e.complete(t, true, TODAY);
    expect(r.next).toBeNull();
    expect(r.remindersMoved).toBe(0);
    expect(only(e, t).at).toBe(at(TODAY, '07:00'));
    expect(e.reminders()).toHaveLength(0); // finished tasks do not show reminders
    expect(describeCompletion(r, TODAY)).toBeNull();
  });
  it('unticking does not move anything', async () => {
    const { e } = await offline();
    const { t } = setup(e, { due: TODAY });
    e.addDueReminder(t, '07:00');
    e.complete(t, true, TODAY);
    const r = e.complete(t, false, TODAY);
    expect(r.remindersMoved).toBe(0);
    expect(only(e, t).at).toBe(at(TODAY, '07:00'));
  });
  it('a repeating parent finished by its last subtask moves its reminders too, and Undo undoes them all', async () => {
    const { e } = await offline();
    const { list, t } = setup(e, { due: TODAY, repeat: 'daily' });
    const sub = e.addTask(list, 'Bins', { parent: t })!;
    e.addDueReminder(t, '07:00');
    const r = e.complete(sub, true, TODAY);
    expect(e.task(t)!.due).toBe('2026-11-24');
    expect(only(e, t).at).toBe(at('2026-11-24', '07:00'));
    expect(r.remindersMoved).toBe(1);
    r.undo();
    expect(e.task(t)!.due).toBe(TODAY);
    expect(only(e, t).at).toBe(at(TODAY, '07:00'));
  });
});

describe('moving the task', () => {
  it('a moved task keeps its "due day" reminder, including one still waiting for a date', async () => {
    const { e } = await offline();
    const { t } = setup(e, { due: '2026-11-30' });
    const other = e.createList('Elsewhere');
    e.addDueReminder(t, '07:00');
    const moved = e.moveTask(t, other);
    expect(e.reminderEntries(moved.id)).toHaveLength(1);
    expect(e.reminderEntries(moved.id)[0].onDue).toBe('07:00');
    expect(e.reminderEntries(moved.id)[0].at).toBe(at('2026-11-30', '07:00'));
    expect(e.reminderEntries(t)).toHaveLength(0);

    const { t: waiting } = setup(e, { due: null });
    const home = e.createList('Third');
    e.setDue(waiting, '2026-12-01');
    e.addDueReminder(waiting, '09:00');
    e.setDue(waiting, null);
    const m2 = e.moveTask(waiting, home);
    expect(e.reminderEntries(m2.id).map((r) => [r.onDue, r.at])).toEqual([['09:00', null]]);
  });
});

describe('another person or device changes the due date', () => {
  it('the next pull brings the reminder back in line', async () => {
    const { e, api } = await offline();
    const { list, t } = setup(e, { due: '2026-11-30' });
    e.addDueReminder(t, '07:00');
    api.pull = async () => ({
      lists: [],
      entities: [{ type: 'task', id: t, listId: list, rev: 99, fields: { due_date: { value: '2026-12-09', stamp: newer() } } }],
      removed: [],
    }) as never;
    await (e as unknown as { pullOnce: () => Promise<void> }).pullOnce();
    expect(e.task(t)!.due).toBe('2026-12-09');
    expect(only(e, t).at).toBe(at('2026-12-09', '07:00'));
  });
  it('and when they clear it, the reminder waits instead of firing on the old day', async () => {
    const { e, api } = await offline();
    const { list, t } = setup(e, { due: '2026-11-30' });
    e.addDueReminder(t, '07:00');
    api.pull = async () => ({
      lists: [],
      entities: [{ type: 'task', id: t, listId: list, rev: 99, fields: { due_date: { value: null, stamp: newer() } } }],
      removed: [],
    }) as never;
    await (e as unknown as { pullOnce: () => Promise<void> }).pullOnce();
    expect(e.task(t)!.due).toBeNull();
    expect(only(e, t).at).toBeNull();
  });
  it('a pull that changes nothing about it writes nothing', async () => {
    const { e, api } = await offline();
    const { t } = setup(e, { due: '2026-11-30' });
    e.addDueReminder(t, '07:00');
    const before = e.stats ? JSON.stringify(e.reminderEntries(t)) : '';
    api.pull = async () => ({ lists: [], entities: [], removed: [] }) as never;
    await (e as unknown as { pullOnce: () => Promise<void> }).pullOnce();
    await (e as unknown as { pullOnce: () => Promise<void> }).pullOnce();
    expect(JSON.stringify(e.reminderEntries(t))).toBe(before);
  });
});
