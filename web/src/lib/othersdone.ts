// Words for "someone else finished something on a list you share" (see Engine.onOthersDone), and whether this device
// wants to hear about it. Pure, so the wording is unit tested.

import type { OthersDone } from './engine';

const KEY = 'todone.othersDoneToast';

/** On unless this device switched it off. */
export function showOthersDone(): boolean {
  try {
    return localStorage.getItem(KEY) !== 'off';
  } catch {
    return true;
  }
}

export function setShowOthersDone(on: boolean): void {
  try {
    if (on) localStorage.removeItem(KEY);
    else localStorage.setItem(KEY, 'off');
  } catch {
    /* not remembered: the default (on) applies next time */
  }
}

const short = (t: string): string => (t.length > 40 ? `${t.slice(0, 39)}…` : t);

/**
 * One line for everything that arrived at once: who, what, and where. A person who finishes many things is one
 * message ("Kim finished 12 tasks in Groceries"), not twelve.
 */
export function describeOthersDone(events: OthersDone[], nameOf: (userId: string) => string, listNameOf: (listId: string) => string): string {
  const people = [...new Set(events.map((e) => e.by))].map(nameOf);
  const lists = [...new Set(events.map((e) => e.listId))];
  const who = people.length === 1 ? people[0] : people.length === 2 ? `${people[0]} and ${people[1]}` : `${people[0]} and ${people.length - 1} others`;
  const where = lists.length === 1 && listNameOf(lists[0]) ? ` in ${listNameOf(lists[0])}` : '';
  if (events.length === 1) return `${who} finished “${short(events[0].title)}”${where}`;
  return `${who} finished ${events.length} tasks${where}`;
}

/** "Kim gave you “Dishes” in Chores", "Kim gave you 3 tasks", "Kim and Sam gave you 4 tasks". */
export function describeAssignedToMe(events: OthersDone[], nameOf: (userId: string) => string, listNameOf: (listId: string) => string): string {
  const people = [...new Set(events.map((e) => e.by))].map(nameOf);
  const lists = [...new Set(events.map((e) => e.listId))];
  const who = people.length === 1 ? people[0] : people.length === 2 ? `${people[0]} and ${people[1]}` : `${people[0]} and ${people.length - 1} others`;
  const where = lists.length === 1 && listNameOf(lists[0]) ? ` in ${listNameOf(lists[0])}` : '';
  if (events.length === 1) return `${who} gave you “${short(events[0].title)}”${where}`;
  return `${who} gave you ${events.length} tasks${where}`;
}
