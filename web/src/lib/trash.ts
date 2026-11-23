import { TRASH_DAYS } from './schema';

const DAY = 86_400_000;

/** Whole days before the server empties something deleted at `deletedMs` (never below 0). */
export function daysLeft(deletedMs: number, nowMs: number): number {
  // The app's clock ticks now and then, so it can read a moment before the delete: never more than the whole period.
  return Math.min(TRASH_DAYS, Math.max(0, Math.ceil((deletedMs + TRASH_DAYS * DAY - nowMs) / DAY)));
}

/** "Gone for good in 12 days", "…tomorrow", "…today". */
export function leftText(deletedMs: number, nowMs: number): string {
  const d = daysLeft(deletedMs, nowMs);
  if (d <= 0) return 'Removed for good today';
  if (d === 1) return 'Removed for good tomorrow';
  return `Removed for good in ${d} days`;
}
