import { describe, expect, it } from 'vitest';
import type { ReminderEntry } from '../src/lib/engine';
import { defaultWhen, from12, hasPassed, monthGrid, popupTimes, quickTimes, sameReminder, to12 } from '../src/lib/reminderpick';
import { dueAt } from '../src/lib/when';

const at = (day: string, clock: string) => dueAt(day, clock)!;
const entry = (over: Partial<ReminderEntry>): ReminderEntry => {
  const when = over.at ?? at('2031-05-04', '09:00');
  return { id: 'r', taskId: 't', at: when, atMs: Date.parse(when), repeat: '', days: [], tzMode: '', tz: '', ackedFor: null, lastDue: null, onDue: '', forUser: null, fromUser: null, mine: true, ...over };
};

describe('the calendar', () => {
  it('lays a month out in weeks from Sunday, with gaps around it', () => {
    const weeks = monthGrid(2026, 11); // December 2026 starts on a Tuesday
    expect(weeks[0]).toEqual([null, null, '2026-12-01', '2026-12-02', '2026-12-03', '2026-12-04', '2026-12-05']);
    expect(weeks.flat().filter(Boolean)).toHaveLength(31);
    expect(weeks.every((w) => w.length === 7)).toBe(true);
  });
});

describe('the time', () => {
  it('goes between the 12 and 24 hour clocks, noon and midnight included', () => {
    expect(to12('00:05')).toEqual({ hour: 12, minute: 5, pm: false });
    expect(to12('12:00')).toEqual({ hour: 12, minute: 0, pm: true });
    expect(to12('15:45')).toEqual({ hour: 3, minute: 45, pm: true });
    expect(from12(12, 5, false)).toBe('00:05');
    expect(from12(12, 0, true)).toBe('12:00');
    expect(from12(3, 45, true)).toBe('15:45');
  });

  it('starts on the next of the chip times, or 9 AM tomorrow', () => {
    expect(defaultWhen(new Date(2026, 11, 15, 8, 0).getTime())).toEqual({ day: '2026-12-15', clock: '09:00' });
    expect(defaultWhen(new Date(2026, 11, 15, 14, 20).getTime())).toEqual({ day: '2026-12-15', clock: '15:00' });
    expect(defaultWhen(new Date(2026, 11, 15, 18, 0).getTime())).toEqual({ day: '2026-12-16', clock: '09:00' });
    expect(defaultWhen(new Date(2026, 11, 31, 23, 20).getTime())).toEqual({ day: '2027-01-01', clock: '09:00' });
  });

  it('counts an earlier minute as passed, but not this one', () => {
    const now = new Date(2026, 11, 15, 14, 20, 40).getTime();
    expect(hasPassed(at('2026-12-15', '14:20'), now)).toBe(false);
    expect(hasPassed(at('2026-12-15', '14:19'), now)).toBe(true);
  });

  it('offers this evening only while it is still ahead', () => {
    const ids = (h: number) => quickTimes(new Date(2026, 11, 15, h).getTime(), '2026-12-15').map((q) => q.id);
    expect(ids(10)).toEqual(['1h', 'evening', 'tomorrow']);
    expect(ids(20)).toEqual(['1h', 'tomorrow']);
  });
});

describe('the same reminder twice', () => {
  it('is the same minute and the same repeating', () => {
    const one = [entry({})];
    expect(sameReminder(one, at('2031-05-04', '09:00'), '', [])).toBeDefined();
    expect(sameReminder(one, at('2031-05-04', '09:01'), '', [])).toBeUndefined();
    expect(sameReminder(one, at('2031-05-04', '09:00'), 'daily', [])).toBeUndefined();
  });

  it('knows that no days picked means the day of the time', () => {
    const sunday = [entry({ repeat: 'weekly', days: [0] })]; // 4 May 2031 is a Sunday
    expect(sameReminder(sunday, at('2031-05-04', '09:00'), 'weekly', [])).toBeDefined();
    expect(sameReminder(sunday, at('2031-05-04', '09:00'), 'weekly', [0, 1])).toBeUndefined();
    expect(sameReminder([entry({ repeat: 'monthly', days: [4] })], at('2031-05-04', '09:00'), 'monthly', [])).toBeDefined();
  });

  it('leaves reminders that follow the due date alone', () => {
    expect(sameReminder([entry({ onDue: '09:00' })], at('2031-05-04', '09:00'), '', [])).toBeUndefined();
  });
});

describe('the popup list', () => {
  const at = (d: number, h: number) => new Date(2026, 11, d, h, 0).getTime();
  const ids = (now: number, today: string, due: string | null) => popupTimes(now, today, due).map((c) => c.id);

  it('offers soon, then the weekend and next week, then the day before a due date', () => {
    expect(ids(at(15, 10), '2026-12-15', null)).toEqual(['1h', 'evening', 'tomorrow', 'weekend', 'monday']);
    expect(ids(at(15, 10), '2026-12-15', '2026-12-20')).toEqual(['1h', 'evening', 'tomorrow', 'weekend', 'monday', 'due-1']);
  });

  it('does not offer the same moment twice, or one that has gone', () => {
    expect(ids(at(18, 10), '2026-12-18', null)).toEqual(['1h', 'evening', 'tomorrow', 'monday']); // Friday: the weekend is tomorrow
    expect(ids(at(19, 20), '2026-12-19', null)).toEqual(['1h', 'tomorrow', 'monday']); // Saturday night
  });
});
