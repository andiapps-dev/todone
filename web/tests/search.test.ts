import { describe, expect, it } from 'vitest';
import { DEFAULT_FILTERS, hasActiveFilters, search, type Filters, type SearchItem } from '../src/lib/search';

const today = '2026-11-20';
let n = 0;
const item = (o: Partial<SearchItem>): SearchItem => ({
  id: `id${n++}`, listId: 'L1', listName: 'Groceries', title: 'Milk', description: '', completed: false, due: null,
  parentId: null, parentTitle: '', shared: false, archived: false, ...o,
});
const run = (items: SearchItem[], f: Partial<Filters>) => search(items, { ...DEFAULT_FILTERS, ...f }, today).map((i) => i.title);

describe('search', () => {
  const items = [
    item({ title: 'Milk' }),
    item({ title: 'Pay vet', listId: 'L2', listName: 'Home', due: '2026-11-18' }),
    item({ title: 'Call mom', listId: 'L2', listName: 'Home', due: today, shared: true }),
    item({ title: 'Eggs', description: 'free range, large', due: '2026-11-25' }),
    item({ title: 'Old bill', listId: 'L2', listName: 'Home', due: '2026-10-01', completed: true }),
    item({ title: 'Costco run', archived: true, listId: 'L3', listName: 'Old list' }),
    item({ title: 'Butter', parentId: 'p', parentTitle: 'Costco trip' }),
  ];

  it('finds words in the title, notes, parent task and list name, case-insensitively, all words required', () => {
    expect(run(items, { query: 'MILK' })).toEqual(['Milk']);
    expect(run(items, { query: 'free range' })).toEqual(['Eggs']); // notes
    expect(run(items, { query: 'costco' })).toEqual(['Butter']); // parent title; the archived list's own task is hidden
    expect(run(items, { query: 'home mom' })).toEqual(['Call mom']); // list name + title
    expect(run(items, { query: 'milk eggs' })).toEqual([]);
  });

  it('shows everything with an empty query, open tasks first, then soonest due', () => {
    expect(run(items, {})).toEqual(['Pay vet', 'Call mom', 'Eggs', 'Butter', 'Milk', 'Old bill']);
  });

  it('filters by completion', () => {
    expect(run(items, { status: 'done' })).toEqual(['Old bill']);
    expect(run(items, { status: 'open' })).not.toContain('Old bill');
  });

  it('filters by due date: overdue ignores finished tasks', () => {
    expect(run(items, { due: 'overdue' })).toEqual(['Pay vet']);
    expect(run(items, { due: 'today' })).toEqual(['Call mom']);
    expect(run(items, { due: 'week' })).toEqual(['Call mom', 'Eggs']);
    expect(run(items, { due: 'none' })).toEqual(['Butter', 'Milk']);
    expect(run(items, { due: 'dated' })).toEqual(['Pay vet', 'Call mom', 'Eggs', 'Old bill']);
  });

  it('filters shared versus private lists', () => {
    expect(run(items, { kind: 'shared' })).toEqual(['Call mom']);
    expect(run(items, { kind: 'private' })).not.toContain('Call mom');
  });

  it('hides archived lists unless asked, and always searches inside a named list', () => {
    expect(run(items, { query: 'costco run' })).toEqual([]);
    expect(run(items, { query: 'costco run', archived: true })).toEqual(['Costco run']);
    expect(run(items, { listId: 'L3' })).toEqual(['Costco run']); // opened from inside that list
  });

  it('limits to one list when asked', () => {
    expect(run(items, { listId: 'L2' })).toEqual(['Pay vet', 'Call mom', 'Old bill']);
  });

  it('knows when a filter is narrowing the results', () => {
    expect(hasActiveFilters(DEFAULT_FILTERS)).toBe(false);
    expect(hasActiveFilters({ ...DEFAULT_FILTERS, due: 'overdue' })).toBe(true);
  });
});
