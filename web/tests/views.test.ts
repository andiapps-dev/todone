import { describe, expect, it } from 'vitest';
import type { SearchItem } from '../src/lib/search';
import { importantItems, todayItems } from '../src/lib/views';

const today = '2026-12-01';
const item = (o: Partial<SearchItem>): SearchItem => ({
  id: o.title ?? 'x', listId: 'L', listName: 'List', title: 'x', description: '', completed: false, due: null,
  parentId: null, path: '', shared: false, archived: false, ...o,
});
const titles = (xs: SearchItem[]) => xs.map((i) => i.title);

describe('Today', () => {
  it('has tasks due today or with a reminder today, and nothing else', () => {
    const items = [
      item({ title: 'due today', due: today }),
      item({ title: 'reminder today', remindDays: [today], remindMs: 5 }),
      item({ title: 'overdue', due: '2026-11-30' }),
      item({ title: 'tomorrow', due: '2026-12-02' }),
      item({ title: 'reminder tomorrow', remindDays: ['2026-12-02'] }),
      item({ title: 'nothing' }),
    ];
    expect(titles(todayItems(items, today)).sort()).toEqual(['due today', 'reminder today']);
  });

  it('leaves out finished tasks and archived lists', () => {
    const items = [
      item({ title: 'done', due: today, completed: true }),
      item({ title: 'archived', due: today, archived: true }),
      item({ title: 'open', due: today }),
    ];
    expect(titles(todayItems(items, today))).toEqual(['open']);
  });

  it('includes a subtask on its own merits, with its parent for context, and not because its parent is due', () => {
    const items = [
      item({ title: 'Parent', id: 'p', due: today }),
      item({ title: 'sub due today', id: 's1', parentId: 'p', path: 'Parent', due: today }),
      item({ title: 'sub with nothing', id: 's2', parentId: 'p', path: 'Parent' }),
      item({ title: 'Other parent', id: 'q' }),
      item({ title: 'sub reminded', id: 's3', parentId: 'q', path: 'Other parent', remindDays: [today], remindMs: 1 }),
    ];
    const out = todayItems(items, today);
    expect(titles(out).sort()).toEqual(['Parent', 'sub due today', 'sub reminded']);
    expect(out.find((i) => i.title === 'sub reminded')!.path).toBe('Other parent');
  });

  it('puts timed reminders first, earliest first, then the rest by title', () => {
    const items = [
      item({ title: 'banana', due: today }),
      item({ title: 'late', remindDays: [today], remindMs: 900 }),
      item({ title: 'apple', due: today }),
      item({ title: 'early', remindDays: [today], remindMs: 100 }),
    ];
    expect(titles(todayItems(items, today))).toEqual(['early', 'late', 'apple', 'banana']);
  });
});

describe('Important', () => {
  it('has open starred tasks and subtasks only, soonest due first, undated last', () => {
    const items = [
      item({ title: 'later', important: true, due: '2026-12-09' }),
      item({ title: 'undated', important: true }),
      item({ title: 'soon', important: true, due: '2026-12-02' }),
      item({ title: 'not starred', due: '2026-12-01' }),
      item({ title: 'done star', important: true, completed: true }),
      item({ title: 'archived star', important: true, archived: true }),
      item({ title: 'starred sub', important: true, parentId: 'p', path: 'Parent', due: '2026-12-05' }),
    ];
    expect(titles(importantItems(items))).toEqual(['soon', 'starred sub', 'later', 'undated']);
  });

  it('does not include subtasks of a starred parent that are not starred themselves', () => {
    const items = [item({ title: 'Parent', id: 'p', important: true }), item({ title: 'child', parentId: 'p', path: 'Parent' })];
    expect(titles(importantItems(items))).toEqual(['Parent']);
  });
});

describe('reviewItems', () => {
  const item = (o: Partial<SearchItem>): SearchItem => ({
    id: 'i', listId: 'l', listName: 'Needs review', title: 'x', description: '', completed: false, due: null,
    parentId: null, path: '', shared: false, archived: false, ...o,
  });
  it('lists open top-level Review: tasks only', async () => {
    const { reviewItems } = await import('../src/lib/views');
    const got = reviewItems([
      item({ id: 'a', title: 'Review: add paint to the garage list' }),
      item({ id: 'b', title: 'Review: done one', completed: true }),
      item({ id: 'c', title: 'paint', parentId: 'a', path: 'Review: add paint' }),
      item({ id: 'd', title: 'Reviewing my budget' }),
      item({ id: 'e', title: 'Review: archived', archived: true }),
    ]);
    expect(got.map((i) => i.id)).toEqual(['a']);
  });
});

import { overdueItems, upcomingGroups } from '../src/lib/views';

describe('overdue and upcoming', () => {
  const today = '2026-11-21';
  const it2 = (o: Partial<SearchItem>): SearchItem => ({ id: 'x', listId: 'l', listName: 'L', title: 't', description: '', completed: false, due: null, parentId: null, path: '', shared: false, archived: false, ...o });

  it('overdue is open tasks before today, oldest first, and skips done, archived and undated', () => {
    const items = [
      it2({ id: 'a', title: 'later', due: '2026-11-20' }),
      it2({ id: 'b', title: 'oldest', due: '2026-11-01' }),
      it2({ id: 'c', title: 'today', due: today }),
      it2({ id: 'd', title: 'done', due: '2026-11-01', completed: true }),
      it2({ id: 'e', title: 'archived', due: '2026-11-01', archived: true }),
      it2({ id: 'f', title: 'undated' }),
      it2({ id: 'g', title: 'a tie', due: '2026-11-20' }),
    ];
    expect(overdueItems(items, today).map((i) => i.title)).toEqual(['oldest', 'a tie', 'later']);
  });

  it('upcoming is the next seven days, grouped by day in order, across month and year ends', () => {
    const items = [
      it2({ id: '1', title: 'b', due: '2026-11-23' }),
      it2({ id: '2', title: 'a', due: '2026-11-23' }),
      it2({ id: '3', title: 'c', due: '2026-11-28' }), // exactly seven days out: included
      it2({ id: '4', title: 'd', due: '2026-11-29' }), // eight days: not yet
      it2({ id: '5', title: 'today', due: today }),
      it2({ id: '6', title: 'past', due: '2026-11-20' }),
      it2({ id: '7', title: 'done', due: '2026-11-22', completed: true }),
      it2({ id: '8', title: 'archived', due: '2026-11-22', archived: true }),
    ];
    const g = upcomingGroups(items, today);
    expect(g.map((x) => [x.date, x.items.map((i) => i.title)])).toEqual([['2026-11-23', ['a', 'b']], ['2026-11-28', ['c']]]);
    expect(upcomingGroups([it2({ id: '9', due: '2027-01-02' })], '2026-12-30').map((x) => x.date)).toEqual(['2027-01-02']);
    expect(upcomingGroups(items, today, 10).map((x) => x.date)).toContain('2026-11-29');
    expect(upcomingGroups([], today)).toEqual([]);
  });
});
