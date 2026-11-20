import { describe, expect, it } from 'vitest';
import type { SearchItem } from '../src/lib/search';
import { importantItems, todayItems } from '../src/lib/views';

const today = '2026-12-01';
const item = (o: Partial<SearchItem>): SearchItem => ({
  id: o.title ?? 'x', listId: 'L', listName: 'List', title: 'x', description: '', completed: false, due: null,
  parentId: null, parentTitle: '', shared: false, archived: false, ...o,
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
      item({ title: 'sub due today', id: 's1', parentId: 'p', parentTitle: 'Parent', due: today }),
      item({ title: 'sub with nothing', id: 's2', parentId: 'p', parentTitle: 'Parent' }),
      item({ title: 'Other parent', id: 'q' }),
      item({ title: 'sub reminded', id: 's3', parentId: 'q', parentTitle: 'Other parent', remindDays: [today], remindMs: 1 }),
    ];
    const out = todayItems(items, today);
    expect(titles(out).sort()).toEqual(['Parent', 'sub due today', 'sub reminded']);
    expect(out.find((i) => i.title === 'sub reminded')!.parentTitle).toBe('Other parent');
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
      item({ title: 'starred sub', important: true, parentId: 'p', parentTitle: 'Parent', due: '2026-12-05' }),
    ];
    expect(titles(importantItems(items))).toEqual(['soon', 'starred sub', 'later', 'undated']);
  });

  it('does not include subtasks of a starred parent that are not starred themselves', () => {
    const items = [item({ title: 'Parent', id: 'p', important: true }), item({ title: 'child', parentId: 'p', parentTitle: 'Parent' })];
    expect(titles(importantItems(items))).toEqual(['Parent']);
  });
});

describe('reviewItems', () => {
  const item = (o: Partial<SearchItem>): SearchItem => ({
    id: 'i', listId: 'l', listName: 'Needs review', title: 'x', description: '', completed: false, due: null,
    parentId: null, parentTitle: '', shared: false, archived: false, ...o,
  });
  it('lists open top-level Review: tasks only', async () => {
    const { reviewItems } = await import('../src/lib/views');
    const got = reviewItems([
      item({ id: 'a', title: 'Review: add paint to the garage list' }),
      item({ id: 'b', title: 'Review: done one', completed: true }),
      item({ id: 'c', title: 'paint', parentId: 'a', parentTitle: 'Review: add paint' }),
      item({ id: 'd', title: 'Reviewing my budget' }),
      item({ id: 'e', title: 'Review: archived', archived: true }),
    ]);
    expect(got.map((i) => i.id)).toEqual(['a']);
  });
});
