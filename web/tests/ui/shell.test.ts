// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
  Object.defineProperty(navigator, 'userAgent', { value: 'Mozilla/5.0 (jsdom)', configurable: true });
  history.replaceState(null, '', '/');
});

const SAM = { id: 'u-sam', username: 'sam', displayName: 'Sam' };

describe('starting up', () => {
  it('asks a signed-out visitor to sign in, going back to the front page after', async () => {
    ui = await boot({ user: null });
    expect(ui.text()).toContain('Sign in');
    expect(ui.$('a.btn.primary')!.getAttribute('href')).toBe('/auth/login?return=%2F');
  });

  it('remembers where a shared page was going when sign-in is needed', async () => {
    ui = await boot({ user: null, before: () => history.replaceState(null, '', '/share?title=x') });
    expect(ui.$('a.btn.primary')!.getAttribute('href')).toContain(encodeURIComponent('/share?title=x'));
  });

  it('with no connection and nobody remembered, asks to connect once', async () => {
    ui = await boot({ online: false });
    expect(ui.text()).toContain("You're offline");
    expect(ui.$('.gate .btn')!.textContent).toBe('Try again');
  });

  it('with no connection but a remembered person, opens their lists from the device', async () => {
    ui = await boot({ online: false, user: SAM, before: () => localStorage.setItem('todone.user', JSON.stringify(SAM)) });
    expect(ui.app.phase).toBe('ready');
    expect(ui.text()).toContain('No lists yet');
    expect(ui.$('.pill.offline')!.textContent).toContain('Offline');
  });

  it('shows what went wrong when the server answers something unexpected', async () => {
    ui = await boot({ setup: (s) => s.on('/api/me', () => ({ status: 400, json: { error: 'bad cookie' } })) });
    expect(ui.text()).toContain('Something went wrong');
    expect(ui.text()).toContain('bad cookie');
  });

  it('a person remembered from last time is used while the server is unwell', async () => {
    ui = await boot({ user: SAM, before: () => localStorage.setItem('todone.user', JSON.stringify(SAM)), setup: (s) => s.on('/api/me', () => ({ status: 503, json: {} })) });
    expect(ui.app.phase).toBe('ready');
    expect(ui.app.user!.username).toBe('sam');
  });

  it('goes back to the list the person was last in when the app is opened fresh', async () => {
    ui = await boot();
    await ui.add('New list name', 'Groceries');
    await ui.settle(10); // let the device finish saving before the "relaunch"
    const place = location.hash;
    expect(place).toMatch(/^#\/l\//);
    // Relaunch: same device storage, front door address.
    const user = ui.app.user!;
    const saved = Object.fromEntries(Object.entries(localStorage));
    ui.close();
    ui = await boot({ user, before: () => {
      for (const [k, v] of Object.entries(saved)) localStorage.setItem(k, v);
    } });
    expect(location.hash).toBe(place);
  });

  it('a newer app version is announced as reloading now, with a button to do it sooner', async () => {
    ui = await boot();
    ui.app.updateReady = true;
    await ui.settle();
    const text = ui.$('.update-notice')!.textContent!.replace(/\s+/g, ' ');
    expect(text).toContain('A new version of ToDone is ready. Reloading now…');
    expect(text).toContain('Reload now');
    expect(ui.$('.update-notice')!.getAttribute('role')).toBe('status');
    expect(ui.$('.update-notice button')!.textContent).toBe('Reload now');
  });

  it('says so when the reload is being held back for words that are typed and not sent', async () => {
    ui = await boot();
    ui.app.updateReady = true;
    ui.app.updateHeld = true;
    await ui.settle();
    expect(ui.$('.update-notice')!.textContent).toContain('Reloading as soon as you finish typing.');
  });
});

describe('the sync status', () => {
  it('is a quiet dot when all is well', async () => {
    ui = await boot();
    expect(ui.$('.sync-dot')!.getAttribute('aria-label')).toBe('Up to date');
  });

  it('says Offline with how many changes are waiting', async () => {
    ui = await boot();
    ui.server.on('/api/sync/', () => {
      throw new TypeError('offline');
    });
    ui.app.engine!.createList('L');
    await ui.app.engine!.sync();
    await ui.settle(8);
    expect(ui.$('.pill.offline')!.textContent).toMatch(/Offline · \d+ waiting/);
  });

  it('says Signed out with a way back in', async () => {
    ui = await boot();
    ui.server.signedIn = false;
    await ui.app.engine!.sync();
    await ui.settle(8);
    expect(ui.$('.pill.signedOut')!.textContent).toContain('Signed out');
    expect(ui.$('a.btn.primary[href^="/auth/login"]')).not.toBeNull();
  });

  it('says there is a sync problem when the server refuses what was sent', async () => {
    ui = await boot();
    ui.server.on('/api/sync/pull', () => ({ status: 400, json: { error: 'bad cursors' } }));
    await ui.app.engine!.sync();
    await ui.settle(8);
    expect(ui.$('.pill.error')!.textContent).toContain('Sync problem');
    expect(ui.$('.pill.error')!.getAttribute('title')).toContain('bad cursors');
  });
});

describe('the reminders bell', () => {
  it('shows how many reminders are due', async () => {
    ui = await boot();
    const e = ui.app.engine!;
    const list = e.createList('L');
    const task = e.addTask(list, 'Milk')!;
    expect(ui.$('a.bell')!.getAttribute('aria-label')).toBe('Reminders');
    expect(ui.$('a.bell b')).toBeNull();
    e.addReminder(task, new Date(Date.now() - 60_000).toISOString());
    await ui.settle();
    expect(ui.$('a.bell')!.getAttribute('aria-label')).toBe('1 reminders due');
    expect(ui.$('a.bell b')!.textContent).toBe('1');
    expect(ui.$('a.bell')!.getAttribute('href')).toBe('#/reminders');
  });
});

describe('the install banner and help', () => {
  const IOS = 'Mozilla/5.0 (iPhone; CPU iPhone OS 17_5 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.5 Mobile/15E148 Safari/604.1';
  const ANDROID = 'Mozilla/5.0 (Linux; Android 14; Pixel) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0 Mobile Safari/537.36';

  it('offers iPhone users the steps, and "Not now" hides it for a while', async () => {
    Object.defineProperty(navigator, 'userAgent', { value: IOS, configurable: true });
    ui = await boot();
    ui.app.engine!.createList('L'); // a banner belongs on the lists page
    await ui.settle();
    expect(ui.$('aside.install-banner')).not.toBeNull();
    expect(ui.$('.install-banner .btn.primary')!.textContent).toBe('Show me how');
    await ui.clickText('.install-banner .btn', 'Not now');
    expect(ui.$('aside.install-banner')).toBeNull();
    expect(localStorage.getItem('todone.installDismissed')).not.toBeNull();
  });

  it('shows the manual steps in a sheet and closes it again', async () => {
    Object.defineProperty(navigator, 'userAgent', { value: IOS, configurable: true });
    ui = await boot();
    await ui.clickText('.install-banner .btn', 'Show me how');
    expect(ui.$('.sheet')!.textContent).toContain('Install ToDone');
    expect(ui.$$('.install-steps li').length).toBeGreaterThan(1);
    await ui.clickText('.sheet .btn', 'Done');
    expect(ui.$('.sheet')).toBeNull();
  });

  it('uses the browser\'s own install dialog where it offers one', async () => {
    Object.defineProperty(navigator, 'userAgent', { value: ANDROID, configurable: true });
    ui = await boot();
    const prompt = vi.fn(async () => {});
    const e = new Event('beforeinstallprompt', { cancelable: true }) as Event & { prompt: () => Promise<void>; userChoice: Promise<{ outcome: string }> };
    e.prompt = prompt;
    e.userChoice = Promise.resolve({ outcome: 'accepted' });
    window.dispatchEvent(e);
    await ui.settle();
    expect(ui.$('.install-banner .btn.primary')!.textContent).toBe('Install');
    await ui.clickText('.install-banner .btn', 'Install');
    expect(prompt).toHaveBeenCalled();
    expect(ui.$('aside.install-banner')).toBeNull(); // installed
  });
});

describe('saving something shared to ToDone', () => {
  const shareUrl = (q: Record<string, string>) => '/share?' + new URLSearchParams(q).toString();
  const boot2 = async (q: Record<string, string>) => {
    ui = await boot({ before: () => history.replaceState(null, '', shareUrl(q)) });
    return ui;
  };

  it('offers each list to save to, and saving puts the link at the top with its title', async () => {
    ui = await boot({ before: () => history.replaceState(null, '', shareUrl({ title: 'Great article', url: 'https://example.com/a?x=1#frag', text: 'read later' })) });
    const e = ui.app.engine!;
    const l1 = e.createList('Watch later');
    e.createList('Home');
    e.addTask(l1, 'Older');
    await ui.settle();
    expect(ui.app.route.name).toBe('share');
    expect(ui.$<HTMLInputElement>('#share-title')!.value).toBe('Great article');
    expect(ui.$$('.share-pick').map((b) => b.textContent!.trim()).sort()).toEqual(['Home', 'Watch later']);
    await ui.click(ui.find('.share-pick', 'Watch later'));
    expect(ui.$('.toast')!.textContent).toContain('Saved to Watch later.');
    expect(ui.titles()[0]).toBe('Great article');
    expect(e.taskWithUrl(l1, 'https://example.com/a?x=1')).toBeTruthy();
  });

  it('files what is shared in the list’s Look at later category, when it has one', async () => {
    await boot2({ title: 'Article', url: 'https://example.com/b' });
    const e = ui.app.engine!;
    const inbox = e.createList('Inbox');
    const plain = e.createList('Plain');
    e.createCategory(inbox, 'To review');
    const later = e.createCategory(inbox, 'Look at later');
    await ui.settle();
    await ui.click(ui.find('.share-pick', 'Inbox'));
    expect(ui.$('.toast')!.textContent).toContain('Saved to Inbox · Look at later.');
    expect(e.taskWithUrl(inbox, 'https://example.com/b')!.categoryId).toBe(later);
    expect(e.taskWithUrl(plain, 'https://example.com/b')).toBeUndefined();
  });

  it('saving the same link twice says it is already there and opens it', async () => {
    await boot2({ title: 'Article', url: 'https://example.com/a' });
    const e = ui.app.engine!;
    const list = e.createList('Watch later');
    e.addTask(list, 'Article', { url: 'https://example.com/a' });
    await ui.settle();
    await ui.click(ui.find('.share-pick', 'Watch later'));
    expect(ui.$('.toast')!.textContent).toContain('Already in Watch later.');
    expect(location.hash).toContain('/t/');
  });

  it('makes a new list by name, and reuses one that already has that name', async () => {
    await boot2({ title: 'Article', url: 'https://example.com/a' });
    const e = ui.app.engine!;
    const existing = e.createList('Watch later');
    await ui.settle();
    await ui.add('New list name', 'watch LATER'); // same name, any case: no second list
    expect(e.listIds()).toEqual([existing]);
    expect(ui.$('.toast')!.textContent).toContain('Saved to Watch later.');
  });

  it('creates a list that does not exist yet', async () => {
    await boot2({ title: 'Article', url: 'https://example.com/a' });
    await ui.add('New list name', 'Reading');
    expect(ui.app.engine!.listIds()).toHaveLength(1);
    expect(ui.$('.toast')!.textContent).toContain('Saved to Reading.');
  });

  it('asks for a title when there is nothing to call it', async () => {
    await boot2({ text: 'just words' });
    const list = ui.app.engine!.createList('Notes');
    await ui.settle();
    await ui.type(ui.$('#share-title'), '   ');
    await ui.click(ui.find('.share-pick', 'Notes'));
    expect(ui.$('[role="alert"]')!.textContent).toBe('Give it a title.');
    expect(ui.app.engine!.tasks(list, null)).toHaveLength(0);
  });

  it('uses the address as the title when no title was shared', async () => {
    await boot2({ url: 'https://example.com/a' });
    const list = ui.app.engine!.createList('Notes');
    await ui.settle();
    await ui.type(ui.$('#share-title'), '');
    await ui.click(ui.find('.share-pick', 'Notes'));
    expect(ui.app.engine!.tasks(list, null)[0].title).toBe('example.com');
  });

  it('Cancel leaves without saving, and lists put the last used one first', async () => {
    await boot2({ title: 'Article', url: 'https://example.com/a' });
    const e = ui.app.engine!;
    e.createList('Alpha');
    const beta = e.createList('Beta');
    localStorage.setItem('todone.shareList', beta);
    await ui.settle();
    expect(ui.$$('.share-pick')[0].textContent).toContain('Beta');
    await ui.clickText('.btn.small', 'Cancel');
    expect(ui.app.route.name).toBe('lists');
    expect(e.tasks(beta, null)).toHaveLength(0);
  });
});

describe('signing out', () => {
  it('stops reminders, signs out on the server and forgets the person on this device', async () => {
    ui = await boot();
    ui.app.engine!.createList('L');
    await ui.settle(8);
    vi.stubGlobal('confirm', () => true); // in case a change was still on its way out
    await ui.app.signOut();
    await ui.settle(4);
    expect(ui.server.calls.some((c) => c.path === '/auth/logout')).toBe(true);
    expect(ui.app.phase).toBe('signedOut');
    expect(localStorage.getItem('todone.user')).toBeNull();
  });

  it('warns first when changes have not synced, and stays signed in if declined', async () => {
    ui = await boot();
    ui.server.on('/api/sync/', () => {
      throw new TypeError('offline');
    });
    ui.app.engine!.createList('L');
    await ui.settle(4);
    vi.stubGlobal('confirm', vi.fn(() => false));
    await ui.app.signOut();
    expect(confirm).toHaveBeenCalled();
    expect(ui.app.phase).toBe('ready');
    expect(ui.server.calls.some((c) => c.path === '/auth/logout')).toBe(false);
  });

  it('cannot sign out without a connection, and says so', async () => {
    ui = await boot();
    ui.server.on('/auth/logout', () => ({ status: 503, json: {} }));
    await ui.app.signOut();
    expect(ui.$('.toast')!.textContent).toContain('Connect to the internet to sign out.');
    expect(ui.app.phase).toBe('ready');
  });
});
