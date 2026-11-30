// IndexedDB persistence. Everything the engine changes is written in ONE
// transaction per operation, so a crash or lost connection can never leave a
// row edited without its outbox entry (or the reverse): "never lose locally
// created or modified data".
//
// Several windows of the app can have the same database open. It is what they share, so a write never replaces a
// newer value another window saved (rows are merged field by field), and each write is counted so a window can tell
// that its own copy in memory is behind (see isStale and Engine.absorb).

import { openDB, type DBSchema, type IDBPDatabase } from 'idb';
import type { Change, FieldState, Row } from './types';
import type { ListInfo } from './api';
import { combine, UNSAVED_MAX, type Unsaved } from './unsaved';

export interface StoredRow {
  key: string; // "type/id"
  listId: string;
  row: Row;
}

export interface OutboxItem {
  seq: number; // assigned by the engine: increasing in each window, and never the same in two (see Engine.nextKey)
  listId: string;
  change: Change;
}

interface Schema extends DBSchema {
  rows: { key: string; value: StoredRow; indexes: { byList: string } };
  outbox: { key: number; value: OutboxItem };
  lists: { key: string; value: ListInfo };
  meta: { key: string; value: unknown };
}

export type Meta = {
  device?: { node: string };
  clock?: { high: string };
  cursors?: Record<string, number>;
  view?: Record<string, string>; // per-list sort mode (local preference)
  /** Which version of the data model this device's copy was last (re)built under; see SCHEMA_EPOCH. */
  epoch?: number;
  /** Changes that will never be sent, waiting for the person to see them (see unsaved.ts). */
  unsaved?: Unsaved[];
  /** How many writes this database has had, from any window. */
  rev?: number;
};

export interface Snapshot {
  rows: StoredRow[];
  outbox: OutboxItem[];
  lists: ListInfo[];
  meta: Meta;
}

/** One atomic batch of changes. */
export interface Batch {
  /** Merged into what is stored, the newer stamp winning each field. */
  putRows?: StoredRow[];
  /** Stored exactly as given: for taking fields away (emptying the Trash). */
  replaceRows?: StoredRow[];
  deleteRows?: string[];
  deleteListRows?: string[]; // delete every row belonging to these lists
  addOutbox?: OutboxItem[];
  deleteOutbox?: number[];
  deleteOutboxForLists?: string[];
  putLists?: ListInfo[];
  deleteLists?: string[];
  addUnsaved?: Unsaved[];
  removeUnsaved?: string[];
  meta?: Partial<Meta>;
}

/** One row from two copies of it: for each field, the one stamped later (`next` when they are the same). */
function newest(old: Row, next: Row): Row {
  const fields: Record<string, FieldState> = { ...old.fields };
  for (const [name, f] of Object.entries(next.fields)) if (!(name in fields) || f.stamp >= fields[name].stamp) fields[name] = f;
  return { ...next, fields };
}

export class Db {
  /**
   * Called when another window of the app deletes (signing out there) or upgrades this database. By then this
   * connection has been closed, because holding it open would make the other window wait for ever, and the next load
   * of the app would queue up behind that and sit on "Loading…" for good.
   */
  onRemoved: (() => void) | null = null;
  private gone = false;
  /** The write count as of what this window last read or wrote. */
  private seen = 0;
  private behind = false;

  private constructor(private readonly db: IDBPDatabase<Schema>) {}

  static async open(name = 'todone'): Promise<Db> {
    let self: Db | null = null;
    let early = false; // told to let go before the connection was handed back
    const letGo = (): void => {
      if (self) self.removed();
      else early = true;
    };
    const db = await openDB<Schema>(name, 1, {
      upgrade(d) {
        const rows = d.createObjectStore('rows', { keyPath: 'key' });
        rows.createIndex('byList', 'listId');
        d.createObjectStore('outbox', { keyPath: 'seq' });
        d.createObjectStore('lists', { keyPath: 'id' });
        d.createObjectStore('meta');
      },
      blocking: letGo, // someone else wants to delete or upgrade it
      terminated: letGo, // the browser closed it under us (site data cleared)
    });
    self = new Db(db);
    if (early) self.removed();
    return self;
  }

  /** Let go of the database and say so, once. */
  private removed(): void {
    if (this.gone) return;
    this.gone = true;
    try {
      this.db.close();
    } catch {
      /* already closed */
    }
    this.onRemoved?.();
  }

  async load(): Promise<Snapshot> {
    const tx = this.db.transaction(['rows', 'outbox', 'lists', 'meta'], 'readonly');
    const [rows, outbox, lists, metaKeys] = await Promise.all([
      tx.objectStore('rows').getAll(),
      tx.objectStore('outbox').getAll(),
      tx.objectStore('lists').getAll(),
      tx.objectStore('meta').getAllKeys(),
    ]);
    const meta: Record<string, unknown> = {};
    for (const k of metaKeys) meta[String(k)] = await tx.objectStore('meta').get(k);
    await tx.done;
    outbox.sort((a, b) => a.seq - b.seq);
    return { rows, outbox, lists, meta: meta as Meta };
  }

  /**
   * This window now holds what `snap` read. Separate from load: what is read and then thrown away (something was
   * saved meanwhile) has not been seen, and must be read again.
   */
  caughtUp(snap: Snapshot): void {
    this.seen = snap.meta.rev ?? 0;
    this.behind = false;
  }

  /** Has another window written since this one last read everything? */
  async isStale(): Promise<boolean> {
    return this.behind || (((await this.db.get('meta', 'rev')) as number | undefined) ?? 0) !== this.seen;
  }

  /** Apply a batch atomically: all of it is saved, or none of it. */
  async write(b: Batch): Promise<void> {
    const tx = this.db.transaction(['rows', 'outbox', 'lists', 'meta'], 'readwrite');
    const rows = tx.objectStore('rows');
    const outbox = tx.objectStore('outbox');
    const lists = tx.objectStore('lists');
    const meta = tx.objectStore('meta');
    const ops: Promise<unknown>[] = [];

    for (const l of b.deleteListRows ?? []) {
      const keys = await rows.index('byList').getAllKeys(l);
      for (const k of keys) ops.push(rows.delete(k));
    }
    for (const k of b.deleteRows ?? []) ops.push(rows.delete(k));
    // Another window may have saved something newer than our copy, so what is stored is read first (all at once, along
    // with the write count and the clock: one wait, however much is being saved).
    const put = b.putRows ?? [];
    const keys = [...new Set(put.map((r) => r.key))];
    const [stored, rev, clock] = await Promise.all([Promise.all(keys.map((k) => rows.get(k))), meta.get('rev'), meta.get('clock')]);
    const merged = new Map(keys.map((k, i) => [k, stored[i]]));
    for (const r of put) {
      const old = merged.get(r.key);
      merged.set(r.key, old ? { ...r, row: newest(old.row, r.row) } : r);
    }
    for (const k of keys) ops.push(rows.put(merged.get(k)!));
    for (const r of b.replaceRows ?? []) ops.push(rows.put(r));

    if (b.deleteOutboxForLists?.length) {
      const drop = new Set(b.deleteOutboxForLists);
      for (const item of await outbox.getAll()) if (drop.has(item.listId)) ops.push(outbox.delete(item.seq));
    }
    for (const s of b.deleteOutbox ?? []) ops.push(outbox.delete(s));
    for (const o of b.addOutbox ?? []) ops.push(outbox.put(o));

    for (const id of b.deleteLists ?? []) ops.push(lists.delete(id));
    for (const l of b.putLists ?? []) ops.push(lists.put(l));
    const was = (rev as number | undefined) ?? 0;
    if (was !== this.seen) this.behind = true;
    this.seen = was + 1;
    ops.push(meta.put(was + 1, 'rev'));
    // Added to and removed from what is stored, never replaced: two windows each keep the other's.
    if (b.addUnsaved?.length || b.removeUnsaved?.length) {
      const byId = new Map((((await meta.get('unsaved')) as Unsaved[] | undefined) ?? []).map((u) => [u.id, u]));
      for (const id of b.removeUnsaved ?? []) byId.delete(id);
      for (const u of b.addUnsaved ?? []) byId.set(u.id, combine(byId.get(u.id), u));
      ops.push(meta.put([...byId.values()].sort((x, y) => x.at - y.at).slice(-UNSAVED_MAX), 'unsaved'));
    }
    for (const [k, v] of Object.entries(b.meta ?? {})) {
      // The clock only moves forward, whichever window saves last.
      if (k === 'clock') {
        const old = clock as Meta['clock'];
        if (old && old.high > (v as NonNullable<Meta['clock']>).high) continue;
      }
      ops.push(meta.put(v, k));
    }

    await Promise.all(ops);
    await tx.done;
  }

  close(): void {
    this.db.close();
  }
}
