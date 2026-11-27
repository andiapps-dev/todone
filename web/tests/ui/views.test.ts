// @vitest-environment jsdom
import { afterEach, describe, expect, it } from 'vitest';
import { boot } from './harness';

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => ui?.close());

const iso = (ms: number) => new Date(ms).toISOString();
const day = (offset: number) => {
  const d = new Date(Date.now() + offset * 86_400_000);
  const p = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}`;
};

/** A signed-in app with a few lists and tasks made straight through the engine. */
async function seeded() {
  ui = await boot();
  const e = ui.app.engine!;
  const groceries = e.createList('Groceries');
  const home = e.createList('Home');
  const id = (list: string, title: string) => e.addTask(list, title)!;
  const milk = id(groceries, 'Milk');
  const eggs = id(groceries, 'Eggs');
  const bread = id(groceries, 'Bread');
  const sink = id(home, 'Fix the sink');
  e.setDue(milk, day(0)); // due today
  e.setDue(eggs, day(-3)); // overdue
  e.setDue(bread, day(5)); // next week
  e.setImportant(sink, true);
  e.setCompleted(bread, true);
  await ui.settle();
  return { e, groceries, home, milk, eggs, bread, sink };
}
const results = () => ui.$$('ul.results li.task .title').map((t) => t.textContent!.trim());

describe('search', () => {
  it('from inside a list only looks in that list, and from the lists page looks everywhere', async () => {
    const { groceries, home } = await seeded();
    await ui.go(`#/l/${groceries}`);
    await ui.click(ui.$('a[aria-label="Search this list"]'));
    expect(location.hash).toBe(`#/search/${groceries}`);
    expect(ui.text()).toContain('Search Groceries');
    await ui.type(ui.$('input[aria-label="Search"]'), 'e');
    expect(results()).toEqual(expect.arrayContaining(['Milk', 'Eggs']));
    expect(results()).not.toContain('Fix the sink'); // that one is in the other list
    await ui.go('#/');
    await ui.click(ui.$('a[aria-label="Search all lists"]'));
    expect(location.hash).toBe('#/search');
    await ui.type(ui.$('input[aria-label="Search"]'), 'sink');
    expect(results()).toEqual(['Fix the sink']);
    expect(home).toBeTruthy();
  });

  it('finds tasks in every list by what they are called', async () => {
    await seeded();
    await ui.go('#/search');
    expect(results()).toEqual([]); // nothing typed: no list of everything, just a prompt
    expect(ui.$('.result-count')).toBeNull();
    expect(ui.text()).toContain('Search all your lists');
    await ui.type(ui.$('input[aria-label="Search"]'), 'sink');
    expect(results()).toEqual(['Fix the sink']);
    expect(ui.$('.result-count')!.textContent).toContain('1 task match');
  });

  it('says so when nothing matches, and how to get out of it', async () => {
    await seeded();
    await ui.go('#/search');
    await ui.type(ui.$('input[aria-label="Search"]'), 'zzzzz');
    expect(ui.text()).toContain('Nothing found');
    expect(ui.text()).toContain('Try a different word');
  });

  it('narrows by done or not done, by date, and by kind of list, and clears the filters', async () => {
    const s = await seeded();
    await ui.go('#/search');
    await ui.clickText('button', 'Filters');
    await ui.clickText('[aria-label="Status"] [role="radio"]', 'Not done');
    expect(results()).not.toContain('Bread');
    // 'Done' must be the exact button: a text match would also hit 'Not done'.
    await ui.click(ui.$$('[aria-label="Status"] [role="radio"]').find((b) => b.textContent!.trim() === 'Done') ?? null);
    expect(results()).toEqual(['Bread']);
    await ui.clickText('[aria-label="Status"] [role="radio"]', 'All');
    await ui.clickText('[aria-label="Due date"] [role="radio"]', 'Overdue');
    expect(results()).toEqual(['Eggs']);
    await ui.clickText('[aria-label="Due date"] [role="radio"]', 'Today');
    expect(results()).toEqual(['Milk']);
    await ui.clickText('[aria-label="Due date"] [role="radio"]', 'No date');
    expect(results()).toEqual(['Fix the sink']);
    expect(ui.find('button', 'Filters')!.textContent).toContain('•'); // a filter is on
    await ui.clickText('.link-btn', 'Clear filters');
    expect(results()).toEqual([]); // and with nothing typed again, back to the prompt
    expect(ui.text()).toContain('Search all your lists');
    await ui.type(ui.$('input[aria-label="Search"]'), 'e'); // Milk, Eggs, Bread, Fix the sink: every title has one
    expect(results()).toHaveLength(4);
    // Shared / private: nothing is shared here, so private keeps everything and shared nothing.
    await ui.clickText('[aria-label="Kind of list"] [role="radio"]', 'Shared');
    expect(results()).toEqual([]);
    await ui.clickText('[aria-label="Kind of list"] [role="radio"]', 'Private');
    expect(results()).toHaveLength(4);
    // Archived lists are left out unless asked for.
    s.e.setPrefs(s.home, { archived: true });
    await ui.settle();
    expect(results()).not.toContain('Fix the sink');
    await ui.clickText('[role="checkbox"]', 'Include archived');
    expect(results()).toContain('Fix the sink');
  });

  it('can be limited to one list', async () => {
    const s = await seeded();
    await ui.go(`#/search/${s.home}`);
    expect(ui.$('input[aria-label="Search"]')!.getAttribute('placeholder')).toBe('Search this list');
    expect(results()).toEqual([]);
    await ui.type(ui.$('input[aria-label="Search"]'), 'i');
    expect(results()).toEqual(['Fix the sink']);
    expect(ui.$('a.back-btn')!.getAttribute('href')).toBe(`#/l/${s.home}`);
  });

  it('lets a result be ticked off from the results', async () => {
    await seeded();
    await ui.go('#/search');
    await ui.type(ui.$('input[aria-label="Search"]'), 'milk');
    await ui.click(ui.$('ul.results li.task .check'));
    expect(ui.$('ul.results li.task')!.classList.contains('done')).toBe(true);
  });
});

describe('Today', () => {
  it('lists open tasks due today or with a reminder today, and not done ones, with overdue ones in their own section', async () => {
    const s = await seeded();
    // An hour from now, but never past midnight: late in the evening that would be tomorrow, and not "today".
    const endOfToday = new Date().setHours(23, 59, 0, 0);
    s.e.addReminder(s.sink, iso(Math.min(Date.now() + 3600_000, endOfToday)));
    await ui.go('#/today');
    await ui.settle();
    const sections = ui.$$('h2.section').map((h) => h.textContent!.replace(/\d+$/, '').trim());
    expect(sections).toEqual(['Today', 'Overdue', 'Done']); // Done is collapsed by default
    const [todayList, overdueList] = ui.$$('ul.results').map((u) => [...u.querySelectorAll('li.task .title')].map((t) => t.textContent!.trim()));
    expect(overdueList).toEqual(['Eggs']); // due three days ago
    expect(todayList.sort()).toEqual(['Fix the sink', 'Milk']);
    expect(todayList).not.toContain('Bread'); // done: only in the collapsed Done section
  });

  it('shows the count on the home page and says what an empty day looks like', async () => {
    ui = await boot();
    ui.app.engine!.createList('L');
    await ui.go('#/today');
    expect(ui.text()).toContain('Nothing for today');
    await ui.go('#/');
    expect(ui.find('.view-card', 'Today')!.querySelector('.view-count')!.textContent).toBe('0');
  });

  it('a task can be ticked off from Today and leaves it', async () => {
    await seeded();
    await ui.go('#/today');
    const milk = ui.$$('ul.results li.task').find((li) => li.querySelector('.title')!.textContent!.trim() === 'Milk')!;
    await ui.click(milk.querySelector('.check'));
    const open = ui.$$('ul.results:not(.done-list) li.task .title').map((t) => t.textContent!.trim());
    expect(open).not.toContain('Milk');
    expect(ui.$$('ul.done-list li.task .title').map((t) => t.textContent!.trim())).toContain('Milk'); // it moved to Done
  });
});

describe('Important', () => {
  it('lists starred tasks and the star takes a task off', async () => {
    await seeded();
    await ui.go('#/important');
    expect(results()).toEqual(['Fix the sink']);
    await ui.click(ui.$('ul.results .star-btn'));
    expect(ui.text()).toContain('Nothing marked important');
  });
});

describe('Reminders', () => {
  it('shows what is due now, and what to do about it', async () => {
    const s = await seeded();
    s.e.addReminder(s.milk, iso(Date.now() - 60_000));
    await ui.go('#/reminders');
    expect(ui.$$('.reminder.due')).toHaveLength(1);
    expect(ui.$('.reminder.due')!.textContent).toContain('Milk');
    expect(ui.$('.tab.on')!.textContent).toContain('Due now');
  });

  it('Got it marks it seen without finishing the task', async () => {
    const s = await seeded();
    s.e.addReminder(s.milk, iso(Date.now() - 60_000));
    await ui.go('#/reminders');
    await ui.clickText('.reminder.due .btn', 'Got it');
    expect(ui.$$('.reminder.due')).toHaveLength(0);
    expect(ui.text()).toContain('Nothing due');
  });

  it('ticking finishes the task, with Undo', async () => {
    const s = await seeded();
    s.e.addReminder(s.milk, iso(Date.now() - 60_000));
    await ui.go('#/reminders');
    await ui.click(ui.$('.reminder.due input.check'));
    expect(ui.$$('.reminder.due')).toHaveLength(0);
    expect(ui.$('.toast')!.textContent).toContain('Marked done');
    await ui.click(ui.$('.toast .link'));
    expect(ui.$$('.reminder.due')).toHaveLength(1);
  });

  it('can be snoozed for ten minutes, an hour, or until tomorrow', async () => {
    const s = await seeded();
    for (const [button, said] of [['10 min', 'Snoozed 10 minutes'], ['1 hour', 'Snoozed 1 hour'], ['Tomorrow', 'Snoozed until tomorrow']]) {
      s.e.addReminder(s.milk, iso(Date.now() - 60_000));
      await ui.go('#/reminders');
      await ui.go('#/reminders/overdue'); // reset the view between rounds
      await ui.go('#/reminders');
      await ui.clickText('.reminder.due .btn', button);
      expect(ui.$('.toast')!.textContent).toContain(said);
      expect(ui.$$('.reminder.due')).toHaveLength(0);
      for (const r of s.e.reminders()) s.e.removeReminder(r.id);
    }
  });

  it('can be removed', async () => {
    const s = await seeded();
    s.e.addReminder(s.milk, iso(Date.now() - 60_000));
    await ui.go('#/reminders');
    await ui.clickText('.reminder.due .btn', 'Remove');
    expect(s.e.reminders()).toHaveLength(0);
  });

  it('lists upcoming reminders grouped by day, and finishing the task from there', async () => {
    const s = await seeded();
    s.e.addReminder(s.milk, iso(Date.now() + 2 * 86_400_000));
    s.e.addReminder(s.sink, iso(Date.now() + 2 * 86_400_000 + 3600_000));
    await ui.go('#/reminders/upcoming');
    expect(ui.$$('h2.section').length).toBeGreaterThanOrEqual(1);
    expect(ui.$$('.reminder')).toHaveLength(2);
    await ui.click(ui.$('.reminder input.check'));
    expect(ui.$$('.reminder')).toHaveLength(1);
  });

  it('has an empty state for upcoming', async () => {
    ui = await boot();
    await ui.go('#/reminders/upcoming');
    expect(ui.text()).toContain('No upcoming reminders');
  });

  it('shows overdue tasks and lets one be ticked off', async () => {
    await seeded();
    await ui.go('#/reminders/overdue');
    expect(ui.$$('ul.results li.task .title').map((t) => t.textContent!.trim())).toEqual(['Eggs']);
    await ui.click(ui.$('ul.results li.task .check'));
    expect(ui.text()).toContain('Nothing overdue');
  });

  it('counts each tab', async () => {
    const s = await seeded();
    s.e.addReminder(s.milk, iso(Date.now() - 60_000));
    s.e.addReminder(s.sink, iso(Date.now() + 86_400_000));
    await ui.go('#/reminders');
    const counts = Object.fromEntries(ui.$$('.tab').map((t) => [t.textContent!.replace(/\d+$/, '').trim(), t.querySelector('.count')?.textContent]));
    expect(counts).toEqual({ 'Due now': '1', Upcoming: '1', Overdue: '1' });
  });
});
