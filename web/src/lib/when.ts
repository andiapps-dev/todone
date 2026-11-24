// Dates for reminders. The server stores an instant (RFC 3339, UTC); people think
// in their own clock. <input type="datetime-local"> works in local time.

const pad = (n: number): string => String(n).padStart(2, '0');

/** "2026-12-01T14:00:00Z" -> "2026-12-01T09:00" in the browser's time zone (for datetime-local). */
export function isoToLocalInput(iso: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

/** "2026-12-01T09:00" (local) -> "2026-12-01T14:00:00Z". Empty/invalid -> null. */
export function localInputToIso(value: string): string | null {
  if (!value) return null;
  const d = new Date(value);
  if (Number.isNaN(d.getTime())) return null;
  return d.toISOString().replace(/\.\d{3}Z$/, 'Z');
}

const dayFmt = new Intl.DateTimeFormat(undefined, { weekday: 'short', day: 'numeric', month: 'short' });
const timeFmt = new Intl.DateTimeFormat(undefined, { hour: 'numeric', minute: '2-digit' });

const startOfDay = (d: Date): number => new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime();

/** "Today 9:00 AM", "Tomorrow 8:30 AM", "Mon 7 Dec 9:00 AM", "Yesterday 5:00 PM". */
export function describeWhen(iso: string, nowMs: number): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  const days = Math.round((startOfDay(d) - startOfDay(new Date(nowMs))) / 86_400_000);
  const day = days === 0 ? 'Today' : days === 1 ? 'Tomorrow' : days === -1 ? 'Yesterday' : dayFmt.format(d);
  return `${day} ${timeFmt.format(d)}`;
}

/** The instant a clock time ("07:00") on a calendar day ("2026-11-30") is, in this device's zone. Null for a bad day or time. */
export function dueAt(day: string, clock: string): string | null {
  const d = /^(\d{4})-(\d{2})-(\d{2})$/.exec(day);
  const c = /^(\d{2}):(\d{2})$/.exec(clock);
  if (!d || !c) return null;
  const t = new Date(Number(d[1]), Number(d[2]) - 1, Number(d[3]), Number(c[1]), Number(c[2]));
  return Number.isNaN(t.getTime()) ? null : t.toISOString().replace(/\.\d{3}Z$/, 'Z');
}

/** A moment `minutes` from now as an ISO instant (for Snooze). */
export function inMinutes(nowMs: number, minutes: number): string {
  return new Date(nowMs + minutes * 60_000).toISOString().replace(/\.\d{3}Z$/, 'Z');
}

/** 9:00 tomorrow morning, local, as an ISO instant. */
export function tomorrowMorning(nowMs: number): string {
  const d = new Date(nowMs);
  const t = new Date(d.getFullYear(), d.getMonth(), d.getDate() + 1, 9, 0, 0);
  return t.toISOString().replace(/\.\d{3}Z$/, 'Z');
}

const shortDay = new Intl.DateTimeFormat(undefined, { month: 'short', day: 'numeric' });

/** "2026-11-10" -> "Today", "Tomorrow", "Yesterday" or "Nov 10", relative to `today` (YYYY-MM-DD). */
export function describeDay(date: string, today: string): string {
  const d = new Date(`${date}T00:00:00`);
  const t = new Date(`${today}T00:00:00`);
  if (Number.isNaN(d.getTime()) || Number.isNaN(t.getTime())) return date;
  const days = Math.round((d.getTime() - t.getTime()) / 86_400_000);
  if (days === 0) return 'Today';
  if (days === 1) return 'Tomorrow';
  if (days === -1) return 'Yesterday';
  return shortDay.format(d);
}

const longDay = new Intl.DateTimeFormat(undefined, { weekday: 'long', month: 'short', day: 'numeric' });

/**
 * A day with its weekday ("Friday Nov 27") for a heading that picks out a day among several, such as Upcoming. Today,
 * Tomorrow and Yesterday keep their names, which say more than a date would.
 */
export function describeDayLong(date: string, today: string): string {
  const named = describeDay(date, today);
  if (named === 'Today' || named === 'Tomorrow' || named === 'Yesterday') return named;
  const d = new Date(`${date}T00:00:00`);
  if (Number.isNaN(d.getTime())) return named;
  return longDay.format(d).replace(',', ''); // "Friday, Nov 27" reads better as "Friday Nov 27" in a heading
}

export interface Preset {
  id: string;
  label: string;
  /** ISO instant. */
  iso: string;
}

const isoOf = (ms: number): string => new Date(ms).toISOString().replace(/\.\d{3}Z$/, 'Z');

/** 9:00 local on a YYYY-MM-DD day, `offsetDays` later, as an ISO instant; null for a bad date. */
function nineAm(day: string, offsetDays: number): string | null {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(day);
  if (!m) return null;
  const d = new Date(Number(m[1]), Number(m[2]) - 1, Number(m[3]) + offsetDays, 9, 0, 0);
  return Number.isNaN(d.getTime()) ? null : isoOf(d.getTime());
}

/**
 * Quick choices for "remind me": a few moments from now, and (when the task has
 * a due date) the morning of it and the morning before. Choices already in the
 * past are left out.
 */
export function reminderPresets(nowMs: number, due: string | null): Preset[] {
  const out: Preset[] = [
    { id: '5m', label: 'In 5 minutes', iso: isoOf(nowMs + 5 * 60_000) },
    { id: '30m', label: 'In 30 minutes', iso: isoOf(nowMs + 30 * 60_000) },
    { id: '1h', label: 'In 1 hour', iso: isoOf(nowMs + 60 * 60_000) },
    { id: '1d', label: 'In 1 day', iso: isoOf(nowMs + 24 * 3_600_000) },
    { id: '1w', label: 'In 1 week', iso: isoOf(nowMs + 7 * 24 * 3_600_000) },
  ];
  if (due) {
    const day = nineAm(due, 0);
    const before = nineAm(due, -1);
    if (before) out.push({ id: 'due-1', label: '9:00 the day before it is due', iso: before });
    if (day) out.push({ id: 'due', label: '9:00 on the due date', iso: day });
  }
  return out.filter((p) => Date.parse(p.iso) > nowMs);
}

export const REPEAT_LABELS: Record<string, string> = { '': 'Does not repeat', daily: 'Every day', weekly: 'Every week', monthly: 'Every month' };

export interface DuePreset {
  id: string;
  label: string;
  /** YYYY-MM-DD */
  date: string;
}

const dayStr = (d: Date): string => d.toISOString().slice(0, 10);

/**
 * Quick due dates relative to `today` (YYYY-MM-DD): today, tomorrow, the coming
 * Saturday (today, if it is Saturday) and next Monday (always a later day).
 */
export function duePresets(today: string): DuePreset[] {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(today);
  if (!m) return [];
  const base = Date.UTC(Number(m[1]), Number(m[2]) - 1, Number(m[3]));
  const at = (n: number) => dayStr(new Date(base + n * 86_400_000));
  const dow = new Date(base).getUTCDay(); // 0 = Sunday
  const toSaturday = (6 - dow + 7) % 7;
  const toMonday = ((1 - dow + 7) % 7) || 7;
  return [
    { id: 'today', label: 'Today', date: at(0) },
    { id: 'tomorrow', label: 'Tomorrow', date: at(1) },
    { id: 'weekend', label: 'This weekend', date: at(toSaturday) },
    { id: 'monday', label: 'Next week', date: at(toMonday) },
  ];
}
