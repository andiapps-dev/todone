// Whether finished tasks are hidden from one list on this device: a way of looking at the list, not a change to it, so
// it is remembered here and never synced. Finished tasks always stay where they were ticked; this only keeps them out
// of sight until the person asks to see them again.

const key = (listId: string): string => `todone.hidedone.${listId}`;

export function loadHideDone(listId: string, storage: Pick<Storage, 'getItem'> | undefined = safeStorage()): boolean {
  try {
    return storage?.getItem(key(listId)) === '1';
  } catch {
    return false;
  }
}

export function saveHideDone(listId: string, hidden: boolean, storage: Pick<Storage, 'setItem' | 'removeItem'> | undefined = safeStorage()): void {
  try {
    if (hidden) storage?.setItem(key(listId), '1');
    else storage?.removeItem(key(listId));
  } catch {
    /* storage blocked or full: it simply starts shown next time */
  }
}

function safeStorage(): Storage | undefined {
  try {
    return typeof localStorage === 'undefined' ? undefined : localStorage;
  } catch {
    return undefined;
  }
}
