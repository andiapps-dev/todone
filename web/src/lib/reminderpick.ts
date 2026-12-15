// The logic behind ToDone's own date and time picker for reminders (components/ReminderPicker.svelte). The phone's own
// picker is drawn by the phone, so the app cannot make its chosen day or AM/PM easy to see; this one can.

import type { ReminderEntry, Repeat } from './engine';
import { dueAt, reminderPresets, tomorrowMorning } from './when';

const pad = (n: number): string => String(n).padStart(2, '0');
export const dayKey = (d: Date): string => `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;

/** The weeks of a month (month 0-11), Sunday first; null where the week belongs to the month before or after. */
export function monthGrid(year: number, month: number): (string | null)[][] {
  const lead = new Date(year, month, 1).getDay();
  const length = new Date(year, month + 1, 0).getDate();
  const cells: (string | null)[] = [...Array<null>(lead).fill(null)];
  for (let d = 1; d <= length; d++) cells.push(dayKey(new Date(year, month, d)));
  while (cells.length % 7) cells.push(null);
  return Array.from({ length: cells.length / 7 }, (_, w) => cells.slice(w * 7, w * 7 + 7));
}

/** Whether this device writes times on a 24-hour clock. */
export function uses24h(): boolean {
  return new Intl.DateTimeFormat(undefined, { hour: 'numeric' }).resolvedOptions().hour12 === false;
}

/** "15:45" -> { hour: 3, minute: 45, pm: true } */
export function to12(clock: string): { hour: number; minute: number; pm: boolean } {
  const [h, m] = clock.split(':').map(Number);
  return { hour: h % 12 || 12, minute: m, pm: h >= 12 };
}

export function from12(hour: number, minute: number, pm: boolean): string {
  return `${pad((hour % 12) + (pm ? 12 : 0))}:${pad(minute)}`;
}

export const clockOf = (h: number, m: number): string => `${pad(h)}:${pad(m)}`;

/** Where the picker starts: the next whole hour. */
export function defaultWhen(nowMs: number): { day: string; clock: string } {
  const d = new Date(nowMs);
  const next = new Date(d.getFullYear(), d.getMonth(), d.getDate(), d.getHours() + 1);
  return { day: dayKey(next), clock: clockOf(next.getHours(), 0) };
}

/** An earlier minute than this one. The current minute still counts: it goes off straight away. */
export function hasPassed(iso: string, nowMs: number): boolean {
  return Math.floor(Date.parse(iso) / 60_000) < Math.floor(nowMs / 60_000);
}

/** The one-tap times offered first. */
export function quickTimes(nowMs: number, today: string): { id: string; label: string; iso: string }[] {
  const out: { id: string; label: string; iso: string }[] = [];
  const hour = reminderPresets(nowMs, null).find((p) => p.id === '1h');
  if (hour) out.push({ id: '1h', label: 'In 1 hour', iso: hour.iso });
  const evening = dueAt(today, '19:00');
  if (evening && Date.parse(evening) > nowMs) out.push({ id: 'evening', label: 'This evening', iso: evening });
  out.push({ id: 'tomorrow', label: 'Tomorrow 9 AM', iso: tomorrowMorning(nowMs) });
  return out;
}

/** The weekdays or days of the month a repeating reminder lands on, filling in what "none chosen" means. */
function landsOn(atMs: number, repeat: Repeat, days: number[]): string {
  if (repeat !== 'weekly' && repeat !== 'monthly') return '';
  const d = new Date(atMs);
  const chosen = days.length ? days : [repeat === 'weekly' ? d.getDay() : d.getDate()];
  return [...new Set(chosen)].sort((a, b) => a - b).join(',');
}

/** A reminder this task already has for the same minute, repeating the same way: adding it again would ring twice. */
export function sameReminder(entries: ReminderEntry[], atIso: string, repeat: Repeat, days: number[]): ReminderEntry | undefined {
  const at = Date.parse(atIso);
  return entries.find(
    (r) => !r.onDue && r.repeat === repeat && Math.floor(r.atMs / 60_000) === Math.floor(at / 60_000) && landsOn(r.atMs, repeat, r.days) === landsOn(at, repeat, days),
  );
}
