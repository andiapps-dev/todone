import { describe, expect, it } from 'vitest';
import { alignFirst, describeRepeat, LAST_DAY } from '../src/lib/repeat';

// Local-time helpers so the tests hold in whatever zone they run in.
const local = (y: number, mo: number, d: number, h = 9, mi = 0) => new Date(y, mo - 1, d, h, mi, 0).toISOString().replace(/\.\d{3}Z$/, 'Z');
const parts = (iso: string) => {
  const d = new Date(iso);
  return [d.getFullYear(), d.getMonth() + 1, d.getDate(), d.getHours(), d.getMinutes()];
};

describe('describing a repeat in words', () => {
  it('names the weekdays in week order', () => {
    expect(describeRepeat('weekly', [5, 1, 3])).toBe('every Mon, Wed, Fri');
    expect(describeRepeat('weekly', [])).toBe('every week');
    expect(describeRepeat('daily')).toBe('every day');
  });
  it('names the days of the month, with the last day', () => {
    expect(describeRepeat('monthly', [15, 1])).toBe('monthly on the 1st and 15th');
    expect(describeRepeat('monthly', [1, 15, LAST_DAY])).toBe('monthly on the 1st, 15th and last day');
    expect(describeRepeat('monthly', [LAST_DAY])).toBe('monthly on the last day');
    expect(describeRepeat('monthly', [2, 3, 11, 12, 13, 21, 22, 23])).toBe('monthly on the 2nd, 3rd, 11th, 12th, 13th, 21st, 22nd and 23rd');
    expect(describeRepeat('monthly', [])).toBe('every month');
  });
});

describe('placing the first occurrence', () => {
  it('keeps the chosen time when it already falls on a chosen day', () => {
    const fri = local(2026, 11, 20); // a Friday
    expect(alignFirst(fri, 'weekly', [5])).toBe(fri);
    expect(alignFirst(fri, 'weekly', [])).toBe(fri);
    expect(alignFirst(fri, 'daily', [1])).toBe(fri);
  });
  it('moves to the next chosen weekday at the same time of day', () => {
    expect(parts(alignFirst(local(2026, 11, 20), 'weekly', [1, 3]))).toEqual([2026, 11, 23, 9, 0]); // Friday -> Monday
    expect(parts(alignFirst(local(2026, 11, 20), 'weekly', [0]))).toEqual([2026, 11, 22, 9, 0]); // -> Sunday
  });
  it('moves to the next chosen day of the month, this month or next', () => {
    expect(parts(alignFirst(local(2026, 11, 10), 'monthly', [15]))).toEqual([2026, 11, 15, 9, 0]);
    expect(parts(alignFirst(local(2026, 11, 20), 'monthly', [1, 15]))).toEqual([2026, 12, 1, 9, 0]);
    expect(parts(alignFirst(local(2026, 2, 10), 'monthly', [LAST_DAY]))).toEqual([2026, 2, 28, 9, 0]);
    expect(parts(alignFirst(local(2026, 4, 10), 'monthly', [31]))).toEqual([2026, 4, 30, 9, 0]); // April has no 31st
  });
});
