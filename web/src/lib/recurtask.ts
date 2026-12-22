// A repeating task: when it is completed it moves to its next due date instead of being finished.
//
// nextDue is a line-for-line port of recur.NextDue in Go (internal/recur/duedate.go), checked against thousands of
// Go-generated cases (tests/conformance.test.ts), so the app and the server can never disagree about month ends or
// leap years. A due date is a calendar day, not an instant, so no time zone is involved.

export type TaskRepeat = '' | 'daily' | 'weekly' | 'monthly' | 'yearly';
export const LAST_DAY = -1;
const WEEKDAYS = ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat'] as const;

const DAY_MS = 86_400_000;
const DAY_RE = /^(\d{4})-(\d{2})-(\d{2})$/;

/** YYYY-MM-DD to a UTC midnight, or null if it is not a real date. */
function parseDay(s: string): number | null {
  const m = DAY_RE.exec(s);
  if (!m) return null;
  const [y, mo, d] = [Number(m[1]), Number(m[2]), Number(m[3])];
  const t = Date.UTC(y, mo - 1, d);
  const back = new Date(t);
  return back.getUTCFullYear() === y && back.getUTCMonth() === mo - 1 && back.getUTCDate() === d ? t : null;
}
const fmt = (t: number): string => new Date(t).toISOString().slice(0, 10);
const addDays = (t: number, n: number): number => t + n * DAY_MS;
const daysBetween = (a: number, b: number): number => Math.trunc((b - a) / DAY_MS);
const dim = (year: number, month0: number): number => new Date(Date.UTC(year, month0 + 1, 0)).getUTCDate();
const weekday = (t: number): number => new Date(t).getUTCDay();

/** A monthly day list for one month: 31 in a short month and the last-day marker both become its last day. */
function monthDays(days: number[], daysInMonth: number): number[] {
  const seen = new Set<number>();
  for (let d of days) {
    if (d === LAST_DAY || d > daysInMonth) d = daysInMonth;
    if (d >= 1) seen.add(d);
  }
  return [...seen].sort((a, b) => a - b);
}

/**
 * The next due date for a repeating task that has just been completed (see the Go original for the rules): the
 * schedule is fixed by the old due date, and the answer is the first date strictly after both it and today. A task
 * with no due date counts as due today. Returns null for an unknown repeat or a date that is not YYYY-MM-DD.
 */
export function nextDue(due: string, repeat: string, every: number, days: number[], today: string): string | null {
  if (every < 1) every = 1;
  const t = parseDay(today);
  if (t === null) return null;
  let d = t;
  if (due !== '') {
    const p = parseDay(due);
    if (p === null) return null;
    d = p;
  }
  const after = Math.max(t, d);

  switch (repeat) {
    case 'daily': {
      const k = Math.trunc(daysBetween(d, after) / every) + 1;
      return fmt(addDays(d, k * every));
    }
    case 'weekly': {
      if (days.length === 0) {
        const step = 7 * every;
        const k = Math.trunc(daysBetween(d, after) / step) + 1;
        return fmt(addDays(d, k * step));
      }
      const want = new Set(days);
      const weekStart = (x: number): number => addDays(x, -weekday(x));
      const anchor = weekStart(d);
      for (let i = 0, c = addDays(after, 1); i < 7 * every + 7; i++, c = addDays(c, 1)) {
        if (want.has(weekday(c)) && Math.trunc(daysBetween(anchor, weekStart(c)) / 7) % every === 0) return fmt(c);
      }
      return null;
    }
    case 'monthly': {
      const dd = new Date(d);
      const [y, m0, dom] = [dd.getUTCFullYear(), dd.getUTCMonth(), dd.getUTCDate()];
      const pick = days.length === 0 ? [dom] : days;
      for (let m = 0; m < 12 * 100; m += every) {
        const month = new Date(Date.UTC(y, m0 + m, 1));
        const [yy, mm] = [month.getUTCFullYear(), month.getUTCMonth()];
        for (const day of monthDays(pick, dim(yy, mm))) {
          const c = Date.UTC(yy, mm, day);
          if (c > after) return fmt(c);
        }
      }
      return null;
    }
    case 'yearly': {
      const dd = new Date(d);
      const [y, m0, dom] = [dd.getUTCFullYear(), dd.getUTCMonth(), dd.getUTCDate()];
      for (let i = 0; i < 200; i += every) {
        const year = y + i;
        const c = Date.UTC(year, m0, Math.min(dom, dim(year, m0)));
        if (c > after) return fmt(c);
      }
      return null;
    }
  }
  return null;
}

/**
 * nextDue for a repeat that ends (recur.NextDueUntil in Go): `until` is the last day it may fall on, '' or null for no
 * end. When the next date would come after it there is none, and completing the task finishes it for good. The last day
 * itself still counts. An end date that is not a date ends nothing.
 */
export function nextDueUntil(due: string, repeat: string, every: number, days: number[], until: string | null, today: string): string | null {
  const next = nextDue(due, repeat, every, days, today);
  if (next === null || !until) return next;
  return parseDay(until) !== null && next > until ? null : next;
}

const ordinal = (n: number): string => {
  const v = n % 100;
  if (v >= 11 && v <= 13) return `${n}th`;
  return `${n}${({ 1: 'st', 2: 'nd', 3: 'rd' } as Record<number, string>)[n % 10] ?? 'th'}`;
};

/** In words: "Every day", "Every 2 weeks", "Every Tue, Thu", "Monthly on the 1st and 15th", "Every year". '' when it does not repeat. */
export function describeTaskRepeat(repeat: string, every = 1, days: number[] = [], until: string | null = null): string {
  const base = describeRepeatRule(repeat, every, days);
  if (!base || !until || parseDay(until) === null) return base;
  return `${base}, until ${new Date(`${until}T00:00:00Z`).toLocaleDateString('en-US', { day: 'numeric', month: 'short', year: 'numeric', timeZone: 'UTC' })}`;
}

function describeRepeatRule(repeat: string, every: number, days: number[]): string {
  const n = every > 1 ? every : 1;
  switch (repeat) {
    case 'daily':
      return n === 1 ? 'Every day' : `Every ${n} days`;
    case 'weekly':
      if (days.length === 0) return n === 1 ? 'Every week' : `Every ${n} weeks`;
      return `Every ${n === 1 ? '' : `${n} weeks on `}${[...new Set(days)].sort((a, b) => a - b).map((d) => WEEKDAYS[d]).join(', ')}`;
    case 'monthly': {
      const every_ = n === 1 ? '' : `Every ${n} months, `;
      if (days.length === 0) return n === 1 ? 'Every month' : `Every ${n} months`;
      const nums = [...new Set(days)].filter((d) => d > 0).sort((a, b) => a - b).map(ordinal);
      const parts = days.includes(LAST_DAY) ? [...nums, 'last day'] : nums;
      const joined = parts.length > 1 ? `${parts.slice(0, -1).join(', ')} and ${parts[parts.length - 1]}` : parts[0];
      return `${every_ || 'Monthly, '}on the ${joined}`.replace('Monthly, on', 'Monthly on');
    }
    case 'yearly':
      return n === 1 ? 'Every year' : `Every ${n} years`;
  }
  return '';
}
