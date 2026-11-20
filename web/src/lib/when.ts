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
