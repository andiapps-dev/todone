// Where something shared to ToDone goes, and what to do with a share that has just arrived.
//
// The choice itself lives on the server (so the phone's share sheet and the browser extension agree). A copy is
// kept on this device so a share still works with no connection, which is exactly when a share-sheet is used.

import type { ShareSettings } from './api';

export type SharePref = ShareSettings;
export const NO_PREF: SharePref = { listId: '', ask: false };

const key = (userId: string): string => `todone.sharepref.${userId}`;

/** What this device last knew, or null if it has never heard from the server. */
export function loadSharePref(userId: string, storage: Pick<Storage, 'getItem'> | undefined = safeStorage()): SharePref | null {
  try {
    const raw = storage?.getItem(key(userId));
    if (!raw) return null;
    const v = JSON.parse(raw) as Partial<SharePref>;
    if (typeof v !== 'object' || v === null) return null;
    return { listId: typeof v.listId === 'string' ? v.listId : '', ask: v.ask === true };
  } catch {
    return null;
  }
}

export function saveSharePref(userId: string, pref: SharePref, storage: Pick<Storage, 'setItem'> | undefined = safeStorage()): void {
  try {
    storage?.setItem(key(userId), JSON.stringify({ listId: pref.listId, ask: pref.ask }));
  } catch {
    /* storage blocked or full: the next share just asks the server again */
  }
}

/** Why the person is being asked which list, when they are (shown as a short note above the choices). */
export type AskReason = 'none' | 'asked' | 'unavailable' | 'nothing-to-save';

export type SharePlan = { kind: 'save'; listId: string } | { kind: 'ask'; preselect: string; reason: AskReason };

/**
 * What to do with a share. Straight to the default list only when one is chosen, they did not ask to be asked,
 * the list can still be added to, and there is something to save. In every other case ask, and say why.
 */
export function planShare(pref: SharePref | null, payload: { url: string; title: string }, usable: (listId: string) => boolean): SharePlan {
  const p = pref ?? NO_PREF;
  const ok = p.listId !== '' && usable(p.listId); // asked once: the list may have been archived or lost since
  const preselect = ok ? p.listId : '';
  if (!payload.url && !payload.title.trim()) return { kind: 'ask', preselect, reason: 'nothing-to-save' }; // they need to type something
  if (p.ask) return { kind: 'ask', preselect, reason: 'asked' };
  if (!p.listId) return { kind: 'ask', preselect: '', reason: 'none' };
  if (!ok) return { kind: 'ask', preselect: '', reason: 'unavailable' };
  return { kind: 'save', listId: p.listId };
}

function safeStorage(): Storage | undefined {
  try {
    return typeof localStorage === 'undefined' ? undefined : localStorage;
  } catch {
    return undefined;
  }
}
