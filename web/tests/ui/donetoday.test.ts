// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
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
  const list = e.createList('Home');
  const dishes = e.addTask(list, 'Dishes', { index: -1 })!;
  const laundry = e.addTask(list, 'Laundry', { index: -1 })!;
  const bins = e.addTask(list, 'Bins', { index: -1 })!;
  await ui.go('#/');
  return { e, list, dishes, laundry, bins };
}
const rows = () => ui.$$('ul.done-list li.task .title').map((x) => x.textContent!.trim());
const heads = () => ui.$$('h2.section').map((h) => h.textContent!.replace(/\s+/g, ' ').trim());
const doneBox = () => ui.$('details.done-section') as HTMLDetailsElement | null;

describe('Done, a section of Today', () => {
  it('there is no separate Done today card or sidebar entry, and the old link opens Today', async () => {
    await plan();
    expect(ui.$('a.view-card[href="#/done"]')).toBeNull();
    expect(ui.$('.sidebar a[href="#/done"]')).toBeNull();
    await ui.go('#/done');
    expect(ui.app.route.name).toBe('today');
  });

  it('is collapsed by default, with its count, and opens to what was ticked today, newest first', async () => {
    const t = await plan();
    t.e.setCompleted(t.dishes, true);
    await new Promise((r) => setTimeout(r, 5));
    t.e.setCompleted(t.bins, true);
    await ui.go('#/today');
    expect(doneBox()!.open).toBe(false);
    expect(doneBox()!.querySelector('h2')!.textContent!.replace(/\s+/g, ' ').trim()).toBe('Done 2');
    doneBox()!.open = true;
    await ui.settle();
    expect(rows()).toEqual(['Bins', 'Dishes']);
    const chips = ui.$$('ul.done-list li.task .chip-s').map((c) => c.textContent!.trim());
    expect(chips.some((c) => c === 'Home')).toBe(true);
    expect(chips.some((c) => /\d{1,2}:\d{2}/.test(c))).toBe(true);
    expect(chips.join(' ')).not.toContain('You'); // on my own private list there is no need to say who
  });

  it('is left out when nothing was done, and the open count does not include done tasks', async () => {
    await plan();
    await ui.go('#/today');
    expect(doneBox()).toBeNull();
  });

  it('shows the open Today and Overdue sections as well, in their own sections', async () => {
    const t = await plan();
    t.e.setCompleted(t.dishes, true);
    t.e.setDue(t.laundry, ui.app.today());
    t.e.setDue(t.bins, '2000-01-01');
    await ui.go('#/today');
    expect(heads()).toEqual(['Today 1', 'Overdue 1', 'Done 1']);
    expect(ui.text()).toContain('2 tasks'); // the open ones; the done one is not counted
  });

  it('unticking a task there reopens it, and it leaves the Done section', async () => {
    const t = await plan();
    t.e.setCompleted(t.dishes, true);
    await ui.go('#/today');
    doneBox()!.open = true;
    await ui.settle();
    await ui.click(ui.$('ul.done-list li.task input.check'));
    expect(t.e.task(t.dishes)!.completed).toBe(false);
    expect(rows()).toEqual([]);
  });

  it('says it is all clear when everything due is done', async () => {
    const t = await plan();
    t.e.setCompleted(t.dishes, true);
    await ui.go('#/today');
    expect(ui.text()).toContain('All clear for today');
    expect(doneBox()).not.toBeNull();
  });

  it('a repeating task done today is there too, marked as repeating, and cannot be unticked from here', async () => {
    const t = await plan();
    const today = ui.app.today();
    t.e.setDue(t.laundry, today);
    t.e.setRepeat(t.laundry, 'daily', 1, [], today);
    t.e.complete(t.laundry, true, today);
    await ui.go('#/today');
    doneBox()!.open = true;
    await ui.settle();
    expect(rows()).toEqual(['Laundry']);
    expect(ui.$('ul.done-list li.task [aria-label="Done, and repeating"]')).not.toBeNull();
    expect(ui.$('ul.done-list li.task input.check')).toBeNull();
    expect(ui.$('.seg')).toBeNull(); // no Everyone / Me when only I have done anything
  });
});
