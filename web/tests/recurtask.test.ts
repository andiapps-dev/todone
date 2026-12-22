import { describe, expect, it } from 'vitest';
import { describeTaskRepeat, nextDue, nextDueUntil } from '../src/lib/recurtask';

describe('describing a repeat', () => {
  it('says it in words', () => {
    expect(describeTaskRepeat('')).toBe('');
    expect(describeTaskRepeat('daily')).toBe('Every day');
    expect(describeTaskRepeat('daily', 3)).toBe('Every 3 days');
    expect(describeTaskRepeat('weekly')).toBe('Every week');
    expect(describeTaskRepeat('weekly', 2)).toBe('Every 2 weeks');
    expect(describeTaskRepeat('weekly', 1, [4, 2])).toBe('Every Tue, Thu');
    expect(describeTaskRepeat('weekly', 2, [1])).toBe('Every 2 weeks on Mon');
    expect(describeTaskRepeat('monthly')).toBe('Every month');
    expect(describeTaskRepeat('monthly', 1, [1, 15])).toBe('Monthly on the 1st and 15th');
    expect(describeTaskRepeat('monthly', 1, [11, -1])).toBe('Monthly on the 11th and last day');
    expect(describeTaskRepeat('yearly', 2)).toBe('Every 2 years');
  });
  it('refuses what it cannot work out', () => {
    expect(nextDue('2026-02-30', 'daily', 1, [], '2026-02-01')).toBeNull();
    expect(nextDue('', 'sometimes', 1, [], '2026-02-01')).toBeNull();
    expect(nextDue('', 'daily', 1, [], 'today')).toBeNull();
  });
});

describe('a repeat that ends', () => {
  const next = (due: string, repeat: string, until: string | null, today: string, days: number[] = []) => nextDueUntil(due, repeat, 1, days, until, today);
  it('moves on up to and including the end date', () => {
    expect(next('2026-11-20', 'daily', null, '2026-11-20')).toBe('2026-11-21');
    expect(next('2026-11-20', 'daily', '', '2026-11-20')).toBe('2026-11-21');
    expect(next('2026-11-20', 'daily', '2026-11-21', '2026-11-20')).toBe('2026-11-21');
  });
  it('finishes when the next date would come after it', () => {
    expect(next('2026-11-21', 'daily', '2026-11-21', '2026-11-21')).toBeNull();
    expect(next('2026-11-20', 'weekly', '2026-01-01', '2026-11-20')).toBeNull();
    expect(next('2026-11-01', 'daily', '2026-11-10', '2026-11-21')).toBeNull();
    expect(next('2026-11-20', 'weekly', '2026-11-22', '2026-11-20', [1])).toBeNull();
    expect(next('2026-11-20', 'weekly', '2026-11-23', '2026-11-20', [1])).toBe('2026-11-23');
  });
  it('treats an end that is not a date as no end', () => {
    expect(next('2026-11-20', 'daily', 'soon', '2026-11-20')).toBe('2026-11-21');
  });
  it('says the end date in words', () => {
    expect(describeTaskRepeat('daily', 1, [], '2026-06-30')).toBe('Every day, until Jun 30, 2026');
    expect(describeTaskRepeat('weekly', 2, [], null)).toBe('Every 2 weeks');
    expect(describeTaskRepeat('', 1, [], '2026-06-30')).toBe('');
    expect(describeTaskRepeat('daily', 1, [], 'soon')).toBe('Every day');
  });
});
