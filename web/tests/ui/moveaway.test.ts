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
    await ui.click(ui.find('button', 'Task actions…'));
    await ui.click(action('Move…'));
    await ui.click(action('Home'));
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
    await ui.click(ui.find('button', 'Task actions…'));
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

describe('several popups at once, in every order', () => {
  const locked = () => document.body.style.overflow;
  const wide = (on: boolean) => {
    window.matchMedia = ((q: string) => ({ matches: on && q.includes('960px'), media: q, addEventListener() {}, removeEventListener() {} })) as unknown as typeof window.matchMedia;
  };

  async function both() {
    const t = await plan();
    ui.app.openTask(t.list, t.cake);
    await ui.settle();
    ui.app.openActions(t.cake);
    await ui.settle();
    expect(locked()).toBe('hidden');
    expect(ui.$$('.sheet')).toHaveLength(2);
    return t;
  }

  it('Escape closes both at once and the page scrolls again', async () => {
    await both();
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
    await ui.settle();
    expect(ui.$$('.sheet')).toHaveLength(0);
    expect(locked()).toBe('');
  });

  it('closing the menu on top first keeps the page locked under the details, then the details free it', async () => {
    const t = await both();
    ui.app.actionsFor = null;
    await ui.settle();
    expect(ui.$$('.sheet')).toHaveLength(1);
    expect(locked()).toBe('hidden'); // the details are still a modal over the page
    ui.app.closeTask(t.list);
    await ui.settle();
    expect(locked()).toBe('');
  });

  it('closing the details underneath first keeps the page locked under the menu, then the menu frees it', async () => {
    const t = await both();
    ui.app.closeTask(t.list);
    await ui.settle();
    expect(ui.$$('.sheet')).toHaveLength(1);
    expect(locked()).toBe('hidden');
    ui.app.actionsFor = null;
    await ui.settle();
    expect(locked()).toBe('');
  });

  it('tapping the dimmed area closes only the sheet on top', async () => {
    await both();
    const backdrops = ui.$$('.sheet-backdrop');
    expect(backdrops).toHaveLength(2);
    await ui.click(backdrops[1]);
    expect(ui.$$('.sheet')).toHaveLength(1);
    expect(locked()).toBe('hidden');
  });

  it('opening and closing them over and over never drifts: it always ends unlocked', async () => {
    const t = await plan();
    for (let i = 0; i < 6; i++) {
      ui.app.openTask(t.list, t.cake);
      await ui.settle();
      ui.app.openActions(t.cake);
      await ui.settle();
      if (i % 2) ui.app.actionsFor = null;
      await ui.settle();
      window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
      await ui.settle();
      ui.app.actionsFor = null;
      await ui.settle();
    }
    expect(ui.$$('.sheet')).toHaveLength(0);
    expect(locked()).toBe('');
  });

  it('on a wide screen the details are docked beside the list (no lock), and a menu over them locks only while it is open', async () => {
    const t = await plan();
    wide(true);
    ui.app.openTask(t.list, t.cake);
    await ui.settle();
    expect(document.body.classList.contains('docked')).toBe(true);
    expect(locked()).toBe('');
    ui.app.openActions(t.cake);
    await ui.settle();
    expect(locked()).toBe('hidden');
    ui.app.actionsFor = null;
    await ui.settle();
    expect(locked()).toBe('');
    expect(document.body.classList.contains('docked')).toBe(true); // the details are still open
    ui.app.closeTask(t.list);
    await ui.settle();
    expect(document.body.classList.contains('docked')).toBe(false);
    wide(false);
  });

  it('moving from the details on a wide screen also leaves everything usable', async () => {
    const t = await plan();
    wide(true);
    ui.app.openTask(t.list, t.cake);
    await ui.settle();
    await ui.click(ui.find('button', 'Task actions…'));
    await ui.click(action('Move…'));
    await ui.click(action('Home'));
    await ui.click(action('Party'));
    await ui.settle();
    expect(ui.$$('.sheet')).toHaveLength(0);
    expect(locked()).toBe('');
    expect(document.body.classList.contains('docked')).toBe(false);
    wide(false);
  });
});
