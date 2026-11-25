import { describe, expect, it } from 'vitest';
import { ago, buildActivity, byDay, describeEvent, describeRow, fold, matchesText, taskWho, timeRange, type ActivityEvent } from '../src/lib/activity';
import { format } from '../src/lib/hlc';
import type { Row } from '../src/lib/types';

const at = (ms: number, node = 'n') => format(ms, 0, node);
const names = (u?: string) => (u === undefined || u === 'me' ? 'You' : u === 'sam' ? 'Sam' : u === 'kim' ? 'Kim' : 'Someone');
const T0 = 1_800_000_000_000;
const row = (id: string, f: Record<string, [unknown, number, string?]>): Row => ({
  type: 'task',
  id,
  fields: Object.fromEntries(Object.entries(f).map(([k, [value, ms, by]]) => [k, { value, stamp: at(ms), by }])),
});

describe('who did what', () => {
  const task = row('t1', {
    list_id: ['L', T0, 'sam'],
    title: ['Milk', T0, 'sam'],
    position: ['V', T0 + 99_000, 'kim'], // moving a task is not changing it
    completed: [true, T0 + 60_000, 'kim'],
    description: ['2%', T0 + 30_000, 'sam'],
  });

  it('names who completed it and who last changed it, ignoring reordering', () => {
    const w = taskWho(task, names)!;
    expect(w.completedBy).toBe('Kim');
    expect(w.completedAtMs).toBe(T0 + 60_000);
    expect(w.changedBy).toBe('Kim');
    expect(w.changedAtMs).toBe(T0 + 60_000);
  });

  it('says nothing about completion for an open task, and shows own unsent edits as You', () => {
    const open = row('t2', { list_id: ['L', T0, 'sam'], title: ['Eggs', T0 + 5000, undefined], completed: [false, T0 + 5000, undefined] });
    const w = taskWho(open, names)!;
    expect(w.completedBy).toBeNull();
    expect(w.changedBy).toBe('You');
  });

  it('builds a newest-first activity list with who, what and when', () => {
    const sub = row('t3', { list_id: ['L', T0 + 10_000, 'kim'], title: ['Butter', T0 + 10_000, 'kim'], parent_id: ['t1', T0 + 10_000, 'kim'] });
    const gone = row('t4', { list_id: ['L', T0, 'sam'], title: ['Old', T0, 'sam'], deleted: [true, T0 + 120_000, 'sam'] });
    const ev = buildActivity([task, sub, gone], names);
    expect(ev.map((e) => describeEvent(e))).toEqual([
      'Sam deleted “Old”',
      'Kim completed “Milk”',
      'Sam edited the notes of “Milk”',
      'Kim added “Butter (in Milk)”',
      'Sam added “Milk”',
      'Sam added “Old”',
    ]);
  });

  it('treats a title written with the task as creation, but a later one as a rename', () => {
    const r = row('t5', { list_id: ['L', T0, 'sam'], title: ['Bread', T0 + 60_000, 'kim'] });
    expect(buildActivity([r], names).map((e) => e.kind)).toEqual(['renamed', 'added']);
  });

  it('describes elapsed time in plain words', () => {
    expect(ago(T0, T0 + 10_000)).toBe('just now');
    expect(ago(T0, T0 + 5 * 60_000)).toBe('5 min ago');
    expect(ago(T0, T0 + 3 * 3_600_000)).toBe('3 h ago');
    expect(ago(T0, T0 + 30 * 3_600_000)).toBe('yesterday');
  });

  it('limits the list', () => {
    const many = Array.from({ length: 80 }, (_, i) => row(`x${i}`, { list_id: ['L', T0 + i, 'sam'], title: ['t', T0 + i, 'sam'] }));
    expect(buildActivity(many, names, 50)).toHaveLength(50);
  });
});

describe('what counts as a change', () => {
  const kinds = (f: Record<string, [unknown, number, string?]>) => buildActivity([row('t', { list_id: ['L', T0, 'sam'], title: ['Milk', T0, 'sam'], ...f })], names).map((e) => describeEvent(e));

  it('does not report what was set while the task was being made as a change to it', () => {
    expect(kinds({ due_date: ['2026-01-02', T0, 'sam'], description: ['2%', T0, 'sam'], completed: [false, T0, 'sam'], assignee: [null, T0, 'sam'] })).toEqual(['Sam added “Milk”']);
  });

  it('says who a task was given to, by whom, and when it was taken back', () => {
    expect(kinds({ assignee: ['kim', T0 + 60_000, 'sam'] })[0]).toBe('Sam gave “Milk” to Kim');
    expect(kinds({ assignee: ['me', T0 + 60_000, 'sam'] })[0]).toBe('Sam gave “Milk” to you');
    expect(kinds({ assignee: ['sam', T0 + 60_000, 'sam'] })[0]).toBe('Sam gave “Milk” to themselves');
    expect(kinds({ assignee: ['me', T0 + 60_000, 'me'] })[0]).toBe('You gave “Milk” to yourself');
    expect(kinds({ assignee: [null, T0 + 60_000, 'kim'] })[0]).toBe('Kim unassigned “Milk”');
  });

  it('calls ticking a repeating task completing it, not changing its date or reopening it', () => {
    const ticked = { last_done: ['2026-01-02', T0 + 60_000, 'kim'], due_date: ['2026-01-09', T0 + 60_000, 'kim'], completed: [false, T0 + 60_000, 'kim'] } as Record<string, [unknown, number, string?]>;
    expect(kinds(ticked)).toEqual(['Kim completed “Milk”', 'Sam added “Milk”']);
    expect(kinds({ ...ticked, due_date: ['2026-02-01', T0 + 600_000, 'sam'] })[0]).toBe('Sam changed the due date of “Milk”'); // moved later by hand
  });

  it('says nothing about a task emptied from the Trash', () => {
    expect(buildActivity([row('t', { list_id: ['L', T0, 'sam'], title: ['', T0 + 60_000, 'sam'], deleted: [true, T0 + 60_000, 'sam'] })], names)).toEqual([]);
  });

  it('narrows before applying the limit, so what is wanted is not crowded out', () => {
    const many = Array.from({ length: 60 }, (_, i) => row(`m${i}`, { list_id: ['L', T0 + 100_000 + i, 'me'], title: ['mine', T0 + 100_000 + i, 'me'] }));
    const hers = row('k', { list_id: ['L', T0, 'kim'], title: ['hers', T0, 'kim'] });
    expect(buildActivity([...many, hers], names, 10, (e) => e.by === 'kim').map((e) => e.what)).toEqual(['hers']);
  });

  it('groups by day', () => {
    const noon = new Date(2026, 5, 15, 12).getTime();
    const one = (atMs: number) => ({ key: String(atMs), events: [{ key: String(atMs), kind: 'added' as const, who: 'Kim', what: 'x', taskId: 'x', listId: 'L', atMs }] });
    const groups = byDay([one(noon), one(noon - 3_600_000), one(noon - 86_400_000), one(noon - 5 * 86_400_000), one(new Date(2025, 11, 31, 12).getTime())], noon);
    expect(groups.map((g) => g.rows.length)).toEqual([2, 1, 1, 1]);
    expect(groups.map((g) => g.label).slice(0, 2)).toEqual(['Today', 'Yesterday']);
    expect(groups[3].label).toContain('2025'); // another year says which
  });
});

describe('folding alike changes', () => {
  const noon = new Date(2026, 5, 15, 12).getTime();
  let k = 0;
  const ev = (minutesAgo: number, over: Partial<ActivityEvent> = {}): ActivityEvent => ({ key: `e${k++}`, kind: 'added', who: 'Kim', by: 'kim', what: `t${k}`, taskId: 't', listId: 'L', atMs: noon - minutesAgo * 60_000, ...over });
  const lines = (events: ActivityEvent[]) => fold(events).map((r) => describeRow(r).replace(/“.*”/, '“…”'));

  it('makes one line of three or more alike in a row, and leaves two as they are', () => {
    expect(lines([ev(0), ev(1), ev(2), ev(3)])).toEqual(['Kim added 4 tasks']);
    expect(lines([ev(0), ev(1)])).toEqual(['Kim added “…”', 'Kim added “…”']);
  });

  it('keeps apart what differs: the person, the kind, the list, who it was given to', () => {
    expect(lines([ev(0), ev(1), ev(2, { by: 'sam', who: 'Sam' }), ev(3), ev(4)])).toHaveLength(5);
    expect(lines([ev(0), ev(1), ev(2, { kind: 'completed' }), ev(3)])).toHaveLength(4);
    expect(lines([ev(0), ev(1), ev(2, { listId: 'M' }), ev(3)])).toHaveLength(4);
    const give = (m: number, to: string) => ev(m, { kind: 'assigned', to });
    expect(lines([give(0, 'Sam'), give(1, 'Sam'), give(2, 'Sam'), give(3, 'You'), give(4, 'You'), give(5, 'You')])).toEqual(['Kim gave 3 tasks to Sam', 'Kim gave 3 tasks to you']);
  });

  it('keeps separate occasions apart: a long pause, or another day', () => {
    expect(lines([ev(0), ev(1), ev(2), ev(60), ev(61), ev(62)])).toEqual(['Kim added 3 tasks', 'Kim added 3 tasks']);
    const midnight = (new Date(2026, 5, 15, 12).getHours() * 60) as number;
    expect(lines([ev(midnight - 2), ev(midnight - 1), ev(midnight + 1)])).toHaveLength(3);
  });

  it('keeps a row\'s key while newer changes join it', () => {
    const older = [ev(5), ev(6), ev(7)];
    expect(fold([ev(0), ...older])[0].key).toBe(fold(older)[0].key);
  });
});

describe('narrowing by time and by name', () => {
  const noon = new Date(2026, 5, 15, 12).getTime();
  const inside = (id: string, at: Date) => {
    const [from, until] = timeRange(id, noon);
    return at.getTime() >= from && at.getTime() < until;
  };

  it('counts whole days, with their first minute and not the next day\'s', () => {
    expect(inside('today', new Date(2026, 5, 15, 0, 0))).toBe(true);
    expect(inside('today', new Date(2026, 5, 14, 23, 59))).toBe(false);
    expect(inside('yesterday', new Date(2026, 5, 14, 0, 0))).toBe(true);
    expect(inside('yesterday', new Date(2026, 5, 14, 23, 59))).toBe(true);
    expect(inside('yesterday', new Date(2026, 5, 15, 0, 0))).toBe(false);
    expect(inside('week', new Date(2026, 5, 9, 0, 0))).toBe(true);
    expect(inside('week', new Date(2026, 5, 8, 23, 59))).toBe(false);
    expect(inside('month', new Date(2026, 4, 17, 0, 0))).toBe(true);
    expect(inside('month', new Date(2026, 4, 16, 23, 59))).toBe(false);
    expect(inside('', new Date(2001, 0, 1))).toBe(true);
  });

  it('matches every word typed, in any order and any case', () => {
    expect(matchesText('Almond Milk (in Costco)', 'milk')).toBe(true);
    expect(matchesText('Almond Milk (in Costco)', 'COSTCO  almond')).toBe(true);
    expect(matchesText('Almond Milk (in Costco)', 'oat milk')).toBe(false);
    expect(matchesText('Anything', '')).toBe(true);
  });
});

describe('a task made already theirs', () => {
  const kinds = (assignee: [unknown, number, string?]) => buildActivity([row('t', { list_id: ['L', T0, 'sam'], title: ['Milk', T0, 'sam'], assignee })], names).map((e) => describeEvent(e));

  it('is only "added" when whoever made it made it theirs', () => {
    expect(kinds(['sam', T0, 'sam'])).toEqual(['Sam added “Milk”']);
  });

  it('still says so when it was made for someone else, or taken later', () => {
    expect(kinds(['kim', T0, 'sam'])).toContain('Sam gave “Milk” to Kim');
    expect(kinds(['sam', T0 + 60_000, 'sam'])[0]).toBe('Sam gave “Milk” to themselves');
  });
});
