// The time of the person's morning summary ("07:00"), which is also when a reminder set for "the due day" goes off.
// It lives in their notification settings on the server; this keeps the last value seen so the answer is there offline.

const KEY = 'todone.morning';
export const DEFAULT_MORNING = '07:00';

const valid = (s: unknown): s is string => typeof s === 'string' && /^([01]\d|2[0-3]):[0-5]\d$/.test(s);

/** The last morning time this device saw (07:00 until it has seen one). */
export function lastMorning(): string {
  try {
    const v = localStorage.getItem(KEY);
    if (valid(v)) return v;
  } catch {
    /* storage unavailable */
  }
  return DEFAULT_MORNING;
}

/** Ask the server for the morning time and remember it; offline, or if it does not answer, the remembered one. */
export async function loadMorning(api: { getSettings: () => Promise<{ digestTime?: string }> }): Promise<string> {
  try {
    const s = await api.getSettings();
    const t = valid(s.digestTime) ? s.digestTime : DEFAULT_MORNING;
    try {
      localStorage.setItem(KEY, t);
    } catch {
      /* storage unavailable */
    }
    return t;
  } catch {
    return lastMorning();
  }
}

/** "07:00" as a person reads it: "7:00 AM". */
export function clockLabel(clock: string): string {
  const [h, m] = clock.split(':').map(Number);
  const d = new Date(2000, 0, 1, h, m);
  return d.toLocaleTimeString(undefined, { hour: 'numeric', minute: '2-digit' });
}
