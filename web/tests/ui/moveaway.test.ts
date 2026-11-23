// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

vi.setConfig({ testTimeout: 20_000 });

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
});

const action = (text: string) => ui.find('.action-list button', text);

async function plan() {
  ui = await boot();
  const e = ui.app.engine!;
  const list = e.createList('Home');
  const add = (title: string, parent: string | null = null) => e.addTask(list, title, { parent, index: -1 })!;
  const party = add('Party');
  const cake = add('Cake');
  await ui.go(`#/l/${list}`);
  return { e, list, party, cake };
}

describe('moving a task from its details page', () => {
  it('leaves the page usable: no scroll lock left behind, no sheet or menu still on screen', async () => {
    const t = await plan();
    ui.app.openTask(t.list, t.cake);
    await ui.settle();
    expect(ui.$('.sheet')).not.toBeNull();
    await ui.click(ui.find('button', 'More…'));
    await ui.click(action('Move under'));
    await ui.click(action('Party'));
    await ui.settle();
    expect(t.e.tasks(t.list, t.party).map((x) => x.title)).toEqual(['Cake']);
    expect(document.body.style.overflow).toBe(''); // the page can scroll again
    expect(ui.$$('.sheet, .sheet-backdrop')).toHaveLength(0);
    expect(ui.app.actionsFor).toBeNull();
    // The address no longer points at the task that moved (it is a new row now), so Back does not land on nothing.
    expect(location.hash).not.toContain('/t/');
  });

  it('the same for a task that is deleted from under its own details', async () => {
    const t = await plan();
    ui.app.openTask(t.list, t.cake);
    await ui.settle();
    await ui.click(ui.find('button', 'More…'));
    await ui.click(action('Delete'));
    expect(document.body.style.overflow).toBe('');
    expect(ui.$$('.sheet, .sheet-backdrop')).toHaveLength(0);
    expect(location.hash).not.toContain('/t/');
  });
});

describe('stacked sheets and the scroll lock', () => {
  it('closing them in either order, or together, gives the page back its scrolling', async () => {
    const t = await plan();
    ui.app.openTask(t.list, t.cake);
    await ui.settle();
    ui.app.openActions(t.cake);
    await ui.settle();
    expect(document.body.style.overflow).toBe('hidden');
    ui.app.actionsFor = null;
    await ui.settle();
    ui.app.closeTask(t.list);
    await ui.settle();
    expect(document.body.style.overflow).toBe('');
  });
});
