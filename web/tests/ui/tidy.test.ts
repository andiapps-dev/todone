// @vitest-environment jsdom
import { readFileSync } from 'node:fs';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
});

const css = () => readFileSync('src/app.css', 'utf8');

describe('on a computer', () => {
  it('keeps the account button and the home button in the top bar, and only drops the second "ToDone"', async () => {
    ui = await boot();
    expect(ui.$('.topbar button[aria-label="Account"]')).not.toBeNull();
    expect(ui.$('.sidebar button[aria-label="Account"]')).toBeNull();
    await ui.go('#/today');
    expect(ui.$('.topbar a.home-btn')).not.toBeNull();
    expect(css()).toMatch(/\.shell\.with-sidebar \.topbar a\.brand \{ display: none; \}/);
    expect(css()).not.toMatch(/a\.home-btn \{ display: none/);
  });
});

describe('a list and a task in it', () => {
  async function inList() {
    ui = await boot();
    await ui.add('New list name', 'Groceries');
    await ui.add('New task', 'Costco');
    return ui.app.engine!;
  }

  it('makes the list name small inside a task', async () => {
    const e = await inList();
    expect(ui.$('.topbar')!.classList.contains('sub')).toBe(false);
    const list = e.listIds()[0];
    await ui.go(`#/l/${list}/z/${e.tasks(list, null)[0].id}`);
    expect(ui.$('.topbar')!.classList.contains('sub')).toBe(true);
  });

  it('keeps the sort choices inside one menu item that names the one in use', async () => {
    await inList();
    await ui.click(ui.$('button[aria-label="List options"]'));
    const head = ui.$('.menu .menu-sub-head')!;
    const body = ui.$('.menu .menu-sub-body')!;
    expect(head.textContent).toBe('Sort: My order');
    expect([head.getAttribute('aria-expanded'), body.hidden]).toEqual(['false', true]);
    await ui.click(head);
    expect([head.getAttribute('aria-expanded'), body.hidden]).toEqual(['true', false]);
    await ui.click(ui.find('.menu-sub [role="menuitemradio"]', 'Due date'));
    await ui.click(ui.$('button[aria-label="List options"]'));
    expect(ui.$('.menu .menu-sub-head')!.textContent).toBe('Sort: Due date');
  });
});

describe('small things', () => {
  it('Help shows the sync state like other pages', async () => {
    ui = await boot({ hash: '#/help' });
    expect(ui.$('.topbar .bar-actions .sync-dot, .topbar .bar-actions .pill')).not.toBeNull();
  });

  it('does not count nothing above a message that says there is nothing', async () => {
    ui = await boot({ hash: '#/important' });
    expect(ui.$('.result-count')!.textContent).toBe('');
    expect(ui.text()).toContain('Nothing marked important');
  });

  it('says in Settings when this device will not receive what is switched on', async () => {
    ui = await boot({ hash: '#/settings' });
    ui.server.on('/api/settings', (body, method) => (method === 'PUT' ? { json: body } : undefined)); // answers with what it saved
    await ui.settle(8);
    const note = ui.$('section[aria-label="Your day"] .device-off')!;
    expect(note.textContent).toContain("This device isn't receiving them");
    expect(note.querySelector('a')!.getAttribute('href')).toBe('#/notifications');
    const master = ui.$<HTMLInputElement>('section[aria-label="Your day"] input[type="checkbox"]')!;
    master.checked = false;
    master.dispatchEvent(new Event('change', { bubbles: true }));
    await ui.settle();
    expect(ui.$('.device-off')).toBeNull(); // nothing is switched on to miss
  });

  it('draws tick boxes in the app colour and the connection name as a box', () => {
    expect(css()).toMatch(/input\[type='checkbox'\], input\[type='radio'\] \{ accent-color: var\(--accent\); \}/);
    expect(css()).toMatch(/\.connect \.inline-add input \{[^}]*border: 1px solid/);
  });
});
