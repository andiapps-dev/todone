// Who did what, worked out from the data each device already holds. Every field
// remembers who last wrote it and when (its stamp), so "Sam completed this" and
// a recent-activity list need no extra storage. The limit of this approach: only
// the latest value of each field is known, so a task ticked and then unticked
// shows just the latest of the two.

import { parse } from './hlc';
import type { Row } from './types';

export interface TaskWho {
  /** Who last changed anything the person can see about the task (not its position), and when. */
  changedBy: string;
  changedAtMs: number;
  /** Set only while the task is completed. */
  completedBy: string | null;
  completedAtMs: number | null;
}

/** Fields that are the person's content; moving a task around is not "changing" it. */
const CONTENT = ['title', 'description', 'completed', 'due_date', 'deleted'] as const;

const wallMs = (stamp: string): number => {
  try {
    return parse(stamp).wallMs;
  } catch {
    return 0;
  }
};

/** `name` maps a user id (undefined = this device's own unsent edit) to a display name. */
export function taskWho(row: Row, name: (userId: string | undefined) => string): TaskWho | null {
  let best: { stamp: string; by?: string } | null = null;
  for (const f of [...CONTENT, 'list_id'] as const) {
    const fs = row.fields[f];
    if (fs && (best === null || fs.stamp > best.stamp)) best = { stamp: fs.stamp, by: fs.by };
  }
  if (best === null) return null;
  const done = row.fields['completed'];
  const isDone = done?.value === true;
  return {
    changedBy: name(best.by),
    changedAtMs: wallMs(best.stamp),
    completedBy: isDone ? name(done.by) : null,
    completedAtMs: isDone ? wallMs(done.stamp) : null,
  };
}

export type ActivityKind = 'added' | 'completed' | 'reopened' | 'renamed' | 'notes' | 'due' | 'assigned' | 'unassigned' | 'deleted';

export interface ActivityEvent {
  key: string;
  kind: ActivityKind;
  who: string;
  /** The task's title, with its parent for a subtask. */
  what: string;
  taskId: string;
  /** The list the task is in (filled in by the engine). */
  listId: string;
  /** The user id that made the change; undefined is this device's own change not yet sent. */
  by?: string;
  /** Who a task was given to ('assigned'). */
  to?: string;
  atMs: number;
}

/** Fields written within this long of a task being made are part of making it, not a later change. */
const MAKING_MS = 5000;

/**
 * Recent changes to the tasks of one list, newest first. `tasks` are the task
 * and subtask rows of the list (deleted ones included, so deletions show).
 * `keep` narrows what is wanted (by person, by kind), before the limit is applied.
 */
export function buildActivity(tasks: Row[], name: (userId: string | undefined) => string, limit = 50, keep: (e: ActivityEvent) => boolean = () => true): ActivityEvent[] {
  const titleOf = new Map(tasks.map((t) => [t.id, String(t.fields['title']?.value ?? '')]));
  const out: ActivityEvent[] = [];
  for (const t of tasks) {
    const title = titleOf.get(t.id) ?? '';
    if (!title) continue; // emptied for good from the Trash: there is nothing to say about it
    const parentId = t.fields['parent_id']?.value;
    const what = typeof parentId === 'string' && titleOf.has(parentId) ? `${title} (in ${titleOf.get(parentId)})` : title;
    const created = t.fields['list_id']; // immutable: its stamp is the moment of creation
    const createdMs = created ? wallMs(created.stamp) : 0;
    const later = (f: { stamp: string }) => createdMs === 0 || wallMs(f.stamp) - createdMs > MAKING_MS;
    const push = (kind: ActivityKind, f: { stamp: string; by?: string } | undefined, extra: Partial<ActivityEvent> = {}) => {
      if (!f) return;
      const e: ActivityEvent = { key: `${t.id}/${kind}`, kind, who: name(f.by), what, taskId: t.id, listId: '', by: f.by, atMs: wallMs(f.stamp), ...extra };
      if (keep(e)) out.push(e);
    };
    push('added', created);
    // The title is written at creation too; only a later write is a rename.
    const ti = t.fields['title'];
    if (ti && createdMs > 0 && later(ti)) push('renamed', ti);
    const de = t.fields['description'];
    if (de && de.value !== '' && later(de)) push('notes', de);
    // Ticking a repeating task moves it to its next date and leaves it open: that is "completed", not a date change.
    const done = t.fields['last_done'];
    const repeated = !!done && done.value !== null && t.fields['completed']?.value !== true;
    const withTick = (f: { stamp: string }) => repeated && Math.abs(wallMs(f.stamp) - wallMs(done!.stamp)) <= MAKING_MS;
    if (repeated) push('completed', done);
    const du = t.fields['due_date'];
    if (du && later(du) && !withTick(du)) push('due', du);
    const as = t.fields['assignee'];
    if (as && typeof as.value === 'string') {
      // Made already theirs by whoever made it (a task added under Me): the "added" line says enough.
      if (later(as) || name(as.value) !== name(as.by)) push('assigned', as, { to: name(as.value) });
    }
    else if (as && later(as)) push('unassigned', as);
    const co = t.fields['completed'];
    if (co && co.value === true) push('completed', co);
    else if (co && later(co) && !withTick(co)) push('reopened', co);
    const dl = t.fields['deleted'];
    if (dl && dl.value === true) push('deleted', dl);
  }
  return out
    .filter((e) => e.atMs > 0)
    .sort((a, b) => b.atMs - a.atMs || a.key.localeCompare(b.key))
    .slice(0, limit);
}

/** The rows (newest first) grouped under "Today", "Yesterday" or the day's date. */
export function byDay(rows: ActivityRow[], nowMs: number): { label: string; rows: ActivityRow[] }[] {
  const day = (ms: number) => new Date(ms).toDateString();
  const y = new Date(nowMs);
  y.setDate(y.getDate() - 1);
  const out: { label: string; rows: ActivityRow[] }[] = [];
  for (const row of rows) {
    const e = row.events[0];
    const label =
      day(e.atMs) === day(nowMs) ? 'Today'
      : day(e.atMs) === y.toDateString() ? 'Yesterday'
      : new Date(e.atMs).toLocaleDateString(undefined, { weekday: 'short', month: 'short', day: 'numeric', ...(new Date(e.atMs).getFullYear() === new Date(nowMs).getFullYear() ? {} : { year: 'numeric' }) });
    if (out.at(-1)?.label !== label) out.push({ label, rows: [] });
    out.at(-1)!.rows.push(row);
  }
  return out;
}

/** The kinds of change as a person would pick between them. */
export const ACTIVITY_FILTERS: { id: string; label: string; kinds: ActivityKind[] }[] = [
  { id: 'added', label: 'Added', kinds: ['added'] },
  { id: 'completed', label: 'Completed', kinds: ['completed'] },
  { id: 'assigned', label: 'Assigned', kinds: ['assigned', 'unassigned'] },
  { id: 'edited', label: 'Edited', kinds: ['renamed', 'notes', 'due', 'reopened'] },
  { id: 'deleted', label: 'Deleted', kinds: ['deleted'] },
];

export const ACTIVITY_TIMES: { id: string; label: string }[] = [
  { id: 'today', label: 'Today' },
  { id: 'yesterday', label: 'Yesterday' },
  { id: 'week', label: 'Last 7 days' },
  { id: 'month', label: 'Last 30 days' },
];

/** When a time choice starts and ends (end not included), in whole local days; anything else means any time. */
export function timeRange(id: string, nowMs: number): [number, number] {
  const midnight = (daysAgo: number): number => {
    const d = new Date(nowMs);
    d.setHours(0, 0, 0, 0);
    d.setDate(d.getDate() - daysAgo); // by date, so a day the clocks change is still one day
    return d.getTime();
  };
  if (id === 'today') return [midnight(0), Infinity];
  if (id === 'yesterday') return [midnight(1), midnight(0)];
  if (id === 'week') return [midnight(6), Infinity];
  if (id === 'month') return [midnight(29), Infinity];
  return [0, Infinity];
}

/** True when every word typed is somewhere in the task's name (its parent's too, for a subtask). */
export function matchesText(what: string, typed: string): boolean {
  const name = what.toLocaleLowerCase();
  return typed.toLocaleLowerCase().split(/\s+/).every((w) => name.includes(w));
}

/** This many alike in a row are shown as one line. */
export const FOLD_AT = 3;
/** Alike changes further apart than this are separate occasions. */
const FOLD_GAP_MS = 30 * 60_000;

export interface ActivityRow {
  /** Stays the same while newer changes join the row, so a row opened by the person stays open. */
  key: string;
  /** Newest first; one, or FOLD_AT or more. */
  events: ActivityEvent[];
}

/** Fold runs of the same person doing the same thing in the same list, close together on one day. */
export function fold(events: ActivityEvent[]): ActivityRow[] {
  const runs: ActivityEvent[][] = [];
  for (const e of events) {
    const run = runs.at(-1);
    const last = run?.at(-1);
    const alike = last && last.kind === e.kind && last.by === e.by && last.who === e.who && last.to === e.to && last.listId === e.listId;
    if (alike && last.atMs - e.atMs <= FOLD_GAP_MS && new Date(last.atMs).toDateString() === new Date(e.atMs).toDateString()) run!.push(e);
    else runs.push([e]);
  }
  return runs.flatMap((run) => (run.length >= FOLD_AT ? [{ key: `fold/${run.at(-1)!.key}`, events: run }] : run.map((e) => ({ key: e.key, events: [e] }))));
}

const VERB: Record<Exclude<ActivityKind, 'assigned'>, string> = {
  added: 'added',
  completed: 'completed',
  reopened: 'reopened',
  renamed: 'renamed',
  notes: 'edited the notes of',
  due: 'changed the due date of',
  unassigned: 'unassigned',
  deleted: 'deleted',
};
const toWhom = (e: ActivityEvent): string => (e.to === e.who ? (e.who === 'You' ? 'yourself' : 'themselves') : e.to === 'You' ? 'you' : (e.to ?? 'someone'));

export function describeEvent(e: ActivityEvent): string {
  if (e.kind === 'assigned') return `${e.who} gave “${e.what}” to ${toWhom(e)}`;
  return `${e.who} ${VERB[e.kind]} “${e.what}”`;
}

/** "Kim added 8 tasks". */
export function describeRow(row: ActivityRow): string {
  const e = row.events[0];
  const n = row.events.length;
  if (n === 1) return describeEvent(e);
  return e.kind === 'assigned' ? `${e.who} gave ${n} tasks to ${toWhom(e)}` : `${e.who} ${VERB[e.kind]} ${n} tasks`;
}

/** "just now", "5 min ago", "3 h ago", "yesterday", "Nov 10". */
export function ago(ms: number, nowMs: number): string {
  const s = Math.max(0, Math.round((nowMs - ms) / 1000));
  if (s < 45) return 'just now';
  if (s < 3600) return `${Math.max(1, Math.round(s / 60))} min ago`;
  if (s < 86_400) return `${Math.round(s / 3600)} h ago`;
  if (s < 172_800) return 'yesterday';
  return new Date(ms).toLocaleDateString(undefined, { month: 'short', day: 'numeric' });
}
