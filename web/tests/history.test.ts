import { describe, expect, it } from 'vitest';
import { clockOf, describeEntry, historyDays, type HistoryEntry, type HistoryNames } from '../src/lib/history';

const names: HistoryNames = {
  me: 'me',
  today: '2031-05-04',
  people: { me: 'Sam', kim: 'Kim', lee: 'Lee' },
  category: (id) => ({ c1: 'Food', c2: 'Toys' })[id],
  list: (id) => ({ l2: 'Errands' })[id],
  listId: 'l1',
};
const say = (field: string, old?: unknown, now?: unknown, userId: string | undefined = 'kim') => {
  const line = describeEntry({ id: 1, userId: userId || undefined, name: userId ? { me: 'Sam', kim: 'Kim' }[userId] : undefined, field, old, new: now, at: '2031-05-04T12:00:00Z' }, names);
  return `${line.who} ${line.did}`;
};

describe('each kind of change in words', () => {
  it.each([
    ['created', undefined, 'Cake', 'Kim created it as “Cake”'],
    ['title', 'Cake', 'Pie', 'Kim renamed it from “Cake” to “Pie”'],
    ['completed', false, true, 'Kim completed it'],
    ['completed', true, false, 'Kim reopened it'],
    ['ticked', '2031-05-04', '2031-05-05', 'Kim completed it (next due Tomorrow)'],
    ['ticked', '2031-05-04', null, 'Kim completed it'],
    ['due_date', null, '2031-05-04', 'Kim set the due date to Today'],
    ['due_date', '2031-05-04', '2031-05-05', 'Kim changed the due date from Today to Tomorrow'],
    ['due_date', '2031-05-03', null, 'Kim removed the due date (was Yesterday)'],
    ['repeat', null, { repeat: 'weekly', every: 2, days: [] }, 'Kim set it to repeat every 2 weeks'],
    ['repeat', null, { repeat: 'monthly', every: 1, days: [1] }, 'Kim set it to repeat monthly on the 1st'],
    ['repeat', { repeat: 'daily', every: 1, days: [] }, null, 'Kim stopped it repeating'],
    ['assignee', null, 'me', 'Kim assigned it to you'],
    ['assignee', null, 'kim', 'Kim assigned it to themselves'],
    ['assignee', 'kim', 'lee', 'Kim assigned it to Lee'],
    ['assignee', null, 'gone', 'Kim assigned it to someone'],
    ['assignee', 'lee', null, 'Kim unassigned Lee'],
    ['assignee', 'kim', null, 'Kim unassigned themselves'],
    ['category_id', null, 'c1', 'Kim put it in Food'],
    ['category_id', 'c1', 'c2', 'Kim changed the category from Food to Toys'],
    ['category_id', 'c1', null, 'Kim removed the category (was Food)'],
    ['category_id', null, 'deleted-one', 'Kim put it in a category'],
    ['important', false, true, 'Kim marked it Important'],
    ['important', true, false, 'Kim removed Important'],
    ['on_top', false, true, 'Kim kept it on top'],
    ['on_top', true, false, 'Kim stopped keeping it on top'],
    ['deleted', false, true, 'Kim deleted it'],
    ['deleted', true, false, 'Kim restored it'],
    ['moved', 'l2', 'Cake', 'Kim moved it from Errands'],
    ['moved', 'l9', 'Cake', 'Kim moved it from another list'],
    ['moved', 'l1', 'Cake', 'Kim moved it'],
    ['moved', undefined, 'Cake', 'Kim moved it'],
    ['something_new', 1, 2, 'Kim changed it'],
  ])('%s %j to %j', (field, old, now, want) => {
    expect(say(field, old, now)).toBe(want);
  });

  it('calls the reader You, and someone unknown Someone', () => {
    expect(say('assignee', null, 'me', 'me')).toBe('You assigned it to yourself');
    expect(say('completed', false, true, '')).toBe('Someone completed it');
  });

  it('folds notes and links under the line, with what was there before and after', () => {
    const line = (field: string, old: unknown, now: unknown) => describeEntry({ id: 1, field, old, new: now, at: '' }, names);
    expect(line('description', '', 'milk')).toMatchObject({ did: 'added notes', detail: [{ label: 'After', text: 'milk' }] });
    expect(line('description', 'milk', 'eggs').detail).toEqual([{ label: 'Before', text: 'milk' }, { label: 'After', text: 'eggs' }]);
    expect(line('description', 'milk', '')).toMatchObject({ did: 'removed the notes', detail: [{ label: 'Before', text: 'milk' }] });
    expect(line('url', null, 'https://a.example').did).toBe('added a link');
    expect(line('url', 'https://a.example', 'https://b.example').did).toBe('changed the link');
    expect(line('url', 'https://a.example', null).did).toBe('removed the link');
    expect(line('url', null, null).detail).toBeUndefined();
  });
});

describe('by day', () => {
  it('groups entries under the day they happened here', () => {
    const at = (day: number, hour: number, id: number): HistoryEntry => ({ id, field: 'completed', at: new Date(2031, 4, day, hour).toISOString() });
    const days = historyDays([at(4, 15, 3), at(4, 9, 2), at(3, 23, 1)], '2031-05-04');
    expect(days.map((d) => [d.label, d.entries.map((e) => e.id)])).toEqual([['Today', [3, 2]], ['Yesterday', [1]]]);
    expect(clockOf(at(4, 15, 1).at)).toMatch(/3:00/);
  });
});
