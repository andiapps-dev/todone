// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { AdminUser } from '../../src/lib/admin';
import { boot } from './harness';

vi.setConfig({ testTimeout: 20_000 });

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
});

const me = (o: object = {}) => ({ id: 'u-sam', username: 'sam', displayName: 'Sam', ...o });
const user = (o: Partial<AdminUser>): AdminUser => ({
  id: 'x', username: 'x', displayName: '', isAdmin: false, disabled: false, groups: [], lastLoginAt: null, lastSeenAt: null,
  createdAt: '2026-01-05T00:00:00Z', sessions: 0, devices: 0, lists: 0, notificationsOn: true, platforms: [], tokens: 0, ...o,
});

describe('changing my own password (a server that keeps passwords itself)', () => {
  async function settings(local: boolean) {
    ui = await boot({
      hash: '#/settings',
      setup: (s) => s.on('/api/me', () => ({ json: me(local ? { local: true } : {}) })),
    });
    await ui.settle();
  }
  const fill = async (cur: string, next: string, again: string) => {
    await ui.type(ui.$('#pw-current'), cur);
    await ui.type(ui.$('#pw-new'), next);
    await ui.type(ui.$('#pw-again'), again);
  };
  const submit = async () => {
    ui.$('section[aria-label="Password"] form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }));
    await ui.settle();
  };

  it('is only offered when this server keeps passwords', async () => {
    await settings(false);
    expect(ui.$('section[aria-label="Password"]')).toBeNull();
    ui.close();
    await settings(true);
    expect(ui.$('section[aria-label="Password"]')).not.toBeNull();
  });

  it('sends the old and new password, says so, and clears the boxes', async () => {
    await settings(true);
    ui.server.on('/api/me/password', () => ({ status: 204 }));
    await fill('old password!', 'a new password!', 'a new password!');
    await submit();
    expect(ui.server.calls.find((c) => c.path === '/api/me/password')!.body).toEqual({ current: 'old password!', new: 'a new password!' });
    expect(ui.text()).toContain('Password changed.');
    expect(ui.$<HTMLInputElement>('#pw-new')!.value).toBe('');
  });

  it('does not ask the server when the two new passwords differ', async () => {
    await settings(true);
    await fill('old password!', 'a new password!', 'something else!!');
    await submit();
    expect(ui.text()).toContain('The two new passwords are different.');
    expect(ui.server.calls.some((c) => c.path === '/api/me/password')).toBe(false);
  });

  it("shows the server's reason when it refuses, and keeps what was typed", async () => {
    await settings(true);
    ui.server.on('/api/me/password', () => ({ status: 403, json: { error: 'the current password is not right' } }));
    await fill('wrong one here', 'a new password!', 'a new password!');
    await submit();
    expect(ui.$('[role="alert"]')!.textContent).toContain('the current password is not right');
    expect(ui.text()).not.toContain('Password changed.');
    expect(ui.$<HTMLInputElement>('#pw-new')!.value).toBe('a new password!');
  });
});

// A button on kim's card (the cards are in the order of who was last here, so a position would not do).
const kimsButton = (label: string): HTMLButtonElement => {
  const card = ui.$$('li.admin-person').find((li) => li.textContent!.includes('kim'))!;
  return [...card.querySelectorAll('button')].find((b) => b.textContent === label)!;
};

describe('adding people on a server that keeps passwords', () => {
  const issued = { id: 'u-new', username: 'kim', link: 'https://todone.example/auth/link/abc', expiresInDays: 7 };
  async function page(local: boolean, users: AdminUser[], extra?: (s: typeof ui.server) => void) {
    ui = await boot({
      hash: '#/admin',
      setup: (s) => {
        s.on('/api/me', () => ({ json: me({ isAdmin: true, ...(local ? { local: true } : {}) }) }));
        s.on('/api/admin/users', () => ({ json: { users } }));
        extra?.(s);
      },
    });
    await new Promise((r) => setTimeout(r, 10));
    await ui.settle();
  }
  const submit = async () => {
    ui.$('section[aria-label="Add a person"] form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }));
    await ui.settle();
  };

  it('offers nothing of the kind with an identity provider', async () => {
    await page(false, [user({ id: 'u1', username: 'kim', local: false })]);
    expect(ui.$('section[aria-label="Add a person"]')).toBeNull();
    expect(ui.find('button', 'Reset password')).toBeNull();
    expect(ui.find('button', 'Make admin')).toBeNull();
  });

  it('adds someone and shows the one-time link to hand over', async () => {
    await page(true, [user({ id: 'u-sam', username: 'sam', isAdmin: true, local: true, hasPassword: true })], (s) =>
      s.on('/api/admin/people', () => ({ status: 201, json: issued })),
    );
    await ui.type(ui.$('#add-username'), 'kim');
    await ui.type(ui.$('#add-display'), 'Kim K');
    await ui.click(ui.$('section[aria-label="Add a person"] input[type="checkbox"]'));
    await submit();
    expect(ui.server.calls.find((c) => c.path === '/api/admin/people')!.body).toEqual({ username: 'kim', displayName: 'Kim K', isAdmin: true });
    const box = ui.$('[aria-label="Sign-in link"][role="status"]')!;
    expect(box.textContent).toContain('kim');
    expect(box.textContent).toContain('works once, for 7 days');
    expect(ui.$<HTMLInputElement>('input[readonly]')!.value).toBe(issued.link);
    expect(ui.$<HTMLInputElement>('#add-username')!.value).toBe('');
  });

  it('copies the link, and quietly falls back to selecting it by hand when it cannot', async () => {
    await page(true, [user({ id: 'u-sam', username: 'sam', isAdmin: true, local: true })], (s) => s.on('/api/admin/people', () => ({ status: 201, json: issued })));
    await ui.type(ui.$('#add-username'), 'kim');
    await submit();
    const write = vi.fn(async () => {});
    vi.stubGlobal('navigator', { ...navigator, clipboard: { writeText: write } });
    await ui.click(ui.find('button', 'Copy link'));
    expect(write).toHaveBeenCalledWith(issued.link);
    expect(ui.find('button', 'Copied')).not.toBeNull();
    vi.stubGlobal('navigator', { ...navigator, clipboard: { writeText: async () => { throw new Error('no'); } } });
    await ui.click(ui.find('button', 'Copied'));
    expect(ui.find('button', 'Copy link')).not.toBeNull();
    ui.$<HTMLInputElement>('input[readonly]')!.dispatchEvent(new FocusEvent('focus'));
  });

  it("shows the server's reason when a person cannot be added", async () => {
    await page(true, [user({ id: 'u-sam', username: 'sam', isAdmin: true, local: true })], (s) =>
      s.on('/api/admin/people', () => ({ status: 409, json: { error: 'that username is taken' } })),
    );
    await ui.type(ui.$('#add-username'), 'kim');
    await submit();
    expect(ui.$('[role="alert"]')!.textContent).toContain('that username is taken');
    expect(ui.$('[aria-label="Sign-in link"][role="status"]')).toBeNull();
  });

  it('gives a fresh link to someone, saying reset or new depending on whether they ever chose a password', async () => {
    await page(
      true,
      [
        user({ id: 'u-sam', username: 'sam', isAdmin: true, local: true, hasPassword: true }),
        user({ id: 'u-kim', username: 'kim', displayName: 'Kim', local: true, hasPassword: true }),
        user({ id: 'u-pen', username: 'pen', displayName: 'Pen', local: true, hasPassword: false }),
      ],
      (s) => s.on('/api/admin/users/u-kim/link', () => ({ json: { ...issued, id: 'u-kim' } })),
    );
    expect(ui.$$('button').filter((b) => b.textContent === 'New sign-in link')).toHaveLength(1);
    await ui.click(ui.find('button', 'Reset password'));
    expect(ui.server.calls.some((c) => c.path === '/api/admin/users/u-kim/link' && c.method === 'POST')).toBe(true);
    expect(ui.$('[aria-label="Sign-in link"][role="status"]')).not.toBeNull();
  });

  it('shows why a link could not be made', async () => {
    await page(true, [user({ id: 'u-kim', username: 'kim', local: true, hasPassword: true })], (s) =>
      s.on('/api/admin/users/u-kim/link', () => ({ status: 404, json: { error: 'not found' } })),
    );
    await ui.click(ui.find('button', 'Reset password'));
    expect(ui.$('[role="alert"]')!.textContent).toContain('not found');
  });

  it('makes someone an admin or takes it away, never offering it for yourself', async () => {
    let admin = false;
    await page(
      true,
      [user({ id: 'u-sam', username: 'sam', isAdmin: true, local: true, hasPassword: true }), user({ id: 'u-kim', username: 'kim', local: true, hasPassword: true })],
      (s) => {
        s.on('/api/admin/users/u-kim/role', (b) => {
          admin = (b as { isAdmin: boolean }).isAdmin;
          return { status: 204 };
        });
        s.on('/api/admin/users', () => ({
          json: { users: [user({ id: 'u-sam', username: 'sam', isAdmin: true, local: true, hasPassword: true }), user({ id: 'u-kim', username: 'kim', isAdmin: admin, local: true, hasPassword: true })] },
        }));
      },
    );
    expect(ui.$$('button').filter((b) => /admin$/.test(b.textContent!))).toHaveLength(1); // not for Sam, who is looking
    await ui.click(ui.find('button', 'Make admin'));
    expect(ui.server.calls.find((c) => c.path === '/api/admin/users/u-kim/role')!.body).toEqual({ isAdmin: true });
    await ui.settle();
    expect(ui.find('button', 'Remove admin')).not.toBeNull();
  });

  it('changes the name shown for someone, and can cancel', async () => {
    let shown = '';
    await page(
      true,
      [user({ id: 'u-sam', username: 'sam', isAdmin: true, local: true, hasPassword: true }), user({ id: 'u-kim', username: 'kim', displayName: 'Kim', local: true, hasPassword: true })],
      (s) => {
        s.on('/api/admin/users/u-kim/name', (b) => {
          shown = (b as { displayName: string }).displayName;
          return { json: { displayName: shown } };
        });
        s.on('/api/admin/users', () => ({
          json: { users: [user({ id: 'u-sam', username: 'sam', isAdmin: true, local: true, hasPassword: true }), user({ id: 'u-kim', username: 'kim', displayName: shown || 'Kim', local: true, hasPassword: true })] },
        }));
      },
    );
    const open = async () => ui.click(kimsButton('Change name'));
    await open();
    expect(ui.$<HTMLInputElement>('input[aria-label="Name for kim"]')!.value).toBe('Kim');
    await ui.click(ui.find('button', 'Cancel'));
    expect(ui.$('input[aria-label="Name for kim"]')).toBeNull();
    expect(ui.server.calls.some((c) => c.path === '/api/admin/users/u-kim/name')).toBe(false);
    await open();
    const box = ui.$<HTMLInputElement>('input[aria-label="Name for kim"]')!;
    await ui.type(box, '');
    box.value = 'Kim Park';
    box.dispatchEvent(new Event('input', { bubbles: true }));
    ui.$('form.admin-rename')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }));
    await ui.settle();
    expect(ui.server.calls.find((c) => c.path === '/api/admin/users/u-kim/name')!.body).toEqual({ displayName: 'Kim Park' });
    expect(ui.text()).toContain('Kim Park');
    expect(ui.$('form.admin-rename')).toBeNull();
  });

  it('blocks and unblocks someone, never offering it for yourself', async () => {
    let blocked = false;
    const people = () => [user({ id: 'u-sam', username: 'sam', isAdmin: true, local: true, hasPassword: true }), user({ id: 'u-kim', username: 'kim', disabled: blocked, local: true, hasPassword: true })];
    await page(true, people(), (s) => {
      s.on('/api/admin/users/u-kim/revoke', () => ((blocked = true), { status: 204 }));
      s.on('/api/admin/users/u-kim/restore', () => ((blocked = false), { status: 204 }));
      s.on('/api/admin/users', () => ({ json: { users: people() } }));
    });
    expect(ui.$$('button').filter((b) => /^(Block|Unblock)$/.test(b.textContent!))).toHaveLength(1);
    await ui.click(ui.find('button', 'Block'));
    await ui.settle();
    expect(ui.server.calls.some((c) => c.path === '/api/admin/users/u-kim/revoke')).toBe(true);
    expect(ui.text()).toContain('blocked');
    await ui.click(ui.find('button', 'Unblock'));
    await ui.settle();
    expect(ui.server.calls.some((c) => c.path === '/api/admin/users/u-kim/restore')).toBe(true);
    expect(ui.find('button', 'Unblock')).toBeNull();
  });

  it('offers no sign-in link for someone who is blocked, since they could not use it', async () => {
    await page(true, [user({ id: 'u-sam', username: 'sam', isAdmin: true, local: true, hasPassword: true }), user({ id: 'u-kim', username: 'kim', disabled: true, local: true, hasPassword: true }),
      user({ id: 'u-pen', username: 'pen', disabled: true, local: true, hasPassword: false }), user({ id: 'u-lee', username: 'lee', local: true, hasPassword: true })]);
    // Only people who are not blocked have a reset button.
    expect(ui.$$('button').filter((b) => b.textContent === 'Reset password')).toHaveLength(2); // sam and lee
    expect(ui.find('button', 'New sign-in link')).toBeNull(); // pen has no password but is blocked
    expect(ui.find('button', 'Unblock')).not.toBeNull();
  });

  it('shows why a name or a block could not be saved', async () => {
    await page(true, [user({ id: 'u-sam', username: 'sam', isAdmin: true, local: true }), user({ id: 'u-kim', username: 'kim', local: true })], (s) => {
      s.on('/api/admin/users/u-kim/name', () => ({ status: 400, json: { error: 'that name is too long' } }));
      s.on('/api/admin/users/u-kim/revoke', () => ({ status: 409, json: { error: 'database is down' } }));
    });
    await ui.click(kimsButton('Change name'));
    ui.$('form.admin-rename')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }));
    await ui.settle();
    expect(ui.$('[role="alert"]')!.textContent).toContain('too long');
    await ui.click(ui.find('button', 'Cancel'));
    await ui.click(ui.find('button', 'Block'));
    expect(ui.$('[role="alert"]')!.textContent).toContain('database is down');
  });

  it('shows why a role could not be changed', async () => {
    await page(true, [user({ id: 'u-sam', username: 'sam', isAdmin: true, local: true }), user({ id: 'u-kim', username: 'kim', isAdmin: true, local: true })], (s) =>
      s.on('/api/admin/users/u-kim/role', () => ({ status: 409, json: { error: 'there must be at least one admin' } })),
    );
    await ui.click(ui.find('button', 'Remove admin'));
    expect(ui.$('[role="alert"]')!.textContent).toContain('at least one admin');
  });
});
