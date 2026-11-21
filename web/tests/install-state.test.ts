// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

// The shared install state (banner, menu entry, help sheet). A fresh module each time, because it is a
// singleton that remembers what happened to it.
async function fresh(ua = 'Mozilla/5.0 (Linux; Android 14; Pixel) Chrome/126.0 Mobile Safari/537.36', standalone = false) {
  vi.resetModules();
  vi.stubGlobal('navigator', { userAgent: ua, platform: 'Linux armv8l', maxTouchPoints: 5, serviceWorker: {} });
  vi.stubGlobal('matchMedia', () => ({ matches: standalone }));
  window.matchMedia = (() => ({ matches: standalone })) as unknown as typeof window.matchMedia;
  const m = await import('../src/lib/install.svelte');
  m.install.init();
  return m.install;
}

const promptEvent = (outcome: 'accepted' | 'dismissed', fail = false) => {
  const e = new Event('beforeinstallprompt', { cancelable: true }) as Event & { prompt: () => Promise<void>; userChoice: Promise<{ outcome: string }> };
  e.prompt = async () => { if (fail) throw new Error('boom'); };
  e.userChoice = Promise.resolve({ outcome });
  return e;
};

beforeEach(() => localStorage.clear());
afterEach(() => vi.unstubAllGlobals());

describe('the install state shared by banner, menu and help', () => {
  it('has no browser prompt until the browser offers one, then keeps it for our own button', async () => {
    const i = await fresh();
    expect(i.canPrompt).toBe(false);
    const e = promptEvent('accepted');
    window.dispatchEvent(e);
    expect(e.defaultPrevented).toBe(true); // the browser's own mini-bar is suppressed
    expect(i.canPrompt).toBe(true);
  });
  it('shows the browser dialog and remembers an accepted install', async () => {
    const i = await fresh();
    window.dispatchEvent(promptEvent('accepted'));
    await i.start();
    expect(i.installed).toBe(true);
    expect(i.canPrompt).toBe(false); // a prompt can be used only once
    expect(i.helpOpen).toBe(false);
  });
  it('a dismissed dialog is not an install', async () => {
    const i = await fresh();
    window.dispatchEvent(promptEvent('dismissed'));
    await i.start();
    expect(i.installed).toBe(false);
  });
  it('falls back to the step-by-step help when the dialog cannot be shown', async () => {
    const i = await fresh();
    window.dispatchEvent(promptEvent('accepted', true));
    await i.start();
    expect(i.helpOpen).toBe(true);
  });
  it('opens the help straight away when the browser never offered a prompt', async () => {
    const i = await fresh();
    await i.start();
    expect(i.helpOpen).toBe(true);
  });
  it('notices the app being installed from the browser menu', async () => {
    const i = await fresh();
    window.dispatchEvent(promptEvent('accepted'));
    window.dispatchEvent(new Event('appinstalled'));
    expect(i.installed).toBe(true);
    expect(i.isInstalled).toBe(true);
    expect(i.canPrompt).toBe(false);
    expect(i.canOfferInstall).toBe(false);
  });
  it('an app already running installed is never asked to install', async () => {
    const i = await fresh(undefined, true);
    expect(i.isInstalled).toBe(true);
    expect(i.showBanner(Date.now())).toBe(false);
    expect(i.canOfferInstall).toBe(false);
  });
  it('offers install in the menu on a phone, but not on a desktop browser with nothing to offer', async () => {
    expect((await fresh()).canOfferInstall).toBe(true);
    const desktop = await fresh('Mozilla/5.0 (X11; Linux x86_64) Chrome/126.0 Safari/537.36');
    expect(desktop.canOfferInstall).toBe(false);
    window.dispatchEvent(promptEvent('accepted'));
    expect(desktop.canOfferInstall).toBe(true); // the browser offered a prompt, so there is something to do
  });
  it('dismissing hides the banner and is remembered across visits', async () => {
    const i = await fresh();
    const now = Date.now();
    expect(i.isDismissedNow(now)).toBe(false);
    i.dismiss(now);
    expect(i.isDismissedNow(now + 1000)).toBe(true);
    expect(localStorage.getItem('todone.installDismissed')).toBe(String(now));
    const next = await fresh(); // a later visit reads it back
    expect(next.isDismissedNow(now + 1000)).toBe(true);
  });
  it('still works when storage is blocked', async () => {
    const i = await fresh();
    const orig = Storage.prototype.setItem;
    Storage.prototype.setItem = () => { throw new Error('blocked'); };
    try {
      expect(() => i.dismiss(5)).not.toThrow();
      expect(i.isDismissedNow(6)).toBe(true); // for this visit at least
    } finally {
      Storage.prototype.setItem = orig;
    }
  });
});
