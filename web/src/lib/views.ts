// The "smart lists" on the main page: what is overdue, on today and coming up, and what is starred.
// Pure functions over the same snapshot search uses, so they work offline and
// are easy to test. Subtasks count as tasks of their own: a subtask has its own
// due date, reminders and star, and appears with its parent's name for context.
// A subtask is never included just because its parent is.

import type { SearchItem } from './search';

const byTitle = (a: SearchItem, b: SearchItem) => a.title.toLowerCase().localeCompare(b.title.toLowerCase()) || a.id.localeCompare(b.id);

/** Open tasks due today, or with one of my reminders today (an overdue one is under Overdue instead). Lists I archived are left out. */
export function todayItems(items: SearchItem[], today: string): SearchItem[] {
  return items
    .filter((it) => !it.completed && !it.archived && !(it.due !== null && it.due < today) && (it.due === today || (it.remindDays ?? []).includes(today)))
    .sort(
      (a, b) =>
        (a.remindMs ?? Infinity) - (b.remindMs ?? Infinity) || // timed reminders first, in order
        byTitle(a, b),
    );
}

/**
 * Tasks the voice pipeline filed because it was not sure ("Review: …"), still open. The person is meant to check
 * each one, move whatever is wrong, and complete it; the main page counts them so they are not forgotten.
 */
export function reviewItems(items: SearchItem[]): SearchItem[] {
  return items.filter((it) => !it.completed && !it.archived && it.parentId === null && it.title.startsWith('Review: ')).sort(byTitle);
}

/** Open starred tasks, soonest due first, undated last. Lists I archived are left out. */
export function importantItems(items: SearchItem[]): SearchItem[] {
  return items
    .filter((it) => !it.completed && !it.archived && it.important === true)
    .sort((a, b) => (a.due === b.due ? 0 : a.due === null ? 1 : b.due === null ? -1 : a.due < b.due ? -1 : 1) || byTitle(a, b));
}

/** Open tasks that are past due (before today), oldest first. Lists I archived are left out. */
export function overdueItems(items: SearchItem[], today: string): SearchItem[] {
  return items
    .filter((it) => !it.completed && !it.archived && it.due !== null && it.due < today)
    .sort((a, b) => (a.due! < b.due! ? -1 : a.due! > b.due! ? 1 : 0) || byTitle(a, b));
}

function addDays(day: string, n: number): string {
  const [y, m, d] = day.split('-').map(Number);
  return new Date(Date.UTC(y, m - 1, d + n)).toISOString().slice(0, 10);
}

/** The local calendar day (YYYY-MM-DD, this device's time zone) a moment in ms falls on. */
export function localDay(ms: number): string {
  const d = new Date(ms);
  const p = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}`;
}

/**
 * What was finished today, newest first: tasks ticked today (subtasks count as tasks of their own), and repeating
 * tasks done today. Lists I archived are left out. `justMe` keeps only what I finished myself.
 */
export function doneTodayItems(items: SearchItem[], today: string, justMe = false): SearchItem[] {
  return items
    .filter((it) => !it.archived && it.doneMs !== undefined && localDay(it.doneMs) === today && (!justMe || it.doneByMe === true))
    .sort((a, b) => b.doneMs! - a.doneMs! || byTitle(a, b));
}

export interface DayGroup {
  date: string;
  items: SearchItem[];
}

/**
 * Open tasks due in the `days` days after today (tomorrow first), grouped by day, soonest day first. Today itself is
 * its own view and overdue is another, so neither is repeated here. Lists I archived are left out.
 */
export function upcomingGroups(items: SearchItem[], today: string, days = 7): DayGroup[] {
  const last = addDays(today, days);
  const byDay = new Map<string, SearchItem[]>();
  for (const it of items) {
    if (it.completed || it.archived || it.due === null || it.due <= today || it.due > last) continue;
    (byDay.get(it.due) ?? byDay.set(it.due, []).get(it.due)!).push(it);
  }
  return [...byDay.keys()]
    .sort()
    .map((date) => ({ date, items: byDay.get(date)!.sort(byTitle) }));
}

/** A list is finished once it has tasks and none are left (an empty one is only new). */
export const isFinished = (stats: { tasks: number; tasksLeft: number }): boolean => stats.tasks > 0 && stats.tasksLeft === 0;

/**
 * The numbers beside Today, Upcoming and Important, on the home page and at the left of a wide screen. They match what
 * the page they lead to shows, so with "Me" chosen they count only mine. Today includes what is overdue.
 */
export function smartCounts(every: SearchItem[], justMe: boolean, today: string): { today: number; overdue: number; upcoming: number; important: number } {
  const items = justMe ? every.filter((i) => i.mine) : every;
  const overdue = overdueItems(items, today).length;
  return {
    today: todayItems(items, today).length + overdue,
    overdue,
    upcoming: upcomingGroups(items, today).reduce((n, g) => n + g.items.length, 0),
    important: importantItems(items).length,
  };
}
