// Remembering where the person was, so reopening the app puts them back there.
// A PWA that is closed and relaunched starts again at its start URL, so the app
// saves its own location (per person, on this device) and restores it on launch.

const LIST = /^#\/l\/([0-9a-f-]{36})(?:\/z\/([0-9a-f-]{36}))?(?:\/t\/([0-9a-f-]{36}))?$/;
const PLAIN = new Set(['#/today', '#/upcoming', '#/important', '#/reminders', '#/reminders/upcoming', '#/reminders/overdue', '#/review']);

export const placeKey = (userId: string): string => `todone.place.${userId}`;

/** True when the app was opened at its front door rather than at a specific place (a link, a notification). */
export const isLaunch = (hash: string): boolean => hash === '' || hash === '#' || hash === '#/';

export interface Exists {
  list(id: string): boolean;
  /** The task exists, is not deleted, and lives in that list. */
  task(listId: string, taskId: string): boolean;
}

/**
 * The addresses to visit, in order, to put the person back where they were.
 * Several, so Back works naturally: a task sheet sits on top of its list, which
 * sits on top of the Lists screen. Empty means "stay on the Lists screen", which
 * is also the answer for anything that no longer exists.
 */
export function planRestore(saved: string | null, current: string, exists: Exists): string[] {
  if (!saved || !isLaunch(current)) return [];
  if (PLAIN.has(saved)) return [saved];
  const m = LIST.exec(saved);
  if (!m) return [];
  const [, listId, zoomId, taskId] = m;
  if (!exists.list(listId)) return [];
  const list = `#/l/${listId}`;
  // The zoom level (if it is still there) sits on the list, and a task's details on top of that, so Back unwinds
  // one step at a time.
  const zoom = zoomId && exists.task(listId, zoomId) ? `${list}/z/${zoomId}` : '';
  const out = zoom ? [list, zoom] : [list];
  return taskId && exists.task(listId, taskId) ? [...out, zoom ? saved : `${list}/t/${taskId}`] : out;
}

/** Only places worth coming back to are remembered. */
export function worthRemembering(hash: string): boolean {
  return PLAIN.has(hash) || LIST.test(hash) || isLaunch(hash);
}
