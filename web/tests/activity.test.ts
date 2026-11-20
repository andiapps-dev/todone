import { describe, expect, it } from 'vitest';
import { ago, buildActivity, describeEvent, taskWho } from '../src/lib/activity';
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
