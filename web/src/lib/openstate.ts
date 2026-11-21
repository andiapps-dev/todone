// Which tasks are expanded to show what is nested under them, remembered per list on this device only.
// Nothing here is shared or synced: opening a branch is a way of looking at a list, not a change to it.

const key = (listId: string): string => `todone.open.${listId}`;

/** The ids of the tasks that were left expanded in this list. Anything unreadable means none. */
export function loadOpen(listId: string, storage: Pick<Storage, 'getItem'> | undefined = safeStorage()): string[] {
  try {
    const raw = storage?.getItem(key(listId));
    const v: unknown = raw ? JSON.parse(raw) : [];
    return Array.isArray(v) ? v.filter((x): x is string => typeof x === 'string').slice(0, 500) : [];
  } catch {
    return [];
  }
}

/**
 * Remember which tasks are expanded. `exists` lets it forget tasks that are gone, so the saved list cannot grow
 * for ever; with nothing expanded the entry is removed.
 */
export function saveOpen(listId: string, ids: Iterable<string>, exists: (id: string) => boolean, storage: Pick<Storage, 'setItem' | 'removeItem'> | undefined = safeStorage()): void {
  try {
    const keep = [...new Set(ids)].filter(exists).slice(0, 500);
    if (keep.length === 0) storage?.removeItem(key(listId));
    else storage?.setItem(key(listId), JSON.stringify(keep));
  } catch {
    /* storage blocked or full: the branches simply start closed next time */
  }
}

function safeStorage(): Storage | undefined {
  try {
    return typeof localStorage === 'undefined' ? undefined : localStorage;
  } catch {
    return undefined;
  }
}
