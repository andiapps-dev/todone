// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

let ui: Awaited<ReturnType<typeof boot>>;
let jumps: string[] = [];
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
  delete (Element.prototype as { scrollIntoView?: unknown }).scrollIntoView;
});

/** jsdom does not scroll, so remember which section was asked to come into view. */
function watchJumps(): void {
  jumps = [];
  Element.prototype.scrollIntoView = function (this: Element) {
    jumps.push(this.getAttribute('aria-label') ?? this.tagName);
  };
}
const sections = () => ui.$$('.settings > section').map((s) => s.getAttribute('aria-label'));
const theme = (name: string) => ui.$<HTMLInputElement>(`input[name="theme"][aria-label="${name}"]`)!;

describe('the Settings screen', () => {
  it('has what is about you first, then this device, connected apps, and how it looks', async () => {
    ui = await boot({ hash: '#/settings' });
    expect(sections()).toEqual(['Your picture', 'Your day', 'This device', 'Connected apps', 'Appearance']);
    expect(ui.$('section[aria-label="Your day"] button[aria-label^="Morning summary time"]')!.getAttribute('data-value')).toBe('07:00');
    const connect = ui.$('section[aria-label="Connected apps"] a[href="#/connect"]')!;
    expect(connect.classList.contains('btn')).toBe(true); // a button to be seen, not a line of small print
    expect(connect.textContent).toBe('Connect a browser or app');
  });

  it('switches between Automatic, Light and Dark and remembers it', async () => {
    ui = await boot({ hash: '#/settings' });
    expect(ui.$$('input[name="theme"]').map((r) => r.getAttribute('aria-label'))).toEqual(['Automatic', 'Light', 'Dark']);
    expect(theme('Automatic').checked).toBe(true);
    await ui.click(theme('Dark'));
    expect(document.documentElement.getAttribute('data-theme')).toBe('dark');
    expect(localStorage.getItem('todone.theme')).toBe('dark');
    await ui.go('#/');
    await ui.go('#/settings');
    expect(theme('Dark').checked).toBe(true); // still the one chosen
    await ui.click(theme('Light'));
    expect(document.documentElement.getAttribute('data-theme')).toBe('light');
    await ui.click(theme('Automatic'));
    expect(document.documentElement.hasAttribute('data-theme')).toBe(false);
    expect(localStorage.getItem('todone.theme')).toBeNull();
  });

  it('still shows what belongs to the device when the server cannot be reached for the rest', async () => {
    ui = await boot();
    ui.server.on('/api/settings', () => ({ status: 503, json: { error: 'down' } }));
    await ui.go('#/settings');
    expect(ui.$('[role="alert"]')!.textContent).toContain('need a connection');
    expect(ui.$('section[aria-label="This device"] .switch-row')).not.toBeNull();
    expect(theme('Automatic')).not.toBeNull();
  });

  it('opens at This device for the old Notifications address', async () => {
    ui = await boot();
    watchJumps(); // after boot: the harness puts its own stand-in there
    await ui.go('#/notifications');
    expect(ui.app.route).toEqual({ name: 'settings', section: 'device' });
    expect(jumps.at(-1)).toBe('This device');
  });

  it('opens at Connected apps when asked for that', async () => {
    ui = await boot();
    watchJumps();
    await ui.go('#/settings/sharing');
    expect(jumps.at(-1)).toBe('Connected apps');
  });

  it('does not move the page for someone who just opened Settings', async () => {
    ui = await boot();
    watchJumps();
    await ui.go('#/settings');
    expect(jumps).toEqual([]);
  });

  it('is where the Reminders list and the Connect page point', async () => {
    ui = await boot({ hash: '#/reminders' });
    expect(ui.find('a', 'Notification settings')!.getAttribute('href')).toBe('#/settings');
    await ui.go('#/connect');
    expect(ui.$('.share-pref')).toBeNull(); // chosen in one place only
    expect(ui.$('.connect a[href="#/settings/sharing"]')).not.toBeNull();
  });
});
