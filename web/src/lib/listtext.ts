// A list as plain text, for pasting into a message or a note: the name, then its tasks, each level indented a little.
// Tasks that are done are left out (it is what is still to do); a task is kept when something under it is not done.

import type { Task } from './engine';

const INDENT = '  ';

/** `root`: a task, to copy only what is under it (then `name` is its title). */
export function listAsText(name: string, childrenOf: (parent: string | null) => Task[], root: string | null = null): string {
  const lines: string[] = [name];
  const walk = (parent: string | null, depth: number): void => {
    for (const t of childrenOf(parent)) {
      if (t.deleted) continue;
      const below = collect(t.id);
      if (t.completed && !below) continue; // done, and nothing still open under it
      lines.push(`${INDENT.repeat(depth)}${t.title}`);
      walk(t.id, depth + 1);
    }
  };
  /** Whether anything under a task is still to do. */
  const collect = (id: string): boolean => childrenOf(id).some((c) => !c.deleted && (!c.completed || collect(c.id)));
  walk(root, 0);
  return lines.join('\n');
}
