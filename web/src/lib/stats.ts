// The numbers on the Stats screen. Pure functions over a snapshot the engine provides, so they are easy to test
// and run offline. Nothing here touches the network: every figure comes from this device's own copy.

import { parse } from './hlc';

/** One task, as the Stats screen needs to see it. */
export interface StatTask {
  listId: string;
  parentId: string | null;
  /** The task and every task above it are live (not deleted). */
  visible: boolean;
  deleted: boolean;
  completed: boolean;
  important: boolean;
  due: string | null;
  repeating: boolean;
  assigned: boolean;
  hasLink: boolean;
  hasNotes: boolean;
  /** 1 directly in its list, 2 for a subtask, and so on. */
  depth: number;
  /** Milliseconds since 1970, from the stamps (0 when unknown). */
  createdMs: number;
  completedMs: number;
}

export interface StatList {
  id: string;
  name: string;
  role: 'owner' | 'editor' | 'operator' | 'viewer';
  /** People on it besides the owner. */
  others: number;
  archived: boolean;
  deleted: boolean;
}

export interface StatsInput {
  lists: StatList[];
  tasks: StatTask[];
  reminders: number;
  /** Stored rows by kind (task, list, reminder, listpref) and the bytes they take, estimated from their JSON. */
  rowCounts: Record<string, number>;
  rowBytes: number;
  /** Bytes per list, estimated the same way. */
  listBytes: Record<string, number>;
  pending: number;
}

export interface ListLine {
  id: string;
  name: string;
  role: StatList['role'];
  open: number;
  done: number;
  bytes: number;
}

export interface Stats {
  lists: { total: number; mine: number; sharedWithMe: number; sharedByMe: number; archived: number; inTrash: number };
  tasks: {
    total: number; // everything you can see, subtasks included
    open: number;
    done: number;
    subtasks: number;
    deepest: number;
    inTrash: number;
    overdue: number;
    dueToday: number;
    withDue: number;
    important: number;
    repeating: number;
    assigned: number;
    withLink: number;
    withNotes: number;
    reminders: number;
  };
  activity: {
    addedWeek: number;
    addedMonth: number;
    doneWeek: number;
    doneMonth: number;
    /** Share of visible tasks that are done, as a whole percentage. */
    percentDone: number;
    /** Days since the oldest open task was added, or null when nothing is open. */
    oldestOpenDays: number | null;
    busiest: { name: string; open: number } | null;
  };
  perList: ListLine[];
  data: { rows: number; rowCounts: Record<string, number>; bytes: number; pending: number };
}

const DAY = 86_400_000;

/** Every figure on the Stats screen, from the snapshot. `today` is the local YYYY-MM-DD. */
export function computeStats(input: StatsInput, nowMs: number, today: string): Stats {
  const lists = input.lists;
  const live = lists.filter((l) => !l.deleted);
  const liveIds = new Set(live.map((l) => l.id));
  const seen = input.tasks.filter((t) => t.visible && liveIds.has(t.listId));
  const trashed = input.tasks.filter((t) => t.deleted && liveIds.has(t.listId));

  const open = seen.filter((t) => !t.completed);
  const week = nowMs - 7 * DAY;
  const month = nowMs - 30 * DAY;
  const inRange = (ms: number, from: number) => ms > 0 && ms >= from;

  const oldest = open.reduce<number>((m, t) => (t.createdMs > 0 && (m === 0 || t.createdMs < m) ? t.createdMs : m), 0);

  const perList: ListLine[] = live
    .map((l) => {
      const mine = seen.filter((t) => t.listId === l.id);
      return {
        id: l.id,
        name: l.name || 'Untitled',
        role: l.role,
        open: mine.filter((t) => !t.completed).length,
        done: mine.filter((t) => t.completed).length,
        bytes: input.listBytes[l.id] ?? 0,
      };
    })
    .sort((a, b) => b.bytes - a.bytes || a.name.localeCompare(b.name));

  const busiest = perList.reduce<ListLine | null>((m, l) => (l.open > (m?.open ?? 0) ? l : m), null);

  return {
    lists: {
      total: live.length,
      mine: live.filter((l) => l.role === 'owner').length,
      sharedWithMe: live.filter((l) => l.role !== 'owner').length,
      sharedByMe: live.filter((l) => l.role === 'owner' && l.others > 0).length,
      archived: live.filter((l) => l.archived).length,
      inTrash: lists.length - live.length,
    },
    tasks: {
      total: seen.length,
      open: open.length,
      done: seen.length - open.length,
      subtasks: seen.filter((t) => t.parentId !== null).length,
      deepest: seen.reduce((m, t) => Math.max(m, t.depth), 0),
      inTrash: trashed.length,
      overdue: open.filter((t) => t.due !== null && t.due < today).length,
      dueToday: open.filter((t) => t.due === today).length,
      withDue: open.filter((t) => t.due !== null).length,
      important: open.filter((t) => t.important).length,
      repeating: seen.filter((t) => t.repeating).length,
      assigned: open.filter((t) => t.assigned).length,
      withLink: seen.filter((t) => t.hasLink).length,
      withNotes: seen.filter((t) => t.hasNotes).length,
      reminders: input.reminders,
    },
    activity: {
      addedWeek: seen.filter((t) => inRange(t.createdMs, week)).length,
      addedMonth: seen.filter((t) => inRange(t.createdMs, month)).length,
      doneWeek: seen.filter((t) => t.completed && inRange(t.completedMs, week)).length,
      doneMonth: seen.filter((t) => t.completed && inRange(t.completedMs, month)).length,
      percentDone: seen.length === 0 ? 0 : Math.round(((seen.length - open.length) / seen.length) * 100),
      oldestOpenDays: oldest === 0 ? null : Math.max(0, Math.floor((nowMs - oldest) / DAY)),
      busiest: busiest && busiest.open > 0 ? { name: busiest.name, open: busiest.open } : null,
    },
    perList,
    data: {
      rows: Object.values(input.rowCounts).reduce((a, b) => a + b, 0),
      rowCounts: input.rowCounts,
      bytes: input.rowBytes,
      pending: input.pending,
    },
  };
}

/** The wall-clock time inside a stamp, or 0 when it is missing or malformed. */
export function stampMs(stamp: string | undefined): number {
  if (!stamp) return 0;
  try {
    return parse(stamp).wallMs;
  } catch {
    return 0;
  }
}

/** "1.4 MB", "820 KB", "12 B". */
export function formatBytes(n: number): string {
  if (!Number.isFinite(n) || n < 0) return '–';
  if (n < 1024) return `${Math.round(n)} B`;
  const units = ['KB', 'MB', 'GB', 'TB'];
  let v = n / 1024;
  let i = 0;
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024;
    i++;
  }
  return `${v >= 100 ? Math.round(v) : Math.round(v * 10) / 10} ${units[i]}`;
}

/** What the browser says about this site's storage on this device. All of it can be missing. */
export interface BrowserStorage {
  usage: number | null;
  quota: number | null;
  /** Bytes the browser attributes to the database and to the offline app files, when it says. */
  database: number | null;
  files: number | null;
  /**
   * The offline app files measured from the app's own cache (the real size of what is stored), not the browser's
   * figure, which can stay far larger for a while after old versions' caches are deleted. Null when there is no cache.
   */
  appFiles: number | null;
  /** Whether the browser promised not to clear this data when space runs low. */
  persistent: boolean | null;
}

/** The real bytes in the app's offline cache (every `todone-shell-*` cache), or null when there is none to read. */
export async function measureAppFiles(): Promise<number | null> {
  try {
    if (typeof caches === 'undefined') return null;
    let total = 0;
    let found = false;
    for (const name of await caches.keys()) {
      if (!name.startsWith('todone-shell-')) continue;
      found = true;
      const cache = await caches.open(name);
      for (const req of await cache.keys()) {
        const res = await cache.match(req);
        if (res) total += (await res.arrayBuffer()).byteLength;
      }
    }
    return found ? total : null;
  } catch {
    return null;
  }
}

export async function browserStorage(): Promise<BrowserStorage> {
  const out: BrowserStorage = { usage: null, quota: null, database: null, files: null, appFiles: null, persistent: null };
  try {
    const s = typeof navigator !== 'undefined' ? navigator.storage : undefined;
    if (!s) return out;
    if (s.estimate) {
      const e = (await s.estimate()) as StorageEstimate & { usageDetails?: Record<string, number> };
      out.usage = e.usage ?? null;
      out.quota = e.quota ?? null;
      out.database = e.usageDetails?.indexedDB ?? null;
      out.files = e.usageDetails?.caches ?? null;
    }
    if (s.persisted) out.persistent = await s.persisted();
    out.appFiles = await measureAppFiles();
  } catch {
    /* the browser refused; show what we have */
  }
  return out;
}
