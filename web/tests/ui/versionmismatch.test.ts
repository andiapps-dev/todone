// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { MISMATCH_RELOADED } from '../../src/lib/reloadapp';
import { boot } from './harness';

vi.setConfig({ testTimeout: 20_000 });

// A page that stays open keeps running the code it loaded with. When the server is updated underneath it, that old page
// can save things the old way to a server that now expects the new way. Every reply says which build the server runs;
// a page that is not that build must say so, in the middle of the screen, and stop sending anything.

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
  try {
    sessionStorage.clear();
  } catch {
    /* ignore */
  }
});

const THIS_BUILD = __BUILD_ID__;
const THIS_VERSION = __APP_VERSION__;
const server = (build: string | null, version: string | null = THIS_VERSION): Record<string, string> => {
  const h: Record<string, string> = {};
  if (build !== null) h['X-ToDone-Build'] = build;
  if (version !== null) h['X-ToDone-Version'] = version;
  return h;
};
const dialog = () => ui.$('.mismatch-card[role="alertdialog"]');
const pushes = () => ui.server.calls.filter((c) => c.path === '/api/sync/push');

describe('a page that is the build the server runs', () => {
  it('says nothing', async () => {
    ui = await boot({ setup: (s) => (s.headers = server(THIS_BUILD)) });
    expect(dialog()).toBeNull();
    expect(ui.app.buildMismatch).toBeNull();
  });

  it('says nothing when the server does not say which build it runs (no app built into it, or an older server)', async () => {
    ui = await boot({ setup: (s) => (s.headers = server(null, null)) });
    expect(dialog()).toBeNull();
    ui.server.headers = server(null, '9.9.9'); // a release number alone is not enough to call it a mismatch
    await ui.app.engine!.sync();
    expect(dialog()).toBeNull();
  });
});

describe('a page that is not', () => {
  it('stops everything with a message in the middle of the screen that cannot be dismissed', async () => {
    ui = await boot({ setup: (s) => (s.headers = server('1.9.0-someotherbuild')) });
    const card = dialog()!;
    expect(card).not.toBeNull();
    expect(card.getAttribute('aria-modal')).toBe('true');
    expect(card.textContent).toContain('ToDone has been rebuilt');
    expect(card.textContent).toContain('could save things the wrong way round');
    expect(card.textContent).toContain('Nothing you have done is lost');
    // a way to act, and no way to ignore it
    expect(ui.$$('.mismatch-card button').map((b) => b.textContent!.trim())).toEqual(['Reload now']);
    expect(ui.$('.mismatch-card [aria-label="Close"], .mismatch-card .sheet-close')).toBeNull();
    await ui.key(document.body, 'Escape');
    expect(dialog()).not.toBeNull();
    // The dialog has the focus, not the button: typing when it appears must not press Reload by accident.
    expect(document.activeElement).toBe(dialog());
    expect(document.activeElement).not.toBe(ui.find('.mismatch-card button', 'Reload now'));
  });

  it('switches off everything behind it, for the keyboard, a screen reader and a tap', async () => {
    ui = await boot({ setup: (s) => (s.headers = server('1.9.0-someotherbuild')) });
    expect(ui.$('.shell')!.hasAttribute('inert')).toBe(true);
    expect(ui.$('.mismatch-scrim')!.closest('[inert]')).toBeNull(); // but not the dialog itself
  });

  it('says whether the page is older than the server, with both numbers', async () => {
    ui = await boot({ setup: (s) => (s.headers = server('99.0.0-x', '99.0.0')) });
    expect(dialog()!.textContent).toContain('ToDone has been updated');
    expect(dialog()!.textContent).toContain(`this page is ${THIS_VERSION}, the server is 99.0.0`);
  });

  it('says so when the page is newer than the server', async () => {
    ui = await boot({ setup: (s) => (s.headers = server('0.0.1-x', '0.0.1')) });
    expect(dialog()!.textContent).toContain('This page and the server do not match');
    expect(dialog()!.textContent).toContain('newer than the server');
  });

  it('appears while the page is in use, when the server is updated underneath it', async () => {
    ui = await boot({ setup: (s) => (s.headers = server(THIS_BUILD)) });
    expect(dialog()).toBeNull();
    ui.server.headers = server('99.0.0-new', '99.0.0'); // the server is redeployed
    await ui.app.engine!.sync(); // the next thing the page says to it
    await ui.settle();
    expect(dialog()).not.toBeNull();
    expect(dialog()!.textContent).toContain('ToDone has been updated');
  });

  it('stops sending at once, keeps what was done on this device, and sends nothing more', async () => {
    ui = await boot({ setup: (s) => (s.headers = server(THIS_BUILD)) });
    await ui.add('New list name', 'Chores');
    await ui.app.engine!.sync();
    const before = pushes().length;
    ui.server.headers = server('99.0.0-new', '99.0.0');
    await ui.app.engine!.sync();
    await ui.settle();
    expect(ui.app.engine!.syncIsPaused).toBe(true);
    // Syncing and writes only: a background read still on its way from startup may land at any moment, and is harmless.
    const sends = () => ui.server.calls.filter((c) => c.method !== 'GET' || c.path.startsWith('/api/sync/')).length;
    const calls = sends();
    // more work is possible in principle (a timer, a nudge, a tap that got through): none of it reaches the server
    const e = ui.app.engine!;
    const list = e.listIds()[0];
    e.addTask(list, 'Made after the server changed');
    await e.sync();
    await new Promise((r) => setTimeout(r, 800)); // longer than the delay before an edit is sent
    expect(sends()).toBe(calls);
    expect(pushes().length).toBe(before);
    expect(e.status.pending).toBeGreaterThan(0); // still waiting, on this device, for a page that is the right build
    expect(e.tasks(list, null).map((t) => t.title)).toContain('Made after the server changed');
  });

  it('is shown, and sends nothing, when the server refuses a write as out of date (426)', async () => {
    ui = await boot({ setup: (s) => (s.headers = server(THIS_BUILD)) });
    await ui.add('New list name', 'Chores');
    await ui.app.engine!.sync();
    ui.server.headers = server('99.0.0-new', '99.0.0');
    ui.server.on('/api/sync/push', () => ({ status: 426, json: { error: 'this page is out of date: reload it' } }));
    const e = ui.app.engine!;
    const before = pushes().length;
    e.addTask(e.listIds()[0], 'Sent by an old page');
    await e.sync();
    await ui.settle();
    expect(dialog()).not.toBeNull();
    await e.sync();
    await e.sync();
    expect(pushes().length).toBe(before + 1); // the one refused, and no retries
  });

  it('is noticed on the very first reply, before the app has finished starting', async () => {
    ui = await boot({ setup: (s) => (s.headers = server('1.9.0-other')) });
    expect(ui.app.buildMismatch).not.toBeNull();
    expect(ui.app.engine!.syncIsPaused).toBe(true); // the engine did not exist yet when the reply came; it is paused when made
  });
});

describe('reloading by itself', () => {
  it('says it is reloading and does so after a few seconds, with nobody pressing anything', async () => {
    ui = await boot({ setup: (s) => (s.headers = server('99.0.0-new', '99.0.0')) });
    const restart = vi.fn();
    ui.app.restart = restart;
    expect(dialog()!.textContent).toContain('Reloading now…');
    expect(restart).not.toHaveBeenCalled(); // a moment to read it first
    await vi.waitFor(() => expect(restart).toHaveBeenCalledTimes(1), { timeout: 8000 });
    expect(sessionStorage.getItem(MISMATCH_RELOADED)).toBe('99.0.0-new');
  });

  it('waits while there are words typed into a box and not sent, and says so', async () => {
    ui = await boot({ setup: (s) => (s.headers = server(THIS_BUILD)) });
    const box = document.createElement('input');
    box.value = 'half a task';
    document.body.append(box);
    const restart = vi.fn();
    ui.app.restart = restart;
    ui.server.headers = server('99.0.0-new', '99.0.0');
    await ui.app.engine!.sync();
    await ui.settle();
    await new Promise((r) => setTimeout(r, 4500));
    expect(restart).not.toHaveBeenCalled();
    expect(dialog()!.textContent).toContain('as soon as you finish typing');
    box.value = '';
    await vi.waitFor(() => expect(restart).toHaveBeenCalledTimes(1), { timeout: 4000 });
    box.remove();
  });

  it('does not keep reloading when the browser is still serving old files: it offers to clear them instead', async () => {
    ui = await boot({ before: () => sessionStorage.setItem(MISMATCH_RELOADED, '99.0.0-new'), setup: (s) => (s.headers = server('99.0.0-new', '99.0.0')) });
    const restart = vi.fn();
    ui.app.restart = restart;
    await new Promise((r) => setTimeout(r, 4000));
    expect(restart).not.toHaveBeenCalled();
    expect(dialog()!.textContent).not.toContain('Reloading now');
  });
});

describe('getting out of it', () => {
  it('Reload now asks the browser for the new files and then reloads, remembering which build it reloaded for', async () => {
    ui = await boot({ setup: (s) => (s.headers = server('99.0.0-new', '99.0.0')) });
    const restart = vi.fn();
    ui.app.restart = restart;
    await ui.click(ui.find('.mismatch-card button', 'Reload now'));
    await vi.waitFor(() => expect(restart).toHaveBeenCalledTimes(1));
    expect(sessionStorage.getItem(MISMATCH_RELOADED)).toBe('99.0.0-new');
  });

  it('does not reload twice if it is pressed twice', async () => {
    ui = await boot({ setup: (s) => (s.headers = server('99.0.0-new', '99.0.0')) });
    const restart = vi.fn();
    ui.app.restart = restart;
    const b = ui.find('.mismatch-card button', 'Reload now')!;
    b.click();
    b.click();
    await vi.waitFor(() => expect(restart).toHaveBeenCalled());
    expect(restart).toHaveBeenCalledTimes(1);
  });

  it('if the reloaded page is still not the build, it says the browser is keeping the old files and offers to clear them', async () => {
    ui = await boot({ before: () => sessionStorage.setItem(MISMATCH_RELOADED, '99.0.0-new'), setup: (s) => (s.headers = server('99.0.0-new', '99.0.0')) });
    expect(ui.app.stillMismatched).toBe(true);
    expect(dialog()!.textContent).toContain('keeping the old app files');
    expect(ui.$$('.mismatch-card button').map((b) => b.textContent!.trim())).toEqual(['Clear the app files and reload', 'Just reload']);
    const restart = vi.fn();
    ui.app.restart = restart;
    await ui.click(ui.find('.mismatch-card button', 'Clear the app files'));
    await vi.waitFor(() => expect(restart).toHaveBeenCalledTimes(1));
    expect(sessionStorage.getItem(MISMATCH_RELOADED)).toBeNull(); // a fresh start
  });

  it('a reload made for an earlier build does not count: it is the first time for this one', async () => {
    ui = await boot({ before: () => sessionStorage.setItem(MISMATCH_RELOADED, '1.9.0-old'), setup: (s) => (s.headers = server('99.0.0-new', '99.0.0')) });
    expect(ui.app.stillMismatched).toBe(false);
    expect(ui.$$('.mismatch-card button').map((b) => b.textContent!.trim())).toEqual(['Reload now']);
  });
});
