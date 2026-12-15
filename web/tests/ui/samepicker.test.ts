// @vitest-environment jsdom
// Every date and time is picked with ToDone's own calendar and buttons, so a choice looks the same everywhere.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';
import { pickTime } from './pick';

vi.setConfig({ testTimeout: 30_000 });

const sources = import.meta.glob('../../src/components/*.svelte', { query: '?raw', import: 'default', eager: true }) as Record<string, string>;

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
});

describe('one picker everywhere', () => {
  it('no screen uses the phone\'s own date or time picker', () => {
    const files = Object.entries(sources);
    expect(files.length).toBeGreaterThan(30);
    expect(files.filter(([, s]) => /type="(date|time|datetime-local|month)"/.test(s)).map(([f]) => f)).toEqual([]);
  });

  it('the calendar from a menu closes with Escape, and leaves the tasks selected', async () => {
    ui = await boot();
    await ui.add('New list name', 'Home');
    await ui.add('New task', 'Eggs');
    const e = ui.app.engine!;
    const id = e.tasks(e.listIds()[0], null)[0].id;
    ui.app.startSelect(id);
    await ui.settle();
    await ui.click(ui.$('button[aria-label="Date: schedule the selected tasks"]'));
    await ui.clickText('.menu [role="menuitem"]', 'Pick date');
    expect(ui.$('.sheet .cal')).not.toBeNull();
    await ui.key(document.body, 'Escape');
    expect(ui.$('.sheet .cal')).toBeNull();
    expect(ui.app.selecting).toBe(true);
    expect(e.task(id)!.due).toBeNull();
  });

  it('a time in Settings changes nothing until it is saved', async () => {
    ui = await boot({ hash: '#/settings' });
    ui.server.on('/api/settings', (body, method) => (method === 'PUT' ? { json: body } : undefined));
    const puts = () => ui.server.calls.filter((c) => c.method === 'PUT' && c.path === '/api/settings');
    await ui.click(ui.$('button[aria-label^="Morning summary time"]'));
    await pickTime(ui, '18:45', '.time-field-pick');
    expect(puts()).toHaveLength(0);
    await ui.click(ui.find('.time-field-pick button', 'Save time'));
    expect(puts()).toHaveLength(1);
    expect(puts()[0].body).toMatchObject({ digestTime: '18:45' });
    expect(ui.$('.time-field-pick')).toBeNull();
  });
});
