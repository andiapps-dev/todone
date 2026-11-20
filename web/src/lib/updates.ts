// When to look for a new version of the app, and what to do when one arrives.
// Pure, so the policy is unit tested. The page that is open keeps running the
// version it loaded with, so on a phone (where an app is resumed, not reopened)
// it can stay old for days unless it asks.

/** Look at most this often (ms) when the app comes back to the foreground. */
export const CHECK_EVERY_MS = 5 * 60_000;
/** While the app stays open and visible, look this often (ms). */
export const POLL_EVERY_MS = 30 * 60_000;
/** An update found this soon after the page loaded is applied silently (ms). */
export const QUIET_WINDOW_MS = 15_000;

/** Is it time to ask the server whether there is a newer version? */
export function shouldCheck(nowMs: number, lastCheckMs: number | null, minGapMs = CHECK_EVERY_MS): boolean {
  return lastCheckMs === null || nowMs - lastCheckMs >= minGapMs;
}

export interface UpdateContext {
  /** The app is in the background (the person is not looking at it). */
  hidden: boolean;
  /** How long ago this page loaded (ms). */
  sinceLoadMs: number;
  /** Edits made on this device that have not reached the server yet. */
  pending: number;
  /** A text box has focus (the person may be typing). */
  typing: boolean;
}

/**
 * 'reload' now, or 'banner' (say so and let them choose, reloading as soon as they
 * look away). Reloading never loses work (edits are saved on the device first), but
 * it must not interrupt someone mid-thought or hide what is happening to their edits.
 */
export function updateAction(c: UpdateContext): 'reload' | 'banner' {
  if (c.hidden) return 'reload';
  if (c.sinceLoadMs <= QUIET_WINDOW_MS && c.pending === 0 && !c.typing) return 'reload';
  return 'banner';
}
