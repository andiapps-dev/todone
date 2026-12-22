// Changes made here that will never reach the server: it refused them, or the person lost access to the list before
// they could be sent. They are kept on this device, in words, until the person has seen them and dismissed them.

import type { Change } from './types';

export interface Unsaved {
  /** "type/id": later refusals for the same thing are added to the same entry. */
  id: string;
  at: number;
  /** What was being done, for example: New task “Milk”. */
  what: string;
  /** The list it was in, if known. */
  list: string;
  why: string;
  /** What the person had typed, so it can be copied and put somewhere else. */
  text: string[];
}

/** Entries kept; beyond this the oldest go. */
export const UNSAVED_MAX = 100;

/** The words already there plus the new ones, for one thing refused more than once. */
export function combine(old: Unsaved | undefined, next: Unsaved): Unsaved {
  if (!old) return next;
  // How it started says most ("New task …"); the latest reason is the current one.
  return { ...next, what: old.what, list: next.list || old.list, text: [...new Set([...old.text, ...next.text])] };
}

/** The server's reason in the person's terms. */
export function plainReason(error: string): string {
  if (/read-only|only the list owner|a helper cannot/.test(error)) return 'You are not allowed to make this change on this list any more.';
  if (/list not found/.test(error)) return 'You no longer have access to this list, or it has been removed.';
  return `The server did not accept it: ${error}.`;
}

export const LOST_ACCESS = 'You no longer have access to this list, or it has been removed.';

/** Describe one refused change. `now` gives what this device holds for a field, `title` the name of a task. */
export function describe(c: Change, now: (field: string) => unknown, title: (taskId: string) => string): { what: string; text: string[] } | null {
  const sent = (f: string): unknown => c.fields[f]?.value;
  const text = ['title', 'name', 'description', 'url'].map((f) => sent(f)).filter((v): v is string => typeof v === 'string' && v !== '');
  const named = (f: string) => {
    const v = sent(f) ?? now(f);
    return typeof v === 'string' && v ? `“${v}”` : '(no name)';
  };
  const deleting = sent('deleted') === true;
  if (c.type === 'task') {
    const t = named('title');
    if ('list_id' in c.fields) return { what: `New task ${t}`, text };
    if (deleting) return { what: `Deleting ${t}`, text };
    if ('title' in c.fields) return { what: `Renaming a task to ${t}`, text };
    if ('completed' in c.fields) return { what: `${sent('completed') ? 'Ticking off' : 'Unticking'} ${t}`, text };
    if ('description' in c.fields) return { what: `Notes on ${t}`, text };
    if ('due_date' in c.fields) return { what: `Due date of ${t}`, text };
    if ('category_id' in c.fields) return { what: `Category of ${t}`, text };
    return { what: `A change to ${t}`, text };
  }
  if (c.type === 'list') {
    const n = named('name');
    if (deleting) return { what: `Deleting the list ${n}`, text };
    return { what: 'name' in c.fields ? `List name ${n}` : `A change to the list ${n}`, text };
  }
  if (c.type === 'category') {
    const n = named('name');
    if (deleting) return { what: `Deleting the category ${n}`, text };
    return { what: 'list_id' in c.fields ? `New category ${n}` : `A change to the category ${n}`, text };
  }
  if (c.type === 'attachment') {
    const n = named('name');
    if (deleting) return { what: `Removing the attachment ${n}`, text };
    return { what: 'list_id' in c.fields ? `Attaching ${n}` : `A change to the attachment ${n}`, text };
  }
  if (c.type === 'reminder') {
    const task = String(sent('task_id') ?? now('task_id') ?? '');
    return { what: `A reminder on ${title(task) ? `“${title(task)}”` : 'a task'}`, text };
  }
  return null; // a person's own display settings: nothing they would want to type again
}
