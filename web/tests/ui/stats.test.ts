// @vitest-environment jsdom
import { readFileSync } from 'node:fs';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
});

const text = (sel: string) => (ui.$(sel)?.textContent ?? '').replace(/\s+/g, ' ');
/** The number on the tile with this label in a section. */
const tile = (section: string, label: string) =>
  ui.$$(`section[aria-label="${section}"] .stat-grid li`).find((li) => li.querySelector('span')?.textContent === label)?.querySelector('b')?.textContent;

describe('the Stats screen', () => {
  it('is reached from the account menu', async () => {
    ui = await boot();
    await ui.click(ui.$('button[aria-label="Account"]'));
    await ui.clickText('[role="menuitem"]', 'Stats & storage');
    expect(location.hash).toBe('#/stats');
    await ui.settle();
    expect(ui.$('section[aria-label="Storage on this device"]')).not.toBeNull();
  });

  it('counts what is on this device and follows changes', async () => {
    ui = await boot();
    await ui.add('New list name', 'Home');
    const e = ui.app.engine!;
    const id = e.listIds()[0];
    const a = e.addTask(id, 'Milk')!;
    e.addTask(id, 'Eggs');
    e.complete(a, true, ui.app.today());
    await ui.go('#/stats');
    await ui.settle();
    expect(tile('Lists', 'lists')).toBe('1');
    expect(tile('Tasks', 'tasks in all')).toBe('2');
    expect(tile('Tasks', 'to do')).toBe('1');
    expect(tile('Tasks', 'done')).toBe('1');
    expect(text('section[aria-label="Tasks"]')).toContain('50% of your tasks are done');
    expect(tile('Activity', 'added this week')).toBe('2');
    expect(tile('Activity', 'finished this week')).toBe('1');
    expect(text('section[aria-label="Space by list"]')).toContain('Home');

    e.addTask(id, 'Bread');
    await ui.settle();
    expect(tile('Tasks', 'tasks in all')).toBe('3');
  });

  it('lets the tiles fill the card, several to a line (the card centres its children to the left, which shrinks a grid)', () => {
    // jsdom does no layout, so check the rules: the grid must stretch to the card's width.
    const css = readFileSync('src/app.css', 'utf8');
    const grid = /\.stat-grid\s*\{([^}]*)\}/.exec(css)![1];
    expect(grid).toMatch(/justify-self:\s*stretch/);
    expect(grid).toMatch(/width:\s*100%/);
    expect(grid).toMatch(/auto-fill/);
  });

  it('shows the browser storage, and says so when the browser will not tell', async () => {
    vi.stubGlobal('navigator', { ...navigator, storage: { estimate: async () => ({ usage: 2 * 1024 * 1024, quota: 1024 ** 3 }), persisted: async () => false } });
    ui = await boot({ hash: '#/stats' });
    await ui.settle();
    expect(text('section[aria-label="Storage on this device"]')).toContain('2 MB used by ToDone');
    expect(text('section[aria-label="Storage on this device"]')).toContain('may clear this data');
    ui.close();

    vi.stubGlobal('navigator', { ...navigator, storage: undefined });
    ui = await boot({ hash: '#/stats' });
    await ui.settle();
    expect(text('section[aria-label="Storage on this device"]')).toContain('does not say how much space');
  });

  const shellCache = (sizes: Record<string, number>) => ({
    keys: async () => ['todone-shell-now'],
    open: async () => ({ keys: async () => Object.keys(sizes), match: async (k: string) => ({ arrayBuffer: async () => new ArrayBuffer(sizes[k]) }) }),
  });

  it('shows the real size of the offline files, and explains a much bigger figure from the browser', async () => {
    vi.stubGlobal('caches', shellCache({ '/': 1024, '/app.js': 300 * 1024 }));
    vi.stubGlobal('navigator', { ...navigator, storage: { estimate: async () => ({ usage: 17 * 1024 * 1024, quota: 10 * 1024 ** 3, usageDetails: { indexedDB: 1.6 * 1024 * 1024, caches: 15.7 * 1024 * 1024 } }), persisted: async () => true } });
    ui = await boot({ hash: '#/stats' });
    await ui.settle();
    expect(tile('Storage on this device', 'app files kept for offline')).toBe('301 KB'); // measured, not the browser's 15.7 MB
    const t = text('section[aria-label="Storage on this device"]');
    expect(t).toContain('Your browser counts 15.7 MB');
    expect(t).toContain('older versions');
  });

  it('adds no explanation when the browser agrees with the measurement', async () => {
    vi.stubGlobal('caches', shellCache({ '/': 1024, '/app.js': 300 * 1024 }));
    vi.stubGlobal('navigator', { ...navigator, storage: { estimate: async () => ({ usage: 5 * 1024 * 1024, quota: 10 * 1024 ** 3, usageDetails: { caches: 400 * 1024 } }), persisted: async () => true } });
    ui = await boot({ hash: '#/stats' });
    await ui.settle();
    expect(tile('Storage on this device', 'app files kept for offline')).toBe('301 KB');
    expect(text('section[aria-label="Storage on this device"]')).not.toContain('Your browser counts');
  });

  it('falls back to the browser\'s figure, labelled as such, when there is no cache to measure', async () => {
    vi.stubGlobal('navigator', { ...navigator, storage: { estimate: async () => ({ usage: 5 * 1024 * 1024, quota: 10 * 1024 ** 3, usageDetails: { caches: 4 * 1024 * 1024 } }), persisted: async () => true } });
    ui = await boot({ hash: '#/stats' });
    await ui.settle();
    expect(tile('Storage on this device', "app files kept for offline (browser's figure)")).toBe('4 MB');
  });
});
