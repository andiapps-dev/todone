import { describe, expect, it } from 'vitest';
import { loadOpen, saveOpen } from '../src/lib/openstate';

/** A tiny stand-in for localStorage. */
function store(initial: Record<string, string> = {}) {
  const m = new Map(Object.entries(initial));
  return {
    m,
    getItem: (k: string) => m.get(k) ?? null,
    setItem: (k: string, v: string) => void m.set(k, v),
    removeItem: (k: string) => void m.delete(k),
  };
}

describe('remembering which branches are open', () => {
  it('starts with nothing open', () => {
    expect(loadOpen('list-1', store())).toEqual([]);
  });

  it('keeps what was open, per list', () => {
    const s = store();
    saveOpen('a', ['t1', 't2'], () => true, s);
    saveOpen('b', ['t3'], () => true, s);
    expect(loadOpen('a', s)).toEqual(['t1', 't2']);
    expect(loadOpen('b', s)).toEqual(['t3']);
    expect(loadOpen('c', s)).toEqual([]);
  });

  it('forgets tasks that no longer exist, and does not repeat one', () => {
    const s = store();
    saveOpen('a', ['t1', 't2', 't1', 'gone'], (id) => id !== 'gone', s);
    expect(loadOpen('a', s)).toEqual(['t1', 't2']);
  });

  it('removes the entry when nothing is left open', () => {
    const s = store();
    saveOpen('a', ['t1'], () => true, s);
    saveOpen('a', [], () => true, s);
    expect(s.m.size).toBe(0);
    saveOpen('a', ['t1'], () => false, s); // everything it named is gone
    expect(s.m.size).toBe(0);
  });

  it('treats anything unreadable as nothing open', () => {
    for (const bad of ['{not json', '"a string"', '{"a":1}', 'null', '5']) {
      expect(loadOpen('a', store({ 'todone.open.a': bad })), bad).toEqual([]);
    }
    expect(loadOpen('a', store({ 'todone.open.a': '["x", 3, null, "y"]' }))).toEqual(['x', 'y']); // only the ids
  });

  it('never grows without bound', () => {
    const many = Array.from({ length: 800 }, (_, i) => `t${i}`);
    const s = store();
    saveOpen('a', many, () => true, s);
    expect(loadOpen('a', s)).toHaveLength(500);
    expect(loadOpen('a', store({ 'todone.open.a': JSON.stringify(many) }))).toHaveLength(500);
  });

  it('carries on when storage is blocked or missing', () => {
    const broken = {
      getItem: () => {
        throw new Error('blocked');
      },
      setItem: () => {
        throw new Error('blocked');
      },
      removeItem: () => {
        throw new Error('blocked');
      },
    };
    expect(loadOpen('a', broken)).toEqual([]);
    expect(() => saveOpen('a', ['t1'], () => true, broken)).not.toThrow();
    expect(() => saveOpen('a', [], () => true, broken)).not.toThrow();
    expect(loadOpen('a', undefined)).toEqual([]); // no storage at all in this environment
    expect(() => saveOpen('a', ['t1'], () => true, undefined)).not.toThrow();
  });
});
