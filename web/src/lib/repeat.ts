// Helpers for repeating reminders that name days: weekdays (weekly) or days of
// the month (monthly). The server works out every later occurrence; this only
// places the first one and words the result.

import type { Repeat } from './engine';

export const WEEKDAYS = ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat'] as const;
/** The monthly day value meaning "the last day of the month". */
export const LAST_DAY = -1;

const ordinal = (n: number): string => {
  const v = n % 100;
  if (v >= 11 && v <= 13) return `${n}th`;
  return `${n}${({ 1: 'st', 2: 'nd', 3: 'rd' } as Record<number, string>)[n % 10] ?? 'th'}`;
};

/** "Every day", "Every Mon, Wed, Fri", "Monthly on the 1st, 15th and last day". */
export function describeRepeat(repeat: Repeat, days: number[] = []): string {
  if (repeat === 'daily') return 'every day';
  if (repeat === 'weekly') {
    if (days.length === 0) return 'every week';
    return `every ${[...new Set(days)].sort((a, b) => a - b).map((d) => WEEKDAYS[d]).join(', ')}`;
  }
  if (repeat === 'monthly') {
    if (days.length === 0) return 'every month';
    const nums = [...new Set(days)].filter((d) => d > 0).sort((a, b) => a - b).map(ordinal);
    const parts = days.includes(LAST_DAY) ? [...nums, 'last day'] : nums;
    const joined = parts.length > 1 ? `${parts.slice(0, -1).join(', ')} and ${parts[parts.length - 1]}` : parts[0];
    return `monthly on the ${joined}`;
  }
  return '';
}

const iso = (d: Date) => d.toISOString().replace(/\.\d{3}Z$/, 'Z');
const dim = (y: number, m: number) => new Date(y, m + 1, 0).getDate();

/**
 * The first time a repeating reminder should fire: the chosen time itself if it
 * already falls on one of the chosen days, otherwise the next chosen day at the
 * same time of day (local). With no days chosen the time is kept as is.
 */
export function alignFirst(atIso: string, repeat: Repeat, days: number[]): string {
  const at = new Date(atIso);
  if (Number.isNaN(at.getTime()) || days.length === 0) return atIso;
  if (repeat === 'weekly') {
    for (let k = 0; k < 7; k++) {
      const c = new Date(at.getFullYear(), at.getMonth(), at.getDate() + k, at.getHours(), at.getMinutes(), at.getSeconds());
      if (days.includes(c.getDay())) return iso(c);
    }
  }
  if (repeat === 'monthly') {
    for (let k = 0; k < 2; k++) {
      const first = new Date(at.getFullYear(), at.getMonth() + k, 1);
      const last = dim(first.getFullYear(), first.getMonth());
      const resolved = [...new Set(days.map((d) => (d === LAST_DAY || d > last ? last : d)).filter((d) => d >= 1))].sort((a, b) => a - b);
      for (const day of resolved) {
        const c = new Date(first.getFullYear(), first.getMonth(), day, at.getHours(), at.getMinutes(), at.getSeconds());
        if (c.getTime() >= at.getTime()) return iso(c);
      }
    }
  }
  return atIso;
}
