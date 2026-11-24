import 'fake-indexeddb/auto';
import { afterEach, describe, expect, it } from 'vitest';
import { Api } from '../src/lib/api';
import { Engine } from '../src/lib/engine';

let n = 0;
const live: Engine[] = [];
async function offline(): Promise<Engine> {
  const api = new Api({ base: 'http://127.0.0.1:1', fetch: () => Promise.reject(new TypeError('offline')) });
  const e = await Engine.open({ api, dbName: `repremind-${process.pid}-${Date.now()}-${n++}`, userId: 'u' });
  live.push(e);
  return e;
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
const at = (day: string) => new Date(`${day}T19:00:00`).toISOString().replace(/\.\d{3}Z$/, 'Z');

describe('ticking a repeating task moves its one-off reminders on with it', () => {
  it('"Take out garbage": due and reminded today, ticked, next Monday: the 7 pm reminder goes to that day too', async () => {
    const e = await offline();
    const list = e.createList('Home');
    const t = e.addTask(list, 'Take out garbage', { due: TODAY, repeat: 'weekly', repeatEvery: 1, repeatDays: [1] })!;
    const rid = e.addReminder(t, at(TODAY));
    const r = e.complete(t, true, TODAY);
    expect(r.next).toBe('2026-11-30');
    expect(e.reminderEntries(t).find((x) => x.id === rid)!.at).toBe(at('2026-11-30'));
    expect(e.reminderAt(t)).toBe(at('2026-11-30'));
  });

  it('Undo puts the reminder back where it was', async () => {
    const e = await offline();
    const list = e.createList('Home');
    const t = e.addTask(list, 'Bins', { due: TODAY, repeat: 'weekly', repeatEvery: 1, repeatDays: [1] })!;
    const rid = e.addReminder(t, at(TODAY));
    const r = e.complete(t, true, TODAY);
    r.undo();
    expect(e.reminderEntries(t).find((x) => x.id === rid)!.at).toBe(at(TODAY));
  });

  it('leaves a repeating reminder on its own schedule', async () => {
    const e = await offline();
    const list = e.createList('Home');
    const t = e.addTask(list, 'Pills', { due: TODAY, repeat: 'daily', repeatEvery: 1 })!;
    const rid = e.addReminder(t, at(TODAY), 'daily');
    e.complete(t, true, TODAY);
    expect(e.reminderEntries(t).find((x) => x.id === rid)!.at).toBe(at(TODAY));
  });
});
