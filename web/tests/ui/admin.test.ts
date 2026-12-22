// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { ago, byLastSeen, notificationState, summarise, type AdminUser } from '../../src/lib/admin';
import { boot } from './harness';

vi.setConfig({ testTimeout: 20_000 });

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
});

const NOW = Date.parse('2026-11-23T12:00:00Z');
const iso = (msAgo: number) => new Date(NOW - msAgo).toISOString();
const H = 3600_000;
const D = 24 * H;
const person = (o: Partial<AdminUser>): AdminUser => ({
  id: o.username ?? 'x',
  username: 'x',
  displayName: '',
  isAdmin: false,
  disabled: false,
  groups: [],
  lastLoginAt: null,
  lastSeenAt: null,
  createdAt: '2026-01-05T00:00:00Z',
  sessions: 1,
  devices: 1,
  lists: 2,
  notificationsOn: true,
  platforms: ['Android · Chrome'],
  tokens: 0,
  ...o,
});

describe('how long ago', () => {
  it('speaks in the biggest sensible unit, and says never when there is no time', () => {
    expect(ago(null, NOW)).toBe('never');
    expect(ago(iso(5_000), NOW)).toBe('just now');
    expect(ago(iso(60_000), NOW)).toBe('1 minute ago');
    expect(ago(iso(45 * 60_000), NOW)).toBe('45 minutes ago');
    expect(ago(iso(H), NOW)).toBe('1 hour ago');
    expect(ago(iso(23 * H), NOW)).toBe('23 hours ago');
    expect(ago(iso(D), NOW)).toBe('1 day ago');
    expect(ago(iso(40 * D), NOW)).toBe('40 days ago');
    expect(ago(iso(90 * D), NOW)).toBe('3 months ago');
    expect(ago(iso(800 * D), NOW)).toBe('2 years ago');
  });
});

describe('whether notifications reach someone', () => {
  it('needs both a device and the switch on, and says which is missing', () => {
    expect(notificationState({ devices: 2, notificationsOn: true })).toEqual({ ok: true, text: 'On, 2 devices' });
    expect(notificationState({ devices: 1, notificationsOn: true }).text).toBe('On, 1 device');
    expect(notificationState({ devices: 0, notificationsOn: true })).toEqual({ ok: false, text: 'No device set up for notifications' });
    expect(notificationState({ devices: 0, notificationsOn: false }).ok).toBe(false);
    expect(notificationState({ devices: 1, notificationsOn: false })).toEqual({ ok: false, text: 'Turned off (1 device set up)' });
  });
});

describe('ordering and totals', () => {
  const users = [
    person({ username: 'old', lastSeenAt: iso(30 * D) }),
    person({ username: 'new', lastSeenAt: iso(H), devices: 0 }),
    person({ username: 'never', lastSeenAt: null }),
    person({ username: 'blocked', lastSeenAt: iso(2 * D), disabled: true, notificationsOn: false }),
  ];
  it('puts the most recently seen first and people never seen last', () => {
    expect(byLastSeen(users).map((u) => u.username)).toEqual(['new', 'blocked', 'old', 'never']);
  });
  it('counts people, this week, notified and blocked', () => {
    expect(summarise(users, NOW)).toEqual({ total: 4, activeWeek: 2, notified: 2, blocked: 1 });
  });
});

describe('an admin whose sign-in is too old to be trusted', () => {
  async function lapsed() {
    const ui = await boot({ user: { id: 'u-sam', username: 'sam', displayName: 'Sam', isAdmin: false, adminLapsed: true } as never });
    await ui.click(ui.$('button[aria-label="Account"]'));
    return ui;
  }
  it('still has the menu item, so it does not come and go', async () => {
    const u = await lapsed();
    expect([...u.$$('[role="menu"] [role="menuitem"]')].some((b) => b.textContent!.includes('Users'))).toBe(true);
    u.close();
  });
  it('is sent through the sign-in service by itself on that page, not told it is not an admin or asked to sign out', async () => {
    sessionStorage.removeItem('todone.adminConfirm');
    const u = await lapsed();
    await u.go('#/admin');
    await u.settle();
    expect(u.$('.empty-state')!.textContent).toContain('Confirming you are an administrator');
    expect(u.$('.empty-state a.btn')!.getAttribute('href')).toBe('/auth/login?return=%2F%23%2Fadmin');
    expect(u.$('.empty-state')!.textContent).not.toContain('Sign out');
    expect(sessionStorage.getItem('todone.adminConfirm')).not.toBeNull(); // it tried, and will not again for a minute
    expect(u.$('.empty-state')!.textContent).not.toContain('Only for administrators');
    expect(u.server.calls.some((c) => c.path === '/api/admin/users')).toBe(false);
    u.close();
  });
  it('is not offered to people outside the group', async () => {
    const u = await boot({ user: { id: 'u-kim', username: 'kim', displayName: 'Kim' } });
    await u.click(u.$('button[aria-label="Account"]'));
    expect([...u.$$('[role="menu"] [role="menuitem"]')].some((b) => b.textContent!.includes('Users'))).toBe(false);
    u.close();
  });
});

describe('the Users page', () => {
  const sam = { id: 'u-sam', username: 'sam', displayName: 'Sam', isAdmin: true };
  async function page(admin: boolean, list: AdminUser[] | { status: number }) {
    ui = await boot({
      setup: (server) => {
        server.on('/api/me', () => ({ json: { ...sam, isAdmin: admin } }));
        server.on('/api/admin/users', () => ('status' in list ? { status: list.status, json: { error: 'admins only' } } : { json: { users: list } }));
      },
    });
    await ui.go('#/admin');
    await new Promise((r) => setTimeout(r, 10));
    await ui.settle();
  }

  it('lists each person with when they were last here, notifications, device and lists', async () => {
    const now = Date.now();
    await page(true, [
      person({ username: 'kim', displayName: 'Kim', lastSeenAt: new Date(now - 3 * D).toISOString(), devices: 1, platforms: ['Android · Chrome', 'Windows · Edge'], lists: 3 }),
      person({ username: 'lee', displayName: 'Lee', lastSeenAt: new Date(now - 5 * 60_000).toISOString(), devices: 0, tokens: 2, platforms: [] }),
      person({ username: 'old', displayName: 'Old', disabled: true, lastSeenAt: null }),
    ]);
    const cards = ui.$$('.admin-person');
    expect(cards.map((c) => c.querySelector('b')!.textContent)).toEqual(['Lee', 'Kim', 'Old']); // most recent first
    const kim = cards[1].textContent!;
    expect(kim).toContain('3 days ago');
    expect(kim).toContain('On, 1 device');
    expect(kim).toContain('Android · Chrome, Windows · Edge');
    expect(kim).toContain('3 lists owned');
    expect(cards[0].textContent).toContain('5 minutes ago');
    expect(cards[0].textContent).toContain('No device set up for notifications');
    expect(cards[0].textContent).toContain('2 connected apps');
    expect(cards[0].textContent).toContain('Not signed in anywhere right now');
    expect(cards[2].textContent).toContain('never');
    expect(cards[2].textContent).toContain('blocked');
    expect(ui.$('[aria-label="Summary"]')!.textContent).toContain('3people');
  });

  it('says how many files a person has attached and the room they take, only when there are some', async () => {
    await page(true, [person({ username: 'kim', displayName: 'Kim', files: 3, fileBytes: 1_572_864 }), person({ username: 'lee', displayName: 'Lee', files: 0, fileBytes: 0 })]);
    const text = (name: string) => ui.$$('.admin-person').find((c) => c.textContent!.includes(name))!.textContent!;
    expect(text('Kim')).toContain('3 files, 1.5 MB');
    expect(text('Lee')).not.toContain('Files');
  });

  it('is reached from the account menu, for an administrator only', async () => {
    await page(true, []);
    await ui.go('#/');
    await ui.click(ui.$('button[aria-label="Account"]'));
    expect(ui.find('[role="menuitem"]', 'Users')).not.toBeNull();
    ui.close();
    await page(false, { status: 403 });
    await ui.go('#/');
    await ui.click(ui.$('button[aria-label="Account"]'));
    expect(ui.find('[role="menuitem"]', 'Users')).toBeNull();
  });

  it('tells anyone else that it is for administrators, and does not ask the server', async () => {
    await page(false, { status: 403 });
    expect(ui.text()).toContain('Only for administrators');
    expect(ui.server.calls.some((c) => c.path === '/api/admin/users')).toBe(false);
  });

  it('shows the error, with a way to try again, when the server will not say', async () => {
    await page(true, { status: 500 });
    expect(ui.text()).toContain('Could not load');
    expect(ui.find('button', 'Try again')).not.toBeNull();
  });
});
