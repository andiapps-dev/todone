import { describe, expect, it } from 'vitest';
import { describeTaskRepeat, nextDue } from '../src/lib/recurtask';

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
