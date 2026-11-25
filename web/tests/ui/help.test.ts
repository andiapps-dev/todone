// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import voice from '../../testdata/help-voice.json';
import { ROLE_HELP } from '../../src/lib/roles';
import { ROW_SHORTCUTS } from '../../src/lib/rowkeys';
import { SHORTCUTS } from '../../src/lib/shortcuts';
import { extract } from '../../src/lib/spoken';
import { boot } from './harness';

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
});

const topics = () => ui.$$('.help summary').map((s) => s.textContent!.trim());
const topic = (name: string) => ui.$$('.help details').find((d) => d.querySelector('summary')!.textContent!.trim() === name)!;
const words = (el: Element) => el.textContent!.replace(/\s+/g, ' ');

describe('the Help page', () => {
  it('is reached from the account menu', async () => {
    ui = await boot();
    await ui.click(ui.$('button[aria-label="Account"]'));
    await ui.click(ui.find('[role="menu"] [role="menuitem"]', 'Help'));
    expect(location.hash).toBe('#/help');
    expect(topics()).toEqual(['Adding tasks', 'Adding by voice', 'Working with tasks', 'Sharing a list', 'Today, and who is shown', 'Reminders and notifications', 'Saving links', 'Keyboard shortcuts']);
  });

  it('lists every keyboard shortcut the app has', async () => {
    ui = await boot({ hash: '#/help' });
    const listed = [...topic('Keyboard shortcuts').querySelectorAll('dl.shortcuts dt')].map((d) => d.textContent!.trim());
    expect(listed).toEqual([...SHORTCUTS, ...ROW_SHORTCUTS].map((s) => s.keys));
  });

  it('shows the voice examples and describes the roles as the sharing screen does', async () => {
    ui = await boot({ hash: '#/help' });
    for (const ex of voice.examples) expect(words(topic('Adding by voice'))).toContain(`“${ex.say}”`);
    for (const text of Object.values(ROLE_HELP)) expect(words(topic('Sharing a list'))).toContain(text);
  });

  it('links to pages that exist', async () => {
    ui = await boot({ hash: '#/help' });
    const links = ui.$$('.help a').map((a) => a.getAttribute('href')!);
    expect(links.length).toBeGreaterThanOrEqual(3);
    for (const href of links) {
      await ui.go(href);
      expect(ui.app.route.name, href).not.toBe('lists'); // an address nobody knows falls back to the lists
      await ui.go('#/help');
    }
  });

  it('gives dated examples the app understands as dated', () => {
    const now = new Date('2026-11-25T08:00:00');
    for (const say of voice.dates) {
      const s = extract(say.replace(/^Add /, ''), now);
      expect(Boolean(s.due || s.remind || s.repeat), say).toBe(true);
    }
  });
});
