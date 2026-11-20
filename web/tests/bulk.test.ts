import { describe, expect, it } from 'vitest';
import { looksLikeAList, MAX_BULK, parseLines } from '../src/lib/bulk';
import { duePresets } from '../src/lib/when';

describe('turning pasted text into tasks', () => {
  it('makes one title per line and drops blanks', () => {
    expect(parseLines('Milk\n\n  Eggs  \r\nBread\n   \n')).toEqual(['Milk', 'Eggs', 'Bread']);
  });
  it('strips bullets, numbering and checkboxes', () => {
    expect(parseLines('- milk\n* eggs\n• bread\n1. butter\n2) jam\n[ ] tea\n[x] coffee\n– oats')).toEqual(['milk', 'eggs', 'bread', 'butter', 'jam', 'tea', 'coffee', 'oats']);
  });
  it('keeps a hyphen or number that is part of the title', () => {
    expect(parseLines('7-Up\n2% milk\n3 apples\nT-shirts')).toEqual(['7-Up', '2% milk', '3 apples', 'T-shirts']);
  });
  it('splits on commas only when asked', () => {
    expect(parseLines('milk, eggs, bread')).toEqual(['milk, eggs, bread']);
    expect(parseLines('milk, eggs, bread\nfruit,veg', true)).toEqual(['milk', 'eggs', 'bread', 'fruit', 'veg']);
  });
  it('collapses spaces and caps a title at 500 characters', () => {
    expect(parseLines('a   b \t c')).toEqual(['a b c']);
    expect([...parseLines('x'.repeat(900))[0]]).toHaveLength(500);
    expect([...parseLines('😀'.repeat(600))[0]]).toHaveLength(500);
  });
  it('knows when text is a list', () => {
    expect(looksLikeAList('milk')).toBe(false);
    expect(looksLikeAList('milk\n')).toBe(false);
    expect(looksLikeAList('milk\neggs')).toBe(true);
    expect(MAX_BULK).toBe(200);
  });
});

describe('due date shortcuts', () => {
  const by = (today: string) => Object.fromEntries(duePresets(today).map((p) => [p.id, p.date]));
  it('gives today, tomorrow, the coming Saturday and next Monday', () => {
    expect(by('2026-11-20')).toEqual({ today: '2026-11-20', tomorrow: '2026-11-21', weekend: '2026-11-21', monday: '2026-11-23' }); // a Friday
  });
  it('treats Saturday as the weekend and always moves "next week" forward', () => {
    expect(by('2026-11-21')).toMatchObject({ weekend: '2026-11-21', monday: '2026-11-23' }); // Saturday
    expect(by('2026-11-22')).toMatchObject({ weekend: '2026-11-28', monday: '2026-11-23' }); // Sunday
    expect(by('2026-11-23')).toMatchObject({ weekend: '2026-11-28', monday: '2026-11-30' }); // Monday: next Monday, not today
  });
  it('crosses month and year ends', () => {
    expect(by('2026-12-31')).toMatchObject({ tomorrow: '2027-01-01', monday: '2027-01-04' });
    expect(by('2028-02-28')).toMatchObject({ tomorrow: '2028-02-29' }); // leap year
  });
  it('returns nothing for a bad date', () => {
    expect(duePresets('nope')).toEqual([]);
  });
});
