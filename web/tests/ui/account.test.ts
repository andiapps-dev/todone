// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
});

const openMenu = async () => ui.click(ui.$('button[aria-label="Account"]'));
const item = (text: string) => ui.find('[role="menu"] [role="menuitem"]', text);

describe('the account menu', () => {
  it('shows who is signed in, with their initial on the button', async () => {
    ui = await boot();
    expect(ui.$('button[aria-label="Account"]')!.textContent).toBe('S');
    await openMenu();
    expect(ui.$('.menu-head')!.textContent).toContain('Sam');
  });

  it('switches between Automatic, Light and Dark and remembers it', async () => {
    ui = await boot();
    await openMenu();
    const radios = ui.$$('[role="menu"] [role="menuitemradio"]');
    expect(radios.map((r) => r.textContent!.replace('✓', ''))).toEqual(['Automatic', 'Light', 'Dark']);
    expect(radios[0].getAttribute('aria-checked')).toBe('true');
    await ui.click(radios[2]);
    expect(document.documentElement.getAttribute('data-theme')).toBe('dark');
    expect(localStorage.getItem('todone.theme')).toBe('dark');
    await ui.click(ui.$$('[role="menu"] [role="menuitemradio"]')[1]);
    expect(document.documentElement.getAttribute('data-theme')).toBe('light');
    await ui.click(ui.$$('[role="menu"] [role="menuitemradio"]')[0]);
    expect(document.documentElement.hasAttribute('data-theme')).toBe(false);
    expect(localStorage.getItem('todone.theme')).toBeNull();
  });

  it('goes to Notifications and to Save links & connect apps', async () => {
    ui = await boot();
    await openMenu();
    await ui.click(item('Notifications'));
    expect(location.hash).toBe('#/notifications');
    await ui.go('#/');
    await openMenu();
    await ui.click(item('Save links'));
    expect(location.hash).toBe('#/connect');
  });

  it('syncs on request', async () => {
    ui = await boot();
    const before = ui.server.calls.filter((c) => c.path === '/api/sync/pull').length;
    await openMenu();
    await ui.click(item('Sync now'));
    await ui.settle(8);
    expect(ui.server.calls.filter((c) => c.path === '/api/sync/pull').length).toBeGreaterThan(before);
  });

  it('offers a download of everything the person has', async () => {
    ui = await boot();
    await openMenu();
    const link = ui.$('a[role="menuitem"].menu-link')!;
    expect(link.getAttribute('href')).toBe('/api/export');
    expect(link.getAttribute('download')).toBe('todone-export.json');
    expect(link.textContent).toBe('Export my data');
  });

  it('shows the app version, and the server\'s only when it differs', async () => {
    ui = await boot();
    await openMenu();
    const v = ui.$('.menu-version')!.textContent!;
    expect(v).toMatch(/^ToDone \d+\.\d+\.\d+/);
    expect(v).toContain('server 0.0.0-test'); // the fake server answers a different number
  });

  it('closes when something is chosen', async () => {
    ui = await boot();
    await openMenu();
    await ui.click(item('Sync now'));
    expect(ui.$('[role="menu"]')).toBeNull();
  });

  it('signs out', async () => {
    ui = await boot();
    await openMenu();
    await ui.click(item('Sign out'));
    await ui.settle(8);
    expect(ui.server.calls.some((c) => c.path === '/auth/logout' && c.method === 'POST')).toBe(true);
  });
});

describe('replaced edits', () => {
  const stamp = '0000000000001-0000-srv';
  async function withConflict(over: Record<string, unknown> = {}) {
    ui = await boot();
    const e = ui.app.engine!;
    const list = e.createList('Groceries');
    const task = e.addTask(list, 'Mine')!;
    await ui.settle();
    ui.server.on('/api/conflicts', (_b, method) =>
      method === 'GET'
        ? { json: { conflicts: [{ id: 7, listId: list, entityType: 'task', entityId: task, field: 'title', yourValue: '"Mine"', keptValue: '"Theirs"', yourStamp: stamp, keptStamp: stamp, ...over }] } }
        : undefined,
    );
    await ui.app.loadConflicts();
    await ui.settle();
    return { e, list, task };
  }

  it('is announced on the home page with a link to review it', async () => {
    await withConflict();
    const notice = ui.$('a.notice')!;
    expect(notice.textContent).toContain("1 of your edits was replaced by someone else's");
    expect(notice.getAttribute('href')).toBe('#/review');
  });

  it('counts several of them', async () => {
    // Served by the (fake) server rather than set on the app: the app loads its conflicts in the background, and
    // on a busy machine that load could land after a value set by hand and wipe it.
    const three = [1, 2, 3].map((id) => ({ id, listId: 'l', entityType: 'task', entityId: 't', field: 'title', yourValue: '"a"', keptValue: '"b"', yourStamp: 's', keptStamp: 's' }));
    ui = await boot({ setup: (server) => server.on('/api/conflicts', () => ({ json: { conflicts: three } })) });
    await ui.app.loadConflicts();
    for (let i = 0; i < 60 && !ui.$('a.notice'); i++) await ui.settle();
    expect(ui.$('a.notice')!.textContent).toContain('3 of your edits were replaced');
  });

  it('shows what was yours and what was kept', async () => {
    await withConflict();
    await ui.go('#/review');
    expect(ui.$('.conflicts .what')!.textContent).toContain('title');
    expect(ui.$('.conflicts .mine')!.textContent).toContain('Mine');
    expect(ui.$('.conflicts .theirs')!.textContent).toContain('Theirs');
    expect(ui.$('a.notice')).toBeNull(); // not shown on the review screen itself
  });

  it('Keep theirs dismisses it', async () => {
    await withConflict();
    await ui.go('#/review');
    ui.server.on('/api/conflicts/7/dismiss', () => ({ status: 204 }));
    await ui.clickText('.conflicts .btn', 'Keep theirs');
    expect(ui.server.calls.some((c) => c.path === '/api/conflicts/7/dismiss')).toBe(true);
    expect(ui.text()).toContain('No replaced edits');
  });

  it('Use mine puts the person\'s version back and dismisses it', async () => {
    const { e, task } = await withConflict();
    await ui.go('#/review');
    ui.server.on('/api/conflicts/7/dismiss', () => ({ status: 204 }));
    e.setTitle(task, 'Theirs');
    await ui.clickText('.conflicts .btn', 'Use mine');
    expect(e.task(task)!.title).toBe('Mine');
    expect(ui.$('.toast')!.textContent).toContain('Your version is back');
    expect(ui.text()).toContain('No replaced edits');
  });

  it('cannot put mine back for something that no longer exists', async () => {
    await withConflict({ entityId: '99999999-9999-4999-8999-999999999999' });
    await ui.go('#/review');
    expect(ui.$('.conflicts .what')!.textContent).toContain('no longer available');
    expect(ui.find('.conflicts .btn', 'Use mine')!.hasAttribute('disabled')).toBe(true);
  });

  it('says so when it cannot reach the server to finish', async () => {
    await withConflict();
    await ui.go('#/review');
    ui.server.on('/api/conflicts/7/dismiss', () => ({ status: 503, json: { error: 'down' } }));
    await ui.clickText('.conflicts .btn', 'Keep theirs');
    expect(ui.$('.toast')!.textContent).toContain('Connect to the internet');
    expect(ui.$$('.conflicts li')).toHaveLength(1); // still there to try again
  });
});
