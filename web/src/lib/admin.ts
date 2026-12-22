// What the admin page shows about each person, worked out from what the server reports.

export interface AdminUser {
  id: string;
  username: string;
  displayName: string;
  isAdmin: boolean;
  disabled: boolean;
  groups: string[];
  lastLoginAt: string | null;
  lastSeenAt: string | null;
  createdAt: string;
  sessions: number;
  devices: number;
  lists: number;
  /** Files they attached that are still on a task, and the room those take on the server. */
  files?: number;
  fileBytes?: number;
  notificationsOn: boolean;
  platforms: string[];
  tokens: number;
  /** An account this server keeps itself (not one from an identity provider). */
  local?: boolean;
  /** A local account that has chosen a password; false until the first link is used. */
  hasPassword?: boolean;
}

const MIN = 60_000;
const HOUR = 60 * MIN;
const DAY = 24 * HOUR;

/** "just now", "5 minutes ago", "3 days ago", "2 months ago"; "never" when there is no time. */
export function ago(iso: string | null, nowMs: number): string {
  if (!iso) return 'never';
  const d = nowMs - new Date(iso).getTime();
  const n = (x: number, u: string) => `${x} ${u}${x === 1 ? '' : 's'} ago`;
  if (d < MIN) return 'just now';
  if (d < HOUR) return n(Math.floor(d / MIN), 'minute');
  if (d < DAY) return n(Math.floor(d / HOUR), 'hour');
  if (d < 60 * DAY) return n(Math.floor(d / DAY), 'day');
  if (d < 365 * DAY) return n(Math.floor(d / (30 * DAY)), 'month');
  return n(Math.floor(d / (365 * DAY)), 'year');
}

/** Whether notifications can actually reach this person, and if not, why. */
export function notificationState(u: Pick<AdminUser, 'notificationsOn' | 'devices'>): { ok: boolean; text: string } {
  if (u.devices === 0) return { ok: false, text: 'No device set up for notifications' };
  if (!u.notificationsOn) return { ok: false, text: `Turned off (${u.devices} ${u.devices === 1 ? 'device' : 'devices'} set up)` };
  return { ok: true, text: `On, ${u.devices} ${u.devices === 1 ? 'device' : 'devices'}` };
}

/** People most recently seen first; anyone never seen last. */
export function byLastSeen(users: AdminUser[]): AdminUser[] {
  return [...users].sort((a, b) => (b.lastSeenAt ?? '').localeCompare(a.lastSeenAt ?? '') || a.username.localeCompare(b.username));
}

export function summarise(users: AdminUser[], nowMs: number): { total: number; activeWeek: number; notified: number; blocked: number } {
  const week = nowMs - 7 * DAY;
  return {
    total: users.length,
    activeWeek: users.filter((u) => u.lastSeenAt && new Date(u.lastSeenAt).getTime() >= week).length,
    notified: users.filter((u) => notificationState(u).ok).length,
    blocked: users.filter((u) => u.disabled).length,
  };
}
