// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
});

const sections = () => ui.$$('.settings section').map((s) => s.getAttribute('aria-label'));
const theme = (name: string) => ui.$<HTMLInputElement>(`input[name="theme"][aria-label="${name}"]`)!;

describe('the Settings screen', () => {
  it('has what is about you first, then this device, connected apps, and how it looks', async () => {
    ui = await boot({ hash: '#/settings' });
    expect(sections()).toEqual(['Your picture', 'Your day', 'This device', 'Appearance', 'Connected apps', 'Where shared things go', 'Install ToDone']);
    expect(ui.$('section[aria-label="Your day"] button[aria-label^="Morning summary time"]')!.getAttribute('data-value')).toBe('07:00');
    const connect = ui.$('section[aria-label="Connected apps"] a[href="#/connect"]')!;
    expect(connect.classList.contains('btn')).toBe(true); // a button to be seen, not a line of small print
    expect(connect.textContent).toBe('Manage integrations');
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

  const selected = () => ui.$$('.tabs .tab[aria-selected="true"]').map((t) => t.textContent);
  const shown = () => ui.$$('.settings [role="tabpanel"]').filter((p) => !p.hasAttribute('hidden')).map((p) => p.getAttribute('aria-label'));

  it('opens at This device for the old Notifications address', async () => {
    ui = await boot();
    await ui.go('#/notifications');
    expect(ui.app.route).toEqual({ name: 'settings', section: 'device' });
    expect(selected()).toEqual(['This device']);
    expect(shown()).toEqual(['This device']);
  });

  it('opens at Apps when asked for the sharing address', async () => {
    ui = await boot();
    await ui.go('#/settings/sharing');
    expect(selected()).toEqual(['Apps']);
  });

  it('groups settings in tabs, opening at You, and shows one group at a time', async () => {
    ui = await boot({ hash: '#/settings' });
    expect(ui.$$('.tabs .tab').map((t) => t.textContent)).toEqual(['You', 'This device', 'Apps']);
    expect(shown()).toEqual(['You']);
    await ui.clickText('.tabs .tab', 'Apps');
    expect(shown()).toEqual(['Apps']);
    expect(ui.$('section[aria-label="Install ToDone"]')).not.toBeNull();
    await ui.clickText('.tabs .tab', 'This device');
    expect(shown()).toEqual(['This device']);
  });

  it('is where the Reminders list and the Connect page point', async () => {
    ui = await boot({ hash: '#/reminders' });
    expect(ui.find('a', 'Notification settings')!.getAttribute('href')).toBe('#/settings');
    await ui.go('#/connect');
    expect(ui.$('.share-pref')).toBeNull(); // chosen in one place only
    expect(ui.$('.connect a[href="#/settings/sharing"]')).not.toBeNull();
  });
});

describe('Install ToDone in Settings', () => {
  const IOS = 'Mozilla/5.0 (iPhone; CPU iPhone OS 17_5 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.5 Mobile/15E148 Safari/604.1';
  const original = navigator.userAgent;
  afterEach(() => Object.defineProperty(navigator, 'userAgent', { value: original, configurable: true }));
  const card = () => ui.$('section[aria-label="Install ToDone"]')!;

  it('offers the steps where the browser cannot install by itself, and is gone from the account menu', async () => {
    Object.defineProperty(navigator, 'userAgent', { value: IOS, configurable: true });
    ui = await boot({ hash: '#/settings' });
    await ui.clickText('.tabs .tab', 'Apps');
    expect(card().textContent).toContain('Home Screen');
    await ui.clickText('section[aria-label="Install ToDone"] .btn', 'Show me how');
    expect(ui.$('.sheet')!.textContent).toContain('Install ToDone');
    await ui.go('#/');
    await ui.click(ui.$('button[aria-label="Account"]'));
    expect([...ui.$$('[role="menu"] [role="menuitem"]')].some((b) => b.textContent!.includes('Install'))).toBe(false);
  });

  it('says so when this browser has no way to install', async () => {
    ui = await boot({ hash: '#/settings' });
    expect(card().textContent).toMatch(/no way to install|installed on this device/);
  });
});
