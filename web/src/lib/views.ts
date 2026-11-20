// The two "smart lists" on the main page: what is on today, and what is starred.
// Pure functions over the same snapshot search uses, so they work offline and
// are easy to test. Subtasks count as tasks of their own: a subtask has its own
// due date, reminders and star, and appears with its parent's name for context.
// A subtask is never included just because its parent is.

import type { SearchItem } from './search';

const byTitle = (a: SearchItem, b: SearchItem) => a.title.toLowerCase().localeCompare(b.title.toLowerCase()) || a.id.localeCompare(b.id);

/** Open tasks due today, or with one of my reminders today. Lists I archived are left out. */
export function todayItems(items: SearchItem[], today: string): SearchItem[] {
  return items
    .filter((it) => !it.completed && !it.archived && (it.due === today || (it.remindDays ?? []).includes(today)))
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
