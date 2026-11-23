// IndexedDB persistence. Everything the engine changes is written in ONE
// transaction per operation, so a crash or lost connection can never leave a
// row edited without its outbox entry (or the reverse): "never lose locally
// created or modified data".

import { openDB, type DBSchema, type IDBPDatabase } from 'idb';
import type { Change, Row } from './types';
import type { ListInfo } from './api';

export interface StoredRow {
  key: string; // "type/id"
  listId: string;
  row: Row;
}

export interface OutboxItem {
  seq: number; // assigned by the engine, strictly increasing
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
};

export interface Snapshot {
  rows: StoredRow[];
  outbox: OutboxItem[];
  lists: ListInfo[];
  meta: Meta;
}

/** One atomic batch of changes. */
export interface Batch {
  putRows?: StoredRow[];
  deleteRows?: string[];
  deleteListRows?: string[]; // delete every row belonging to these lists
  addOutbox?: OutboxItem[];
  deleteOutbox?: number[];
  deleteOutboxForLists?: string[];
  putLists?: ListInfo[];
  deleteLists?: string[];
  meta?: Partial<Meta>;
}

export class Db {
  /**
   * Called when another window of the app deletes (signing out there) or upgrades this database. By then this
   * connection has been closed, because holding it open would make the other window wait for ever, and the next load
   * of the app would queue up behind that and sit on "Loading…" for good.
   */
  onRemoved: (() => void) | null = null;
  private gone = false;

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
    for (const r of b.putRows ?? []) ops.push(rows.put(r));

    if (b.deleteOutboxForLists?.length) {
      const drop = new Set(b.deleteOutboxForLists);
      for (const item of await outbox.getAll()) if (drop.has(item.listId)) ops.push(outbox.delete(item.seq));
    }
    for (const s of b.deleteOutbox ?? []) ops.push(outbox.delete(s));
    for (const o of b.addOutbox ?? []) ops.push(outbox.put(o));

    for (const id of b.deleteLists ?? []) ops.push(lists.delete(id));
    for (const l of b.putLists ?? []) ops.push(lists.put(l));
    for (const [k, v] of Object.entries(b.meta ?? {})) ops.push(meta.put(v, k));

    await Promise.all(ops);
    await tx.done;
  }

  close(): void {
    this.db.close();
  }
}
