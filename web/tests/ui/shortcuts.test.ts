// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
});

async function listWith(tasks: string[]) {
  ui = await boot();
  await ui.add('New list name', 'Groceries');
  for (const t of tasks) await ui.add('New task', t);
}
const key = async (k: string, target: EventTarget = document.body) => {
  target.dispatchEvent(new KeyboardEvent('keydown', { key: k, bubbles: true }));
  await ui.settle();
};

describe('keyboard shortcuts in the app', () => {
  it('q puts the cursor in the add box', async () => {
    await listWith(['Milk']);
    (document.activeElement as HTMLElement | null)?.blur();
    await key('q');
    expect(document.activeElement).toBe(ui.$('form.composer input'));
  });

  it('/ searches this list from a list, and everything from the home page', async () => {
    await listWith(['Milk']);
    const id = ui.app.engine!.listIds()[0];
    await key('/');
    expect(location.hash).toBe(`#/search/${id}`);
    await ui.go('#/');
    await key('/');
    expect(location.hash).toBe('#/search');
  });

  it('g then t, u, i or h jumps to a view', async () => {
    await listWith(['Milk']);
    for (const [k, hash] of [['t', '#/today'], ['u', '#/upcoming'], ['i', '#/important'], ['h', '#/']] as const) {
      await key('g');
      await key(k);
      expect(location.hash, k).toBe(hash);
    }
  });

  it('? shows the list of shortcuts, and Escape closes it', async () => {
    await listWith(['Milk']);
    await key('?');
    expect(ui.$('.shortcuts')!.textContent).toContain('Add a task');
    expect(ui.$$('.shortcuts kbd').map((k) => k.textContent)).toContain('g then t');
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
    await ui.settle();
    expect(ui.$('.shortcuts')).toBeNull();
  });

  it('does nothing while typing in a box', async () => {
    await listWith(['Milk']);
    const input = ui.$<HTMLInputElement>('form.composer input')!;
    input.focus();
    await key('/', input);
    expect(location.hash).toMatch(/^#\/l\//); // still in the list: typing a slash is just a slash
  });

  it('does nothing when signed out', async () => {
    ui = await boot({ user: null });
    await key('?');
    expect(ui.$('.shortcuts')).toBeNull();
  });
});
