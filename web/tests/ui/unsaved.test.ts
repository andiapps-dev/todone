// @vitest-environment jsdom
// The screen for changes that could not be saved.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
});

/** The app, with a server that refuses everything it is sent, and so many things typed into it. */
async function refused(titles: string[]) {
  ui = await boot();
  ui.server.on('/api/sync/push', (body) => ({
    json: { results: (body as { changes: { type: string; id: string }[] }).changes.map((c) => ({ type: c.type, id: c.id, ok: false, error: 'list not found' })) },
  }));
  const e = ui.app.engine!;
  const list = e.createList('Shopping');
  for (const t of titles) e.addTask(list, t);
  await vi.waitFor(async () => {
    await e.sync();
    expect(e.status.pending).toBe(0);
  });
  await ui.settle(8);
  return e;
}

const cards = () => ui.$$('ul.unsaved li');
const whats = () => cards().map((c) => c.querySelector('.what')!.textContent!);

describe('changes that could not be saved', () => {
  it('are announced on every screen, with a way to see them', async () => {
    await refused(['Eggs']);
    // the list itself, and the task
    expect(ui.$('a.unsaved-notice')!.textContent).toContain("2 of your changes couldn't be saved.");
    await ui.go('#/today');
    expect(ui.$('a.unsaved-notice')).not.toBeNull();
    await ui.go('#/review');
    expect(ui.$('a.unsaved-notice')).toBeNull(); // you are looking at them
    expect(ui.text()).toContain('Not saved or replaced');
    expect(whats().some((w) => w.startsWith('New task “Eggs”'))).toBe(true);
    expect(whats().some((w) => w.startsWith('List name “Shopping”'))).toBe(true);
    expect(cards()[0].textContent).toContain('no longer have access');
    expect(ui.text()).not.toContain('No replaced edits');
  });

  it('offer their text to copy', async () => {
    await refused(['Eggs']);
    const writeText = vi.fn(async () => {});
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true });
    await ui.go('#/review');
    const eggs = cards().find((c) => c.textContent!.includes('Eggs'))!;
    await ui.click(eggs.querySelector('.btn'));
    expect(writeText).toHaveBeenCalledWith('Eggs');
    await vi.waitFor(() => expect(ui.$('.toast')!.textContent).toContain('Copied.'));
  });

  it('say so when copying is not allowed', async () => {
    await refused(['Eggs']);
    Object.defineProperty(navigator, 'clipboard', { value: { writeText: async () => Promise.reject(new Error('no')) }, configurable: true });
    await ui.go('#/review');
    await ui.click(cards()[0].querySelector('.btn'));
    await vi.waitFor(() => expect(ui.$('.toast')!.textContent).toContain('Could not copy'));
  });

  it('go one at a time or all together, and the notice with them', async () => {
    const e = await refused(['Eggs', 'Milk']);
    await ui.go('#/review');
    expect(cards()).toHaveLength(3);
    await ui.click(cards()[0].querySelector('.btn.primary'));
    expect(cards()).toHaveLength(2);
    await ui.clickText('button', 'Dismiss all');
    expect(cards()).toHaveLength(0);
    expect(e.unsaved()).toEqual([]);
    expect(ui.text()).toContain('No replaced edits');
    await ui.go('#/');
    expect(ui.$('a.unsaved-notice')).toBeNull();
  });

  it('are not mentioned when there are none', async () => {
    ui = await boot();
    expect(ui.$('a.unsaved-notice')).toBeNull();
  });
});
