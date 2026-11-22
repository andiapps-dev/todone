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
});
