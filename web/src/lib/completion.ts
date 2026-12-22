// What to tell the person after they tick or untick a task, when more happened than the one tick: a repeating task
// moved to its next date, a parent was ticked because its last open subtask was, or a ticked parent was reopened.
// Returns null for the plain case (nothing to say).

import { describeDay } from './when';

export interface CompletionResult {
  next: string | null;
  /** A repeating task that was finished for good, because its end date has passed. */
  ended?: boolean;
  also: string[];
  reopened: string[];
  subsTicked?: number;
  subsUnticked?: number;
  /** How many of this person's reminders moved to the next date with it. */
  remindersMoved?: number;
}

const quoted = (titles: string[]): string => {
  const q = (t: string) => `“${t.length > 40 ? `${t.slice(0, 39)}…` : t}”`;
  if (titles.length === 1) return q(titles[0]);
  if (titles.length === 2) return `${q(titles[0])} and ${q(titles[1])}`;
  return `${q(titles[0])} and ${titles.length - 1} more`;
};

const subtasks = (n: number): string => `${n} subtask${n === 1 ? '' : 's'}`;

/** `message`, followed by the parent tasks that were finished along with it, if any. */
export function alsoDone(message: string, also: string[]): string {
  return also.length > 0 ? `${message}. ${quoted([...new Set(also)])} also done` : message;
}

export function describeCompletion(r: CompletionResult, today: string): string | null {
  if (r.next !== null) {
    const moved = r.remindersMoved ? ` · reminder${r.remindersMoved === 1 ? '' : 's'} moved` : '';
    return `Done. Next: ${describeDay(r.next, today)}${moved}`;
  }
  const parts: string[] = [];
  if (r.ended) parts.push("That was the last one: it won't repeat again");
  if (r.subsTicked) parts.push(`${subtasks(r.subsTicked)} also done`);
  if (r.subsUnticked) parts.push(`${subtasks(r.subsUnticked)} also unticked`);
  if (r.also.length > 0) parts.push(`${quoted(r.also)} also done`);
  if (r.reopened.length > 0) parts.push(`${quoted(r.reopened)} reopened`);
  return parts.length > 0 ? parts.join('. ') : null;
}
