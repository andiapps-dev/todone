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
import { apply, ChangeError } from './merge';
import { TYPE_LIST, TYPE_LISTPREF, TYPE_REMINDER, TYPE_TASK, type Change, type FieldState, type Row } from './types';
import { listPrefId, reminderId } from './uuid5';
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

export interface ReminderItem {
  id: string;
  task: Task;
  listName: string;
  /** ISO instant. */
  at: string;
  atMs: number;
}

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
        });
      }
    }
    return out;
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

  addTask(listId: string, title: string, opts: { parent?: string | null; index?: number } = {}): string | null {
    this.requireEditable(listId);
    const parent = opts.parent ?? null;
    if (parent !== null) {
      const p = this.task(parent);
      if (!p || p.parentId !== null) throw new Error('subtasks can only be added to a top-level task');
    }
    const pos = this.positionAt(listId, parent, opts.index ?? -1);
    if (pos === null) return null;
    const id = crypto.randomUUID();
    this.commit(
      [this.mk(TYPE_TASK, id, [['list_id', listId], ['parent_id', parent], ['title', title], ['position', pos]])],
      listId,
    );
    return id;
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

  private reminderKey(taskId: string): string {
    if (!this.userId) throw new Error('reminders need a signed-in user');
    return key(TYPE_REMINDER, reminderId(this.userId, taskId));
  }

  /** This person's reminder time for a task (an ISO instant), or null. */
  reminderAt(taskId: string): string | null {
    return val<string | null>(this.rows.get(this.reminderKey(taskId)), 'remind_at', null);
  }

  /**
   * Set (or, with null, clear) the reminder this person has on a task. Anyone who
   * can see a task may remind themselves of it, even on a view-only list.
   */
  setReminder(taskId: string, atIso: string | null): void {
    const t = this.task(taskId);
    if (!t) throw new Error('unknown task');
    const id = reminderId(this.userId ?? (() => { throw new Error('reminders need a signed-in user'); })(), taskId);
    const exists = this.rows.has(key(TYPE_REMINDER, id));
    if (atIso === null && !exists) return;
    this.commit(
      [this.mk(TYPE_REMINDER, id, exists ? [['remind_at', atIso]] : [['task_id', taskId], ['remind_at', atIso]])],
      t.listId,
    );
  }

  /**
   * Every reminder this person has on an open task, soonest first. Computed from
   * local data, so it works offline: this is the fallback for platforms (iOS)
   * that cannot schedule a notification on the device itself.
   */
  reminders(): ReminderItem[] {
    const out: ReminderItem[] = [];
    for (const [k, r] of this.rows) {
      if (r.type !== TYPE_REMINDER) continue;
      const at = val<string | null>(r, 'remind_at', null);
      if (!at || val(r, 'deleted', false)) continue;
      const taskId = val<string>(r, 'task_id', '');
      const task = this.task(taskId);
      const listId = this.listOf.get(key(TYPE_TASK, taskId)) ?? this.listOf.get(k) ?? '';
      if (!task || task.deleted || task.completed) continue;
      const list = this.rows.get(key(TYPE_LIST, listId));
      if (!list || val(list, 'deleted', false)) continue;
      const atMs = Date.parse(at);
      if (Number.isNaN(atMs)) continue;
      out.push({ id: r.id, task, listName: val(list, 'name', ''), at, atMs });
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
      const k = key(e.type, e.id);
      try {
        const res = apply(this.rows.get(k) ?? null, { type: e.type, id: e.id, fields: e.fields }, this.nowMs());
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
