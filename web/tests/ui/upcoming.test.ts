// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
});

const day = (offset: number) => {
  const d = new Date(Date.now() + offset * 86_400_000);
  const p = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}`;
};

async function plan() {
  ui = await boot();
  const e = ui.app.engine!;
  const list = e.createList('Plans');
  const add = (title: string, due: string | null) => {
    const id = e.addTask(list, title)!;
    if (due) e.setDue(id, due);
    return id;
  };
  const t = {
    list,
    late1: add('Late one', day(-5)),
    late2: add('Late two', day(-1)),
    now: add('Due today', day(0)),
    tomorrow: add('Tomorrow thing', day(1)),
    soon: add('Midweek', day(4)),
    far: add('Next month', day(30)),
    none: add('Whenever', null),
  };
  await ui.settle();
  return { e, ...t };
}
const rows = (ul: Element) => [...ul.querySelectorAll('li.task .title')].map((x) => x.textContent!.trim());

describe('Today with overdue', () => {
  it('puts today first, then overdue tasks (oldest first), with a count', async () => {
    await plan();
    await ui.go('#/today');
    const heads = ui.$$('h2.section');
    expect(heads.map((h) => h.textContent!.replace(/\s+/g, ' ').trim())).toEqual(['Today 1', 'Overdue 2']);
    const [today, overdue] = ui.$$('ul.results');
    expect(rows(overdue)).toEqual(['Late one', 'Late two']);
    expect(rows(today)).toEqual(['Due today']);
  });

  it('has no section headings when nothing is overdue', async () => {
    ui = await boot();
    const e = ui.app.engine!;
    e.setDue(e.addTask(e.createList('L'), 'Only today')!, day(0));
    await ui.go('#/today');
    expect(ui.$('h2.section')).toBeNull();
    expect(ui.$('.section-bar')).toBeNull();
  });

  it('reschedules everything overdue in one go, says how many, and Undo puts each date back', async () => {
    const t = await plan();
    await ui.go('#/today');
    await ui.click(ui.$('button[aria-label="Reschedule overdue tasks"]'));
    expect(ui.$$('[role="menu"] [role="menuitem"]').map((b) => b.textContent)).toEqual(['Today', 'Tomorrow', 'This weekend', 'Next week', 'Pick date…']);
    await ui.clickText('[role="menuitem"]', 'Tomorrow');
    expect(ui.$('.toast')!.textContent).toContain('Moved 2 overdue tasks to tomorrow');
    expect(t.e.task(t.late1)!.due).toBe(day(1));
    expect(t.e.task(t.late2)!.due).toBe(day(1));
    expect(ui.$('h2.section')).toBeNull(); // nothing is overdue any more
    await ui.click(ui.$('.toast .link'));
    expect(t.e.task(t.late1)!.due).toBe(day(-5)); // each one back to its own date
    expect(t.e.task(t.late2)!.due).toBe(day(-1));
  });

  it('counts overdue and today together on the home page, in red when something is overdue', async () => {
    await plan();
    await ui.go('#/');
    const card = ui.find('.view-card', 'Today')!;
    expect(card.querySelector('.view-count')!.textContent).toBe('3');
    expect(card.querySelector('.view-count')!.classList.contains('bad')).toBe(true);
  });
});

describe('Upcoming', () => {
  it('groups the next seven days by day, soonest first, and leaves out today, overdue, later and undated', async () => {
    await plan();
    await ui.go('#/upcoming');
    expect(ui.$('.bar-title')!.textContent).toBe('Upcoming');
    const heads = ui.$$('h2.section').map((h) => h.textContent!.replace(/\s+/g, ' ').trim());
    expect(heads[0]).toBe('Tomorrow 1'); // tomorrow keeps its name
    expect(heads).toHaveLength(2);
    // every other day says which day of the week it is: "Friday Nov 27", not just "Nov 27"
    const weekday = new Intl.DateTimeFormat(undefined, { weekday: 'long' }).format(new Date(`${day(4)}T00:00:00`));
    expect(heads[1]).toMatch(new RegExp(`^${weekday} [A-Za-z]+ \\d+ 1$`));
    const all = ui.$$('ul.results').map(rows).flat();
    expect(all).toEqual(['Tomorrow thing', 'Midweek']);
  });

  it('shows the list each task is in, and a task can be ticked off from here', async () => {
    const t = await plan();
    await ui.go('#/upcoming');
    expect(ui.$('ul.results .chip-s.path')!.textContent).toContain('Plans');
    await ui.click(ui.$('ul.results li.task .check'));
    expect(t.e.task(t.tomorrow)!.completed).toBe(true);
    expect(ui.$$('ul.results').map(rows).flat()).toEqual(['Midweek']);
  });

  it('says what an empty week looks like', async () => {
    ui = await boot();
    await ui.go('#/upcoming');
    expect(ui.text()).toContain('Nothing coming up');
  });

  it('has its own card on the home page with the count', async () => {
    await plan();
    await ui.go('#/');
    const card = ui.find('.view-card', 'Upcoming')!;
    expect(card.querySelector('.view-count')!.textContent).toBe('2');
    expect(card.getAttribute('href')).toBe('#/upcoming');
    await ui.click(card);
    expect(ui.app.route.name).toBe('upcoming');
  });

  it('is remembered as a place worth coming back to', async () => {
    await plan();
    await ui.go('#/upcoming');
    expect(localStorage.getItem(`todone.place.${ui.app.user!.id}`)).toBe('#/upcoming');
  });
});
