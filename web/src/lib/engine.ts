// The local-first sync engine. Everything the user does works against the local
// database (offline included); sync() pushes the outbox then pulls changes.
//
// It follows, step for step, the simulated client in internal/sim/client.go that
// the multi-user simulation proved against the real server:
//   - every edit carries `base`, the stamp of the value the user was looking at;
//   - a held list's cursor is reset to 0 to refetch it, never omitted;
//   - after a rejected change the list is rebuilt from the server and the
//     still-unsent edits are re-applied on top;
//   - sending is idempotent, so any failure just retries the same outbox.

import { Api, AuthError, NetworkError, type ChangeResult, type ListInfo, type PullResult } from './api';
import { Db, type Batch, type OutboxItem, type StoredRow } from './db';
import * as frac from './fracindex';
import { Clock } from './hlc';
import { SCHEMAS } from './schema';
import { apply, ChangeError } from './merge';
import { TYPE_LIST, TYPE_LISTPREF, TYPE_REMINDER, TYPE_TASK, type Change, type FieldState, type Row } from './types';
import { listPrefId } from './uuid5';
import type { SearchItem } from './search';
import { buildActivity, taskWho, type ActivityEvent, type TaskWho } from './activity';

export type SyncState = 'idle' | 'syncing' | 'offline' | 'signedOut' | 'error';

export interface Status {
  state: SyncState;
  /** Changes made on this device that the server has not acknowledged yet. */
  pending: number;
  lastSync: number | null;
  error: string | null;
}

export type SortMode = 'manual' | 'alpha' | 'due' | 'status';

export interface Task {
  id: string;
  listId: string;
  parentId: string | null;
  title: string;
  description: string;
  completed: boolean;
  important: boolean;
  /** A saved link (Review / Watch later), or null. */
  url: string | null;
  due: string | null; // YYYY-MM-DD
  position: string;
  deleted: boolean;
}

export interface ListStats {
  tasks: number;
  tasksDone: number;
  tasksLeft: number;
  subtasks: number;
  subtasksDone: number;
  overdue: number;
  percent: number; // 0-100, of top-level tasks
}

export interface Rejection {
  change: Change;
  error: string;
  at: number;
}

const key = (type: string, id: string): string => `${type}/${id}`;

/**
 * Bump this whenever a release adds fields or kinds of data. An app that is
 * older than the server's data skips what it does not understand but still moves
 * its sync bookmark past it, so after it updates it would never fetch those rows.
 * On the first start under a new epoch the app therefore re-fetches every list it
 * holds (the one safe way to do that; edits not yet sent are kept and re-applied).
 *   1: before 2026-11-20.  2: tasks gained `important` and `url`.
 */
export const SCHEMA_EPOCH = 2;

/** What makes two saved links "the same page": the address without its #fragment. */
export function linkKey(url: string): string {
  try {
    const u = new URL(url);
    u.hash = '';
    return u.href;
  } catch {
    return url;
  }
}
const PUSH_CHUNK = 500;

function newNode(): string {
  const b = new Uint8Array(8);
  crypto.getRandomValues(b);
  return 'd' + [...b].map((x) => (x % 36).toString(36)).join('');
}

const val = <T>(r: Row | undefined, f: string, d: T): T => {
  const fs = r?.fields[f];
  return fs === undefined || fs.value === null || fs.value === undefined ? d : (fs.value as T);
};

export interface EngineOptions {
  api: Api;
  dbName?: string;
  nowMs?: () => number;
  /** The signed-in person's id; reminders are personal and need it. */
  userId?: string;
}

/** One person's own settings for a list; they are never shared with the other members. */
export interface ListPrefs {
  pinned: boolean;
  archived: boolean;
  color: string; // '' = none, else one of LIST_COLORS
  icon: string; // '' = none, else a short emoji
  /** How finished tasks show: 'group' (collapsible, the default), 'bottom' (inline, last) or 'hide'. */
  doneMode: 'group' | 'bottom' | 'hide';
  hideDoneSubtasks: boolean;
}

export type Repeat = '' | 'daily' | 'weekly' | 'monthly';

/** One reminder record on a task. */
export interface ReminderEntry {
  id: string;
  taskId: string;
  at: string | null;
  atMs: number;
  repeat: Repeat;
  /** Weekdays (weekly) or days of the month (monthly) it repeats on; empty = from the time itself. */
  days: number[];
  /** 'follow' = same clock time wherever the person is; otherwise tied to `tz`. */
  tzMode: string;
  tz: string;
  /** The occurrence the person has acknowledged. */
  ackedFor: string | null;
  /** For a repeating reminder: the occurrence that most recently fired (written by the server). */
  lastDue: string | null;
}

/** One occurrence needing attention, for the Reminders screens. */
export interface ReminderItem {
  /** The reminder record's id (not unique per item: a repeating one can show twice). */
  id: string;
  task: Task;
  listName: string;
  /** For a subtask: the title of the task it belongs to. */
  parentTitle: string;
  /** ISO instant. */
  at: string;
  atMs: number;
  repeat: Repeat;
  days: number[];
  /** A repeating reminder's earlier occurrence that fired and has not been acknowledged. */
  missed: boolean;
}

export const localZone = (): string => {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone || '';
  } catch {
    return '';
  }
};

/** The clock time ("09:00") of an instant in this device's time zone. */
const localWall = (iso: string): string => {
  const d = new Date(iso);
  const p = (n: number) => String(n).padStart(2, '0');
  return `${p(d.getHours())}:${p(d.getMinutes())}`;
};

export class Engine {
  private rows = new Map<string, Row>();
  private listOf = new Map<string, string>();
  private lists = new Map<string, ListInfo>();
  private cursors: Record<string, number> = {};
  private views: Record<string, SortMode> = {};
  private outbox: OutboxItem[] = [];
  private nextSeq = 1;
  private dirty = new Set<string>();

  private listeners = new Set<() => void>();
  private chain: Promise<void> = Promise.resolve();
  private inflight: Promise<void> | null = null;
  private again = false;
  private persistFailure: string | null = null;

  /** Changes the server refused (kept for diagnostics and the UI). */
  readonly rejections: Rejection[] = [];

  status: Status = { state: 'idle', pending: 0, lastSync: null, error: null };

  private constructor(
    private readonly db: Db,
    readonly api: Api,
    readonly clock: Clock,
    private readonly nowMs: () => number,
    readonly userId: string | undefined,
  ) {}

  static async open(opts: EngineOptions): Promise<Engine> {
    const nowMs = opts.nowMs ?? (() => Date.now());
    const db = await Db.open(opts.dbName ?? 'todone');
    const snap = await db.load();

    let node = snap.meta.device?.node;
    if (!node) {
      node = newNode();
      await db.write({ meta: { device: { node } } });
    }
    const clock = new Clock(node, nowMs);
    if (snap.meta.clock?.high) clock.restore(snap.meta.clock.high);

    const e = new Engine(db, opts.api, clock, nowMs, opts.userId);
    for (const s of snap.rows) {
      e.rows.set(s.key, s.row);
      e.listOf.set(s.key, s.listId);
    }
    for (const l of snap.lists) e.lists.set(l.id, l);
    e.cursors = snap.meta.cursors ?? {};
    e.views = (snap.meta.view as Record<string, SortMode>) ?? {};
    if (snap.meta.epoch !== SCHEMA_EPOCH) {
      for (const id of e.lists.keys()) e.dirty.add(id); // see SCHEMA_EPOCH
      await db.write({ meta: { epoch: SCHEMA_EPOCH } });
    }
    e.outbox = snap.outbox;
    e.nextSeq = snap.outbox.reduce((m, o) => Math.max(m, o.seq), 0) + 1;
    e.status.pending = e.outbox.length;
    return e;
  }

  // ---------------------------------------------------------------- plumbing

  subscribe(fn: () => void): () => void {
    this.listeners.add(fn);
    return () => this.listeners.delete(fn);
  }

  private emit(): void {
    this.status = { ...this.status, pending: this.outbox.length };
    for (const fn of this.listeners) fn();
  }

  private setStatus(p: Partial<Status>): void {
    this.status = { ...this.status, ...p, pending: this.outbox.length };
    for (const fn of this.listeners) fn();
  }

  private enqueue(b: Batch): Promise<void> {
    this.chain = this.chain
      .then(() => this.db.write(b))
      .catch((e) => {
        // Storage failing (full disk, evicted DB) is serious: tell the user.
        this.persistFailure = (e as Error).message || 'could not save to this device';
        this.setStatus({ state: 'error', error: `Saving on this device failed: ${this.persistFailure}` });
      });
    return this.chain;
  }

  /** Resolves once everything done so far is safely written to IndexedDB. */
  flush(): Promise<void> {
    return this.chain;
  }

  close(): void {
    this.db.close();
  }

  // ------------------------------------------------------------------ reads

  get node(): string {
    return this.clock.node;
  }

  role(listId: string): ListInfo['role'] | undefined {
    return this.lists.get(listId)?.role;
  }

  canEdit(listId: string): boolean {
    const r = this.role(listId);
    return r === 'owner' || r === 'editor';
  }

  listInfo(listId: string): ListInfo | undefined {
    return this.lists.get(listId);
  }

  listName(listId: string): string {
    return val(this.rows.get(key(TYPE_LIST, listId)), 'name', '');
  }

  /** Visible (not deleted) lists, by name. */
  listIds(): string[] {
    return [...this.lists.keys()]
      .filter((id) => {
        const r = this.rows.get(key(TYPE_LIST, id));
        return r && !val(r, 'deleted', false);
      })
      .sort((a, b) => this.listName(a).toLowerCase().localeCompare(this.listName(b).toLowerCase()) || a.localeCompare(b));
  }

  private toTask(r: Row): Task {
    return {
      id: r.id,
      listId: this.listOf.get(key(TYPE_TASK, r.id)) ?? '',
      parentId: val<string | null>(r, 'parent_id', null),
      title: val(r, 'title', ''),
      description: val(r, 'description', ''),
      completed: val(r, 'completed', false),
      important: val(r, 'important', false),
      url: val<string | null>(r, 'url', null),
      due: val<string | null>(r, 'due_date', null),
      position: val(r, 'position', ''),
      deleted: val(r, 'deleted', false),
    };
  }

  task(id: string): Task | undefined {
    const r = this.rows.get(key(TYPE_TASK, id));
    return r ? this.toTask(r) : undefined;
  }

  /** Every task row of a list, deleted ones included (for stats and internals). */
  private allTasks(listId: string): Task[] {
    const out: Task[] = [];
    for (const [k, r] of this.rows) {
      if (r.type === TYPE_TASK && this.listOf.get(k) === listId) out.push(this.toTask(r));
    }
    return out;
  }

  sortMode(listId: string): SortMode {
    return this.views[listId] ?? 'manual';
  }

  setSortMode(listId: string, mode: SortMode): void {
    this.views = { ...this.views, [listId]: mode };
    void this.enqueue({ meta: { view: this.views } });
    this.emit();
  }

  /**
   * Live tasks under `parent` (null = top level). Sorting is a view over the
   * list, never a rewrite of it, so the manual order is always kept underneath.
   */
  tasks(listId: string, parent: string | null, sort: SortMode = this.sortMode(listId)): Task[] {
    const live = this.allTasks(listId).filter((t) => !t.deleted && t.parentId === parent);
    const manual = (a: Task, b: Task) => (a.position < b.position ? -1 : a.position > b.position ? 1 : a.id < b.id ? -1 : a.id > b.id ? 1 : 0);
    switch (sort) {
      case 'alpha':
        return live.sort((a, b) => a.title.toLowerCase().localeCompare(b.title.toLowerCase()) || manual(a, b));
      case 'due':
        return live.sort((a, b) => (a.due === b.due ? 0 : a.due === null ? 1 : b.due === null ? -1 : a.due < b.due ? -1 : 1) || manual(a, b));
      case 'status':
        return live.sort((a, b) => Number(a.completed) - Number(b.completed) || manual(a, b));
      default:
        return live.sort(manual);
    }
  }

  /** A person's display name from any list this device knows about; "You" for me, "Someone" if unknown. */
  personName(userId: string | undefined): string {
    if (userId === undefined || userId === this.userId) return 'You';
    for (const l of this.lists.values()) {
      for (const m of [l.owner, ...l.members]) {
        if (m.userId === userId) return m.displayName || m.username || 'Someone';
      }
    }
    return 'Someone';
  }

  /** Who last changed a task and who completed it, from data held on this device. */
  taskWho(taskId: string): TaskWho | null {
    const r = this.rows.get(key(TYPE_TASK, taskId));
    return r ? taskWho(r, (u) => this.personName(u)) : null;
  }

  /** Recent changes to a list's tasks, newest first. */
  activity(listId: string, limit = 50): ActivityEvent[] {
    const tasks: Row[] = [];
    for (const [k, r] of this.rows) if (r.type === TYPE_TASK && this.listOf.get(k) === listId) tasks.push(r);
    return buildActivity(tasks, (u) => this.personName(u), limit);
  }

  /** Every live task and subtask in every visible list, for searching. Local data, so it works offline. */
  searchIndex(): SearchItem[] {
    const out: SearchItem[] = [];
    for (const listId of this.listIds()) {
      const info = this.lists.get(listId);
      const prefs = this.prefs(listId);
      const name = this.listName(listId);
      const shared = (info?.members.length ?? 0) > 0 || info?.role !== 'owner';
      const all = this.allTasks(listId).filter((t) => !t.deleted);
      const byId = new Map(all.map((t) => [t.id, t]));
      for (const t of all) {
        const parent = t.parentId ? byId.get(t.parentId) : undefined;
        if (t.parentId && !parent) continue; // orphaned by a deleted parent
        out.push({
          id: t.id,
          listId,
          listName: name,
          title: t.title,
          description: t.description,
          completed: t.completed,
          due: t.due,
          parentId: t.parentId,
          parentTitle: parent?.title ?? '',
          shared,
          archived: prefs.archived,
          important: t.important,
          ...this.reminderDays(t.id),
        });
      }
    }
    return out;
  }

  /**
   * The days (in this device's time zone) this person has a reminder on a task,
   * for the Today view: reminders still waiting, plus one that fired and has not
   * been acknowledged yet.
   */
  private reminderDays(taskId: string): { remindDays: string[]; remindMs?: number } {
    const days = new Set<string>();
    let first: number | undefined;
    const local = (ms: number) => {
      const d = new Date(ms);
      const p = (n: number) => String(n).padStart(2, '0');
      return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}`;
    };
    for (const r of this.reminderEntries(taskId)) {
      if (r.at && r.ackedFor !== r.at && Number.isFinite(r.atMs)) {
        days.add(local(r.atMs));
        first = first === undefined ? r.atMs : Math.min(first, r.atMs);
      }
      const last = r.lastDue ? Date.parse(r.lastDue) : NaN;
      if (r.lastDue && r.ackedFor !== r.lastDue && Number.isFinite(last)) days.add(local(last));
    }
    return { remindDays: [...days], remindMs: first };
  }

  /** Per-list counts, computed from local data so they are right offline. */
  stats(listId: string, today: string): ListStats {
    const all = this.allTasks(listId).filter((t) => !t.deleted);
    const liveTop = new Set(all.filter((t) => t.parentId === null).map((t) => t.id));
    const top = all.filter((t) => t.parentId === null);
    const subs = all.filter((t) => t.parentId !== null && liveTop.has(t.parentId));
    const done = top.filter((t) => t.completed).length;
    return {
      tasks: top.length,
      tasksDone: done,
      tasksLeft: top.length - done,
      subtasks: subs.length,
      subtasksDone: subs.filter((t) => t.completed).length,
      overdue: [...top, ...subs].filter((t) => !t.completed && t.due !== null && t.due < today).length,
      percent: top.length === 0 ? 0 : Math.round((done / top.length) * 100),
    };
  }

  // ------------------------------------------------------------ local writes

  /**
   * Builds a change, stamping every field and recording which version of it the
   * user was looking at (base), exactly as the server's conflict detection needs.
   */
  private mk(type: string, id: string, kv: [string, unknown][]): Change {
    const row = this.rows.get(key(type, id));
    const fields: Record<string, FieldState> = {};
    for (const [name, value] of kv) {
      const fs: FieldState = { value, stamp: this.clock.now() };
      const cur = row?.fields[name];
      if (cur) fs.base = cur.stamp;
      fields[name] = fs;
    }
    return { type, id, fields };
  }

  /** Apply changes locally at once (optimistic) and queue them for the server. */
  private commit(changes: Change[], listId: string): void {
    const putRows: StoredRow[] = [];
    const add: OutboxItem[] = [];
    for (const ch of changes) {
      const k = key(ch.type, ch.id);
      let res;
      try {
        res = apply(this.rows.get(k) ?? null, ch, this.nowMs());
      } catch (e) {
        // The engine built an invalid change: a bug, never user input.
        throw new Error(`internal error: built an invalid ${ch.type} change: ${(e as ChangeError).message}`);
      }
      this.rows.set(k, res.row);
      this.listOf.set(k, listId);
      putRows.push({ key: k, listId, row: res.row });
      const item: OutboxItem = { seq: this.nextSeq++, listId, change: ch };
      this.outbox.push(item);
      add.push(item);
    }
    void this.enqueue({ putRows, addOutbox: add, meta: { clock: { high: this.clock.high } } });
    this.emit();
    this.scheduleSync();
  }

  /**
   * After a local change, sync shortly (debounced, so typing a burst of tasks is
   * one round trip). Only once started, and not while signed out or knowingly
   * offline: the online/foreground triggers pick those up.
   */
  private autoSync = false;
  private syncTimer: ReturnType<typeof setTimeout> | undefined;
  private scheduleSync(): void {
    if (!this.autoSync || this.status.state === 'signedOut') return;
    if (typeof navigator !== 'undefined' && navigator.onLine === false) return;
    clearTimeout(this.syncTimer);
    this.syncTimer = setTimeout(() => void this.sync(), 600);
  }

  private requireEditable(listId: string): void {
    if (!this.canEdit(listId)) throw new Error('this list is read-only for you');
  }

  createList(name: string): string {
    const id = crypto.randomUUID();
    // A list we created is ours until the server says otherwise.
    this.lists.set(id, { id, role: 'owner', version: 0, owner: { userId: '', username: '', displayName: '', role: 'owner' }, members: [] });
    void this.enqueue({ putLists: [this.lists.get(id)!] });
    this.commit([this.mk(TYPE_LIST, id, [['name', name]])], id);
    return id;
  }

  renameList(listId: string, name: string): void {
    if (this.role(listId) !== 'owner') throw new Error('only the owner can rename a list');
    this.commit([this.mk(TYPE_LIST, listId, [['name', name]])], listId);
  }

  deleteList(listId: string): void {
    if (this.role(listId) !== 'owner') throw new Error('only the owner can delete a list');
    this.commit([this.mk(TYPE_LIST, listId, [['deleted', true]])], listId);
  }

  restoreList(listId: string): void {
    if (this.role(listId) !== 'owner') throw new Error('only the owner can restore a list');
    this.commit([this.mk(TYPE_LIST, listId, [['deleted', false]])], listId);
  }

  /** The position key that places something at `idx` among siblings (excluding `exclude`). */
  private positionAt(listId: string, parent: string | null, idx: number, exclude?: string): string | null {
    const sib = this.tasks(listId, parent, 'manual').filter((t) => t.id !== exclude);
    const i = idx < 0 || idx > sib.length ? sib.length : idx;
    try {
      return frac.between(i > 0 ? sib[i - 1].position : '', i < sib.length ? sib[i].position : '');
    } catch {
      return null; // equal neighbours (two devices inserted into the same gap): no room here
    }
  }

  /** A task in the list that already holds this link (ignoring the #fragment), if any: saving a link twice does nothing. */
  taskWithUrl(listId: string, url: string): Task | undefined {
    const want = linkKey(url);
    return this.allTasks(listId).find((t) => !t.deleted && t.url !== null && linkKey(t.url) === want);
  }

  addTask(listId: string, title: string, opts: { parent?: string | null; index?: number; url?: string | null; description?: string } = {}): string | null {
    this.requireEditable(listId);
    const parent = opts.parent ?? null;
    if (parent !== null) {
      const p = this.task(parent);
      if (!p || p.parentId !== null) throw new Error('subtasks can only be added to a top-level task');
    }
    const pos = this.positionAt(listId, parent, opts.index ?? -1);
    if (pos === null) return null;
    const id = crypto.randomUUID();
    const extra: [string, unknown][] = [];
    if (opts.url) extra.push(['url', opts.url]);
    if (opts.description) extra.push(['description', opts.description]);
    this.commit(
      [this.mk(TYPE_TASK, id, [['list_id', listId], ['parent_id', parent], ['title', title], ['position', pos], ...extra])],
      listId,
    );
    return id;
  }

  /**
   * Add several tasks (or subtasks, with `parent`) at the end, in order. Returns
   * the ids created; any that could not be placed are skipped.
   */
  addMany(listId: string, titles: string[], opts: { parent?: string | null } = {}): string[] {
    const ids: string[] = [];
    for (const t of titles) {
      const id = this.addTask(listId, t, { parent: opts.parent ?? null });
      if (id) ids.push(id);
    }
    return ids;
  }

  /** Delete several tasks at once (soft delete); returns an undo. */
  deleteMany(ids: string[]): () => void {
    const live = ids.filter((id) => this.task(id));
    if (live.length === 0) return () => {};
    const listId = this.task(live[0])!.listId;
    this.requireEditable(listId);
    this.commit(live.map((id) => this.mk(TYPE_TASK, id, [['deleted', true]])), listId);
    return () => {
      const back = live.filter((id) => this.task(id)).map((id) => this.mk(TYPE_TASK, id, [['deleted', false]]));
      if (back.length) this.commit(back, listId);
    };
  }

  /** Lists a task could be moved to: visible lists the person can edit, other than the one it is in. */
  moveTargets(fromListId: string): string[] {
    return this.listIds().filter((id) => id !== fromListId && this.canEdit(id));
  }

  /**
   * Move a top-level task, with its subtasks and this person's own reminders on
   * them, to another list. A task's list is fixed at creation, so this makes the
   * copy in the new list first and then removes the original; nothing is lost if
   * it is interrupted between the two. The copy is a new task (it reads as added
   * now) and other people's reminders on the old one do not come along. Returns
   * the new task's id and an undo.
   */
  moveTask(taskId: string, toListId: string): { id: string; undo: () => void } {
    const src = this.task(taskId);
    if (!src || src.deleted) throw new Error('unknown task');
    if (src.parentId !== null) throw new Error('only a task can be moved, not a subtask');
    if (src.listId === toListId) throw new Error('it is already in that list');
    this.requireEditable(src.listId);
    this.requireEditable(toListId);
    if (!this.listIds().includes(toListId)) throw new Error('that list is not available');
    const subs = this.tasks(src.listId, taskId, 'manual');
    const oldIds = [src.id, ...subs.map((t) => t.id)];

    const creates: Change[] = [];
    const idMap = new Map<string, string>();
    const copy = (t: Task, parent: string | null, position: string): string => {
      const id = crypto.randomUUID();
      idMap.set(t.id, id);
      const kv: [string, unknown][] = [['list_id', toListId], ['parent_id', parent], ['title', t.title], ['position', position]];
      if (t.description) kv.push(['description', t.description]);
      if (t.completed) kv.push(['completed', true]);
      if (t.due) kv.push(['due_date', t.due]);
      creates.push(this.mk(TYPE_TASK, id, kv));
      return id;
    };
    const pos = this.positionAt(toListId, null, -1);
    if (pos === null) throw new Error("Couldn't place the task in that list; try again.");
    const newId = copy(src, null, pos);
    for (const t of subs) copy(t, newId, t.position);

    // This person's own reminders come along (what is left to fire, not what was acknowledged).
    const oldReminders: string[] = [];
    const newReminders: string[] = [];
    for (const old of oldIds) {
      for (const r of this.reminderEntries(old)) {
        oldReminders.push(r.id);
        if (!r.at || (r.ackedFor === r.at && !r.repeat)) continue; // nothing left to fire
        const id = crypto.randomUUID();
        newReminders.push(id);
        const kv: [string, unknown][] = [['task_id', idMap.get(old)!], ['remind_at', r.at]];
        if (r.repeat) kv.push(['repeat', r.repeat], ['tz', r.tz], ['tz_mode', r.tzMode]);
        if (r.days.length) kv.push(['repeat_days', r.days]);
        const row = this.rows.get(key(TYPE_REMINDER, r.id));
        const wall = val<string>(row, 'wall', '');
        if (wall) kv.push(['wall', wall]);
        creates.push(this.mk(TYPE_REMINDER, id, kv));
      }
    }

    this.commit(creates, toListId);
    this.commit(
      [...oldIds.map((id) => this.mk(TYPE_TASK, id, [['deleted', true]])), ...oldReminders.map((id) => this.mk(TYPE_REMINDER, id, [['deleted', true]]))],
      src.listId,
    );

    const undo = () => {
      const newTaskIds = [...idMap.values()];
      this.commit([...newTaskIds.map((id) => this.mk(TYPE_TASK, id, [['deleted', true]])), ...newReminders.map((id) => this.mk(TYPE_REMINDER, id, [['deleted', true]]))], toListId);
      this.commit([...oldIds.map((id) => this.mk(TYPE_TASK, id, [['deleted', false]])), ...oldReminders.map((id) => this.mk(TYPE_REMINDER, id, [['deleted', false]]))], src.listId);
    };
    return { id: newId, undo };
  }

  /** The finished top-level tasks of a list that "Clear finished" would remove. */
  finishedCount(listId: string): number {
    return this.tasks(listId, null, 'manual').filter((t) => t.completed).length;
  }

  /**
   * Remove every finished top-level task from a list (their subtasks go with
   * them). Returns how many, and an undo that brings them back.
   */
  clearFinished(listId: string): { count: number; undo: () => void } {
    this.requireEditable(listId);
    const ids = this.tasks(listId, null, 'manual').filter((t) => t.completed).map((t) => t.id);
    return { count: ids.length, undo: this.deleteMany(ids) };
  }

  /**
   * Untick every finished task and subtask in a list: a shopping list is ready
   * to use again. Returns how many were unticked, and an undo.
   */
  uncheckAll(listId: string): { count: number; undo: () => void } {
    this.requireEditable(listId);
    const ids: string[] = [];
    for (const t of this.tasks(listId, null, 'manual')) {
      if (t.completed) ids.push(t.id);
      for (const s of this.tasks(listId, t.id, 'manual')) if (s.completed) ids.push(s.id);
    }
    if (ids.length === 0) return { count: 0, undo: () => {} };
    this.commit(ids.map((id) => this.mk(TYPE_TASK, id, [['completed', false]])), listId);
    return {
      count: ids.length,
      undo: () => {
        const back = ids.filter((id) => this.task(id)).map((id) => this.mk(TYPE_TASK, id, [['completed', true]]));
        if (back.length) this.commit(back, listId);
      },
    };
  }

  private edit(taskId: string, kv: [string, unknown][]): void {
    const t = this.task(taskId);
    if (!t) throw new Error('unknown task');
    this.requireEditable(t.listId);
    this.commit([this.mk(TYPE_TASK, taskId, kv)], t.listId);
  }

  setTitle = (id: string, title: string) => this.edit(id, [['title', title]]);
  setDescription = (id: string, d: string) => this.edit(id, [['description', d]]);
  setCompleted = (id: string, done: boolean) => this.edit(id, [['completed', done]]);
  setImportant = (id: string, on: boolean) => this.edit(id, [['important', on]]);
  setUrl = (id: string, url: string | null) => this.edit(id, [['url', url]]);
  setDue = (id: string, due: string | null) => this.edit(id, [['due_date', due]]);
  deleteTask = (id: string) => this.edit(id, [['deleted', true]]);
  restoreTask = (id: string) => this.edit(id, [['deleted', false]]);

  /** Move a task to `index` among its siblings. */
  reorder(taskId: string, index: number): boolean {
    const t = this.task(taskId);
    if (!t) return false;
    this.requireEditable(t.listId);
    const pos = this.positionAt(t.listId, t.parentId, index, taskId);
    if (pos === null) return false;
    this.edit(taskId, [['position', pos]]);
    return true;
  }

  /**
   * Check or uncheck every subtask of `parent` (only that task's). Returns an
   * undo that restores each subtask's previous value; it is itself a new, later
   * edit, so it syncs like any other.
   */
  setAllSubtasks(parent: string, done: boolean): () => void {
    const p = this.task(parent);
    if (!p) throw new Error('unknown task');
    this.requireEditable(p.listId);
    const prev = new Map<string, boolean>();
    const changes: Change[] = [];
    for (const s of this.tasks(p.listId, parent, 'manual')) {
      if (s.completed !== done) {
        prev.set(s.id, s.completed);
        changes.push(this.mk(TYPE_TASK, s.id, [['completed', done]]));
      }
    }
    if (changes.length) this.commit(changes, p.listId);
    return () => {
      const back: Change[] = [];
      for (const [id, was] of prev) {
        if (this.task(id)) back.push(this.mk(TYPE_TASK, id, [['completed', was]]));
      }
      if (back.length) this.commit(back, p.listId);
    };
  }

  /**
   * Put a value back as a new, later edit. This is how a conflict is resolved in
   * favour of "mine": the losing value is simply written again, so it syncs like
   * any other change and wins over what replaced it.
   */
  overwrite(type: string, id: string, field: string, value: unknown): void {
    const listId = this.listOf.get(key(type, id));
    if (!listId) throw new Error('that item is no longer available');
    if (type === TYPE_LIST ? this.role(listId) !== 'owner' : !this.canEdit(listId)) {
      throw new Error('you can no longer change that');
    }
    this.commit([this.mk(type, id, [[field, value]])], listId);
  }

  /** A human label for an entity (a task's title or a list's name), "" if unknown. */
  entityLabel(type: string, id: string): string {
    const r = this.rows.get(key(type, id));
    return r ? val(r, type === TYPE_LIST ? 'name' : 'title', '') : '';
  }

  // ------------------------------------------------------- personal list settings

  private prefKey(listId: string): string {
    if (!this.userId) throw new Error('list settings need a signed-in user');
    return key(TYPE_LISTPREF, listPrefId(this.userId, listId));
  }

  prefs(listId: string): ListPrefs {
    const r = this.userId ? this.rows.get(this.prefKey(listId)) : undefined;
    const mode = val<string>(r, 'done_mode', '');
    return {
      pinned: val(r, 'pinned', false),
      archived: val(r, 'archived', false),
      color: val(r, 'color', ''),
      icon: val(r, 'icon', ''),
      doneMode: mode === 'bottom' || mode === 'hide' ? mode : 'group',
      hideDoneSubtasks: val(r, 'hide_done_subtasks', false),
    };
  }

  /** Change this person's settings for a list. Anyone who can see a list may do so, even a view-only member. */
  setPrefs(listId: string, p: Partial<ListPrefs>): void {
    if (!this.lists.has(listId)) throw new Error('unknown list');
    const k = this.prefKey(listId);
    const id = k.slice(TYPE_LISTPREF.length + 1);
    const kv: [string, unknown][] = [];
    if (p.pinned !== undefined) kv.push(['pinned', p.pinned]);
    if (p.archived !== undefined) kv.push(['archived', p.archived]);
    if (p.color !== undefined) kv.push(['color', p.color]);
    if (p.icon !== undefined) kv.push(['icon', p.icon]);
    if (p.doneMode !== undefined) kv.push(['done_mode', p.doneMode]);
    if (p.hideDoneSubtasks !== undefined) kv.push(['hide_done_subtasks', p.hideDoneSubtasks]);
    if (kv.length === 0) return;
    if (!this.rows.has(k)) kv.unshift(['list_id', listId]);
    this.commit([this.mk(TYPE_LISTPREF, id, kv)], listId);
  }

  // --------------------------------------------------------------- reminders

  private requireUser(): string {
    if (!this.userId) throw new Error('reminders need a signed-in user');
    return this.userId;
  }

  /** The reminders this person has on a task (not removed), soonest first. */
  reminderEntries(taskId: string): ReminderEntry[] {
    const out: ReminderEntry[] = [];
    for (const r of this.rows.values()) {
      if (r.type !== TYPE_REMINDER || val(r, 'deleted', false) || val<string>(r, 'task_id', '') !== taskId) continue;
      const at = val<string | null>(r, 'remind_at', null);
      out.push({
        id: r.id,
        taskId,
        at,
        atMs: at ? Date.parse(at) : NaN,
        repeat: val<Repeat>(r, 'repeat', ''),
        days: val<number[]>(r, 'repeat_days', []),
        tzMode: val<string>(r, 'tz_mode', ''),
        tz: val<string>(r, 'tz', ''),
        ackedFor: val<string | null>(r, 'acked_for', null),
        lastDue: val<string | null>(r, 'last_due', null),
      });
    }
    return out.sort((a, b) => (a.atMs || Infinity) - (b.atMs || Infinity) || a.id.localeCompare(b.id));
  }

  /** The soonest reminder time on a task that the person has not acknowledged, or null. */
  reminderAt(taskId: string): string | null {
    const live = this.reminderEntries(taskId).filter((r) => r.at && r.ackedFor !== r.at);
    return live.length ? live[0].at : null;
  }

  /** How many unacknowledged reminders a task has. */
  reminderCount(taskId: string): number {
    return this.reminderEntries(taskId).filter((r) => r.at && r.ackedFor !== r.at).length;
  }

  private taskForReminder(taskId: string): Task {
    const t = this.task(taskId);
    if (!t) throw new Error('unknown task');
    return t;
  }

  /**
   * Add a reminder to a task. A task can have any number; each is its own record.
   * Anyone who can see a task may remind themselves of it, even on a view-only list.
   */
  addReminder(taskId: string, atIso: string, repeat: Repeat = '', days: number[] = [], mode: 'follow' | 'fixed' = 'follow'): string {
    this.requireUser();
    const t = this.taskForReminder(taskId);
    const id = crypto.randomUUID();
    const kv: [string, unknown][] = [['task_id', taskId], ['remind_at', atIso]];
    if (repeat) {
      kv.push(['repeat', repeat], ['tz', localZone()], ['tz_mode', mode]);
      let chosen = repeat === 'weekly' || repeat === 'monthly' ? [...new Set(days)].sort((a, b) => a - b) : [];
      if (mode === 'follow') {
        // A following reminder is read in whatever zone the person is in later, so
        // say outright which clock time and which days it means.
        kv.push(['wall', localWall(atIso)]);
        const d = new Date(atIso);
        if (chosen.length === 0 && repeat === 'weekly') chosen = [d.getDay()];
        if (chosen.length === 0 && repeat === 'monthly') chosen = [d.getDate()];
      }
      if (chosen.length) kv.push(['repeat_days', chosen]);
    }
    this.commit([this.mk(TYPE_REMINDER, id, kv)], t.listId);
    return id;
  }

  /** Change when (and how often) a reminder fires. */
  updateReminder(id: string, p: { at?: string; repeat?: Repeat }): void {
    const k = key(TYPE_REMINDER, id);
    const r = this.rows.get(k);
    const listId = this.listOf.get(k);
    if (!r || !listId) throw new Error('unknown reminder');
    const kv: [string, unknown][] = [];
    if (p.at !== undefined) {
      kv.push(['remind_at', p.at], ['tz', localZone()]); // the time is meant in the zone the person is in now
      if (val<string>(r, 'tz_mode', '') === 'follow') kv.push(['wall', localWall(p.at)]);
    }
    if (p.repeat !== undefined) kv.push(['repeat', p.repeat], ['tz', localZone()]);
    if (kv.length) this.commit([this.mk(TYPE_REMINDER, id, kv)], listId);
  }

  removeReminder(id: string): void {
    const k = key(TYPE_REMINDER, id);
    const listId = this.listOf.get(k);
    if (!this.rows.has(k) || !listId) return;
    this.commit([this.mk(TYPE_REMINDER, id, [['deleted', true]])], listId);
  }

  /** Mark one occurrence as seen: it stops counting as due, and is not sent as a notification. */
  acknowledge(id: string, occurrenceIso: string): void {
    const k = key(TYPE_REMINDER, id);
    const listId = this.listOf.get(k);
    if (!this.rows.has(k) || !listId) return;
    this.commit([this.mk(TYPE_REMINDER, id, [['acked_for', occurrenceIso]])], listId);
  }

  /**
   * Snooze an occurrence until `untilIso`. A one-off reminder just moves. A
   * repeating one keeps its schedule: the occurrence is acknowledged and a new
   * one-off reminder is added for the snooze.
   */
  snooze(id: string, occurrenceIso: string, untilIso: string): void {
    const r = this.rows.get(key(TYPE_REMINDER, id));
    if (!r) return;
    if (val<Repeat>(r, 'repeat', '') === '') {
      this.updateReminder(id, { at: untilIso });
      return;
    }
    this.acknowledge(id, occurrenceIso);
    this.addReminder(val<string>(r, 'task_id', ''), untilIso);
  }

  /**
   * Set (or, with null, clear) this person's reminder on a task: the simple
   * single-reminder form. It moves the first reminder if there is one.
   */
  setReminder(taskId: string, atIso: string | null): void {
    this.requireUser();
    const entries = this.reminderEntries(taskId);
    if (atIso === null) {
      for (const e of entries) this.removeReminder(e.id);
      return;
    }
    if (entries.length > 0) this.updateReminder(entries[0].id, { at: atIso });
    else this.addReminder(taskId, atIso);
  }

  /**
   * Every reminder occurrence this person has on an open task that still needs
   * attention, soonest first: the next scheduled time, plus (for a repeating
   * reminder) the last occurrence that fired if it has not been acknowledged.
   * Computed from local data, so it works offline: this is the fallback for
   * platforms (iOS) that cannot schedule a notification on the device itself.
   */
  reminders(): ReminderItem[] {
    const out: ReminderItem[] = [];
    for (const r of this.rows.values()) {
      if (r.type !== TYPE_REMINDER || val(r, 'deleted', false)) continue;
      const taskId = val<string>(r, 'task_id', '');
      const task = this.task(taskId);
      if (!task || task.deleted || task.completed) continue;
      const listId = this.listOf.get(key(TYPE_TASK, taskId)) ?? '';
      const list = this.rows.get(key(TYPE_LIST, listId));
      if (!list || val(list, 'deleted', false)) continue;
      const parentTitle = task.parentId ? (this.task(task.parentId)?.title ?? '') : '';
      const repeat = val<Repeat>(r, 'repeat', '');
      const days = val<number[]>(r, 'repeat_days', []);
      const acked = val<string | null>(r, 'acked_for', null);
      const add = (at: string | null, missed: boolean) => {
        const atMs = at ? Date.parse(at) : NaN;
        if (!at || Number.isNaN(atMs) || acked === at) return;
        out.push({ id: r.id, task, listName: val(list, 'name', ''), parentTitle, at, atMs, repeat, days, missed });
      };
      add(val<string | null>(r, 'last_due', null), true);
      add(val<string | null>(r, 'remind_at', null), false);
    }
    return out.sort((a, b) => a.atMs - b.atMs || a.id.localeCompare(b.id));
  }

  /** How many reminders are due right now. */
  dueCount(nowMs: number = this.nowMs()): number {
    return this.reminders().filter((r) => r.atMs <= nowMs).length;
  }

  // -------------------------------------------------------------------- sync

  /** Push the outbox, then pull. Concurrent calls are merged into one follow-up run. */
  sync(): Promise<void> {
    if (this.inflight) {
      this.again = true;
      return this.inflight;
    }
    this.inflight = this.runSync().finally(() => {
      this.inflight = null;
      if (this.again) {
        this.again = false;
        void this.sync();
      }
    });
    return this.inflight;
  }

  private async runSync(): Promise<void> {
    this.setStatus({ state: 'syncing', error: null });
    try {
      await this.flush();
      await this.pushAll();
      await this.pullOnce();
      this.setStatus({ state: 'idle', lastSync: this.nowMs(), error: null });
    } catch (e) {
      if (e instanceof AuthError) this.setStatus({ state: 'signedOut', error: null });
      else if (e instanceof NetworkError) this.setStatus({ state: 'offline', error: null });
      else this.setStatus({ state: 'error', error: (e as Error).message });
    }
  }

  private async pushAll(): Promise<void> {
    while (this.outbox.length > 0) {
      const batch = this.outbox.slice(0, PUSH_CHUNK);
      const results: ChangeResult[] = await this.api.push(batch.map((b) => b.change));
      if (results.length !== batch.length) throw new Error(`push returned ${results.length} results for ${batch.length} changes`);
      batch.forEach((item, i) => {
        if (results[i].ok) return;
        // Refused. A legitimate edit should not be (that is a bug or lost access),
        // so keep it visible; then rebuild the list from the server.
        this.rejections.push({ change: item.change, error: results[i].error ?? 'rejected', at: this.nowMs() });
        if (this.rejections.length > 50) this.rejections.shift();
        if (item.listId) this.dirty.add(item.listId);
      });
      const seqs = new Set(batch.map((b) => b.seq));
      this.outbox = this.outbox.filter((o) => !seqs.has(o.seq));
      await this.enqueue({ deleteOutbox: [...seqs] });
      this.emit();
    }
  }

  private async pullOnce(): Promise<void> {
    // Reset (never delete) the cursor of a list to refetch it: the server only
    // announces "you lost access" for lists the client reports holding.
    const dropped = [...this.dirty];
    for (const l of dropped) {
      this.dropRows(l);
      this.cursors[l] = 0;
    }
    if (dropped.length) await this.enqueue({ deleteListRows: dropped, meta: { cursors: this.cursors } });

    const pr = await this.api.pull({ ...this.cursors });
    this.ingest(pr);

    // Unsent edits to a rebuilt list go back on top of the server's version.
    for (const l of dropped) {
      for (const item of this.outbox) {
        if (item.listId !== l) continue;
        try {
          const res = apply(this.rows.get(key(item.change.type, item.change.id)) ?? null, item.change, this.nowMs());
          const k = key(item.change.type, item.change.id);
          this.rows.set(k, res.row);
          this.listOf.set(k, l);
          void this.enqueue({ putRows: [{ key: k, listId: l, row: res.row }] });
        } catch {
          /* an edit the server's current state no longer allows; the next push reports it */
        }
      }
      this.dirty.delete(l);
    }
    await this.flush();
    this.emit();
  }

  private dropRows(listId: string): void {
    for (const [k, l] of [...this.listOf]) {
      if (l === listId) {
        this.rows.delete(k);
        this.listOf.delete(k);
      }
    }
  }

  private ingest(pr: PullResult): void {
    const batch: Batch = { putRows: [], putLists: [], deleteLists: [], deleteListRows: [], deleteOutboxForLists: [] };
    for (const e of pr.entities) {
      for (const f of Object.values(e.fields)) this.clock.observe(f.stamp); // anything we write next sorts after what we've seen
      // A server newer than this app may send kinds of data or fields it does not
      // know yet. Ignore those rather than refusing the whole row (which used to
      // drop a task just because it carried a new field).
      const spec = SCHEMAS[e.type];
      if (!spec) continue;
      const fields = Object.fromEntries(Object.entries(e.fields).filter(([name]) => name in spec));
      const k = key(e.type, e.id);
      try {
        const res = apply(this.rows.get(k) ?? null, { type: e.type, id: e.id, fields }, this.nowMs());
        this.rows.set(k, res.row);
        this.listOf.set(k, e.listId);
        batch.putRows!.push({ key: k, listId: e.listId, row: res.row });
      } catch (err) {
        // The server sent something this client cannot merge: never hide that.
        this.rejections.push({ change: { type: e.type, id: e.id, fields: e.fields }, error: `could not merge server row: ${(err as Error).message}`, at: this.nowMs() });
      }
    }
    for (const l of pr.lists) {
      this.lists.set(l.id, l);
      this.cursors[l.id] = l.version;
      batch.putLists!.push(l);
    }
    for (const id of pr.removed) {
      this.dropRows(id);
      this.lists.delete(id);
      delete this.cursors[id];
      this.outbox = this.outbox.filter((o) => o.listId !== id);
      batch.deleteLists!.push(id);
      batch.deleteListRows!.push(id);
      batch.deleteOutboxForLists!.push(id);
    }
    batch.meta = { cursors: this.cursors, clock: { high: this.clock.high } };
    void this.enqueue(batch);
  }

  // ------------------------------------------------------------- live + auto

  private stopFns: (() => void)[] = [];

  /**
   * Keep in sync automatically: now, whenever the browser comes back online or
   * the app returns to the foreground, on server nudges, and periodically.
   * (iOS has no background sync, so these foreground triggers matter.)
   */
  start(opts: { live?: boolean; intervalMs?: number } = {}): void {
    this.autoSync = true;
    void this.sync();
    const trigger = () => void this.sync();
    if (typeof window !== 'undefined') {
      window.addEventListener('online', trigger);
      document.addEventListener('visibilitychange', () => {
        if (!document.hidden) trigger();
      });
      this.stopFns.push(() => window.removeEventListener('online', trigger));
    }
    const t = setInterval(() => {
      if (typeof document === 'undefined' || !document.hidden) trigger();
    }, opts.intervalMs ?? 60_000);
    this.stopFns.push(() => clearInterval(t));
    if (opts.live !== false) this.stopFns.push(startLive(this.api, trigger));
  }

  stop(): void {
    this.autoSync = false;
    clearTimeout(this.syncTimer);
    for (const f of this.stopFns.splice(0)) f();
  }
}

/**
 * Subscribes to the server's event stream. It only ever says "something
 * changed, pull", so a dropped connection or a missed event delays an update
 * and never loses data. Reconnects with backoff.
 */
export function startLive(api: Api, onNudge: () => void): () => void {
  let stopped = false;
  let ctrl: AbortController | null = null;
  let backoff = 1000;

  const loop = async () => {
    while (!stopped) {
      ctrl = new AbortController();
      try {
        const res = await api.raw('/api/events', { signal: ctrl.signal });
        if (res.status === 401 || !res.ok || !res.body) throw new Error(`events ${res.status}`);
        backoff = 1000;
        onNudge(); // we may have missed events while disconnected
        const reader = res.body.pipeThrough(new TextDecoderStream()).getReader();
        let buf = '';
        for (;;) {
          const { value, done } = await reader.read();
          if (done) break;
          buf += value;
          let i: number;
          while ((i = buf.indexOf('\n\n')) >= 0) {
            const block = buf.slice(0, i);
            buf = buf.slice(i + 2);
            if (/^event: sync$/m.test(block)) onNudge();
          }
        }
      } catch {
        /* fall through to the backoff */
      }
      if (stopped) return;
      await new Promise((r) => setTimeout(r, backoff));
      backoff = Math.min(backoff * 2, 30_000);
    }
  };
  void loop();
  return () => {
    stopped = true;
    ctrl?.abort();
  };
}
