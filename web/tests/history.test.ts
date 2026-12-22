import { describe, expect, it } from 'vitest';
import { clockOf, describeEntry, historyDays, type HistoryEntry, type HistoryNames, type HistoryPlace } from '../src/lib/history';

const names: HistoryNames = {
  me: 'me',
  today: '2031-05-04',
  nowMs: new Date(2031, 4, 4, 8).getTime(),
  people: { me: 'Sam', kim: 'Kim', lee: 'Lee' },
  category: (id) => ({ c1: 'Food', c2: 'Toys' })[id],
  list: (id) => ({ l1: 'Home', l2: 'Errands' })[id],
};
const say = (field: string, old?: unknown, now?: unknown, userId: string | undefined = 'kim') => {
  const line = describeEntry({ id: 1, userId: userId || undefined, name: userId ? { me: 'Sam', kim: 'Kim' }[userId] : undefined, field, old, new: now, at: '2031-05-04T12:00:00Z' }, names);
  return `${line.who} ${line.did}`;
};

describe('each kind of change in words', () => {
  it.each([
    ['created', undefined, 'Cake', 'Kim created it as “Cake”'],
    ['title', 'Cake', 'Pie', 'Kim renamed it from “Cake” to “Pie”'],
    ['attachment', undefined, 'bill.pdf', 'Kim attached “bill.pdf”'],
    ['attachment', 'bill.pdf', undefined, 'Kim removed the file “bill.pdf”'],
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

describe('a move, in words', () => {
  const line = (field: string, from?: HistoryPlace, to?: HistoryPlace, sub?: string) =>
    describeEntry({ id: 1, userId: 'kim', name: 'Kim', field, from, to, sub, at: '' }, names).did;
  const home = (under?: string) => ({ list: 'l1', under });
  const errands = (under?: string) => ({ list: 'l2', under });

  it.each<[HistoryPlace | undefined, HistoryPlace | undefined, string]>([
    [errands(), home(), 'moved it from Errands to Home'],
    [errands(), home('Party'), 'moved it from Errands to Home, under “Party”'],
    [{ list: 'l9' }, home(), 'moved it from another list to Home'],
    [undefined, home(), 'moved it'],
    [home(), undefined, 'moved it'],
    [home(), home(), 'moved it'],
    [home('Party'), home('Party'), 'moved it along with “Party”'],
    [home(), home('Party'), 'moved it under “Party”'],
    [home('Party'), home(), 'moved it out from under “Party” to the top of the list'],
  ])('the task itself, %j to %j', (from, to, want) => {
    expect(line('moved', from, to)).toBe(want);
  });

  it.each<[HistoryPlace | undefined, HistoryPlace, string]>([
    [errands(), home('Cake'), 'moved the subtask “Icing” here from Errands'],
    [home('Party'), home('Cake'), 'moved the subtask “Icing” here from under “Party”'],
    [home(), home('Cake'), 'moved the subtask “Icing” here'],
    [undefined, home('Cake'), 'moved the subtask “Icing” here'],
  ])('something brought under it, %j to %j', (from, to, want) => {
    expect(line('moved', from, to, 'Icing')).toBe(want);
  });

  it.each<[HistoryPlace | undefined, string]>([
    [errands(), 'moved the subtask “Icing” to Errands'],
    [errands('Party'), 'moved the subtask “Icing” to Errands, under “Party”'],
    [home('Party'), 'moved the subtask “Icing” under “Party”'],
    [home(), 'moved the subtask “Icing” to the top of the list'],
    [undefined, 'moved the subtask “Icing” elsewhere'],
  ])('something gone from under it, to %j', (to, want) => {
    expect(line('moved_out', home('Cake'), to, 'Icing')).toBe(want);
  });
});

describe('what happened under a task, in words', () => {
  it.each<[string, unknown, string]>([
    ['created', 'Icing', 'added the subtask “Icing”'],
    ['completed', true, 'completed the subtask “Icing”'],
    ['completed', false, 'reopened the subtask “Icing”'],
    ['ticked', '2031-05-05', 'completed the subtask “Icing” (next due Tomorrow)'],
    ['ticked', null, 'completed the subtask “Icing”'],
    ['deleted', true, 'deleted the subtask “Icing”'],
    ['deleted', false, 'restored the subtask “Icing”'],
    ['something_new', 1, 'changed the subtask “Icing”'],
  ])('%s %j', (field, now, want) => {
    expect(describeEntry({ id: 1, field, new: now, sub: 'Icing', at: '' }, names).did).toBe(want);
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

describe('a reminder, which only its owner reads about', () => {
  const at = (day: number, hour: number) => new Date(2031, 4, day, hour).toISOString();
  const rem = (over: Record<string, unknown> = {}) => ({ at: at(4, 9), onDue: '', repeat: '', days: [], ...over });
  const line = (old: unknown, now: unknown) => describeEntry({ id: 1, userId: 'me', field: 'reminder', old, new: now, at: '' }, names);

  it('says it was added, removed or changed, and when it was for', () => {
    expect(line(null, rem()).did).toMatch(/^added a reminder for Today.*9:00/);
    expect(line(rem(), null).did).toMatch(/^removed a reminder for Today.*9:00/);
    expect(line(rem(), rem({ at: at(5, 17) })).did).toMatch(/^changed a reminder from Today.*9:00.* to Tomorrow.*5:00/);
    expect(line(null, rem()).mine).toBe(true);
  });

  it('says how it repeats, and names the due day', () => {
    expect(line(null, rem({ repeat: 'weekly' })).did).toMatch(/^added a reminder repeating every week, next Today/);
    expect(line(rem({ onDue: '07:00', at: null }), null).did).toMatch(/^removed a reminder on the due day at 7:00/);
  });
});
