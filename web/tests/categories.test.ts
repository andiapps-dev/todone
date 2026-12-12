import { describe, expect, it } from 'vitest';
import { NO_CATEGORY, sectionCount, sections } from '../src/lib/categories';
import type { Category, Task } from '../src/lib/engine';

const cat = (id: string, name: string): Category => ({ id, listId: 'l', name, color: 'amber', position: id });
const task = (id: string, category: string | null, completed = false) => ({ id, completed, category }) as unknown as Task & { category: string | null };

describe('sections', () => {
  const cats = [cat('a', 'Produce'), cat('b', 'Dairy')];
  const of = (t: Task) => cats.find((c) => c.id === (t as unknown as { category: string | null }).category);
  it('puts tasks with no category first, then categories in the list order, leaving empty ones out', () => {
    const s = sections([task('1', 'b'), task('2', null), task('3', 'a'), task('4', 'b')], cats, of);
    expect(s.map((x) => x.key)).toEqual([NO_CATEGORY, 'a', 'b']);
    expect(s[2].tasks.map((t) => t.id)).toEqual(['1', '4']); // keeps the order it was given
    expect(sections([task('1', 'a')], cats, of).map((x) => x.key)).toEqual(['a']);
    expect(sections([], cats, of)).toEqual([]);
  });
  it('puts the tasks with no category after the first N categories, and last if N is large', () => {
    const t = [task('1', null), task('2', 'a'), task('3', 'b')];
    expect(sections(t, cats, of, 1).map((x) => x.key)).toEqual(['a', NO_CATEGORY, 'b']);
    expect(sections(t, cats, of, 2).map((x) => x.key)).toEqual(['a', 'b', NO_CATEGORY]);
    expect(sections(t, cats, of, 9).map((x) => x.key)).toEqual(['a', 'b', NO_CATEGORY]);
    expect(sections([task('2', 'a')], cats, of, 1).map((x) => x.key)).toEqual(['a']); // nothing without one: no section
  });
  it('counts the open tasks, or says all done', () => {
    expect(sectionCount([task('1', null), task('2', null, true)])).toBe('1');
    expect(sectionCount([task('1', null, true)])).toBe('all done');
  });
});
