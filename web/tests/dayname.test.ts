import { describe, expect, it } from 'vitest';
import { describeDay, describeDayLong } from '../src/lib/when';

// 2026-11-22 is a Sunday, so 2026-11-27 is the Friday the family asked about.
const TODAY = '2026-11-22';

describe('a day with its weekday, for headings that pick out a day', () => {
  it('writes a date as "Friday Nov 27", without the comma the browser puts after the weekday', () => {
    expect(describeDayLong('2026-11-27', TODAY)).toBe('Friday Nov 27');
    expect(describeDayLong('2026-11-29', TODAY)).toBe('Sunday Nov 29');
    expect(describeDayLong('2026-12-01', TODAY)).toBe('Tuesday Dec 1');
  });

  it('keeps Today, Tomorrow and Yesterday as they are: those names say more than a date', () => {
    expect(describeDayLong('2026-11-22', TODAY)).toBe('Today');
    expect(describeDayLong('2026-11-23', TODAY)).toBe('Tomorrow');
    expect(describeDayLong('2026-11-21', TODAY)).toBe('Yesterday');
  });

  it('gives the weekday of the day it names, across a month and a year end', () => {
    expect(describeDayLong('2027-01-01', '2026-12-30')).toBe('Friday Jan 1');
    expect(describeDayLong('2028-02-29', '2028-02-26')).toBe('Tuesday Feb 29'); // a leap day
  });

  it('falls back to what the short form says for something that is not a date', () => {
    expect(describeDayLong('not a date', TODAY)).toBe(describeDay('not a date', TODAY));
  });

  it('leaves the short form (used on task rows and chips) untouched', () => {
    expect(describeDay('2026-11-27', TODAY)).toBe('Nov 27');
  });
});
