// Searching and filtering tasks across lists. Pure functions over a snapshot the
// engine provides, so they run offline and are easy to test.

export interface SearchItem {
  id: string;
  listId: string;
  listName: string;
  title: string;
  description: string;
  completed: boolean;
  due: string | null; // YYYY-MM-DD
  parentId: string | null;
  path: string;
  /** The list is shared with other people (by me or with me). */
  shared: boolean;
  /** The signed-in person has archived the list. */
  archived: boolean;
  /** Who it is assigned to (a user id) and their name, if anyone; `assignedToOther` when that is someone but me. */
  assignee?: string | null;
  assigneeName?: string;
  assignedToOther?: boolean;
  /** What "Me" shows: assigned to me, or on a list only I use. */
  mine?: boolean;
  /** Starred; shared by everyone on the list. */
  important?: boolean;
  /** Local dates (YYYY-MM-DD) of this person's reminders on the task that they have not acknowledged. */
  remindDays?: string[];
  /** Soonest such reminder, in ms (undefined if none). */
  remindMs?: number;
  /** When it was last finished (ms), and who by: from the stamp on `completed`, or on `last_done` for a repeating task. */
  doneMs?: number;
  doneBy?: string;
  /** The person finishing it was me. */
  doneByMe?: boolean;
  /** Finished by repeating: it is open again (due next time), so it cannot be un-ticked from the list of what is done. */
  repeated?: boolean;
}

export type StatusFilter = 'all' | 'open' | 'done';
export type DueFilter = 'any' | 'overdue' | 'today' | 'week' | 'dated' | 'none';
export type KindFilter = 'all' | 'shared' | 'private';

export interface Filters {
  query: string;
  status: StatusFilter;
  due: DueFilter;
  kind: KindFilter;
  /** Search only inside this list. */
  listId?: string;
  /** Include lists the person has archived (off by default). */
  archived?: boolean;
}

export const DEFAULT_FILTERS: Filters = { query: '', status: 'all', due: 'any', kind: 'all' };

/** True if any filter other than the text query is narrowing the results. */
export function hasActiveFilters(f: Filters): boolean {
  return f.status !== 'all' || f.due !== 'any' || f.kind !== 'all' || !!f.archived;
}

function addDays(day: string, n: number): string {
  const [y, m, d] = day.split('-').map(Number);
  const t = new Date(Date.UTC(y, m - 1, d + n));
  return t.toISOString().slice(0, 10);
}

const tokens = (q: string): string[] =>
  q
    .toLowerCase()
    .split(/\s+/)
    .filter((t) => t.length > 0);

function dueMatches(due: string | null, completed: boolean, f: DueFilter, today: string): boolean {
  switch (f) {
    case 'any':
      return true;
    case 'none':
      return due === null;
    case 'dated':
      return due !== null;
    case 'overdue':
      return due !== null && due < today && !completed;
    case 'today':
      return due === today;
    case 'week':
      return due !== null && due >= today && due <= addDays(today, 7);
  }
}

/** Returns the matching items: open before done, then soonest due, then by title. */
export function search(items: SearchItem[], f: Filters, today: string): SearchItem[] {
  const words = tokens(f.query);
  const out = items.filter((it) => {
    if (f.listId && it.listId !== f.listId) return false;
    if (!f.listId && it.archived && !f.archived) return false;
    if (f.status === 'open' && it.completed) return false;
    if (f.status === 'done' && !it.completed) return false;
    if (f.kind === 'shared' && !it.shared) return false;
    if (f.kind === 'private' && it.shared) return false;
    if (!dueMatches(it.due, it.completed, f.due, today)) return false;
    if (words.length > 0) {
      const hay = `${it.title}\n${it.description}\n${it.path}\n${it.listName}`.toLowerCase();
      if (!words.every((w) => hay.includes(w))) return false;
    }
    return true;
  });
  const titleHit = (it: SearchItem) => (words.length > 0 && words.every((w) => it.title.toLowerCase().includes(w)) ? 0 : 1);
  return out.sort(
    (a, b) =>
      Number(a.completed) - Number(b.completed) ||
      titleHit(a) - titleHit(b) ||
      (a.due === b.due ? 0 : a.due === null ? 1 : b.due === null ? -1 : a.due < b.due ? -1 : 1) ||
      a.title.toLowerCase().localeCompare(b.title.toLowerCase()) ||
      a.id.localeCompare(b.id),
  );
}
