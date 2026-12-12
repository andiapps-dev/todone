// How a list is shown in sections by category: pure, so it can be tested without a screen.

import type { Category, Task } from './engine';

/** One section of a list shown by category. `key` is 'none' for the tasks with no category, else the category's id. */
export interface Section {
  key: string;
  category: Category | null;
  tasks: Task[];
}

/** The key of the section holding the tasks with no category. */
export const NO_CATEGORY = 'none';

/**
 * Split the tasks on screen into sections: one per category in the list's own order, with the tasks that have no category
 * after the first `noneAfter` of the categories (0 puts them first: they are what is waiting to be organised). A section with nothing in it is left out. Tasks keep the order they
 * were given in, within their section. `categoryOf` is how the engine says which category a task is in (none, if its
 * category was deleted).
 */
export function sections(tasks: Task[], categories: Category[], categoryOf: (t: Task) => Category | undefined, noneAfter = 0): Section[] {
  const none: Task[] = [];
  const by = new Map<string, Task[]>();
  for (const t of tasks) {
    const c = categoryOf(t);
    if (!c) none.push(t);
    else (by.get(c.id) ?? by.set(c.id, []).get(c.id)!).push(t);
  }
  const out: Section[] = [];
  const noneAt = Math.min(noneAfter, categories.length);
  const put = (i: number) => {
    if (i === noneAt && none.length > 0) out.push({ key: NO_CATEGORY, category: null, tasks: none });
  };
  categories.forEach((c, i) => {
    put(i);
    const own = by.get(c.id);
    if (own) out.push({ key: c.id, category: c, tasks: own });
  });
  put(categories.length);
  return out;
}

/** "3" for the open tasks in a section, or "all done" when every one of them is. */
export function sectionCount(tasks: Task[]): string {
  const open = tasks.filter((t) => !t.completed).length;
  return open === 0 ? 'all done' : String(open);
}
