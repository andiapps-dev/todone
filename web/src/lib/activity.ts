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

export type ActivityKind = 'added' | 'completed' | 'reopened' | 'renamed' | 'notes' | 'due' | 'deleted';

export interface ActivityEvent {
  key: string;
  kind: ActivityKind;
  who: string;
  /** The task's title, with its parent for a subtask. */
  what: string;
  taskId: string;
  atMs: number;
}

/**
 * Recent changes to the tasks of one list, newest first. `tasks` are the task
 * and subtask rows of the list (deleted ones included, so deletions show).
 */
export function buildActivity(tasks: Row[], name: (userId: string | undefined) => string, limit = 50): ActivityEvent[] {
  const titleOf = new Map(tasks.map((t) => [t.id, String(t.fields['title']?.value ?? '')]));
  const out: ActivityEvent[] = [];
  for (const t of tasks) {
    const title = titleOf.get(t.id) ?? '';
    const parentId = t.fields['parent_id']?.value;
    const what = typeof parentId === 'string' && titleOf.has(parentId) ? `${title} (in ${titleOf.get(parentId)})` : title;
    const created = t.fields['list_id']; // immutable: its stamp is the moment of creation
    const createdMs = created ? wallMs(created.stamp) : 0;
    const push = (kind: ActivityKind, f: { stamp: string; by?: string } | undefined) => {
      if (!f) return;
      out.push({ key: `${t.id}/${kind}`, kind, who: name(f.by), what, taskId: t.id, atMs: wallMs(f.stamp) });
    };
    push('added', created);
    // The title is written at creation too; only a later write is a rename.
    const ti = t.fields['title'];
    if (ti && createdMs > 0 && wallMs(ti.stamp) - createdMs > 5000) push('renamed', ti);
    const de = t.fields['description'];
    if (de && de.value !== '') push('notes', de);
    const du = t.fields['due_date'];
    if (du) push('due', du);
    const co = t.fields['completed'];
    if (co) push(co.value === true ? 'completed' : 'reopened', co);
    const dl = t.fields['deleted'];
    if (dl && dl.value === true) push('deleted', dl);
  }
  return out
    .filter((e) => e.atMs > 0)
    .sort((a, b) => b.atMs - a.atMs || a.key.localeCompare(b.key))
    .slice(0, limit);
}

export function describeEvent(e: ActivityEvent): string {
  const verb: Record<ActivityKind, string> = {
    added: 'added',
    completed: 'completed',
    reopened: 'reopened',
    renamed: 'renamed',
    notes: 'edited the notes of',
    due: 'changed the due date of',
    deleted: 'deleted',
  };
  return `${e.who} ${verb[e.kind]} “${e.what}”`;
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
