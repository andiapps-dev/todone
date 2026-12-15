// @vitest-environment jsdom
// One test (or more) for each item of the UI/UX pass. jsdom does no layout: what only looks right or wrong
// (positions, spacing, what a media query hides) is held by reading the stylesheet, and checked in screenshots.
import { readFileSync } from 'node:fs';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';
import { pickDay, pickDue } from './pick';

vi.setConfig({ testTimeout: 20_000 });

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
  document.body.classList.remove('docked');
  localStorage.removeItem('todone.tip.hold');
});

const day = (offset: number) => {
  const d = new Date(Date.now() + offset * 86_400_000);
  const p = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}`;
};
const css = () => readFileSync('src/app.css', 'utf8');
/** What a media query would answer on this pretend device. */
function device({ wide = false, touch = false }) {
  vi.stubGlobal('matchMedia', (q: string) => ({ matches: q.includes('min-width') ? wide : q.includes('hover: none') ? touch : false, media: q, addEventListener() {}, removeEventListener() {} }));
}

/** "Trip" (one open subtask) and two plain tasks, all due today. */
async function seeded(on: { wide?: boolean; touch?: boolean } = {}) {
  ui = await boot();
  device(on);
  const e = ui.app.engine!;
  const list = e.createList('Home');
  const trip = e.addTask(list, 'Trip', { due: day(0) })!;
  e.addTask(list, 'Book', { parent: trip });
  const eggs = e.addTask(list, 'Eggs', { due: day(0) })!;
  const milk = e.addTask(list, 'Milk', { due: day(0) })!;
  await ui.settle();
  return { e, list, trip, eggs, milk };
}
const row = (id: string) => ui.$(`li.task[data-id="${id}"]`)!;
const key = async (el: Element, k: string) => {
  el.dispatchEvent(new KeyboardEvent('keydown', { key: k, bubbles: true, cancelable: true }));
  await ui.settle();
};

describe('getting around', () => {
  it('Today has search and the bell', async () => {
    await seeded();
    await ui.go('#/today');
    expect(ui.$('.topbar a[aria-label="Search all lists"]')).not.toBeNull();
    expect(ui.$('.topbar a.bell')).not.toBeNull();
  });
  it('Search has the bell and Reminders has search', async () => {
    await seeded();
    await ui.go('#/search');
    expect(ui.$('.topbar a.bell')).not.toBeNull();
    await ui.go('#/reminders');
    expect(ui.$('.topbar a[aria-label="Search all lists"]')).not.toBeNull();
  });
  it('the sidebar leads to search, reminders, settings and help', async () => {
    await seeded({ wide: true });
    await ui.go('#/today');
    for (const href of ['#/search', '#/reminders', '#/settings', '#/help']) expect(ui.$(`.sidebar a[href="${href}"]`), href).not.toBeNull();
  });
  it('Home is there on every inner page, including where Back goes home too', async () => {
    const { list, trip } = await seeded();
    for (const hash of ['#/today', `#/l/${list}`, `#/l/${list}/z/${trip}`]) {
      await ui.go(hash);
      expect(ui.$('.topbar .home-btn'), hash).not.toBeNull();
    }
    expect(css()).not.toMatch(/home-btn[^{}]*\{ display: none/);
  });
  it('Back is there beside the sidebar too, top-level pages included', async () => {
    await seeded({ wide: true });
    for (const hash of ['#/today', '#/upcoming', '#/important', '#/search', '#/reminders']) {
      await ui.go(hash);
      expect(ui.$('.topbar .back-btn'), hash).not.toBeNull();
    }
    expect(css()).not.toMatch(/back-(btn|top)[^{}]*\{ display: none/);
  });
});

describe('the mark at the end of a row', () => {
  it('is › on every task, with subtasks or without', async () => {
    const { list, trip, eggs } = await seeded();
    await ui.go(`#/l/${list}`);
    expect(row(trip).querySelector('.zoom-go')!.textContent).toBe('›');
    expect(row(eggs).querySelector('.zoom-go')!.textContent).toBe('›');
  });
});

describe('reminders use the task row', () => {
  it('a task with open subtasks has a ring and nothing that would finish it', async () => {
    const { e, trip, eggs } = await seeded();
    e.addReminder(trip, new Date(Date.now() - 60_000).toISOString());
    e.addReminder(eggs, new Date(Date.now() - 30_000).toISOString());
    await ui.go('#/reminders');
    expect(row(trip).querySelector('.ring')).not.toBeNull();
    expect(row(trip).querySelector('input.check')).toBeNull();
    expect([...row(trip).querySelectorAll('button')].map((b) => b.textContent!.trim())).not.toContain('Done');
    expect(row(eggs).querySelector('input.check')).not.toBeNull();
    expect(row(trip).textContent).toContain('Got it');
    expect(row(eggs).textContent!.split('🔔')).toHaveLength(2); // the time once, not twice
  });
});

describe('any date, from anywhere', () => {
  it('in the quick actions', async () => {
    const { e, eggs } = await seeded();
    await ui.go('#/today');
    await ui.click(row(eggs).querySelector('.row-more'));
    await pickDue(ui, day(20), '.sheet');
    expect(e.task(eggs)!.due).toBe(day(20));
  });
  it('when several are picked', async () => {
    const { e, eggs, milk } = await seeded();
    await ui.go('#/today');
    await ui.clickText('.pick-several', 'Select');
    ui.app.selected = [eggs, milk];
    await ui.settle();
    await ui.click(ui.$('button[aria-label="Date: schedule the selected tasks"]'));
    await ui.click(ui.$('.select-bar .menu-pick'));
    await pickDay(ui, day(9), '.sheet');
    expect([e.task(eggs)!.due, e.task(milk)!.due]).toEqual([day(9), day(9)]);
  });
  it('when rescheduling everything overdue', async () => {
    const { e, eggs } = await seeded();
    e.setDue(eggs, day(-4));
    await ui.go('#/today');
    await ui.click(ui.$('button[aria-label="Reschedule overdue tasks"]'));
    await ui.click(ui.$('.section-bar .menu-pick'));
    await pickDay(ui, day(6), '.sheet');
    expect(e.task(eggs)!.due).toBe(day(6));
  });
});

describe('picking several on pages across lists', () => {
  it('Today: Select all picks what is on the page, and a row toggles instead of opening', async () => {
    const { trip, eggs, milk } = await seeded();
    await ui.go('#/today');
    await ui.clickText('.pick-several', 'Select');
    await ui.click(row(eggs).querySelector('a.task-main'));
    expect(ui.app.selected).toEqual([eggs]);
    expect(location.hash).toBe('#/today');
    await ui.clickText('.select-bar button', 'Select all');
    expect([...ui.app.selected].sort()).toEqual([trip, eggs, milk].sort());
  });
  it('Search: offers it too, across lists', async () => {
    const { e, eggs } = await seeded();
    const other = e.addTask(e.createList('Shop'), 'Eggs again')!;
    await ui.settle();
    await ui.go('#/search');
    await ui.type(ui.$('input[aria-label="Search"]'), 'eggs');
    await ui.clickText('.pick-several', 'Select');
    await ui.clickText('.select-bar button', 'Select all');
    expect([...ui.app.selected].sort()).toEqual([eggs, other].sort());
    await ui.clickText('.select-bar .sb-btn', 'Important');
    expect([e.task(eggs)!.important, e.task(other)!.important]).toEqual([true, true]);
  });
  it('leaving the page ends it', async () => {
    await seeded();
    await ui.go('#/today');
    await ui.clickText('.pick-several', 'Select');
    await ui.go('#/important');
    expect(ui.app.selecting).toBe(false);
  });
});

describe('keys on pages across lists', () => {
  it('s marks important and x ticks, as in a list', async () => {
    const { e, eggs } = await seeded();
    await ui.go('#/today');
    await key(row(eggs).querySelector('.task-main')!, 's');
    expect(e.task(eggs)!.important).toBe(true);
    await key(row(eggs).querySelector('.task-main')!, 'x');
    expect(e.task(eggs)!.completed).toBe(true);
  });
  it('x does nothing to a task with open subtasks', async () => {
    const { e, trip } = await seeded();
    await ui.go('#/today');
    await key(row(trip).querySelector('.task-main')!, 'x');
    expect(e.task(trip)!.completed).toBe(false);
  });
  it('arrows move between rows', async () => {
    await seeded();
    await ui.go('#/today');
    const mains = ui.$$('ul.tasks > li.task .task-main') as HTMLElement[];
    mains[0].focus();
    await key(mains[0], 'ArrowDown');
    expect(document.activeElement).toBe(mains[1]);
  });
});

describe('beside the row on a computer', () => {
  it('the quick actions open as a menu, not a sheet across the page', async () => {
    const { list, eggs } = await seeded({ wide: true });
    await ui.go(`#/l/${list}`);
    await ui.click(row(eggs).querySelector('.row-more'));
    expect(ui.$('.sheet.popover')).not.toBeNull();
    expect(ui.$('.sheet-backdrop.clear')).not.toBeNull();
  });
  it('on a phone they stay a bottom sheet', async () => {
    const { list, eggs } = await seeded();
    await ui.go(`#/l/${list}`);
    await ui.click(row(eggs).querySelector('.row-more'));
    expect(ui.$('.sheet')).not.toBeNull();
    expect(ui.$('.sheet.popover')).toBeNull();
  });
});

describe('smaller things', () => {
  it('on a touch screen, says once how to reach the quick actions', async () => {
    const { list } = await seeded({ touch: true });
    await ui.go(`#/l/${list}`);
    expect(ui.$('.hold-tip')).not.toBeNull();
    await ui.clickText('.hold-tip button', 'Got it');
    await ui.go('#/today');
    expect(ui.$('.hold-tip')).toBeNull();
  });
  it('stops saying it for good once the quick actions have been opened', async () => {
    const { list } = await seeded({ touch: true });
    await ui.go(`#/l/${list}`);
    expect(ui.$('.hold-tip')).not.toBeNull();
    const e = ui.app.engine!;
    ui.app.openActions(e.tasks(list, null)[0].id);
    await ui.go('#/today');
    expect(ui.$('.hold-tip')).toBeNull();
    await ui.go(`#/l/${list}`);
    expect(ui.$('.hold-tip')).toBeNull();
  });
  it('with a mouse there is no such tip', async () => {
    const { list } = await seeded();
    await ui.go(`#/l/${list}`);
    expect(ui.$('.hold-tip')).toBeNull();
  });
  it('notes stay at the bottom, after the reminder choices', async () => {
    const { list, eggs } = await seeded();
    await ui.go(`#/l/${list}/t/${eggs}`);
    const notes = ui.$('.sheet .notes-section')!;
    expect(notes.compareDocumentPosition(ui.$('.sheet .rem-section')!) & Node.DOCUMENT_POSITION_PRECEDING).toBeTruthy();
  });
  it('shows only the dot, with no word beside it, while all is well', async () => {
    await seeded();
    await ui.go('#/today');
    expect(ui.$('.sync-btn')!.textContent!.trim()).toBe('');
    expect(ui.$('.sync-btn .sync-dot')).not.toBeNull();
  });
  it('tapping the sync dot says what it means', async () => {
    await seeded();
    await ui.go('#/today');
    await ui.click(ui.$('.sync-btn'));
    expect(ui.$('.toast')!.textContent).toMatch(/up to date|Saving/);
  });
  it('closes up the space beside the star on a touch screen', () => {
    expect(css()).toMatch(/@media \(hover: none\) \{\s+li\.task\.tree > \.task-line \{ gap: 8px/);
  });
});
