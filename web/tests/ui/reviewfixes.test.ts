// @vitest-environment jsdom
// What a review of every screen turned up. Layout is checked in a real browser (web-safari/tests/layout.spec.ts).
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

vi.setConfig({ testTimeout: 30_000 });

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

const day = (d: Date) => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;

describe('the day turning while the app is open', () => {
  /** A task due today, shown, and then it is tomorrow. */
  async function overnight() {
    vi.useFakeTimers({ toFake: ['Date'] });
    vi.setSystemTime(new Date(2031, 4, 4, 23, 58));
    ui = await boot();
    const e = ui.app.engine!;
    const list = e.createList('Home');
    e.addTask(list, 'Bins', { due: day(new Date()) });
    await ui.go(`#/l/${list}`);
    expect(ui.$('li.task .chips')!.textContent).toContain('Today');
    vi.setSystemTime(new Date(2031, 4, 5, 0, 3));
  }
  const settled = async () => {
    await ui.settle();
    expect(ui.$('li.task .chips')!.textContent).toContain('Yesterday');
    expect(ui.$('li.task .chips .chip-s')!.classList.contains('bad')).toBe(true);
  };

  it('is noticed by the clock the app keeps', async () => {
    await overnight();
    ui.app.tick();
    await settled();
  });

  it.each([
    ['coming back to the app', () => document.dispatchEvent(new Event('visibilitychange'))],
    ['the window being looked at again', () => window.dispatchEvent(new Event('focus'))],
  ])('is noticed on %s', async (_name, come) => {
    await overnight();
    come();
    await settled();
  });
});

describe('the top bar', () => {
  const has = (label: string) => ui.$(`.topbar [aria-label="${label}"]`) !== null;

  it('has search, reminders and the sync dot on every screen, none offering itself', async () => {
    ui = await boot();
    for (const hash of ['#/today', '#/upcoming', '#/important', '#/settings', '#/trash', '#/stats', '#/activity', '#/help', '#/connect', '#/review', '#/admin']) {
      await ui.go(hash);
      expect(has('Search all lists'), hash).toBe(true);
      expect(has('Reminders'), hash).toBe(true);
      expect(has('Sync status'), hash).toBe(true);
    }
    await ui.go('#/search');
    expect([has('Search all lists'), has('Reminders')]).toEqual([false, true]);
    await ui.go('#/reminders');
    expect([has('Search all lists'), has('Reminders')]).toEqual([true, false]);
  });
});

describe('words and buttons', () => {
  async function home() {
    ui = await boot();
    const e = ui.app.engine!;
    const list = e.createList('Home');
    const id = e.addTask(list, 'Dentist')!;
    await ui.go(`#/l/${list}`);
    return { e, list, id };
  }

  it('counts stored kinds in words', async () => {
    const t = await home();
    t.e.createCategory(t.list, 'One', 'blue');
    t.e.createCategory(t.list, 'Two', 'red');
    await ui.go('#/stats');
    expect(ui.text()).toContain('2 categories');
    expect(ui.text()).not.toMatch(/\d categor(y|ys)\b/);
    expect(ui.text()).toContain('1 list ·');
  });

  it('says "nothing found" once, keeping the count for a screen reader', async () => {
    await home();
    await ui.go('#/search');
    await ui.type(ui.$('input[aria-label="Search"]'), 'Dentist');
    expect(ui.$('.result-count')!.classList.contains('sr-only')).toBe(false);
    await ui.type(ui.$('input[aria-label="Search"]'), 'zzzz');
    expect(ui.$('.result-count')!.classList.contains('sr-only')).toBe(true);
    expect(ui.text()).toContain('Nothing found');
  });

  it('names the button that leaves a typed date as words', async () => {
    await home();
    await ui.type(ui.$('input[aria-label="New task"]'), 'Call mom tomorrow');
    expect(ui.$('.quick-preview button')!.textContent).toBe('Keep as typed');
  });

  it('says Back in the reminder picker, unlike its month arrows', async () => {
    await home();
    await ui.openDetails(ui.$('li.task'));
    await ui.clickText('.sheet button', '+ Add reminder');
    await ui.clickText('.rem-popup .when-item', 'Pick date & time');
    expect(ui.$('.popup-head [aria-label="Back"]')!.textContent).toBe('‹ Back');
  });

  it('removes a reminder with a bin, as elsewhere', async () => {
    const t = await home();
    t.e.addReminder(t.id, new Date(Date.now() + 3_600_000).toISOString().replace(/\.\d{3}Z$/, 'Z'));
    await ui.go('#/reminders/upcoming');
    const remove = ui.find('li.reminder .btn', 'Remove')!;
    expect(remove.querySelector('svg.icon')).not.toBeNull();
  });
});
