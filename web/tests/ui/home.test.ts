// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

vi.setConfig({ testTimeout: 20_000 });

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
});

/** Party > Day of > At home > Pies;  At place under Day of;  Other. */
async function plan() {
  ui = await boot();
  const e = ui.app.engine!;
  const list = e.createList('Plans');
  const add = (title: string, parent: string | null = null) => e.addTask(list, title, { parent, index: -1 })!;
  const party = add('Party');
  const dayOf = add('Day of', party);
  const atHome = add('At home', dayOf);
  const pies = add('Pies', atHome);
  const atPlace = add('At place', dayOf);
  add('Other');
  await ui.go(`#/l/${list}`);
  return { list, party, dayOf, atHome, pies, atPlace };
}
const homeButton = () => ui.$('.topbar a[aria-label="All lists"]');

describe('the way back to the lists', () => {
  it('a home button joins the top bar once you are inside a task, and goes straight to the lists', async () => {
    const t = await plan();
    expect(homeButton()).toBeNull(); // at the top of a list the ‹ is already one tap
    await ui.go(`#/l/${t.list}/z/${t.atHome}`);
    const home = homeButton()!;
    expect(home).not.toBeNull();
    expect(home.getAttribute('href')).toBe('#/');
    expect(home.getAttribute('title')).toBe('All lists');
    expect(home.querySelector('svg.icon')).not.toBeNull();
    await ui.go(home.getAttribute('href')!);
    expect(ui.$('.zoom-head')).toBeNull();
    expect(ui.$$('a.list-card').length).toBeGreaterThan(0); // the lists screen
  });

  it('is on every level, including a task with nothing under it and the deepest one', async () => {
    const t = await plan();
    for (const z of [t.party, t.dayOf, t.atPlace, t.pies]) {
      await ui.go(`#/l/${t.list}/z/${z}`);
      expect(homeButton(), z).not.toBeNull();
    }
  });

  it('leaves the ‹ stepping up one level at a time', async () => {
    const t = await plan();
    await ui.go(`#/l/${t.list}/z/${t.atHome}`);
    expect(ui.$('.back-btn')!.getAttribute('href')).toBe(`#/l/${t.list}/z/${t.dayOf}`);
    expect(homeButton()!.getAttribute('href')).toBe('#/'); // while home skips them all
  });

  it('stays one button, next to search and the bell, so titles keep their room', async () => {
    const t = await plan();
    await ui.go(`#/l/${t.list}/z/${t.dayOf}`);
    const actions = ui.$('.topbar .bar-actions')!;
    expect(actions.querySelectorAll('a[aria-label="All lists"]')).toHaveLength(1);
    expect(actions.querySelectorAll('button, a').length).toBeLessThanOrEqual(5);
  });
});
