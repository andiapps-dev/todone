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

describe('Done today', () => {
  it('is a card on the home page with how many were finished today, and opens the view', async () => {
    const t = await plan();
    const card = () => ui.$('a.view-card[href="#/done"]')!;
    expect(card().querySelector('.view-name')!.textContent).toBe('Done today');
    expect(card().querySelector('.view-count')!.textContent).toBe('0');
    t.e.setCompleted(t.dishes, true);
    await ui.settle();
    expect(card().querySelector('.view-count')!.textContent).toBe('1');
    await ui.click(card());
    expect(location.hash).toBe('#/done');
    expect(ui.$('.topbar .bar-title')!.textContent).toBe('Done today');
  });

  it('lists what was ticked today, newest first, with its list and the time, and nothing that is open', async () => {
    const t = await plan();
    t.e.setCompleted(t.dishes, true);
    await new Promise((r) => setTimeout(r, 5));
    t.e.setCompleted(t.bins, true);
    await ui.go('#/done');
    expect(rows()).toEqual(['Bins', 'Dishes']);
    expect(ui.text()).toContain('2 tasks');
    const chips = ui.$$('ul.done-list li.task .chip-s').map((c) => c.textContent!.trim());
    expect(chips.some((c) => c === 'Home')).toBe(true);
    expect(chips.some((c) => /\d{1,2}:\d{2}/.test(c))).toBe(true); // when
    expect(chips.join(' ')).not.toContain('You'); // on my own private list there is no need to say who
  });

  it('unticking a task here reopens it, and it leaves the view', async () => {
    const t = await plan();
    t.e.setCompleted(t.dishes, true);
    await ui.go('#/done');
    await ui.click(ui.$('ul.done-list li.task input.check'));
    expect(t.e.task(t.dishes)!.completed).toBe(false);
    expect(rows()).toEqual([]);
    expect(ui.text()).toContain('Nothing done yet today');
  });

  it('says so when nothing is done yet, and tells what will show up', async () => {
    await plan();
    await ui.go('#/done');
    expect(ui.text()).toContain('Nothing done yet today');
    expect(ui.text()).toContain('Tasks you tick off today show up here');
    expect(ui.$('.tabs')).toBeNull(); // no Everyone / Just me when only I have done anything
  });

  it('a repeating task done today is there too, marked as repeating, and cannot be unticked from here', async () => {
    const t = await plan();
    const today = ui.app.today();
    t.e.setDue(t.laundry, today);
    t.e.setRepeat(t.laundry, 'daily', 1, [], today);
    t.e.complete(t.laundry, true, today);
    await ui.go('#/done');
    expect(rows()).toEqual(['Laundry']);
    expect(ui.$('ul.done-list li.task [aria-label="Done, and repeating"]')).not.toBeNull();
    expect(ui.$('ul.done-list li.task input.check')).toBeNull();
  });

  it('is in the sidebar with its count', async () => {
    const t = await plan();
    t.e.setCompleted(t.dishes, true);
    await ui.settle();
    const link = ui.$('.sidebar a[href="#/done"]')!;
    expect(link.querySelector('.side-name')!.textContent).toBe('Done today');
    expect(link.querySelector('.side-count')!.textContent).toBe('1');
    await ui.go('#/done');
    expect(ui.$('.sidebar a[href="#/done"]')!.getAttribute('aria-current')).toBe('page');
  });
});
