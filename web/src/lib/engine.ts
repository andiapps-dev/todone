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

import { Api, AuthError, HttpError, NetworkError, type AttachmentLimits, type ChangeResult, type ListInfo, type PullResult } from './api';
import { Db, type Batch, type OutboxItem, type StoredRow, type Snapshot } from './db';
import { combine, describe, LOST_ACCESS, plainReason, UNSAVED_MAX, type Unsaved } from './unsaved';
import * as frac from './fracindex';
import { Clock, parse as parseStamp } from './hlc';
import type { Person } from './whose';
import { NO_CATEGORY } from './categories';
import { CATEGORY_CHOICES, CATEGORY_COLORS, MAX_CATEGORIES, MAX_CATEGORY_NAME, MAX_PINS, MAX_TASK_DEPTH, HELPER_TASK_FIELDS, SCHEMAS, TRASH_DAYS } from './schema';
import { apply, ChangeError } from './merge';
import { stampMs, type StatsInput } from './stats';
import { FileStore, type PendingFile } from './files';
import { browserImageOps, prepare, type ImageOps } from './attachments';
import { TYPE_ATTACHMENT, TYPE_CATEGORY, TYPE_LIST, TYPE_LISTPREF, TYPE_REMINDER, TYPE_TASK, type Change, type FieldState, type Row } from './types';
import { listPrefId } from './uuid5';
import { nextDueUntil, type TaskRepeat } from './recurtask';
import { dueAt } from './when';
import type { SearchItem } from './search';
import type { OutlineNode } from './outline';
import { buildActivity, taskWho, type ActivityEvent, type TaskWho } from './activity';

export type SyncState = 'idle' | 'syncing' | 'offline' | 'signedOut' | 'error';

/** Calling it takes the action back. `also` names the parent tasks that were finished because of it. */
export type Undo = (() => void) & { also: string[] };

/** A file on a task, as the app holds it. The bytes are not in the synced data: see lib/files.ts. */
export interface Attachment {
  id: string;
  taskId: string;
  listId: string;
  name: string;
  mime: string;
  size: number;
  sha: string;
  /** A small picture was kept for it, for lists. */
  hasThumb: boolean;
  /** Degrees clockwise it is shown at: 0, 90, 180 or 270. Shared by everyone on the list. */
  rotation: number;
  addedAt: string;
  addedBy: string;
}

export interface Status {
  state: SyncState;
  /** Changes made on this device that the server has not acknowledged yet. */
  pending: number;
  lastSync: number | null;
  error: string | null;
}

export type SortMode = 'manual' | 'alpha' | 'due' | 'status';

/** Something in the Trash: a task or a whole list a person deleted, and when and by whom. */
export interface TrashItem {
  kind: 'task' | 'list';
  id: string;
  title: string;
  listId: string;
  listName: string;
  deletedMs: number;
  by: string;
  /** Tasks that come back with it (not counting itself). */
  subtasks: number;
}

export interface Task {
  id: string;
  listId: string;
  parentId: string | null;
  title: string;
  description: string;
  completed: boolean;
  important: boolean;
  /** Asked to be kept above the others at its level; it is, for as long as it is open (see keptOnTop). */
  onTop: boolean;
  /**
   * The category it names, or null. It may name one that has been deleted, or one that is not this list's: such a task has
   * no category (see Engine.categoryOf), and this raw value is kept so that bringing the category back brings its tasks too.
   */
  categoryId: string | null;
  /** A saved link (Review / Watch later), or null. */
  url: string | null;
  due: string | null; // YYYY-MM-DD
  /** Who it is for (a list member's user id), or null. */
  assignee: string | null;
  /** How it repeats when completed: '' (not at all), daily, weekly, monthly or yearly. */
  repeat: TaskRepeat;
  repeatEvery: number;
  /** Weekly: weekdays 0 (Sun) to 6; monthly: days 1 to 31, or -1 for the last day. */
  repeatDays: number[];
  /** The last day a repeating task may fall on (after it, completing the task finishes it), or null if it never ends. */
  repeatUntil: string | null;
  /** The day it was last completed, for a repeating task. */
  lastDone: string | null;
  position: string;
  deleted: boolean;
}

/** One of a list's categories: a named, coloured group its tasks can be put in. Each list has its own set. */
export interface Category {
  id: string;
  listId: string;
  name: string;
  /** One of CATEGORY_COLORS. */
  color: string;
  position: string;
}

/** A task someone else finished, as it arrived (`by` is their user id; use Engine.personName for a name). */
export interface OthersDone {
  taskId: string;
  listId: string;
  title: string;
  by: string;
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

/** One list's tasks arranged by parent, built once per change to the data. */
interface TaskTree {
  /** Every task row of the list (deleted ones too), by id. */
  byId: Map<string, Task>;
  /** Live tasks under each parent, in no particular order ('' = directly in the list). */
  kids: Map<string, Task[]>;
  /** Whether each task can be seen: it is live and so is everything above it. */
  visible: Map<string, boolean>;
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
 *   1: before 2026-11-20.  2: tasks gained `important` and `url`.  3: tasks and lists gained `trashed` (the Trash).
 *   4: tasks gained `on_top`.  5: lists gained categories (a new kind of data), and tasks `category_id`.
 *   6: 1.20's data migration (the server folded Look at later and Needs review into the Inbox for everyone), so every
 *      device takes the result in full rather than trusting what it holds.
 *   7: tasks gained `moved_from` (task history over a move).
 *   8: 1.35's data migration (the server pointed existing reminders at the person who has the task), taken in full.
 */
export const SCHEMA_EPOCH = 8;

/** Whether a task is in the group at the top of its level. A finished one drops out until it is open again. */
export const keptOnTop = (t: Task): boolean => t.onTop && !t.completed;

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

// Web Locks, where there are any (every current browser): they hold across the windows of one browser.
const locks = (): LockManager | undefined => (typeof navigator === 'undefined' ? undefined : navigator.locks);

/** Take a lock if no one holds it. Returns how to release it, or null. */
function claim(name: string): Promise<(() => void) | null> {
  const l = locks();
  if (!l) return Promise.resolve(null);
  return new Promise((done) => {
    void l
      .request(name, { ifAvailable: true }, (lock) => {
        if (!lock) return void done(null);
        return new Promise<void>((release) => done(release));
      })
      .catch(() => done(null));
  });
}

/** How long to wait for another window's turn: a window the browser has frozen must not stop this one for ever. */
const LOCK_WAIT_MS = 30_000;

async function oneAtATime(name: string, work: () => Promise<void>): Promise<void> {
  const l = locks();
  if (!l) return work();
  let started = false;
  try {
    await l.request(name, { signal: AbortSignal.timeout(LOCK_WAIT_MS) }, () => {
      started = true;
      return work();
    });
  } catch (e) {
    if (started) throw e;
    await work();
  }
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
  /** What this person types, pastes or says goes to the end of the list rather than the top. */
  addBottom: boolean;
  /** This person has the list shown in sections, one per category, when it has any. On unless they turned it off. */
  groupByCategory: boolean;
  /** How many categories this person has before the "No category" section (0: it comes first). */
  noneAfter: number;
  /** Tasks of this list this person keeps as shortcuts, in the order they pinned them. */
  pins: string[];
  /** How they have the list sorted. */
  sort: SortMode;
  color: string; // '' = none, else one of LIST_COLORS
  icon: string; // '' = none, else a short emoji
  /** How finished tasks show: 'group' (collapsible, the default), 'bottom' (inline, last) or 'hide'. */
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
  /** "On the due day": the clock time ("07:00") it fires at on the task's due date, or '' for an ordinary reminder. */
  onDue: string;
  /** Whom it was made for (someone else on the list), or null for the person who set it. */
  forUser: string | null;
  /** Who set it, when someone else made it for this person (null for this person's own). */
  fromUser: string | null;
  /** Whether it is this person who is told: their own, or made for them while the task is theirs. */
  mine: boolean;
}

/** One occurrence needing attention, for the Reminders screens. */
export interface ReminderItem {
  /** The reminder record's id (not unique per item: a repeating one can show twice). */
  id: string;
  task: Task;
  listName: string;
  /** For a nested task: the tasks above it, outermost first ("Day of › At home"); empty for a task in the list itself. */
  path: string;
  /** ISO instant. */
  at: string;
  atMs: number;
  repeat: Repeat;
  days: number[];
  /** A repeating reminder's earlier occurrence that fired and has not been acknowledged. */
  missed: boolean;
  /** Who set it, when someone else made it for this person (their name); absent for their own. */
  from?: string;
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
  private lastKey = 0;
  /** Bumped by every save, so absorbing another window's changes can tell this one changed meanwhile. */
  private saves = 0;
  private channel: BroadcastChannel | null = null;
  private releaseNode: (() => void) | null = null;
  private absorbTimer: ReturnType<typeof setTimeout> | undefined;
  private closed = false;
  private name = '';
  private dirty = new Set<string>();
  /** Bumped on every change to the data, so the task trees below are rebuilt only when something changed. */
  private seq = 0;
  private trees = new Map<string, { seq: number; tree: TaskTree }>();

  private listeners = new Set<() => void>();
  private chain: Promise<void> = Promise.resolve();
  private inflight: Promise<void> | null = null;
  private again = false;
  private persistFailure: string | null = null;

  /**
   * Called when changes arriving from the server show that someone else finished tasks (never for this person's own
   * edits coming back, and never for a list being fetched for the first time). One call per arrival, so a person
   * who ticks twenty things at once is one event list, not twenty.
   */
  onOthersDone: ((events: OthersDone[]) => void) | null = null;

  /**
   * Called when changes arriving from the server show that someone else gave tasks to this person (a task that had
   * someone else, or no one, on it now has them; or a new task arrives with them on it). Same quiet rules as
   * onOthersDone: never for this person's own edits, never for a list's first fetch.
   */
  onAssignedToMe: ((events: OthersDone[]) => void) | null = null;

  /**
   * Called when this device's copy was deleted by another window (signing out there) and this one has let go of it.
   * The engine has stopped; the app should start over.
   */
  onDatabaseRemoved: (() => void) | null = null;

  /** Changes the server refused (kept for diagnostics and the UI). */
  readonly rejections: Rejection[] = [];

  status: Status = { state: 'idle', pending: 0, lastSync: null, error: null };

  private lost: Unsaved[] = [];

  /** Changes that will never reach the server, oldest first, until dismissed. */
  unsaved(): Unsaved[] {
    return this.lost;
  }

  dismissUnsaved(ids: string[]): void {
    const gone = new Set(ids);
    this.lost = this.lost.filter((u) => !gone.has(u.id));
    void this.enqueue({ removeUnsaved: ids });
    this.emit();
  }

  /** Put refused changes into words, while the rows that name them are still here. Returns what to store. */
  private keepUnsaved(refused: { item: OutboxItem; why: string }[]): Unsaved[] {
    const added: Unsaved[] = [];
    for (const { item, why } of refused) {
      const c = item.change;
      const row = this.rows.get(key(c.type, c.id));
      const d = describe(
        c,
        (f) => row?.fields[f]?.value,
        (id) => val<string>(this.rows.get(key(TYPE_TASK, id)), 'title', ''),
      );
      if (!d) continue;
      const list = val<string>(this.rows.get(key(TYPE_LIST, item.listId)), 'name', '');
      const u: Unsaved = { id: key(c.type, c.id), at: this.nowMs(), what: d.what, list, why, text: d.text };
      const i = this.lost.findIndex((x) => x.id === u.id);
      const merged = combine(this.lost[i], u);
      this.lost = [...this.lost.filter((x) => x.id !== u.id), merged].slice(-UNSAVED_MAX);
      added.push(u);
    }
    return added;
  }

  /** Files waiting to upload and files that have been opened, on this device. */
  files!: FileStore;
  /** What files on tasks may be like on this server; null when it keeps none. Set from the person's details. */
  attachmentLimits: AttachmentLimits | null = null;
  /** Picture tools (the browser's, unless a test supplies its own). */
  imageOps: ImageOps | null = browserImageOps();
  private pending: PendingFile[] = [];
  private attachIdx: { seq: number; map: Map<string, Attachment[]> } | null = null;
  private fileFetches = new Map<string, Promise<Blob>>();
  private lastAddedMs = 0;
  /** The time to stamp a new attachment with: never the same millisecond twice, so files added together keep their order. */
  private nextAddedMs(): number {
    this.lastAddedMs = Math.max(this.nowMs(), this.lastAddedMs + 1);
    return this.lastAddedMs;
  }

  private constructor(
    private readonly db: Db,
    readonly api: Api,
    readonly clock: Clock,
    private readonly nowMs: () => number,
    readonly userId: string | undefined,
  ) {}

  static async open(opts: EngineOptions): Promise<Engine> {
    const nowMs = opts.nowMs ?? (() => Date.now());
    const name = opts.dbName ?? 'todone';
    const db = await Db.open(name);
    let snap = await db.load();

    // The device's id belongs to one window at a time. Others open at the same moment get their own, so two windows
    // never produce the same stamp and the server can tell their edits apart.
    const releaseNode = await claim(`todone-node-${name}`);
    let node = releaseNode ? snap.meta.device?.node : undefined;
    if (!node) {
      node = newNode();
      if (releaseNode) await db.write({ meta: { device: { node } } });
    }
    const clock = new Clock(node, nowMs);
    if (snap.meta.clock?.high) clock.restore(snap.meta.clock.high);

    const e = new Engine(db, opts.api, clock, nowMs, opts.userId);
    e.name = name;
    e.files = await FileStore.open(`${name}-files`, nowMs);
    e.pending = await e.files.allPending();
    void e.files.sweep().catch(() => {}); // what has not been opened for a day goes
    e.releaseNode = releaseNode;
    db.onRemoved = () => {
      e.stop();
      e.letGo();
      e.onDatabaseRemoved?.();
    };
    e.take(snap);
    if (snap.meta.epoch !== SCHEMA_EPOCH) {
      for (const id of e.lists.keys()) e.dirty.add(id); // see SCHEMA_EPOCH
      await db.write({ meta: { epoch: SCHEMA_EPOCH } });
    }
    e.emptyExpiredTrash();
    e.status.pending = e.outbox.length;
    e.listen();
    return e;
  }

  /** Make memory match what was read from the database. */
  private take(snap: Snapshot): void {
    this.rows = new Map(snap.rows.map((s) => [s.key, s.row]));
    this.listOf = new Map(snap.rows.map((s) => [s.key, s.listId]));
    this.lists = new Map(snap.lists.map((l) => [l.id, l]));
    this.cursors = snap.meta.cursors ?? {};
    this.views = (snap.meta.view as Record<string, SortMode>) ?? {};
    this.outbox = snap.outbox;
    this.lost = snap.meta.unsaved ?? [];
    this.db.caughtUp(snap);
    this.lastKey = snap.outbox.reduce((m, o) => Math.max(m, o.seq), this.lastKey);
    if (snap.meta.clock?.high) this.clock.restore(snap.meta.clock.high);
  }

  /** A key for the next unsent change: later ones sort later, and another window cannot pick the same one. */
  private nextKey(): number {
    this.lastKey = Math.max(this.lastKey + 1, Date.now() * 1000 + Math.floor(Math.random() * 1000));
    return this.lastKey;
  }

  // ----------------------------------------------------------- other windows

  /** Hear when another window of the app saves something, and show it here too. */
  private listen(): void {
    if (typeof BroadcastChannel === 'undefined') return;
    this.channel = new BroadcastChannel(`todone-db-${this.name}`);
    (this.channel as unknown as { unref?: () => void }).unref?.(); // tests under Node must be able to exit
    this.channel.onmessage = () => {
      clearTimeout(this.absorbTimer);
      this.absorbTimer = setTimeout(() => void this.absorb(), 50);
    };
  }

  /** Re-read the database if another window has written to it. */
  async absorb(): Promise<void> {
    try {
      for (;;) {
        await this.chain;
        // After a failed save memory holds what the database does not: keep it.
        if (this.closed || this.persistFailure || !(await this.db.isStale())) return;
        const saves = this.saves;
        const snap = await this.db.load();
        if (saves !== this.saves) continue; // changed here while reading: read again
        this.take(snap);
        this.emit();
        return;
      }
    } catch {
      /* the database is going away (signed out in another window) */
    }
  }

  private letGo(): void {
    this.closed = true;
    clearTimeout(this.absorbTimer);
    this.channel?.close();
    this.channel = null;
    this.releaseNode?.();
    this.releaseNode = null;
  }

  // ---------------------------------------------------------------- plumbing

  subscribe(fn: () => void): () => void {
    this.listeners.add(fn);
    return () => this.listeners.delete(fn);
  }

  private emit(): void {
    this.seq++;
    this.status = { ...this.status, pending: this.outbox.length };
    for (const fn of this.listeners) fn();
  }

  private setStatus(p: Partial<Status>): void {
    this.seq++;
    this.status = { ...this.status, ...p, pending: this.outbox.length };
    for (const fn of this.listeners) fn();
  }

  private enqueue(b: Batch): Promise<void> {
    this.saves++;
    this.chain = this.chain
      .then(() => this.db.write(b))
      .then(() => this.channel?.postMessage('saved'))
      .catch((e) => {
        // Storage failing (full disk, evicted DB) is serious: tell the user.
        this.persistFailure = (e as Error).message || 'could not save to this device';
        this.setStatus({ state: 'error', error: `Saving on this device failed: ${this.persistFailure}` });
      });
    return this.chain;
  }

  /**
   * Whether anything has failed to save on this device since the app started. It stays true: a later save working
   * does not put back what was missed, and the status line is overwritten by the next sync.
   */
  get saveFailed(): boolean {
    return this.persistFailure !== null;
  }

  /** Resolves once everything done so far is safely written to IndexedDB. */
  flush(): Promise<void> {
    return this.chain;
  }

  close(): void {
    this.letGo();
    this.db.close();
    this.files.close();
  }

  // ------------------------------------------------------------------ reads

  get node(): string {
    return this.clock.node;
  }

  role(listId: string): ListInfo['role'] | undefined {
    return this.lists.get(listId)?.role;
  }

  /** Whether the person can do everything to this list's tasks: add, delete, rename, move, reorder (owner and editors). */
  canEdit(listId: string): boolean {
    const r = this.role(listId);
    return r === 'owner' || r === 'editor';
  }

  /**
   * Whether the person can act on the tasks that are there: tick them, give them to someone, set their date and notes.
   * The owner and editors can, and so can a helper, who can do nothing else to a task (see HELPER_TASK_FIELDS).
   */
  canWork(listId: string): boolean {
    return this.canEdit(listId) || this.role(listId) === 'helper';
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
      onTop: val(r, 'on_top', false),
      categoryId: val<string | null>(r, 'category_id', null),
      url: val<string | null>(r, 'url', null),
      due: val<string | null>(r, 'due_date', null),
      assignee: val<string | null>(r, 'assignee', null),
      repeat: val<TaskRepeat>(r, 'repeat', ''),
      repeatEvery: val(r, 'repeat_every', 1),
      repeatDays: val<number[]>(r, 'repeat_days', []),
      repeatUntil: val<string | null>(r, 'repeat_until', null),
      lastDone: val<string | null>(r, 'last_done', null),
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

  /** The task tree of a list. Rebuilt only after the data changed, so asking for it row by row stays cheap. */
  private tree(listId: string): TaskTree {
    const hit = this.trees.get(listId);
    if (hit && hit.seq === this.seq) return hit.tree;
    const byId = new Map<string, Task>();
    const kids = new Map<string, Task[]>();
    for (const t of this.allTasks(listId)) {
      byId.set(t.id, t);
      if (t.deleted) continue;
      const k = t.parentId ?? '';
      const list = kids.get(k);
      if (list) list.push(t);
      else kids.set(k, [t]);
    }
    // A task can be seen when it and every task above it is live. Deleting a task hides what is nested under
    // it (those rows stay, and come back if it is restored).
    const visible = new Map<string, boolean>();
    const see = (t: Task, hops: number): boolean => {
      const known = visible.get(t.id);
      if (known !== undefined) return known;
      let ok = !t.deleted;
      if (ok && t.parentId !== null) {
        const parent = byId.get(t.parentId);
        ok = !!parent && hops <= MAX_TASK_DEPTH + 1 && see(parent, hops + 1);
      }
      visible.set(t.id, ok);
      return ok;
    };
    for (const t of byId.values()) see(t, 0);
    const tree = { byId, kids, visible };
    this.trees.set(listId, { seq: this.seq, tree });
    return tree;
  }

  /** How deep a task sits: 1 directly in its list, 2 for its subtask, and so on. 0 if there is no such task. */
  depth(taskId: string): number {
    const t = this.task(taskId);
    if (!t) return 0;
    const { byId } = this.tree(t.listId);
    let d = 1;
    for (let cur: Task | undefined = t; cur && cur.parentId !== null && d <= MAX_TASK_DEPTH + 1; d++) cur = byId.get(cur.parentId);
    return d;
  }

  /** The tasks above this one, outermost first. */
  ancestors(taskId: string): Task[] {
    const t = this.task(taskId);
    if (!t) return [];
    const { byId } = this.tree(t.listId);
    const out: Task[] = [];
    for (let p = t.parentId; p !== null && out.length <= MAX_TASK_DEPTH; ) {
      const parent = byId.get(p);
      if (!parent) break;
      out.unshift(parent);
      p = parent.parentId;
    }
    return out;
  }

  /** "Day of › At home": the titles of the tasks above this one, outermost first. Empty for a task in the list itself. */
  pathOf(taskId: string): string {
    return this.ancestors(taskId).map((a) => a.title).join(' › ');
  }

  /** Everything nested under a task, at any depth, that can be seen: parents before their children, in list order. */
  descendants(taskId: string): Task[] {
    const t = this.task(taskId);
    if (!t) return [];
    const { kids } = this.tree(t.listId);
    const out: Task[] = [];
    const walk = (id: string, depth: number): void => {
      if (depth > MAX_TASK_DEPTH) return;
      for (const c of this.sortTasks([...(kids.get(id) ?? [])], 'manual')) {
        out.push(c);
        walk(c.id, depth + 1);
      }
    };
    walk(taskId, 1);
    return out;
  }

  /** How much of what is nested under a task is done, counting every level. */
  progress(taskId: string): { done: number; total: number } {
    const all = this.descendants(taskId);
    return { done: all.filter((t) => t.completed).length, total: all.length };
  }

  /** Whether a task can be seen: it is live and so is everything above it. */
  isVisible(taskId: string): boolean {
    const t = this.task(taskId);
    return !!t && (this.tree(t.listId).visible.get(taskId) ?? false);
  }

  /**
   * How this person has this list sorted: their own setting, so it is the same on all their devices and changes nobody
   * else's view. A choice made on this device before it was kept with the account still holds until it is carried over.
   */
  sortMode(listId: string): SortMode {
    const r = this.userId ? this.rows.get(this.prefKey(listId)) : undefined;
    return val<SortMode>(r, 'sort', this.views[listId] ?? 'manual');
  }

  setSortMode(listId: string, mode: SortMode): void {
    this.forgetLocalSort(listId);
    this.setPrefs(listId, { sort: mode });
  }

  private forgetLocalSort(listId: string): void {
    if (!(listId in this.views)) return;
    const { [listId]: _gone, ...rest } = this.views;
    this.views = rest;
    void this.enqueue({ meta: { view: this.views } });
  }

  /**
   * Sorts used to be kept by each device. Once this device has heard what the account holds, give it the ones it does
   * not have yet; where another device got there first, that stands.
   */
  private carrySortsOver(): void {
    for (const [listId, mode] of Object.entries(this.views)) {
      const known = this.lists.has(listId) && this.userId ? this.rows.get(this.prefKey(listId))?.fields.sort !== undefined : true;
      this.forgetLocalSort(listId);
      if (!known && mode !== 'manual') this.setPrefs(listId, { sort: mode });
    }
  }

  /**
   * Live tasks under `parent` (null = top level). Sorting is a view over the
   * list, never a rewrite of it, so the manual order is always kept underneath.
   */
  tasks(listId: string, parent: string | null, sort: SortMode = this.sortMode(listId)): Task[] {
    return this.sortTasks([...(this.tree(listId).kids.get(parent ?? '') ?? [])], sort);
  }

  private sortTasks(live: Task[], sort: SortMode): Task[] {
    const manual = (a: Task, b: Task) => (a.position < b.position ? -1 : a.position > b.position ? 1 : a.id < b.id ? -1 : a.id > b.id ? 1 : 0);
    // Whatever the order, what is kept on top comes first, in that same order among itself.
    const first = (by: (a: Task, b: Task) => number) => live.sort((a, b) => Number(keptOnTop(b)) - Number(keptOnTop(a)) || by(a, b));
    switch (sort) {
      case 'alpha':
        return first((a, b) => a.title.toLowerCase().localeCompare(b.title.toLowerCase()) || manual(a, b));
      case 'due':
        return first((a, b) => (a.due === b.due ? 0 : a.due === null ? 1 : b.due === null ? -1 : a.due < b.due ? -1 : 1) || manual(a, b));
      case 'status':
        return first((a, b) => Number(a.completed) - Number(b.completed) || manual(a, b));
      default:
        return first(manual);
    }
  }

  /** The siblings by their position keys alone: what a new position is worked out between. */
  private byPosition(listId: string, parent: string | null): Task[] {
    return [...(this.tree(listId).kids.get(parent ?? '') ?? [])].sort((a, b) => (a.position < b.position ? -1 : a.position > b.position ? 1 : a.id < b.id ? -1 : 1));
  }

  /**
   * A person's own name, wherever they are shown as a label (the chip on a task given to them, the list of people a task
   * can be given to): the same for everyone looking, so "Isha gave it to Dana" reads the same on both screens. Only
   * when this device does not know the name does it fall back, "You" for me and "Someone" for anyone else. Sentences
   * that speak to the person ("You added…") use personName instead.
   */
  personLabel(userId: string | undefined): string {
    for (const l of this.lists.values()) {
      for (const m of [l.owner, ...l.members]) {
        if (m.userId === userId) return m.displayName || m.username || (userId === this.userId ? 'You' : 'Someone');
      }
    }
    return userId === this.userId ? 'You' : 'Someone';
  }

  private authorOf(by: string | undefined): string {
    return !by || by === this.node ? (this.userId ?? '') : by;
  }

  /** A person's display name from any list this device knows about; "You" for me, "Someone" if unknown (for sentences). */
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
  activity(listId: string, limit = 50, keep?: (e: ActivityEvent) => boolean): ActivityEvent[] {
    const tasks: Row[] = [];
    for (const [k, r] of this.rows) if (r.type === TYPE_TASK && this.listOf.get(k) === listId) tasks.push(r);
    return buildActivity(tasks, (u) => this.personName(u), limit, keep).map((e) => ({ ...e, listId, key: `${listId}/${e.key}` }));
  }

  /** Recent changes across every list that is not archived, newest first. */
  activityAll(limit = 200, keep?: (e: ActivityEvent) => boolean): ActivityEvent[] {
    return this.listIds()
      .filter((id) => !this.prefs(id).archived)
      .flatMap((id) => this.activity(id, limit, keep))
      .sort((a, b) => b.atMs - a.atMs || a.key.localeCompare(b.key))
      .slice(0, limit);
  }

  /** The other people with a live task in the list given to them, and how many each, by name. */
  assignedPeople(listId: string): Person[] {
    const tree = this.tree(listId);
    const by = new Map<string, Person>();
    for (const t of tree.byId.values()) {
      if (!tree.visible.get(t.id) || !t.assignee || t.assignee === this.userId) continue;
      const p = by.get(t.assignee) ?? { id: t.assignee, name: this.personLabel(t.assignee), count: 0 };
      p.count++;
      by.set(t.assignee, p);
    }
    return [...by.values()].sort((a, b) => a.name.localeCompare(b.name));
  }

  /** Every live task and subtask in every visible list, for searching. Local data, so it works offline. */
  searchIndex(): SearchItem[] {
    const out: SearchItem[] = [];
    for (const listId of this.listIds()) {
      const info = this.lists.get(listId);
      const prefs = this.prefs(listId);
      const name = this.listName(listId);
      const shared = (info?.members.length ?? 0) > 0 || info?.role !== 'owner';
      const tree = this.tree(listId);
      for (const t of tree.byId.values()) {
        if (!tree.visible.get(t.id)) continue; // deleted, or hidden by a deleted task above it
        out.push({
          id: t.id,
          listId,
          listName: name,
          title: t.title,
          description: t.description,
          completed: t.completed,
          due: t.due,
          parentId: t.parentId,
          path: this.pathOf(t.id),
          shared,
          archived: prefs.archived,
          important: t.important,
          assignee: t.assignee,
          assigneeName: t.assignee ? this.personLabel(t.assignee) : undefined,
          assignedToOther: !!t.assignee && t.assignee !== this.userId,
          mine: !shared || t.assignee === this.userId,
          ...this.doneInfo(t),
          ...this.reminderDays(t.id),
        });
      }
    }
    return out;
  }

  /**
   * When and by whom a task was last finished, read from the stamps each field carries (so it needs no storage of its
   * own). A finished task uses `completed`; a repeating task that was ticked is open again, so it uses `last_done`.
   * Only the latest tick is known: a task ticked and then unticked is not finished and shows nothing.
   */
  private doneInfo(t: Task): { doneMs?: number; doneBy?: string; doneByMe?: boolean; repeated?: boolean } {
    const row = this.rows.get(key(TYPE_TASK, t.id));
    if (!row) return {};
    const repeated = !t.completed && !!t.repeat && !!t.lastDone;
    const f = t.completed ? row.fields['completed'] : repeated ? row.fields['last_done'] : undefined;
    if (!f) return {};
    let ms: number;
    try {
      ms = parseStamp(f.stamp).wallMs;
    } catch {
      return {};
    }
    return { doneMs: ms, doneBy: this.personName(f.by), doneByMe: f.by === undefined || f.by === this.userId, ...(repeated ? { repeated: true } : {}) };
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

  /** Everything the Stats screen counts, read from this device's copy (see lib/stats.ts). */
  statsInput(): StatsInput {
    const lists: StatsInput['lists'] = [];
    const tasks: StatsInput['tasks'] = [];
    const rowCounts: Record<string, number> = {};
    const listBytes: Record<string, number> = {};
    let rowBytes = 0;
    for (const [k, r] of this.rows) {
      rowCounts[r.type] = (rowCounts[r.type] ?? 0) + 1;
      const bytes = JSON.stringify(r).length;
      rowBytes += bytes;
      const owner = this.listOf.get(k);
      if (owner) listBytes[owner] = (listBytes[owner] ?? 0) + bytes;
    }
    for (const [id, info] of this.lists) {
      const r = this.rows.get(key(TYPE_LIST, id));
      if (!r) continue;
      lists.push({
        id,
        name: val(r, 'name', ''),
        role: info.role,
        others: info.members.filter((m) => m.userId !== info.owner.userId).length,
        archived: this.prefs(id).archived,
        deleted: val(r, 'deleted', false),
      });
      const tree = this.tree(id);
      for (const t of tree.byId.values()) {
        const row = this.rows.get(key(TYPE_TASK, t.id))!;
        tasks.push({
          listId: id,
          parentId: t.parentId,
          visible: tree.visible.get(t.id) === true,
          deleted: t.deleted,
          completed: t.completed,
          important: t.important,
          due: t.due,
          repeating: t.repeat !== '',
          assigned: t.assignee !== null,
          hasLink: !!t.url,
          hasNotes: t.description.trim() !== '',
          depth: this.depth(t.id),
          createdMs: stampMs(row.fields['list_id']?.stamp),
          completedMs: t.completed ? stampMs(row.fields['completed']?.stamp) : 0,
        });
      }
    }
    return { lists, tasks, reminders: this.rowsOfType(TYPE_REMINDER), rowCounts, rowBytes, listBytes, pending: this.outbox.length };
  }

  private rowsOfType(type: string): number {
    let n = 0;
    for (const r of this.rows.values()) if (r.type === type && !val(r, 'deleted', false)) n++;
    return n;
  }

  /** Per-list counts, computed from local data so they are right offline. */
  stats(listId: string, today: string): ListStats {
    const tree = this.tree(listId);
    const live = [...tree.byId.values()].filter((t) => tree.visible.get(t.id));
    const top = live.filter((t) => t.parentId === null);
    const subs = live.filter((t) => t.parentId !== null); // at every level, not only the first
    const done = top.filter((t) => t.completed).length;
    return {
      tasks: top.length,
      tasksDone: done,
      tasksLeft: top.length - done,
      subtasks: subs.length,
      subtasksDone: subs.filter((t) => t.completed).length,
      overdue: live.filter((t) => !t.completed && t.due !== null && t.due < today).length,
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
      const item: OutboxItem = { seq: this.nextKey(), listId, change: ch };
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
    if (!this.canEdit(listId)) throw new Error(this.role(listId) === 'helper' ? 'a helper can tick tasks off, assign them and change dates and notes, not this' : 'this list is read-only for you');
  }

  /** For what a helper may do as well as an editor: ticking, dates, notes, giving a task to someone. */
  private requireWork(listId: string): void {
    if (!this.canWork(listId)) throw new Error('this list is read-only for you');
  }

  /** For changing particular fields of a task: an editor may change any, a helper only HELPER_TASK_FIELDS. */
  private requireFields(listId: string, fields: string[]): void {
    if (this.role(listId) === 'helper' && fields.every((f) => HELPER_TASK_FIELDS.has(f))) return;
    this.requireEditable(listId);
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
    this.commit([this.mk(TYPE_LIST, listId, [['deleted', true], ['trashed', true]])], listId);
  }

  restoreList(listId: string): void {
    if (this.role(listId) !== 'owner') throw new Error('only the owner can restore a list');
    this.commit([this.mk(TYPE_LIST, listId, [['deleted', false], ['trashed', false]])], listId);
  }

  /**
   * What is in the Trash: the tasks and lists people deleted (with Delete, Clear done or Delete list) in the last
   * TRASH_DAYS, newest first. A task whose parent or list is deleted is not listed on its own (bringing the parent
   * back brings it); only what this person could bring back is listed: tasks in lists they can edit, and their own lists.
   */
  trash(nowMs: number): TrashItem[] {
    const cutoff = nowMs - TRASH_DAYS * 86_400_000;
    const out: TrashItem[] = [];
    const mine = (r: Row): { atMs: number; by: string } | null => {
      const d = r.fields['deleted'];
      if (!d || d.value !== true || r.fields['trashed']?.value !== true) return null;
      const atMs = stampMs(d.stamp);
      return atMs >= cutoff ? { atMs, by: this.personName(d.by) } : null;
    };
    for (const r of this.rows.values()) {
      if (r.type === TYPE_LIST) {
        const m = mine(r);
        const name = val<string>(r, 'name', '');
        if (!m || !name || this.role(r.id) !== 'owner') continue;
        out.push({ kind: 'list', id: r.id, title: name, listId: r.id, listName: name, deletedMs: m.atMs, by: m.by, subtasks: this.allTasks(r.id).filter((t) => !t.deleted).length });
      } else if (r.type === TYPE_TASK) {
        const m = mine(r);
        const t = m ? this.toTask(r) : null;
        if (!m || !t || !t.title || !t.listId || !this.canEdit(t.listId)) continue;
        const list = this.rows.get(key(TYPE_LIST, t.listId));
        if (!list || val(list, 'deleted', false)) continue;
        let blocked = false;
        for (let p = t.parentId; p !== null && !blocked; ) {
          const up = this.task(p);
          if (!up || up.deleted) blocked = true;
          else p = up.parentId;
        }
        if (blocked) continue;
        out.push({ kind: 'task', id: t.id, title: t.title, listId: t.listId, listName: this.listName(t.listId), deletedMs: m.atMs, by: m.by, subtasks: this.descendants(t.id).length });
      }
    }
    return out.sort((a, b) => b.deletedMs - a.deletedMs || a.id.localeCompare(b.id));
  }

  /** Bring something back from the Trash, with an undo that puts it back. */
  restoreFromTrash(item: TrashItem): { undo: () => void } {
    if (item.kind === 'list') {
      this.restoreList(item.id);
      return { undo: () => this.deleteList(item.id) };
    }
    // Something open coming back under a task that was finished since: that task is no longer finished.
    const t = this.task(item.id);
    const reopened: string[] = [];
    if (t && t.parentId !== null && (!t.completed || this.descendants(t.id).some((d) => !d.completed))) {
      for (let cur = this.task(t.parentId); cur && !cur.deleted; cur = cur.parentId === null ? undefined : this.task(cur.parentId)) {
        if (cur.completed) reopened.push(cur.id);
      }
      for (const id of reopened) this.edit(id, [['completed', false]]);
    }
    this.restoreTask(item.id);
    return {
      undo: () => {
        this.deleteTask(item.id);
        for (const id of reopened) this.edit(id, [['completed', true]]);
      },
    };
  }

  /** The position key that places something at `idx` among siblings (excluding `exclude`). */
  private positionAt(listId: string, parent: string | null, idx: number, exclude?: string): string | null {
    const sib = this.byPosition(listId, parent).filter((t) => t.id !== exclude);
    const i = idx < 0 || idx > sib.length ? sib.length : idx;
    try {
      if (i === 0 && sib.length > 0) return frac.before(sib[0].position); // the top: the slow-growing way (see before)
      return frac.between(i > 0 ? sib[i - 1].position : '', i < sib.length ? sib[i].position : '');
    } catch {
      return null; // equal neighbours (two devices inserted into the same gap): no room here
    }
  }

  isTaskPinned(taskId: string): boolean {
    const t = this.task(taskId);
    return !!t && this.prefs(t.listId).pins.includes(taskId);
  }

  /** Keep a task as a shortcut, or stop. This person's own, and anyone who can see the list may. */
  setTaskPinned(taskId: string, on: boolean): void {
    const t = this.task(taskId);
    if (!t || t.deleted) throw new Error('that task is not available');
    // Shortcuts to things that are gone are dropped as the list of them is rewritten.
    const kept = this.prefs(t.listId).pins.filter((id) => id !== taskId && this.task(id) && !this.task(id)!.deleted);
    if (on && kept.length >= MAX_PINS) throw new Error(`a list can have at most ${MAX_PINS} shortcuts`);
    this.setPrefs(t.listId, { pins: on ? [...kept, taskId] : kept });
  }

  /** This person's shortcuts across the lists that are not archived, with how far along each is. */
  pinnedTasks(): { id: string; listId: string; title: string; listName: string; icon: string; done: number; total: number }[] {
    return this.listIds().flatMap((listId) => {
      const prefs = this.prefs(listId);
      if (prefs.archived) return [];
      return prefs.pins.flatMap((id) => {
        const t = this.task(id);
        if (!t || t.deleted || t.listId !== listId || !this.isVisible(id)) return [];
        return [{ id, listId, title: t.title, listName: this.listName(listId), icon: prefs.icon, ...this.progress(id) }];
      });
    });
  }

  /**
   * A new list of the same things, ready to use: names, notes, links, stars and how they nest, all unticked, without
   * dates, repeats, reminders or who they were given to. The list is the person's own, whoever's the original is.
   */
  duplicateList(listId: string, name: string): string {
    if (!this.lists.has(listId)) throw new Error('unknown list');
    const look = this.prefs(listId);
    const made = this.createList(name);
    if (look.color || look.icon) this.setPrefs(made, { color: look.color, icon: look.icon });
    // The same categories, in the same order, and each task in its own.
    // (Two devices can each make a category of the same name; the copy keeps one, which both map to, rather than failing halfway.)
    const cats = new Map<string, string>();
    const byName = new Map<string, string>();
    for (const c of this.categories(listId)) {
      const same = byName.get(c.name.trim().toLowerCase());
      if (same) {
        cats.set(c.id, same);
        continue;
      }
      const id = this.createCategory(made, c.name, c.color);
      cats.set(c.id, id);
      byName.set(c.name.trim().toLowerCase(), id);
    }
    const copy = (from: string | null, to: string | null): void => {
      for (const t of this.tasks(listId, from, 'manual')) {
        const id = this.addTask(made, t.title, { parent: to, index: -1, url: t.url, description: t.description });
        if (!id) continue;
        if (t.important) this.setImportant(id, true);
        if (t.onTop) this.setOnTop(id, true);
        const own = this.categoryOf(t);
        if (own) this.setCategory([id], cats.get(own.id)!);
        copy(t.id, id);
      }
    };
    copy(null, null);
    return made;
  }

  /** A task in the list that already holds this link (ignoring the #fragment), if any: saving a link twice does nothing. */
  taskWithUrl(listId: string, url: string): Task | undefined {
    const want = linkKey(url);
    return this.allTasks(listId).find((t) => !t.deleted && t.url !== null && linkKey(t.url) === want);
  }

  /**
   * Untick `parentId` and every ticked task above it: something new and open has appeared under it. It goes all the
   * way up, past a parent that is already open, because older data can have a ticked grandparent over an open parent.
   */
  private reopenAbove(parentId: string | null): void {
    let cur = parentId === null ? undefined : this.task(parentId);
    while (cur && !cur.deleted) {
      if (cur.completed) this.edit(cur.id, [['completed', false]]);
      cur = cur.parentId === null ? undefined : this.task(cur.parentId);
    }
  }

  addTask(listId: string, title: string, opts: { parent?: string | null; index?: number; url?: string | null; description?: string; due?: string | null; repeat?: TaskRepeat; repeatEvery?: number; repeatDays?: number[]; repeatUntil?: string | null; assignee?: string } = {}): string | null {
    this.requireEditable(listId);
    const parent = opts.parent ?? null;
    if (parent !== null) {
      if (!this.task(parent)) throw new Error('unknown task');
      if (this.depth(parent) + 1 > MAX_TASK_DEPTH) throw new Error(`tasks can be nested at most ${MAX_TASK_DEPTH} levels deep`);
    }
    // New things go on top, at every level (the same as by voice and from a shared link).
    const pos = this.positionAt(listId, parent, opts.index ?? 0);
    if (pos === null) return null;
    const id = crypto.randomUUID();
    this.reopenAbove(parent); // a ticked task that gets a new open subtask is no longer finished
    const extra: [string, unknown][] = [];
    if (opts.url) extra.push(['url', opts.url]);
    if (opts.description) extra.push(['description', opts.description]);
    if (opts.due) extra.push(['due_date', opts.due]);
    if (opts.assignee && this.assignable(listId).some((p) => p.userId === opts.assignee)) extra.push(['assignee', opts.assignee]);
    if (opts.repeat) {
      extra.push(['repeat', opts.repeat], ['repeat_every', opts.repeatEvery ?? 1]);
      if (opts.repeatDays?.length) extra.push(['repeat_days', opts.repeatDays]);
      if (opts.repeatUntil) extra.push(['repeat_until', opts.repeatUntil]);
    }
    this.commit(
      [this.mk(TYPE_TASK, id, [['list_id', listId], ['parent_id', parent], ['title', title], ['position', pos], ...extra])],
      listId,
    );
    return id;
  }

  /**
   * Add several tasks (or subtasks, with `parent`) as a block at the top (or, with `bottom`, the end), in the order given. Returns the ids created,
   * in that order; any that could not be placed are skipped.
   */
  addMany(listId: string, titles: string[], opts: { parent?: string | null; assignee?: string; bottom?: boolean } = {}): string[] {
    const parent = opts.parent ?? null;
    // On top, each new task goes above the last, so they are added last-first to leave the block in the order given.
    // At the bottom each goes after the last, so the order given is the order to add them in.
    const ids: string[] = [];
    for (const t of opts.bottom ? titles : [...titles].reverse()) {
      const id = this.addTask(listId, t, { parent, assignee: opts.assignee, ...(opts.bottom ? { index: -1 } : {}) });
      if (id) ids.push(id);
    }
    return opts.bottom ? ids : ids.reverse();
  }

  /**
   * Add an outline (see lib/outline.ts) as a block at the top of a list, or at the top of a task's subtasks when `under` is given
   * (the task the person is looking inside), in its own order: each task with everything
   * nested under it, and which are already done. Returns every id created, at every level, so the whole import can be undone at once.
   */
  addOutline(listId: string, nodes: OutlineNode[], under: string | null = null, assignee?: string): string[] {
    this.requireEditable(listId);
    if (under !== null) {
      const p = this.task(under);
      if (!p || p.deleted || p.listId !== listId) throw new Error('that task is not available');
    }
    const ids: string[] = [];
    const add = (node: OutlineNode, parent: string | null): void => {
      const id = this.addTask(listId, node.title, { parent, assignee, url: node.url });
      if (!id) return; // could not be placed: what hangs below it cannot be either
      ids.push(id);
      for (const child of [...node.children].reverse()) add(child, id); // last first, as below
      if (node.done) this.setCompleted(id, true); // after its children: adding one under a ticked task would reopen it
    };
    for (const node of [...nodes].reverse()) add(node, under); // each goes on top, so last first keeps their order
    return ids;
  }

  /**
   * Delete several tasks at once (soft delete); returns an undo. They go to the Trash, unless `trash` is false: that is
   * for taking back what the app itself just added (Undo of an import), which was never anyone's to restore.
   */
  deleteMany(ids: string[], trash = true): Undo {
    const live = ids.filter((id) => this.task(id));
    if (live.length === 0) return Object.assign(() => {}, { also: [] });
    const listId = this.task(live[0])!.listId;
    this.requireEditable(listId);
    const parents = live.map((id) => this.task(id)!.parentId);
    this.commit(live.map((id) => this.mk(TYPE_TASK, id, trash ? [['deleted', true], ['trashed', true]] : [['deleted', true]])), listId);
    const finished = this.finishEmptied(parents);
    return Object.assign(
      () => {
        finished.undo();
        const back = live.filter((id) => this.task(id)).map((id) => this.mk(TYPE_TASK, id, trash ? [['deleted', false], ['trashed', false]] : [['deleted', false]]));
        if (back.length) this.commit(back, listId);
      },
      { also: finished.also },
    );
  }

  /**
   * Something has just left from under these tasks (deleted or moved away), or everything under them was checked at
   * once. A task whose subtasks are now all done is done itself, and so on up, the same rule as ticking the last one.
   * One with nothing left under it stays open, and so does a repeating one: only a tick moves it to its next date.
   */
  finishEmptied(parents: (string | null)[]): { also: string[]; undo: () => void } {
    const done: string[] = [];
    const also: string[] = [];
    for (const start of parents) {
      let cur = start === null ? undefined : this.task(start);
      while (cur && !cur.deleted) {
        if (!cur.completed) {
          const kids = this.tasks(cur.listId, cur.id);
          if (cur.repeat || kids.length === 0 || kids.some((k) => !k.completed)) break;
          this.edit(cur.id, [['completed', true]]);
          done.push(cur.id);
          also.push(cur.title);
        }
        cur = cur.parentId === null ? undefined : this.task(cur.parentId);
      }
    }
    return {
      also,
      undo: () => {
        for (const id of done) if (this.task(id)) this.edit(id, [['completed', false]]);
      },
    };
  }

  /** Whether anything under a task is still to do. Such a task is finished by finishing that, so it has no checkbox. */
  hasOpenBelow(id: string): boolean {
    const p = this.progress(id);
    return p.done < p.total;
  }

  /**
   * Lists a task could be moved to: visible lists the person can edit, other than the one it is in, or including it
   * when `withCurrent` (moving to a place in the list it is already in is moving it under another task, or up a level).
   */
  moveTargets(fromListId: string, withCurrent = false): string[] {
    return this.listIds().filter((id) => (withCurrent || id !== fromListId) && this.canEdit(id));
  }

  /**
   * Move a task from the list itself, with everything nested under it and this person's own reminders on
   * all of it, to another list. A task's list is fixed at creation, so this makes the
   * copy in the new list first and then removes the original; nothing is lost if
   * it is interrupted between the two. The copy is a new task (it reads as added
   * now) and other people's reminders on the old one do not come along. Any task can go, a subtask included. Given its own list it
   * is moved under `toParent` (or to the top level) as `moveUnder` does. It
   * lands at the top of the other list, or at the top of the subtasks of `toParent` (a task in that list) when given.
   * Returns the new task's id and an undo.
   */
  moveTask(taskId: string, toListId: string, toParent: string | null = null, finish = true): { id: string; undo: () => void; also: string[] } {
    const src = this.task(taskId);
    if (!src || src.deleted) throw new Error('unknown task');
    if (src.listId === toListId) return this.moveUnder(taskId, toParent, finish); // the same list: only the place within it changes
    this.requireEditable(src.listId);
    this.requireEditable(toListId);
    if (!this.listIds().includes(toListId)) throw new Error('that list is not available');
    if (toParent !== null) {
      const p = this.task(toParent);
      if (!p || p.deleted || p.listId !== toListId) throw new Error('that task is not available');
      if (this.depth(toParent) + 1 + this.height(taskId) > MAX_TASK_DEPTH) throw new Error(`tasks can be nested at most ${MAX_TASK_DEPTH} levels deep`);
    }
    return this.relocate(src, toListId, toParent, 'move', finish);
  }

  /** How many levels the task's own branch has below it (0 for a task with nothing under it). */
  private height(taskId: string): number {
    const base = this.depth(taskId);
    return this.descendants(taskId).reduce((m, d) => Math.max(m, this.depth(d.id) - base), 0);
  }

  /**
   * The tasks in a list a task could be moved under: not itself or anything beneath it, not where it already is, and
   * only places that leave room for its own branch within the nesting limit. Parents come before their children.
   */
  moveUnderTargets(taskId: string): Task[] {
    const t = this.task(taskId);
    if (!t) return [];
    return this.placesFor(taskId, t.listId);
  }

  /**
   * The tasks in another list a task could be moved under (any level, parents first), leaving room for its own
   * branch. Used after picking the list: the person may put it under one of these or at the top.
   */
  moveToListTargets(taskId: string, listId: string, withCurrent = false): Task[] {
    return this.placesFor(taskId, listId, withCurrent);
  }

  private placesFor(taskId: string, listId: string, withCurrent = false): Task[] {
    const t = this.task(taskId);
    if (!t) return [];
    const same = t.listId === listId;
    const below = new Set([t.id, ...this.descendants(taskId).map((d) => d.id)]);
    const room = MAX_TASK_DEPTH - this.height(taskId);
    const out: Task[] = [];
    const walk = (parent: string | null): void => {
      for (const c of this.tasks(listId, parent, 'manual')) {
        if (below.has(c.id)) continue;
        if (this.depth(c.id) < room && (withCurrent || !(same && c.id === t.parentId))) out.push(c);
        walk(c.id);
      }
    };
    walk(null);
    return out;
  }

  /**
   * Put a task (with everything under it) under another task in the same list, or back at the top level with
   * `null`. A task's parent is fixed at creation, so like a move between lists this copies the branch to its new
   * place and removes the original, with an undo. Refuses a place inside its own branch, or one too deep.
   */
  moveUnder(taskId: string, newParent: string | null, finish = true): { id: string; undo: () => void; also: string[] } {
    const src = this.task(taskId);
    if (!src || src.deleted) throw new Error('unknown task');
    this.requireEditable(src.listId);
    if (newParent === src.parentId) throw new Error('it is already there');
    if (newParent !== null) {
      const p = this.task(newParent);
      if (!p || p.deleted || p.listId !== src.listId) throw new Error('that task is not available');
      if (newParent === src.id || this.descendants(taskId).some((d) => d.id === newParent)) throw new Error('a task cannot go under itself');
      if (this.depth(newParent) + 1 + this.height(taskId) > MAX_TASK_DEPTH) throw new Error(`tasks can be nested at most ${MAX_TASK_DEPTH} levels deep`);
    }
    return this.relocate(src, src.listId, newParent, 'move', finish);
  }

  /** A second copy of a task, with everything under it (all unticked), right after the original. */
  duplicate(taskId: string): { id: string; undo: () => void } {
    const src = this.task(taskId);
    if (!src || src.deleted) throw new Error('unknown task');
    this.requireEditable(src.listId);
    return this.relocate(src, src.listId, src.parentId, 'copy');
  }

  /**
   * The one routine behind moving to another list, moving under another task, and duplicating: it writes a copy of
   * the task and everything under it at the new place. A 'move' then removes the original (and carries this person's
   * own reminders over); a 'copy' leaves it, unticked and without reminders, right after the original.
   */
  private relocate(src: Task, toListId: string, toParent: string | null, mode: 'move' | 'copy', finish = true): { id: string; undo: () => void; also: string[] } {
    const subs = this.descendants(src.id); // every level, parents first
    const oldIds = [src.id, ...subs.map((t) => t.id)];
    const creates: Change[] = [];
    const idMap = new Map<string, string>();
    const canAssign = new Set(this.assignable(toListId).map((p) => p.userId));
    const keptAssignee = new Map<string, string>(); // new task id -> who it is still given to
    const copy = (t: Task, parent: string | null, position: string): string => {
      const id = crypto.randomUUID();
      idMap.set(t.id, id);
      const kv: [string, unknown][] = [['list_id', toListId], ['parent_id', parent], ['title', t.title], ['position', position]];
      if (t.description) kv.push(['description', t.description]);
      if (t.completed && mode === 'move') kv.push(['completed', true]);
      if (t.due) kv.push(['due_date', t.due]);
      // Everything about the task has to come along: it is a copy into the other place, not a move of the row.
      // Which task it was, so the server's history of it carries on. A duplicate is a new task.
      if (mode === 'move') kv.push(['moved_from', t.id]);
      if (t.url) kv.push(['url', t.url]);
      if (t.important) kv.push(['important', true]);
      if (t.onTop) kv.push(['on_top', true]);
      // Its category comes along when the other place has one of the same name (a move within the list always does).
      const cat = this.categoryFor(t, toListId);
      if (cat) kv.push(['category_id', cat]);
      if (t.repeat) {
        kv.push(['repeat', t.repeat], ['repeat_every', t.repeatEvery]);
        if (t.repeatDays.length) kv.push(['repeat_days', t.repeatDays]);
        if (t.repeatUntil) kv.push(['repeat_until', t.repeatUntil]);
      }
      if (t.lastDone) kv.push(['last_done', t.lastDone]);
      // Assigned to someone only if they can work on the list it is going to.
      if (t.assignee && canAssign.has(t.assignee)) {
        kv.push(['assignee', t.assignee]);
        keptAssignee.set(id, t.assignee);
      }
      creates.push(this.mk(TYPE_TASK, id, kv));
      return id;
    };
    let index = 0; // the top of where it is going...
    if (mode === 'copy') index = this.byPosition(src.listId, src.parentId).findIndex((t) => t.id === src.id) + 1; // ...or right after the original
    const pos = this.positionAt(toListId, toParent, index);
    if (pos === null) throw new Error("Couldn't place the task there; try again.");
    const newId = copy(src, toParent, pos);
    for (const t of subs) copy(t, idMap.get(t.parentId!)!, t.position); // a parent is always copied before its children

    // This person's own reminders come along on a move (what is left to fire, not what was acknowledged).
    const oldReminders: string[] = [];
    const newReminders: string[] = [];
    if (mode === 'move') {
      for (const old of oldIds) {
        // Their own, and the ones they made for someone else (which stay for that person if they still have the task).
        for (const r of this.reminderRows(old).filter((x) => x.fromUser === null)) {
          oldReminders.push(r.id);
          if (!r.onDue && (!r.at || (r.ackedFor === r.at && !r.repeat))) continue; // nothing left to fire
          const id = crypto.randomUUID();
          newReminders.push(id);
          const kv: [string, unknown][] = [['task_id', idMap.get(old)!], ['remind_at', r.at]];
          if (r.onDue) kv.push(['on_due', r.onDue], ['tz', localZone()]);
          if (r.repeat) kv.push(['repeat', r.repeat], ['tz', r.tz], ['tz_mode', r.tzMode]);
          if (r.days.length) kv.push(['repeat_days', r.days]);
          if (r.forUser) {
            const dest = keptAssignee.get(idMap.get(old)!) ?? null;
            const fu = r.forUser === this.userId ? (dest && dest !== this.userId ? dest : this.reminderTarget(toListId, dest, null)) : dest === r.forUser ? r.forUser : null;
            if (fu) kv.push(['for_user', fu]);
          }
          const row = this.rows.get(key(TYPE_REMINDER, r.id));
          const wall = val<string>(row, 'wall', '');
          if (wall) kv.push(['wall', wall]);
          creates.push(this.mk(TYPE_REMINDER, id, kv));
        }
      }
    }

    // The files come along (a move or a copy): the same file again under the new task, which costs the server nothing
    // new because files are kept by their content. On a move the old ones go with the old task.
    const oldFiles: string[] = [];
    const newFiles: string[] = [];
    for (const old of oldIds) {
      for (const f of this.attachments(old)) {
        oldFiles.push(f.id);
        const id = crypto.randomUUID();
        newFiles.push(id);
        const kv: [string, unknown][] = [['list_id', toListId], ['task_id', idMap.get(old)!], ['sha256', f.sha], ['size', f.size], ['mime', f.mime], ['added_at', f.addedAt], ['name', f.name]];
        if (f.hasThumb) kv.push(['has_thumb', true]);
        if (f.rotation) kv.push(['rotation', f.rotation]);
        creates.push(this.mk(TYPE_ATTACHMENT, id, kv));
      }
    }

    // Files still waiting to upload follow a move to the new task (a copy leaves them on the original), or the old task
    // being deleted would throw them away at the next sync.
    const followed: [string, string][] = [];
    if (mode === 'move') for (const old of oldIds) if (this.pendingFiles(old).length) followed.push([old, idMap.get(old)!]);
    for (const [from, to] of followed) this.repointPending(from, to, toListId);

    // Something open now sits under a ticked task (or a copy, which is always unticked): it is no longer finished.
    const reopened: string[] = [];
    if (toParent !== null && (mode === 'copy' || [src, ...subs].some((t) => !t.completed))) {
      for (let cur = this.task(toParent); cur && !cur.deleted; cur = cur.parentId === null ? undefined : this.task(cur.parentId)) {
        if (cur.completed) reopened.push(cur.id);
      }
      for (const id of reopened) this.edit(id, [['completed', false]]);
    }

    this.commit(creates, toListId);
    if (mode === 'move') {
      this.commit(
        [...oldIds.map((id) => this.mk(TYPE_TASK, id, [['deleted', true]])), ...oldReminders.map((id) => this.mk(TYPE_REMINDER, id, [['deleted', true]])), ...oldFiles.map((id) => this.mk(TYPE_ATTACHMENT, id, [['deleted', true]]))],
        src.listId,
      );
    }
    // Moving several at once passes finish = false and looks once, at the end: halfway through is not what it leaves.
    const finished = this.finishEmptied(mode === 'move' && finish ? [src.parentId] : []);

    const undo = () => {
      finished.undo();
      for (const [from, to] of followed) this.repointPending(to, from, src.listId);
      const newTaskIds = [...idMap.values()];
      this.commit([...newTaskIds.map((id) => this.mk(TYPE_TASK, id, [['deleted', true]])), ...newReminders.map((id) => this.mk(TYPE_REMINDER, id, [['deleted', true]])), ...newFiles.map((id) => this.mk(TYPE_ATTACHMENT, id, [['deleted', true]]))], toListId);
      if (mode === 'move') {
        this.commit([...oldIds.map((id) => this.mk(TYPE_TASK, id, [['deleted', false]])), ...oldReminders.map((id) => this.mk(TYPE_REMINDER, id, [['deleted', false]])), ...oldFiles.map((id) => this.mk(TYPE_ATTACHMENT, id, [['deleted', false]]))], src.listId);
      }
      for (const id of reopened) this.edit(id, [['completed', true]]); // and what was finished is finished again
    };
    return { id: newId, undo, also: finished.also };
  }

  /** The finished top-level tasks of a list that "Clear finished" would remove. */
  finishedCount(listId: string, parent: string | null = null): number {
    return this.tasks(listId, parent, 'manual').filter((t) => t.completed).length;
  }

  /**
   * Remove every finished task at one level of a list (the top, or the subtasks of `parent`); what is under them goes
   * with them. Returns how many, and an undo that brings them back.
   */
  clearFinished(listId: string, parent: string | null = null, only?: string[]): { count: number; undo: () => void } {
    this.requireEditable(listId);
    const ids = this.tasks(listId, parent, 'manual').filter((t) => t.completed && (!only || only.includes(t.id))).map((t) => t.id);
    return { count: ids.length, undo: this.deleteMany(ids) };
  }

  /**
   * Untick every finished task and subtask in a list (or, with `parent`, in that task and under it): a shopping list is
   * ready to use again. Returns how many were unticked (`reopened` names the finished tasks above `parent` that had
   * to be reopened too), and an undo.
   */
  uncheckAll(listId: string, parent: string | null = null): { count: number; reopened: string[]; undo: () => void } {
    this.requireWork(listId);
    let ids: string[];
    if (parent) {
      const p = this.task(parent);
      ids = [...(p ? [p] : []), ...this.descendants(parent)].filter((t) => t.completed).map((t) => t.id);
    } else {
      const tree = this.tree(listId);
      ids = [...tree.byId.values()].filter((t) => t.completed && tree.visible.get(t.id)).map((t) => t.id);
    }
    if (ids.length === 0) return { count: 0, reopened: [], undo: () => {} };
    // Something under a finished task is open again, so that task is not finished, and so on up.
    const above = parent ? this.ancestors(parent).filter((a) => a.completed) : [];
    const all = [...ids, ...above.map((a) => a.id)];
    this.commit(all.map((id) => this.mk(TYPE_TASK, id, [['completed', false]])), listId);
    return {
      count: ids.length,
      reopened: above.map((a) => a.title),
      undo: () => {
        const back = all.filter((id) => this.task(id)).map((id) => this.mk(TYPE_TASK, id, [['completed', true]]));
        if (back.length) this.commit(back, listId);
      },
    };
  }

  /** Whether some finished task at this level has an unfinished one after it, so moving them down would change something. */
  hasDoneAbove(listId: string, parent: string | null = null): boolean {
    const done = this.tasks(listId, parent, 'manual').map((t) => t.completed);
    return done.lastIndexOf(false) > done.indexOf(true) && done.indexOf(true) !== -1;
  }

  /**
   * Put the finished tasks of one level after the unfinished ones, keeping their order among themselves. Finished
   * tasks otherwise stay exactly where they were ticked, so this is the explicit way to tidy a list. Returns how many
   * moved, and an undo that puts each back.
   */
  moveDoneToBottom(listId: string, parent: string | null = null): { count: number; undo: () => void } {
    this.requireEditable(listId);
    const sib = this.tasks(listId, parent, 'manual');
    const lastOpen = sib.map((t) => t.completed).lastIndexOf(false);
    const stray = sib.filter((t, i) => t.completed && i < lastOpen);
    const moved: { id: string; was: string }[] = [];
    for (const t of stray) {
      const pos = this.positionAt(listId, parent, -1, t.id); // the end, after what has already been moved
      if (pos === null) break; // no room between equal neighbours: leave the rest
      this.edit(t.id, [['position', pos]]);
      moved.push({ id: t.id, was: t.position });
    }
    return {
      count: moved.length,
      undo: () => {
        for (const m of moved) if (this.task(m.id)) this.edit(m.id, [['position', m.was]]);
      },
    };
  }

  private edit(taskId: string, kv: [string, unknown][]): void {
    const t = this.task(taskId);
    if (!t) throw new Error('unknown task');
    this.requireFields(t.listId, kv.map(([f]) => f));
    this.commit([this.mk(TYPE_TASK, taskId, kv)], t.listId);
  }

  setTitle = (id: string, title: string) => this.edit(id, [['title', title]]);
  setDescription = (id: string, d: string) => this.edit(id, [['description', d]]);
  setCompleted = (id: string, done: boolean) => this.edit(id, [['completed', done]]);
  /** Set how a task repeats (repeat '' stops it). Repeating needs a date to count from, so one is given if missing. */
  setRepeat(id: string, repeat: TaskRepeat, every = 1, days: number[] = [], today?: string): void {
    const t = this.task(id);
    if (!t) throw new Error('unknown task');
    const kv: [string, unknown][] = [['repeat', repeat], ['repeat_every', repeat ? every : 1], ['repeat_days', repeat === 'weekly' || repeat === 'monthly' ? days : []]];
    if (!repeat && t.repeatUntil) kv.push(['repeat_until', null]); // no repeat, nothing to end
    if (repeat && !t.due && today) {
      kv.push(['due_date', today]);
      this.requireEditable(t.listId);
      this.commit([this.mk(TYPE_TASK, id, kv), ...this.dueFits(id, today).map((f) => this.mk(TYPE_REMINDER, f.id, [['remind_at', f.now]]))], t.listId);
      return;
    }
    this.edit(id, kv);
  }

  /** Set the last day a repeating task may fall on, or null for never. After it, completing the task finishes it. */
  setRepeatUntil = (id: string, until: string | null) => this.edit(id, [['repeat_until', until]]);

  /** Tick or untick exactly this task (see `complete` for what the person-facing action also does). */
  private completeOne(id: string, done: boolean, today: string): { next: string | null; undo: () => void; moved: number; ended: boolean } {
    const t = this.task(id);
    if (!t) throw new Error('unknown task');
    const next = done && !t.completed && t.repeat ? nextDueUntil(t.due ?? '', t.repeat, t.repeatEvery, t.repeatDays, t.repeatUntil, today) : null;
    if (next === null) {
      this.edit(id, [['completed', done]]);
      // A repeating task whose end date has passed is finished for good, which is worth saying.
      const ended = done && !t.completed && !!t.repeat;
      return { next: null, undo: () => this.edit(id, [['completed', !done]]), moved: 0, ended };
    }
    this.requireWork(t.listId);
    const subs = this.descendants(id).filter((s) => s.completed);
    // This person's reminders were for the occurrence just finished. The task stays open, so left alone they would
    // still fire for it. Ones set for "the due day" follow the new date; other one-off ones are carried on by as many
    // days as the due date moved (a repeating reminder keeps its own schedule).
    const was = t.due || today;
    const shift = Math.round((Date.parse(`${next}T00:00:00Z`) - Date.parse(`${was}T00:00:00Z`)) / 86_400_000);
    const plain = shift > 0 ? this.reminderEntries(id).filter((r) => r.at && r.repeat === '' && !r.onDue && !Number.isNaN(r.atMs)) : [];
    const later = (iso: string): string => {
      const d = new Date(iso);
      d.setDate(d.getDate() + shift); // calendar days in the device's zone, so 7 pm stays 7 pm across a clock change
      return d.toISOString().replace(/\.\d{3}Z$/, 'Z'); // the same shape every other reminder time is stored in
    };
    const fits = this.dueFits(id, next);
    this.commit(
      [
        this.mk(TYPE_TASK, id, [['due_date', next], ['last_done', today], ['completed', false]]),
        ...subs.map((s) => this.mk(TYPE_TASK, s.id, [['completed', false]])),
        ...plain.map((r) => this.mk(TYPE_REMINDER, r.id, [['remind_at', later(r.at!)]])),
        ...fits.map((f) => this.mk(TYPE_REMINDER, f.id, [['remind_at', f.now]])),
      ],
      t.listId,
    );
    return {
      next,
      ended: false,
      moved: plain.length + fits.length,
      undo: () => {
        if (!this.task(id)) return;
        this.commit(
          [
            this.mk(TYPE_TASK, id, [['due_date', t.due], ['last_done', t.lastDone]]),
            ...subs.filter((s) => this.task(s.id)).map((s) => this.mk(TYPE_TASK, s.id, [['completed', true]])),
            ...plain.map((r) => this.mk(TYPE_REMINDER, r.id, [['remind_at', r.at]])),
            ...fits.map((f) => this.mk(TYPE_REMINDER, f.id, [['remind_at', f.was]])),
          ],
          t.listId,
        );
      },
    };
  }

  /**
   * Tick or untick a task. Ticking a repeating task does not finish it: it moves to its next due date, its subtasks
   * are unticked ready for next time, and the day is remembered.
   *
   * Parents and subtasks stay in step. Ticking a task ticks everything open under it, and unticking it unticks
   * everything under it (`subsTicked` / `subsUnticked` count them). Going the other way, ticking the last open
   * subtask ticks the task it belongs to (and so on up the levels, a repeating parent moving to its next date
   * instead), and unticking a subtask reopens a parent that was ticked. `also` names the parents that were ticked,
   * `reopened` those that were reopened, so the app can say so; `undo` puts everything back.
   */
  complete(id: string, done: boolean, today: string): { next: string | null; ended: boolean; undo: () => void; also: string[]; reopened: string[]; subsTicked: number; subsUnticked: number; remindersMoved: number } {
    const first = this.completeOne(id, done, today);
    let remindersMoved = first.moved;
    const undos = [first.undo];
    const also: string[] = [];
    const reopened: string[] = [];
    let subsTicked = 0;
    let subsUnticked = 0;
    // Down: what is under the task follows it (a repeating task already unticked its subtasks for the next round).
    if (first.next === null) {
      const below = this.descendants(id).filter((s) => s.completed !== done);
      if (below.length > 0) {
        const listId = this.task(id)!.listId;
        this.commit(below.map((s) => this.mk(TYPE_TASK, s.id, [['completed', done]])), listId);
        undos.push(() => {
          const back = below.filter((s) => this.task(s.id)).map((s) => this.mk(TYPE_TASK, s.id, [['completed', !done]]));
          if (back.length) this.commit(back, listId);
        });
        if (done) subsTicked = below.length;
        else subsUnticked = below.length;
      }
    }
    let cur = this.task(id);
    if (done && first.next === null) {
      while (cur && cur.parentId !== null) {
        const parent = this.task(cur.parentId);
        if (!parent || parent.deleted) break;
        if (!parent.completed) {
          if (this.tasks(parent.listId, parent.id).some((k) => !k.completed)) break; // something under it is still open
          const r = this.completeOne(parent.id, true, today);
          undos.push(r.undo);
          remindersMoved += r.moved;
          also.push(parent.title);
          if (r.next !== null) break; // a repeating parent moved on instead of finishing: nothing above it changes
        }
        cur = this.task(parent.id); // an already-ticked parent is fine as it is, but the task above it may now be finished
      }
    } else if (!done) {
      while (cur && cur.parentId !== null) {
        const parent = this.task(cur.parentId);
        if (!parent || parent.deleted) break;
        if (parent.completed) {
          const r = this.completeOne(parent.id, false, today);
          undos.push(r.undo);
          reopened.push(parent.title);
        }
        cur = parent; // keep going past an open parent: a ticked grandparent over it is still wrong
      }
    }
    return { next: first.next, ended: first.ended, also, reopened, subsTicked, subsUnticked, remindersMoved, undo: () => [...undos].reverse().forEach((u) => u()) };
  }

  /** The people a task in this list can be given to (the owner, editors and helpers), me first; empty on a list that is not shared. */
  assignable(listId: string): { userId: string; name: string }[] {
    const info = this.lists.get(listId);
    if (!info || (info.members.length === 0 && info.role === 'owner')) return [];
    const people = [info.owner, ...info.members.filter((m) => m.role === 'editor' || m.role === 'helper')];
    const out = people.map((m) => ({ userId: m.userId, name: this.personLabel(m.userId) }));
    return out.sort((a, b) => Number(b.userId === this.userId) - Number(a.userId === this.userId) || a.name.localeCompare(b.name));
  }

  /** Give a task to someone on the list, or to nobody (null). */
  /**
   * Give a task to someone (or to nobody). The reminders this person made for whoever had it are pointed at the new
   * person in the same step, as the server does when it hears of it, so the details say so at once rather than for a
   * moment saying the reminder is only mine.
   */
  setAssignee(id: string, userId: string | null): void {
    const t = this.task(id);
    if (!t) throw new Error('unknown task');
    this.requireFields(t.listId, ['assignee']);
    const changes = [this.mk(TYPE_TASK, id, [['assignee', userId]])];
    if (userId && userId !== t.assignee && userId !== this.userId) {
      for (const r of this.reminderRows(id)) {
        if (r.fromUser === null && r.forUser && r.forUser !== userId) changes.push(this.mk(TYPE_REMINDER, r.id, [['for_user', userId]]));
      }
    }
    this.commit(changes, t.listId);
  }

  setImportant = (id: string, on: boolean) => this.edit(id, [['important', on]]);
  /** Keep a task above the others at its level, for everyone on the list. Its own place is remembered. */
  setOnTop = (id: string, on: boolean) => this.edit(id, [['on_top', on]]);

  /** Where a task comes within its own group (kept on top, or the rest), in the list's own order. */
  placeInGroup(taskId: string): number {
    const t = this.task(taskId);
    if (!t) return -1;
    return this.tasks(t.listId, t.parentId, 'manual').filter((s) => keptOnTop(s) === keptOnTop(t)).findIndex((s) => s.id === taskId);
  }
  // ------------------------------------------------------------- categories

  private catCache = new Map<string, { seq: number; list: Category[] }>();

  /** A list's categories (the ones not deleted), in their own order. */
  categories(listId: string): Category[] {
    const hit = this.catCache.get(listId);
    if (hit && hit.seq === this.seq) return hit.list;
    const list: Category[] = [];
    for (const [k, r] of this.rows) {
      if (r.type !== TYPE_CATEGORY || this.listOf.get(k) !== listId || val(r, 'deleted', false) || r.fields.name === undefined) continue;
      list.push({ id: r.id, listId, name: val(r, 'name', ''), color: val(r, 'color', CATEGORY_CHOICES[0]), position: val(r, 'position', '') });
    }
    list.sort((a, b) => (a.position < b.position ? -1 : a.position > b.position ? 1 : a.id < b.id ? -1 : 1));
    this.catCache.set(listId, { seq: this.seq, list });
    return list;
  }

  /** How many tasks (not deleted) are in each of a list's categories, by category id. */
  categoryUse(listId: string): Map<string, number> {
    const m = new Map<string, number>();
    for (const t of this.allTasks(listId)) if (!t.deleted && t.categoryId) m.set(t.categoryId, (m.get(t.categoryId) ?? 0) + 1);
    return m;
  }

  /** A category by id, if it is there (not deleted). */
  category(id: string): Category | undefined {
    const listId = this.listOf.get(key(TYPE_CATEGORY, id));
    return listId === undefined ? undefined : this.categories(listId).find((c) => c.id === id);
  }

  /**
   * The category a task is in. A task with none, one whose category was deleted, or one that names another list's gets
   * undefined: it simply shows no category.
   */
  categoryOf(t: Task): Category | undefined {
    if (t.categoryId === null) return undefined;
    const c = this.category(t.categoryId);
    return c && c.listId === t.listId ? c : undefined;
  }

  /** What a category's name must look like: 1 to MAX_CATEGORY_NAME characters, and not one the list already has. */
  private checkCategoryName(listId: string, name: string, except?: string): string {
    const n = name.trim();
    const length = [...n].length;
    if (length < 1) throw new Error('A category needs a name.');
    if (length > MAX_CATEGORY_NAME) throw new Error(`A category's name can be at most ${MAX_CATEGORY_NAME} characters.`);
    if (this.categories(listId).some((c) => c.id !== except && c.name.toLowerCase() === n.toLowerCase())) throw new Error(`This list already has a category called “${n}”.`);
    return n;
  }

  /** Make a category at the end of the list's own. The colour is the next one not yet in use here, unless one is given. */
  createCategory(listId: string, name: string, color?: string): string {
    this.requireEditable(listId);
    const have = this.categories(listId);
    if (have.length >= MAX_CATEGORIES) throw new Error(`A list can have at most ${MAX_CATEGORIES} categories.`);
    const n = this.checkCategoryName(listId, name);
    const chosen = color ?? CATEGORY_CHOICES.find((c) => !have.some((x) => x.color === c)) ?? CATEGORY_CHOICES[have.length % CATEGORY_CHOICES.length];
    const id = crypto.randomUUID();
    this.commit([this.mk(TYPE_CATEGORY, id, [['list_id', listId], ['name', n], ['color', chosen], ['position', frac.between(have.at(-1)?.position ?? '', '')]])], listId);
    return id;
  }

  private requireCategory(id: string): Category {
    const c = this.category(id);
    if (!c) throw new Error('That category is not there.');
    this.requireEditable(c.listId);
    return c;
  }

  renameCategory(id: string, name: string): void {
    const c = this.requireCategory(id);
    const n = this.checkCategoryName(c.listId, name, id);
    if (n !== c.name) this.commit([this.mk(TYPE_CATEGORY, id, [['name', n]])], c.listId);
  }

  recolourCategory(id: string, color: string): void {
    const c = this.requireCategory(id);
    if (!(CATEGORY_COLORS as readonly string[]).includes(color)) throw new Error('That is not a colour a category can have.');
    if (color !== c.color) this.commit([this.mk(TYPE_CATEGORY, id, [['color', color]])], c.listId);
  }

  /**
   * Move a category one place up (-1) or down (1) in the list's own order, which is the order its sections show in.
   * Returns where it is now (0 is first), or null when it is already at that end.
   */
  moveCategory(id: string, by: -1 | 1): number | null {
    const c = this.requireCategory(id);
    const all = this.categories(c.listId);
    const at = all.findIndex((x) => x.id === id);
    const to = at + by;
    if (to < 0 || to >= all.length) return null;
    // Between the two it passes: going up it lands between the one before the place and that one; down, after it.
    const without = all.filter((x) => x.id !== id);
    const before = without[to - 1]?.position ?? '';
    const after = without[to]?.position ?? '';
    this.commit([this.mk(TYPE_CATEGORY, id, [['position', frac.between(before, after)]])], c.listId);
    return to;
  }

  /**
   * Put one row of the categories sheet (a category's id, or NO_CATEGORY for the section of tasks with none) at `index`
   * among the other rows, as the list shows them to this person. The categories keep one order for everyone; where
   * "No category" sits is this person's own, as a count of categories before it.
   */
  placeCategoryRow(listId: string, rowKey: string, index: number): void {
    const cats = this.categories(listId);
    const after = Math.min(this.prefs(listId).noneAfter, cats.length);
    const rows: string[] = cats.map((c) => c.id);
    rows.splice(after, 0, NO_CATEGORY);
    const from = rows.indexOf(rowKey);
    if (from < 0) throw new Error('That category is not there.');
    const to = Math.max(0, Math.min(index, rows.length - 1));
    if (to === from) return;
    rows.splice(from, 1);
    rows.splice(to, 0, rowKey);
    const changes: Change[] = [];
    if (rowKey !== NO_CATEGORY) {
      this.requireCategory(rowKey);
      const order = rows.filter((k) => k !== NO_CATEGORY);
      const at = order.indexOf(rowKey);
      const pos = (k: string | undefined) => (k === undefined ? '' : cats.find((c) => c.id === k)!.position);
      changes.push(this.mk(TYPE_CATEGORY, rowKey, [['position', frac.between(pos(order[at - 1]), pos(order[at + 1]))]]));
    }
    const noneAt = rows.indexOf(NO_CATEGORY);
    if (noneAt !== after) {
      const k = this.prefKey(listId);
      const own: [string, unknown][] = [['none_after', noneAt]];
      if (!this.rows.has(k)) own.unshift(['list_id', listId]);
      changes.push(this.mk(TYPE_LISTPREF, k.slice(TYPE_LISTPREF.length + 1), own));
    }
    if (changes.length > 0) this.commit(changes, listId);
  }

  /**
   * Delete a category. The tasks in it are left alone (so they still name it) and show no category; Undo brings the
   * category back and they are in it again. `count` is how many tasks have no category now because of this.
   */
  deleteCategory(id: string): { count: number; undo: () => void } {
    const c = this.requireCategory(id);
    const count = this.allTasks(c.listId).filter((t) => !t.deleted && t.categoryId === id).length;
    this.commit([this.mk(TYPE_CATEGORY, id, [['deleted', true]])], c.listId);
    return { count, undo: () => this.commit([this.mk(TYPE_CATEGORY, id, [['deleted', false]])], c.listId) };
  }

  /**
   * Put tasks of one list in a category, or (null) take them out of any. A task already there is left alone, so `count`
   * is how many changed, and `undo` puts each back where it was. Editors only: it is how the list is organised.
   */
  setCategory(taskIds: string[], categoryId: string | null): { count: number; undo: () => void } {
    const tasks = taskIds.map((id) => this.task(id));
    if (tasks.some((t) => !t || t.deleted)) throw new Error('That task is not available.');
    const listId = tasks[0]?.listId;
    if (listId === undefined) return { count: 0, undo: () => {} };
    if (tasks.some((t) => t!.listId !== listId)) throw new Error('Tasks of different lists cannot be put in one category.');
    this.requireEditable(listId);
    if (categoryId !== null) {
      const c = this.category(categoryId);
      if (!c || c.listId !== listId) throw new Error('That category is not available.');
    }
    const changed = tasks.filter((t) => t!.categoryId !== categoryId) as Task[];
    if (changed.length === 0) return { count: 0, undo: () => {} };
    this.commit(changed.map((t) => this.mk(TYPE_TASK, t.id, [['category_id', categoryId]])), listId);
    return {
      count: changed.length,
      undo: () => {
        const back = changed.filter((t) => this.task(t.id));
        if (back.length > 0) this.commit(back.map((t) => this.mk(TYPE_TASK, t.id, [['category_id', t.categoryId]])), listId);
      },
    };
  }

  /** The category of the same name (any capital letters) in another list: where a task going there keeps its category. */
  private categoryFor(t: Task, toListId: string): string | null {
    if (t.categoryId === null) return null;
    const c = this.categoryOf(t);
    if (!c) return null;
    if (c.listId === toListId) return c.id;
    return this.categories(toListId).find((x) => x.name.toLowerCase() === c.name.toLowerCase())?.id ?? null;
  }

  setUrl = (id: string, url: string | null) => this.edit(id, [['url', url]]);
  /** Set or clear the due date. Reminders set for "the due day" follow it (and wait, without a time, while there is no date). */
  setDue(id: string, due: string | null): void {
    const t = this.task(id);
    if (!t) throw new Error('unknown task');
    this.requireWork(t.listId);
    this.commit([this.mk(TYPE_TASK, id, [['due_date', due]]), ...this.dueFits(id, due).map((f) => this.mk(TYPE_REMINDER, f.id, [['remind_at', f.now]]))], t.listId);
  }

  /** The reminders this person set for "the due day" on a task whose time is not what `due` says it should be. */
  private dueFits(taskId: string, due: string | null): { id: string; was: string | null; now: string | null }[] {
    const out: { id: string; was: string | null; now: string | null }[] = [];
    for (const r of this.reminderRows(taskId)) {
      if (!r.onDue) continue;
      const now = due ? dueAt(due, r.onDue) : null;
      if (now !== r.at) out.push({ id: r.id, was: r.at, now });
    }
    return out;
  }

  /**
   * Another person (or another device) may have changed a due date since this person's "due day" reminders were
   * set: bring each one back in line. Run after every pull; it writes nothing when everything already agrees.
   */
  private refitDueReminders(): void {
    const byList = new Map<string, Change[]>();
    const seen = new Set<string>();
    for (const r of this.rows.values()) {
      if (r.type !== TYPE_REMINDER || val(r, 'deleted', false) || !val<string>(r, 'on_due', '')) continue;
      const taskId = val<string>(r, 'task_id', '');
      if (seen.has(taskId)) continue;
      seen.add(taskId);
      const t = this.task(taskId);
      if (!t || t.deleted) continue;
      const fits = this.dueFits(taskId, t.due);
      if (fits.length === 0) continue;
      const list = byList.get(t.listId) ?? [];
      for (const f of fits) list.push(this.mk(TYPE_REMINDER, f.id, [['remind_at', f.now]]));
      byList.set(t.listId, list);
    }
    for (const [listId, changes] of byList) this.commit(changes, listId);
  }
  /** A person deleting a task: it goes to the Trash (deleted, and marked so the Trash lists it). */
  deleteTask = (id: string): Undo => {
    const parent = this.task(id)?.parentId ?? null;
    this.edit(id, [['deleted', true], ['trashed', true]]);
    const finished = this.finishEmptied([parent]);
    return Object.assign(
      () => {
        finished.undo();
        this.restoreTask(id);
      },
      { also: finished.also },
    );
  };
  /** Bring a task back, from the Trash or by Undo. */
  restoreTask = (id: string) => this.edit(id, [['deleted', false], ['trashed', false]]);

  /**
   * Give several tasks a new due date at once (null clears it): "reschedule everything overdue to today". Tasks in
   * lists the person cannot edit are skipped. Returns how many changed, and an undo that puts each old date back.
   */
  reschedule(ids: string[], due: string | null): { count: number; undo: () => void } {
    const prev = new Map<string, { due: string | null; listId: string }>();
    for (const id of ids) {
      const t = this.task(id);
      if (t && !t.deleted && this.canWork(t.listId) && t.due !== due) prev.set(id, { due: t.due, listId: t.listId });
    }
    const group = (pick: (id: string, p: { due: string | null; listId: string }) => unknown) => {
      const byList = new Map<string, Change[]>();
      for (const [id, p] of prev) {
        const arr = byList.get(p.listId) ?? [];
        arr.push(this.mk(TYPE_TASK, id, [['due_date', pick(id, p)]]));
        byList.set(p.listId, arr);
      }
      for (const [listId, changes] of byList) this.commit(changes, listId);
    };
    group(() => due);
    return {
      count: prev.size,
      undo: () => {
        const live = new Map([...prev].filter(([id]) => this.task(id)));
        const byList = new Map<string, Change[]>();
        for (const [id, p] of live) (byList.get(p.listId) ?? byList.set(p.listId, []).get(p.listId)!).push(this.mk(TYPE_TASK, id, [['due_date', p.due]]));
        for (const [listId, changes] of byList) this.commit(changes, listId);
      },
    };
  }

  /** Move a task to `index` among its siblings. */
  reorder(taskId: string, index: number): boolean {
    const t = this.task(taskId);
    if (!t) return false;
    this.requireEditable(t.listId);
    // `index` counts the rows as shown. A task is ordered within its own group: one dropped past the other group goes
    // to the near end of its own.
    const shown = this.tasks(t.listId, t.parentId, 'manual').filter((s) => s.id !== taskId);
    const group = shown.filter((s) => keptOnTop(s) === keptOnTop(t));
    if (group.length === 0) return true; // alone in its group: there is nothing to order
    const i = Math.max(0, Math.min(group.length, keptOnTop(t) ? index : index - (shown.length - group.length)));
    const places = this.byPosition(t.listId, t.parentId).filter((s) => s.id !== taskId);
    const at = i < group.length ? places.findIndex((s) => s.id === group[i].id) : places.findIndex((s) => s.id === group[group.length - 1].id) + 1;
    const pos = this.positionAt(t.listId, t.parentId, at, taskId);
    if (pos === null) return false;
    this.edit(taskId, [['position', pos]]);
    return true;
  }

  /**
   * Check or uncheck everything nested under `parent`, at every level; checking also finishes `parent`. Returns an
   * undo that restores each subtask's previous value; it is itself a new, later
   * edit, so it syncs like any other.
   */
  setAllSubtasks(parent: string, done: boolean): Undo {
    const p = this.task(parent);
    if (!p) throw new Error('unknown task');
    this.requireWork(p.listId);
    const prev = new Map<string, boolean>();
    const changes: Change[] = [];
    for (const s of this.descendants(parent)) {
      if (s.completed !== done) {
        prev.set(s.id, s.completed);
        changes.push(this.mk(TYPE_TASK, s.id, [['completed', done]]));
      }
    }
    if (changes.length) this.commit(changes, p.listId);
    // Everything under it being done finishes the task itself.
    const finished = this.finishEmptied(done && changes.length ? [parent] : []);
    return Object.assign(
      () => {
        finished.undo();
        const back: Change[] = [];
        for (const [id, was] of prev) {
          if (this.task(id)) back.push(this.mk(TYPE_TASK, id, [['completed', was]]));
        }
        if (back.length) this.commit(back, p.listId);
      },
      { also: finished.also },
    );
  }

  /**
   * Put a value back as a new, later edit. This is how a conflict is resolved in
   * favour of "mine": the losing value is simply written again, so it syncs like
   * any other change and wins over what replaced it.
   */
  overwrite(type: string, id: string, field: string, value: unknown): void {
    const listId = this.listOf.get(key(type, id));
    if (!listId) throw new Error('that item is no longer available');
    const allowed = type === TYPE_LIST ? this.role(listId) === 'owner' : this.canEdit(listId) || (type === TYPE_TASK && this.role(listId) === 'helper' && HELPER_TASK_FIELDS.has(field)) || (type !== TYPE_TASK && this.canWork(listId));
    if (!allowed) {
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

  /** The ids are a hash, and sorting asks for them often, so each is worked out once. */
  private prefKeys = new Map<string, string>();
  private prefKey(listId: string): string {
    if (!this.userId) throw new Error('list settings need a signed-in user');
    let k = this.prefKeys.get(listId);
    if (!k) this.prefKeys.set(listId, (k = key(TYPE_LISTPREF, listPrefId(this.userId, listId))));
    return k;
  }

  prefs(listId: string): ListPrefs {
    const r = this.userId ? this.rows.get(this.prefKey(listId)) : undefined;
    const l = this.rows.get(key(TYPE_LIST, listId));
    const owner = this.lists.get(listId)?.role === 'owner';
    // The look (color and icon) is the owner's and is the same for everyone. Until the owner's own
    // device has copied their older personal settings onto the list (adoptOwnLook), the owner keeps seeing those.
    const look = <T>(field: string, fallback: T): T => (l?.fields[field] !== undefined ? val<T>(l, field, fallback) : owner ? val<T>(r, field, fallback) : fallback);
    return {
      pinned: val(r, 'pinned', false),
      archived: val(r, 'archived', false),
      addBottom: val(r, 'add_bottom', false),
      groupByCategory: val(r, 'group_by_category', true),
      noneAfter: val(r, 'none_after', 0),
      pins: val<string[]>(r, 'pins', []),
      sort: this.sortMode(listId),
      color: look('color', ''),
      icon: look('icon', ''),
    };
  }

  /**
   * Change a list's settings. Pinned, archived, the sort and where new tasks go are this person's own, and anyone who can see the list may change
   * them, even a view-only member. The look (color and icon) belongs to the list: only its owner can change it, and
   * everyone on the list sees it. (Lists once also carried a done-task display choice; finished tasks now always stay
   * where they are, and the old fields are left alone and ignored.)
   */
  setPrefs(listId: string, p: Partial<ListPrefs>): void {
    if (!this.lists.has(listId)) throw new Error('unknown list');
    const look: [string, unknown][] = [];
    if (p.color !== undefined) look.push(['color', p.color]);
    if (p.icon !== undefined) look.push(['icon', p.icon]);
    if (look.length > 0 && this.lists.get(listId)?.role !== 'owner') {
      throw new Error("Only the list's owner can change how it looks: its color and icon are the same for everyone.");
    }
    const k = this.prefKey(listId);
    const id = k.slice(TYPE_LISTPREF.length + 1);
    const own: [string, unknown][] = [];
    if (p.pinned !== undefined) own.push(['pinned', p.pinned]);
    if (p.archived !== undefined) own.push(['archived', p.archived]);
    if (p.addBottom !== undefined) own.push(['add_bottom', p.addBottom]);
    if (p.groupByCategory !== undefined) own.push(['group_by_category', p.groupByCategory]);
    if (p.noneAfter !== undefined) own.push(['none_after', p.noneAfter]);
    if (p.pins !== undefined) own.push(['pins', p.pins]);
    if (p.sort !== undefined) own.push(['sort', p.sort]);
    if (own.length > 0) {
      if (!this.rows.has(k)) own.unshift(['list_id', listId]);
      this.commit([this.mk(TYPE_LISTPREF, id, own)], listId);
    }
    if (look.length > 0) this.commit([this.mk(TYPE_LIST, listId, look)], listId);
  }

  /**
   * Lists I own may still carry the look I set before it was shared (it lived in my own settings). Copy each such
   * setting onto the list once, so everyone sees it. Only fields the list does not have yet are copied, so this does
   * nothing afterwards, and a look chosen since is never overwritten.
   */
  private adoptOwnLook(): void {
    if (!this.userId) return;
    for (const [listId, info] of this.lists) {
      if (info.role !== 'owner') continue;
      const l = this.rows.get(key(TYPE_LIST, listId));
      const r = this.rows.get(this.prefKey(listId));
      if (!l || !r || val<boolean>(l, 'deleted', false)) continue;
      const kv: [string, unknown][] = [];
      for (const field of ['color', 'icon']) {
        if (l.fields[field] === undefined && r.fields[field] !== undefined) kv.push([field, r.fields[field].value]);
      }
      if (kv.length > 0) this.commit([this.mk(TYPE_LIST, listId, kv)], listId);
    }
  }

  // --------------------------------------------------------------- reminders

  private requireUser(): string {
    if (!this.userId) throw new Error('reminders need a signed-in user');
    return this.userId;
  }

  /**
   * Whether a reminder is delivered to this person, the way the server decides it: one made for someone goes to them
   * while they are the task's assignee, and to whoever set it otherwise (the task is someone else's, or nobody's); one
   * made for no one goes to whoever set it. The server sends me only the ones I set or that were made for me, so a reminder
   * I did not set is for me (and mine only while the task is mine).
   */
  private reminderIsMine(r: Row, taskId: string): boolean {
    const forUser = val<string | null>(r, 'for_user', null) || null;
    if (!forUser) return true;
    const t = this.rows.get(key(TYPE_TASK, taskId));
    const assignee = t ? val<string | null>(t, 'assignee', null) : null;
    if (forUser === assignee) return forUser === this.userId;
    return this.authorOf(r.fields['task_id']?.by) === this.userId;
  }

  /** Every reminder on a task this device holds (not removed), whoever it is for, soonest first. */
  private reminderRows(taskId: string): ReminderEntry[] {
    const out: ReminderEntry[] = [];
    for (const r of this.rows.values()) {
      if (r.type !== TYPE_REMINDER || val(r, 'deleted', false) || val<string>(r, 'task_id', '') !== taskId) continue;
      const at = val<string | null>(r, 'remind_at', null);
      const forUser = val<string | null>(r, 'for_user', null) || null;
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
        onDue: val<string>(r, 'on_due', ''),
        forUser,
        fromUser: forUser !== null && forUser === this.userId && this.authorOf(r.fields['task_id']?.by) !== this.userId ? this.authorOf(r.fields['task_id']?.by) : null,
        mine: this.reminderIsMine(r, taskId),
      });
    }
    return out.sort((a, b) => (a.atMs || Infinity) - (b.atMs || Infinity) || a.id.localeCompare(b.id));
  }

  /** The reminders this person is told about on a task (not removed), soonest first: what counts, fires and moves with the task. */
  reminderEntries(taskId: string): ReminderEntry[] {
    return this.reminderRows(taskId).filter((r) => r.mine);
  }

  /**
   * What the task's details list: this person's reminders, and the ones they made for someone else. One someone else
   * made for them is listed only while it is theirs (it is of no use to them once the task has moved on).
   */
  reminderEntriesShown(taskId: string): ReminderEntry[] {
    return this.reminderRows(taskId).filter((r) => r.fromUser === null || r.mine);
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

  /**
   * Whom a new reminder is recorded as being for. Another person when it was made for them. Otherwise, while the task is
   * nobody's or mine and the list has other people it could be given to, it is recorded as for me, which means "whoever
   * has this task": it comes to me until someone does, then goes with the task. When the task is already someone
   * else's a reminder with no one chosen is pinned to me (no name recorded), the same as every reminder before this.
   */
  private reminderTarget(listId: string, assignee: string | null, forUser: string | null): string | null {
    const me = this.requireUser();
    if (forUser && forUser !== me) return forUser;
    if (assignee && assignee !== me) return null;
    const people = this.assignable(listId);
    return people.length > 1 && people.some((p) => p.userId === me) ? me : null;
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
  addReminder(taskId: string, atIso: string, repeat: Repeat = '', days: number[] = [], mode: 'follow' | 'fixed' = 'follow', forUser: string | null = null): string {
    this.requireUser();
    const t = this.taskForReminder(taskId);
    const id = crypto.randomUUID();
    const kv: [string, unknown][] = [['task_id', taskId], ['remind_at', atIso]];
    const target = this.reminderTarget(t.listId, t.assignee, forUser);
    if (target) kv.push(['for_user', target]);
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

  /**
   * Add a reminder for "the due day" at a clock time ("07:00"): it fires on the task's due date and follows it when
   * that changes or the task repeats. The task needs a due date to count from.
   */
  addDueReminder(taskId: string, clock: string, forUser: string | null = null): string {
    this.requireUser();
    const t = this.taskForReminder(taskId);
    if (!t.due) throw new Error('a reminder for the due day needs a due date');
    const at = dueAt(t.due, clock);
    if (at === null) throw new Error('bad time');
    const id = crypto.randomUUID();
    const kv: [string, unknown][] = [['task_id', taskId], ['remind_at', at], ['on_due', clock], ['tz', localZone()]];
    const target = this.reminderTarget(t.listId, t.assignee, forUser);
    if (target) kv.push(['for_user', target]);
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
      if (!this.reminderIsMine(r, taskId)) continue; // made for someone else, or no longer for this person
      const task = this.task(taskId);
      if (!task || task.completed || !this.isVisible(taskId)) continue; // deleted, or under a deleted task
      const listId = this.listOf.get(key(TYPE_TASK, taskId)) ?? '';
      const list = this.rows.get(key(TYPE_LIST, listId));
      if (!list || val(list, 'deleted', false)) continue;
      const path = this.pathOf(taskId);
      const repeat = val<Repeat>(r, 'repeat', '');
      const days = val<number[]>(r, 'repeat_days', []);
      const acked = val<string | null>(r, 'acked_for', null);
      const setBy = val<string | null>(r, 'for_user', null) === this.userId ? this.authorOf(r.fields['task_id']?.by) : '';
      const from = setBy && setBy !== this.userId ? this.personLabel(setBy) : '';
      const add = (at: string | null, missed: boolean) => {
        const atMs = at ? Date.parse(at) : NaN;
        if (!at || Number.isNaN(atMs) || acked === at) return;
        out.push({ id: r.id, task, listName: val(list, 'name', ''), path, at, atMs, repeat, days, missed, ...(from ? { from } : {}) });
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
  /**
   * Stop talking to the server (nothing is sent or fetched) until the page is reloaded: it is not the build the server
   * runs, and an old page sending changes to a newer server can damage lists. Edits made meanwhile are kept on the
   * device, so the reloaded page sends them.
   */
  pauseSync(): void {
    this.syncPaused = true;
    clearTimeout(this.syncTimer);
  }
  get syncIsPaused(): boolean {
    return this.syncPaused;
  }
  private syncPaused = false;

  sync(): Promise<void> {
    if (this.syncPaused) return this.inflight ?? Promise.resolve();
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

  /**
   * Wait until what has been changed here has reached the server, or cannot right now. For a request the server
   * answers from that data: what is said is placed by the list's settings, which may have only just been changed.
   */
  async sendPending(): Promise<void> {
    await this.sync(); // one already running may have been past sending when the change was made
    if (this.outbox.length > 0 && this.status.state !== 'offline' && this.status.state !== 'signedOut') await this.sync();
  }

  private async runSync(): Promise<void> {
    this.setStatus({ state: 'syncing', error: null });
    try {
      // One window at a time, each starting from what the others have saved. (Without Web Locks there are no turns
      // to take, and the windows' messages to each other are what keep them up to date.)
      const turns = !!locks();
      await oneAtATime(`todone-sync-${this.name}`, async () => {
        if (turns) await this.absorb();
        await this.flush();
        await this.pushAll();
        await this.pullOnce();
        // Files go last: a slow or failing upload (a 25 MB photo on a weak connection, a full disk on the server) must not
        // hold back anyone's edits. Their rows are pushed straight after, and the failure is reported once the rest is done.
        let uploadFailed: unknown = null;
        try {
          await this.uploadPending();
          await this.pushAll();
        } catch (e) {
          uploadFailed = e;
        }
        this.carrySortsOver();
        if (turns) await this.flush(); // saved before the next window's turn
        if (uploadFailed) throw uploadFailed;
      });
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
      const refused: { item: OutboxItem; why: string }[] = [];
      batch.forEach((item, i) => {
        if (results[i].ok) return;
        // Refused. A legitimate edit should not be (that is a bug or lost access),
        // so tell the person; then rebuild the list from the server.
        refused.push({ item, why: plainReason(results[i].error ?? 'rejected') });
        this.rejections.push({ change: item.change, error: results[i].error ?? 'rejected', at: this.nowMs() });
        if (this.rejections.length > 50) this.rejections.shift();
        if (item.listId) this.dirty.add(item.listId);
      });
      const seqs = new Set(batch.map((b) => b.seq));
      this.outbox = this.outbox.filter((o) => !seqs.has(o.seq));
      // Dropped from the queue and kept for the person in one write.
      await this.enqueue({ deleteOutbox: [...seqs], addUnsaved: this.keepUnsaved(refused) });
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
    this.refitDueReminders();
    this.emptyExpiredTrash();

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
    this.adoptOwnLook();
    this.emit();
  }

  /**
   * Forget the content of what has been in the Trash for more than TRASH_DAYS, here on this device too (the server
   * does the same for its copy). What stays is the bare mark that it is deleted, so an old copy cannot bring it back.
   */
  private emptyExpiredTrash(): void {
    const cutoff = this.nowMs() - TRASH_DAYS * 86_400_000;
    const expired = (r: Row): boolean => {
      const d = r.fields['deleted'];
      // The later of when the deleting device says and when the server heard: its clock may be badly slow.
      return !!d && d.value === true && r.fields['trashed']?.value === true && stampMs(d.stamp) > 0 && Math.max(stampMs(d.stamp), d.at ?? 0) < cutoff;
    };
    const goneLists = new Map<string, FieldState>(); // list id -> the stamp of its deletion
    for (const r of this.rows.values()) if (r.type === TYPE_LIST && expired(r)) goneLists.set(r.id, r.fields['deleted']);
    const goneTasks = new Set<string>();
    for (const r of this.rows.values()) {
      if (r.type === TYPE_TASK && 'title' in r.fields && (expired(r) || goneLists.has(this.listOf.get(key(r.type, r.id)) ?? ''))) goneTasks.add(r.id);
    }
    const keep = ['deleted', 'trashed', 'list_id', 'parent_id', 'task_id'];
    const put: { key: string; listId: string; row: Row }[] = [];
    for (const [k, r] of this.rows) {
      const content = r.type === TYPE_LIST || r.type === TYPE_CATEGORY ? 'name' : r.type === TYPE_TASK ? 'title' : r.type === TYPE_ATTACHMENT ? 'sha256' : 'remind_at';
      const goes =
        r.type === TYPE_LIST ? goneLists.has(r.id)
        : r.type === TYPE_CATEGORY ? goneLists.has(this.listOf.get(k) ?? '') // a category is only ever emptied with its list
        : r.type === TYPE_TASK ? goneTasks.has(r.id)
        : goneTasks.has(val<string>(r, 'task_id', '')) || (r.type === TYPE_ATTACHMENT && goneLists.has(this.listOf.get(k) ?? ''));
      if (r.type !== TYPE_LIST && r.type !== TYPE_TASK && r.type !== TYPE_CATEGORY && r.type !== TYPE_REMINDER && r.type !== TYPE_ATTACHMENT) continue; // a person's list settings are not content
      if (!goes || !(content in r.fields)) continue;
      const row: Row = { ...r, fields: Object.fromEntries(Object.entries(r.fields).filter(([f]) => keep.includes(f))) };
      // What was emptied because its whole list was is deleted from then on (the server's stub says the same).
      if (row.fields['deleted']?.value !== true) {
        // An attachment goes when its task does, and is deleted from then on, as its task was.
        const withTask = r.type === TYPE_ATTACHMENT ? this.rows.get(key(TYPE_TASK, val<string>(r, 'task_id', '')))?.fields['deleted'] : undefined;
        row.fields['deleted'] = goneLists.get(this.listOf.get(k) ?? '') ?? (withTask?.value === true ? withTask : undefined) ?? row.fields['deleted'];
      }
      if (row.fields['deleted']?.value !== true) continue;
      this.rows.set(k, row);
      put.push({ key: k, listId: this.listOf.get(k) ?? '', row });
    }
    if (put.length) void this.enqueue({ replaceRows: put });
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
    const batch: Batch = { putRows: [], putLists: [], deleteLists: [], deleteListRows: [], deleteOutboxForLists: [], addUnsaved: [] };
    const othersDone: OthersDone[] = [];
    const givenToMe: OthersDone[] = [];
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
        const before = this.rows.get(k);
        const wasOpen = !!before && !val<boolean>(before, 'completed', false); // read first: apply may reuse the row
        const wasMine = !!before && val<string | null>(before, 'assignee', null) === this.userId;
        const listKnown = (this.cursors[e.listId] ?? 0) > 0; // false while a list is being fetched for the first time
        const res = apply(before ?? null, { type: e.type, id: e.id, fields }, this.nowMs());
        this.rows.set(k, res.row);
        this.listOf.set(k, e.listId);
        batch.putRows!.push({ key: k, listId: e.listId, row: res.row });
        // Someone else ticked a task we already had (not a first fetch, not our own edit coming back).
        if (e.type === TYPE_TASK && wasOpen && val<boolean>(res.row, 'completed', false) && !val<boolean>(res.row, 'deleted', false)) {
          const by = res.row.fields['completed']?.by;
          if (by && by !== this.userId) othersDone.push({ taskId: e.id, listId: e.listId, title: val(res.row, 'title', ''), by });
        }
        // Someone else gave this person a task (an existing one, or a new one in a list we already had).
        if (e.type === TYPE_TASK && this.userId && (before ? !wasMine : listKnown) && val<string | null>(res.row, 'assignee', null) === this.userId && !val<boolean>(res.row, 'deleted', false)) {
          const by = res.row.fields['assignee']?.by;
          if (by && by !== this.userId) givenToMe.push({ taskId: e.id, listId: e.listId, title: val(res.row, 'title', ''), by });
        }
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
      // Made after the last push and before hearing the list is gone: they cannot be sent now.
      const stranded = this.outbox.filter((o) => o.listId === id).map((item) => ({ item, why: LOST_ACCESS }));
      batch.addUnsaved!.push(...this.keepUnsaved(stranded));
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
    if (othersDone.length > 0) this.onOthersDone?.(othersDone);
    if (givenToMe.length > 0) this.onAssignedToMe?.(givenToMe);
  }

  // ------------------------------------------------------------- attachments

  /** Every task of a list that is not done, at every level, in list order: for choosing one to put something on. */
  openTasks(listId: string): Task[] {
    const out: Task[] = [];
    const walk = (parent: string | null): void => {
      for (const t of this.tasks(listId, parent, 'manual')) {
        if (!t.completed) out.push(t);
        walk(t.id);
      }
    };
    walk(null);
    return out;
  }

  /** The live attachments of a task, oldest first. */
  attachments(taskId: string): Attachment[] {
    if (!this.attachIdx || this.attachIdx.seq !== this.seq) {
      const map = new Map<string, Attachment[]>();
      for (const r of this.rows.values()) {
        if (r.type !== TYPE_ATTACHMENT || val(r, 'deleted', false) || !('sha256' in r.fields)) continue;
        const a: Attachment = {
          id: r.id,
          taskId: val(r, 'task_id', ''),
          listId: this.listOf.get(key(r.type, r.id)) ?? val(r, 'list_id', ''),
          name: val(r, 'name', ''),
          mime: val(r, 'mime', ''),
          size: val(r, 'size', 0),
          sha: val(r, 'sha256', ''),
          hasThumb: val(r, 'has_thumb', false),
          rotation: val(r, 'rotation', 0),
          addedAt: val(r, 'added_at', ''),
          // until the server has sent the row back, this device's own writes carry the device's id, not the person's
          addedBy: this.authorOf(r.fields['sha256']?.by),
        };
        const list = map.get(a.taskId);
        if (list) list.push(a);
        else map.set(a.taskId, [a]);
      }
      for (const list of map.values()) list.sort((x, y) => x.addedAt.localeCompare(y.addedAt) || x.id.localeCompare(y.id));
      this.attachIdx = { seq: this.seq, map };
    }
    return this.attachIdx.map.get(taskId) ?? [];
  }

  /** Files added to a task here that have not reached the server yet. */
  pendingFiles(taskId: string): PendingFile[] {
    return this.pending.filter((p) => p.taskId === taskId);
  }

  /** How many a task has, counting those still waiting to upload. */
  attachmentCount(taskId: string): number {
    return this.attachments(taskId).length + this.pendingFiles(taskId).length;
  }

  /** What this person may do with attachments on a task: attach (not a viewer), and how many more fit. */
  attachRoom(taskId: string): number {
    const lim = this.attachmentLimits;
    if (!lim) return 0;
    return Math.max(0, lim.maxPerTask - this.attachmentCount(taskId));
  }

  /**
   * Attach a file to a task. It is made ready (a big photo scaled, a JPEG stripped of its metadata, a thumbnail made), kept
   * on this device, and sent at the next sync (at once when online), so it works offline. Returns why it could not be
   * attached, or null.
   */
  async attach(taskId: string, file: File): Promise<string | null> {
    this.requireUser();
    const lim = this.attachmentLimits;
    if (!lim) return 'Attachments are not available on this server.';
    const t = this.task(taskId);
    if (!t || t.deleted) return 'That task is not there any more.';
    if (this.attachRoom(taskId) <= 0) return `A task can have at most ${lim.maxPerTask} attachments.`;
    const tooBig = `That file is too big (the most is ${Math.round(lim.maxBytes / 1048576)} MB).`;
    if (file.size > lim.maxBytes) return tooBig;
    if (file.size === 0) return 'That file is empty.';
    const p = await prepare(file, this.imageOps);
    if (p.blob.size > lim.maxBytes) return tooBig;
    const pending: PendingFile = {
      id: crypto.randomUUID(),
      taskId,
      listId: t.listId,
      name: (file.name || 'file').slice(0, 255),
      mime: p.mime,
      size: p.blob.size,
      sha: p.sha,
      addedAt: new Date(this.nextAddedMs()).toISOString(), // to the millisecond, so files added together keep their order
      blob: p.blob,
      thumb: p.thumb,
    };
    await this.files.addPending(pending);
    this.pending = [...this.pending, pending];
    this.emit();
    this.scheduleSync();
    return null;
  }

  /** Files waiting to upload for one task now belong to another (the task was moved). */
  private repointPending(from: string, to: string, listId: string): void {
    this.pending = this.pending.map((p) => {
      if (p.taskId !== from) return p;
      const moved = { ...p, taskId: to, listId };
      void this.files.addPending(moved);
      return moved;
    });
    this.emit();
  }

  /** Send what is waiting, and attach each file to its task once the server has it. */
  private async uploadPending(): Promise<void> {
    for (const p of [...this.pending]) {
      const done = async () => {
        await this.files.removePending(p.id);
        this.pending = this.pending.filter((x) => x.id !== p.id);
        this.emit();
      };
      const t = this.task(p.taskId);
      if (!t) {
        await done(); // its task is gone for good: nothing to attach it to
        continue;
      }
      if (t.deleted) continue; // in the Trash: it waits, so bringing the task back brings the file too
      try {
        await this.api.putBlob(p.listId, p.sha, p.blob);
        if (p.thumb) await this.api.putThumb(p.listId, p.sha, p.thumb);
      } catch (e) {
        if (!(e instanceof HttpError)) throw e; // offline, or signed out: it stays and goes next time
        await this.loseFile(p, e.message);
        await done();
        continue;
      }
      if (!this.rows.has(key(TYPE_ATTACHMENT, p.id))) {
        const kv: [string, unknown][] = [['list_id', p.listId], ['task_id', p.taskId], ['sha256', p.sha], ['size', p.size], ['mime', p.mime], ['added_at', p.addedAt], ['name', p.name]];
        if (p.thumb) kv.push(['has_thumb', true]);
        this.commit([this.mk(TYPE_ATTACHMENT, p.id, kv)], p.listId);
      }
      // The row is saved (commit writes it in one go with its place in the queue) before the file stops waiting, so a
      // crash between the two leaves a duplicate attempt that finds the row and does nothing.
      await this.flush();
      // Kept on this device as if it had been opened, so the person's own picture opens offline right after adding it.
      await this.files.put(p.sha, p.blob, false).catch(() => {});
      if (p.thumb) await this.files.put(p.sha, p.thumb, true).catch(() => {});
      await done();
    }
  }

  /** A file that could never be sent: say so where the person looks for what was not saved. */
  private async loseFile(p: PendingFile, why: string): Promise<void> {
    const list = val<string>(this.rows.get(key(TYPE_LIST, p.listId)), 'name', '');
    const u: Unsaved = { id: key(TYPE_ATTACHMENT, p.id), at: this.nowMs(), what: `Attaching “${p.name}”`, list, why: plainReason(why), text: [] };
    this.lost = [...this.lost, u].slice(-UNSAVED_MAX);
    await this.enqueue({ addUnsaved: [u] });
    this.emit();
  }

  /** Give up on a file that is waiting to upload. */
  async discardPending(id: string): Promise<void> {
    await this.files.removePending(id);
    this.pending = this.pending.filter((x) => x.id !== id);
    this.emit();
  }

  /** Turn an attachment a quarter turn clockwise (90) or anticlockwise (-90). It is saved, and shows that way for everyone. */
  rotateAttachment(id: string, by: 90 | -90): number {
    const a = this.attachmentById(id);
    if (!a) throw new Error('no such attachment');
    const rotation = (((a.rotation + by) % 360) + 360) % 360;
    this.commit([this.mk(TYPE_ATTACHMENT, id, [['rotation', rotation]])], a.listId);
    return rotation;
  }

  renameAttachment(id: string, name: string): void {
    const a = this.attachmentById(id);
    const n = name.trim().slice(0, 255);
    if (!a || !n || n === a.name) return;
    this.commit([this.mk(TYPE_ATTACHMENT, id, [['name', n]])], a.listId);
  }

  /** Take an attachment off its task. Calling what it returns puts it back. */
  removeAttachment(id: string): () => void {
    const a = this.attachmentById(id);
    if (!a) return () => {};
    this.commit([this.mk(TYPE_ATTACHMENT, id, [['deleted', true]])], a.listId);
    return () => this.commit([this.mk(TYPE_ATTACHMENT, id, [['deleted', false]])], a.listId);
  }

  attachmentById(id: string): Attachment | undefined {
    const r = this.rows.get(key(TYPE_ATTACHMENT, id));
    if (!r || val(r, 'deleted', false) || !('sha256' in r.fields)) return undefined;
    return this.attachments(val(r, 'task_id', '')).find((a) => a.id === id);
  }

  /**
   * An attachment's bytes (or thumbnail): from this device if it was opened in the last day, otherwise from the server,
   * keeping a copy. Throws NetworkError when it is not here and the server cannot be reached.
   */
  async attachmentFile(a: Attachment, thumb = false): Promise<Blob> {
    const cached = await this.files.get(a.sha, thumb);
    if (cached) return cached;
    const k = `${a.sha}:${thumb}`;
    let p = this.fileFetches.get(k);
    if (!p) {
      p = this.api.attachmentBlob(a.listId, a.id, thumb).then(async (b) => {
        await this.files.put(a.sha, b, thumb);
        return b;
      });
      this.fileFetches.set(k, p);
      void p.then(() => this.fileFetches.delete(k), () => this.fileFetches.delete(k));
    }
    return p;
  }

  /** Is it on this device already (so it opens offline)? */
  hasFile = (a: Attachment, thumb = false): Promise<boolean> => this.files.has(a.sha, thumb);

  /**
   * A task was opened: keep what is cached for it another day, and fetch its thumbnails and then its pictures in the background
   * so they are there when tapped (and offline). Never throws.
   */
  async warmAttachments(taskId: string): Promise<void> {
    try {
      const list = this.attachments(taskId);
      for (const a of list) {
        await this.files.touch(a.sha, false);
        await this.files.touch(a.sha, true);
      }
      for (const a of list) if (a.hasThumb && !(await this.files.has(a.sha, true))) await this.attachmentFile(a, true);
      for (const a of list) if (/^image\//.test(a.mime) && !(await this.files.has(a.sha, false))) await this.attachmentFile(a, false);
    } catch {
      /* offline, or gone: it will be fetched when it is opened */
    }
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
    const tidy = setInterval(() => void this.files.sweep().catch(() => {}), 6 * 3_600_000); // files not opened for a day go
    this.stopFns.push(() => clearInterval(tidy));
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
