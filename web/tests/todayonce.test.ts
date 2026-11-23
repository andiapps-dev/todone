import { describe, expect, it } from 'vitest';
import { overdueItems, todayItems } from '../src/lib/views';
import type { SearchItem } from '../src/lib/search';

const item = (id: string, f: Partial<SearchItem>): SearchItem => ({
  id,
  listId: 'l',
  listName: 'L',
  title: id,
  description: '',
  completed: false,
  due: null,
  parentId: null,
  path: '',
  shared: false,
  archived: false,
  ...f,
});

describe('a task is on the Today page once', () => {
  it('an overdue task with a reminder today is under Overdue only, not also under Today', () => {
    const items = [item('late', { due: '2026-11-20', remindDays: ['2026-11-23'] }), item('now', { due: '2026-11-23' }), item('ping', { remindDays: ['2026-11-23'] })];
    expect(overdueItems(items, '2026-11-23').map((i) => i.id)).toEqual(['late']);
    expect(todayItems(items, '2026-11-23').map((i) => i.id).sort()).toEqual(['now', 'ping']);
  });
});
