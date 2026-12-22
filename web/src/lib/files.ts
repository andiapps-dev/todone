// The files on tasks, on this device: uploads waiting to be sent, and a cache of what has been opened.
//
// They live in a database of their own (not the synced rows), because they are big, belong to one device, and must never
// slow or endanger the sync. It is named after the person's data (`todone-<id>-files`), so signing out, which deletes
// that, takes the files with it.
//
// The cache keeps a file for CACHE_HOURS after it was last opened, and no more than CACHE_MAX_BYTES of them: what has not
// been looked at in a day goes, and if there is still too much the least recently looked at goes first. A file is named by
// its content (the SHA-256), so a cached one is never out of date and is never checked with the server again.

import { openDB, type DBSchema, type IDBPDatabase } from 'idb';

export const CACHE_HOURS = 24;
export const CACHE_MAX_BYTES = 200 * 1024 * 1024;

/** A file the person added that has not reached the server yet. */
export interface PendingFile {
  id: string; // the attachment's id: the row that attaches it is made with this id once it is uploaded
  taskId: string;
  listId: string;
  name: string;
  mime: string;
  size: number;
  sha: string;
  addedAt: string; // ISO time it was added
  blob: Blob;
  thumb: Blob | null;
}

interface CacheEntry {
  key: string; // `${sha}` or `${sha}:thumb`
  blob: Blob;
  size: number;
  lastAccess: number; // ms
}

interface Schema extends DBSchema {
  pending: { key: string; value: PendingFile; indexes: { byTask: string } };
  cache: { key: string; value: CacheEntry; indexes: { byAccess: number } };
}

export class FileStore {
  private constructor(
    private readonly db: IDBPDatabase<Schema>,
    private readonly now: () => number,
  ) {}

  static async open(name: string, now: () => number = Date.now): Promise<FileStore> {
    const db = await openDB<Schema>(name, 1, {
      upgrade(d) {
        d.createObjectStore('pending', { keyPath: 'id' }).createIndex('byTask', 'taskId');
        d.createObjectStore('cache', { keyPath: 'key' }).createIndex('byAccess', 'lastAccess');
      },
      blocking() {
        db.close(); // someone wants to delete it (signing out): let go
      },
    });
    return new FileStore(db, now);
  }

  // ---- waiting to upload ----

  addPending = (f: PendingFile): Promise<string> => this.db.put('pending', f);
  removePending = (id: string): Promise<void> => this.db.delete('pending', id);
  allPending = (): Promise<PendingFile[]> => this.db.getAll('pending').then((all) => all.sort((a, b) => a.addedAt.localeCompare(b.addedAt) || a.id.localeCompare(b.id)));

  // ---- what has been opened ----

  /** A cached file (or its thumbnail), counting as looked at now, or null. */
  async get(sha: string, thumb = false): Promise<Blob | null> {
    const key = cacheKey(sha, thumb);
    const e = await this.db.get('cache', key);
    if (!e) return null;
    await this.db.put('cache', { ...e, lastAccess: this.now() });
    return e.blob;
  }

  async put(sha: string, blob: Blob, thumb = false): Promise<void> {
    await this.db.put('cache', { key: cacheKey(sha, thumb), blob, size: blob.size, lastAccess: this.now() });
  }

  /** Say that these were looked at (a task was opened) without reading them, so they last another day. */
  async touch(sha: string, thumb = false): Promise<void> {
    const key = cacheKey(sha, thumb);
    const e = await this.db.get('cache', key);
    if (e) await this.db.put('cache', { ...e, lastAccess: this.now() });
  }

  async has(sha: string, thumb = false): Promise<boolean> {
    return (await this.db.getKey('cache', cacheKey(sha, thumb))) !== undefined;
  }

  /**
   * Forget what has not been looked at for `hours`, and then, if what is left is over `maxBytes`, the least recently looked at
   * until it fits. Returns how many files went.
   */
  async sweep(hours = CACHE_HOURS, maxBytes = CACHE_MAX_BYTES): Promise<number> {
    const cutoff = this.now() - hours * 3_600_000;
    const tx = this.db.transaction('cache', 'readwrite');
    let gone = 0;
    const live: CacheEntry[] = [];
    for (const e of await tx.store.getAll()) {
      if (e.lastAccess < cutoff) {
        await tx.store.delete(e.key);
        gone++;
      } else live.push(e);
    }
    let total = live.reduce((n, e) => n + e.size, 0);
    live.sort((a, b) => a.lastAccess - b.lastAccess);
    for (const e of live) {
      if (total <= maxBytes) break;
      await tx.store.delete(e.key);
      total -= e.size;
      gone++;
    }
    await tx.done;
    return gone;
  }

  /** How much is cached: for Settings, and for tests. */
  async cached(): Promise<{ files: number; bytes: number }> {
    const all = await this.db.getAll('cache');
    return { files: all.length, bytes: all.reduce((n, e) => n + e.size, 0) };
  }

  close(): void {
    this.db.close();
  }
}

const cacheKey = (sha: string, thumb: boolean): string => (thumb ? `${sha}:thumb` : sha);
