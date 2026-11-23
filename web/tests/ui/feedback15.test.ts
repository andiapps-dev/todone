// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { listAsText } from '../../src/lib/listtext';
import { boot } from './harness';

vi.setConfig({ testTimeout: 20_000 });

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
});

async function plan() {
  ui = await boot();
  const e = ui.app.engine!;
  const list = e.createList('Home projects');
  const add = (title: string, parent: string | null = null) => e.addTask(list, title, { parent, index: -1 })!;
  const party = add('Party');
  const cake = add('Cake', party);
  add('Candles', cake);
  const garage = add('Garage');
  const done = add('Old news');
  e.setCompleted(done, true);
  await ui.go(`#/l/${list}`);
  return { e, list, party, cake, garage };
}
const menu = async (item: string) => {
  await ui.click(ui.$('button[aria-label="List options"]'));
  await ui.clickText('[role="menuitem"]', item);
};

describe('copy list', () => {
  it('puts the list on the clipboard as plain text, a little indented per level, without what is done', async () => {
    await plan();
    const writeText = vi.fn(async () => {});
    vi.stubGlobal('navigator', { ...navigator, clipboard: { writeText } });
    await menu('Copy list');
    expect(writeText).toHaveBeenCalledWith('Home projects\nParty\n  Cake\n    Candles\nGarage');
    expect(ui.$('.toast')!.textContent).toContain('List copied');
  });

  it('says so when the browser will not let it', async () => {
    await plan();
    vi.stubGlobal('navigator', { ...navigator, clipboard: { writeText: vi.fn().mockRejectedValue(new Error('denied')) } });
    await menu('Copy list');
    expect(ui.$('.toast')!.textContent).toContain('Could not copy');
  });

  it('keeps a finished task that still has something open under it', () => {
    const t = (id: string, title: string, completed: boolean) => ({ id, title, completed, deleted: false }) as never;
    const kids: Record<string, ReturnType<typeof t>[]> = { '': [t('a', 'Trip', true), t('b', 'Gone', true)], a: [t('c', 'Pack', false)] };
    expect(listAsText('L', (p) => kids[p ?? ''] ?? [])).toBe('L\nTrip\n  Pack');
  });
});

describe('the list shows how it looks in its title', () => {
  it('has the icon once chosen, and no coloured line', async () => {
    const t = await plan();
    expect(ui.$('.topbar .bar-icon')).toBeNull();
    t.e.setPrefs(t.list, { icon: '🏠', color: 'teal' });
    await ui.settle();
    expect(ui.$('.topbar .bar-icon')!.textContent).toBe('🏠');
    expect(ui.$('.topbar')!.getAttribute('data-color')).toBeNull(); // no line or band: just the icon
    expect(ui.$('.topbar')!.classList.contains('colored')).toBe(false);
    expect(ui.$('.bar-title')!.textContent).toContain('Home projects');
  });
});

describe('list appearance', () => {
  it('shows which colour is picked with a tick, and offers many icons', async () => {
    const t = await plan();
    await ui.click(ui.$('button[aria-label="List options"]'));
    await ui.clickText('[role="menuitem"]', 'List appearance');
    expect(ui.$$('.swatch').some((s) => s.textContent!.includes('✓'))).toBe(false); // none picked: the "no colour" one is ringed
    await ui.click(ui.$('.swatch[data-color="blue"]'));
    const on = ui.$$('.swatch.on');
    expect(on).toHaveLength(1);
    expect(on[0].getAttribute('data-color')).toBe('blue');
    expect(on[0].textContent).toContain('✓');
    expect(ui.$$('.swatch').filter((s) => s.textContent!.includes('✓'))).toHaveLength(1);
    expect(ui.$$('.icon-pick').length).toBeGreaterThanOrEqual(60);
    const labels = ui.$$('.icon-pick').map((b) => b.getAttribute('aria-label'));
    expect(new Set(labels).size).toBe(labels.length); // no duplicates
    await ui.click(ui.$$('.icon-pick').find((b) => b.getAttribute('aria-label') === '🛠️')!);
    expect(t.e.prefs(t.list).icon).toBe('🛠️');
  });
});

describe('New list in the sidebar', () => {
  it('puts the cursor in the add box, from another screen and from the lists screen itself', async () => {
    await plan();
    const side = ui.$('.side-new')!;
    expect(side).not.toBeNull();
    await ui.click(side); // from inside a list: goes to the lists screen
    await ui.go('#/');
    await new Promise((r) => setTimeout(r, 10));
    expect(document.activeElement).toBe(ui.$('form.composer input'));
    (document.activeElement as HTMLElement).blur();
    await ui.click(ui.$('.side-new')); // already there: the same hash, so nothing navigates, but the cursor still goes in
    await new Promise((r) => setTimeout(r, 10));
    expect(document.activeElement).toBe(ui.$('form.composer input'));
  });

  it('asks the lists screen to focus its add box, and only once', async () => {
    await plan();
    await ui.go('#/');
    ui.app.wantNewListFocus = true;
    await ui.settle();
    await new Promise((r) => setTimeout(r, 10));
    expect(document.activeElement).toBe(ui.$('form.composer input'));
    expect(ui.app.wantNewListFocus).toBe(false);
  });
});

describe('Trash at the bottom of the sidebar', () => {
  it('is always there with a bin icon, shows how many things are in it, and is marked when open', async () => {
    const t = await plan();
    const link = () => ui.$('.sidebar a.side-trash')!;
    expect(link().getAttribute('href')).toBe('#/trash');
    expect(link().querySelector('svg.icon')).not.toBeNull();
    expect(link().querySelector('.side-count')!.textContent).toBe(''); // nothing in it: no number
    t.e.deleteTask(t.garage);
    t.e.deleteTask(t.party);
    await ui.settle();
    expect(link().querySelector('.side-count')!.textContent).toBe('2');
    const links = [...ui.$('.sidebar')!.children].filter((c) => c.matches('a'));
    expect(links.map((c) => c.className)).toEqual(['brand sidebar-brand', 'side-new', 'side-trash']); // New list, then Trash, last
    await ui.click(link());
    expect(link().getAttribute('aria-current')).toBe('page');
    expect(location.hash).toBe('#/trash');
  });
});
