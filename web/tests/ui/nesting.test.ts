// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
});

/**
 * Party            (Day of, Before)
 *   Day of         (At home, At place)
 *     At home      (Pies, Napkins)
 *       Pies
 *       Napkins
 *     At place
 *   Before
 * Other
 */
async function plan(opts: { hash?: string } = {}) {
  ui = await boot();
  const e = ui.app.engine!;
  const list = e.createList('Plans');
  const add = (title: string, parent: string | null = null) => e.addTask(list, title, { parent })!;
  const t = { list, party: add('Party'), dayOf: '', atHome: '', pies: '', napkins: '', atPlace: '', before: '', other: '' };
  t.dayOf = add('Day of', t.party);
  t.atHome = add('At home', t.dayOf);
  t.pies = add('Pies', t.atHome);
  t.napkins = add('Napkins', t.atHome);
  t.atPlace = add('At place', t.dayOf);
  t.before = add('Before', t.party);
  t.other = add('Other');
  await ui.go(opts.hash ?? `#/l/${list}`);
  return t;
}
/** Titles of the tasks directly in the list (not what is nested under them). */
const top = () => ui.$$('ul.tasks > li.task > .task-line .title').map((x) => x.textContent!.trim());
const row = (title: string) => ui.$$('li.task').find((li) => li.querySelector(':scope > .task-line .title')?.textContent?.trim() === title) as HTMLElement | undefined;
const expander = (title: string) => row(title)?.querySelector<HTMLButtonElement>(':scope > .task-line .expander') ?? null;
const visibleTitles = () => ui.$$('li.task > .task-line .title').map((x) => x.textContent!.trim());
const menu = async (item: string) => {
  await ui.click(ui.$('button[aria-label="List options"]'));
  await ui.clickText('[role="menuitem"]', item);
};

describe('seeing the tree in a list', () => {
  it('shows only the tasks in the list at first, with a count of everything beneath each', async () => {
    await plan();
    expect(top()).toEqual(['Party', 'Other']);
    expect(row('Party')!.querySelector(':scope > .task-line .chips')!.textContent).toContain('☑ 0/6'); // every level counted
    expect(row('Other')!.querySelector('.chips')).toBeNull();
    expect(ui.$('ul.subtree')).toBeNull();
  });

  it('has an arrow only on tasks that have something under them', async () => {
    await plan();
    expect(expander('Party')).not.toBeNull();
    expect(expander('Other')).toBeNull();
    expect(expander('Party')!.getAttribute('aria-expanded')).toBe('false');
    expect(expander('Party')!.getAttribute('aria-label')).toBe('Show the 2 subtasks of “Party”');
  });

  it('lines the rows up only when the list has some nesting, and leaves plain lists exactly as they were', async () => {
    await plan();
    expect(row('Other')!.querySelector(':scope > .task-line .expander-gap')).not.toBeNull(); // room for an arrow
    ui.close();
    ui = await boot();
    await ui.add('New list name', 'Groceries');
    await ui.add('New task', 'Milk');
    expect(ui.$('.expander-gap')).toBeNull();
    expect(ui.$('.expander')).toBeNull();
  });

  it('opens a task to show what is under it, one level at a time', async () => {
    await plan();
    await ui.click(expander('Party'));
    expect(expander('Party')!.getAttribute('aria-expanded')).toBe('true');
    expect(expander('Party')!.getAttribute('aria-label')).toBe('Hide the 2 subtasks of “Party”');
    expect(visibleTitles()).toEqual(['Party', 'Day of', 'Before', 'Other']); // Day of's own children are still hidden
    await ui.click(expander('Day of'));
    expect(visibleTitles()).toEqual(['Party', 'Day of', 'At home', 'At place', 'Before', 'Other']);
    await ui.click(expander('At home'));
    expect(visibleTitles()).toEqual(['Party', 'Day of', 'At home', 'Pies', 'Napkins', 'At place', 'Before', 'Other']);
    expect(row('Pies')!.getAttribute('data-depth')).toBe('4');
    expect(row('Pies')!.closest('ul.subtree')!.getAttribute('aria-label')).toBe('Subtasks of “At home”');
  });

  it('closes a branch and hides everything under it, remembering what was open inside', async () => {
    await plan();
    await ui.click(expander('Party'));
    await ui.click(expander('Day of'));
    await ui.click(expander('Party'));
    expect(visibleTitles()).toEqual(['Party', 'Other']);
    await ui.click(expander('Party'));
    expect(visibleTitles()).toEqual(['Party', 'Day of', 'At home', 'At place', 'Before', 'Other']); // Day of is still open
  });

  it('keeps what you opened when you come back to the list, on this device', async () => {
    const t = await plan();
    await ui.click(expander('Party'));
    await ui.click(expander('Day of'));
    const saved = Object.fromEntries(Object.entries(localStorage));
    const user = ui.app.user!;
    await ui.settle(10);
    ui.close();
    ui = await boot({ user, before: () => Object.entries(saved).forEach(([k, v]) => localStorage.setItem(k, v)) });
    await ui.go(`#/l/${t.list}`);
    expect(visibleTitles()).toEqual(['Party', 'Day of', 'At home', 'At place', 'Before', 'Other']);
  });

  it('shows all or hides all from the list menu, and offers neither when nothing is nested', async () => {
    await plan();
    await ui.click(ui.$('button[aria-label="List options"]'));
    expect(ui.find('[role="menuitem"]', 'Hide all subtasks')).toBeNull(); // nothing is open yet, so only one choice
    await ui.click(ui.find('[role="menuitem"]', 'Show all subtasks'));
    expect(visibleTitles()).toEqual(['Party', 'Day of', 'At home', 'Pies', 'Napkins', 'At place', 'Before', 'Other']);
    await ui.click(ui.$('button[aria-label="List options"]'));
    expect(ui.find('[role="menuitem"]', 'Show all subtasks')).toBeNull(); // everything is open: only hiding makes sense
    await ui.click(ui.find('[role="menuitem"]', 'Hide all subtasks'));
    expect(visibleTitles()).toEqual(['Party', 'Other']);
    ui.close();
    ui = await boot();
    await ui.add('New list name', 'Flat');
    await ui.click(ui.$('button[aria-label="List options"]'));
    expect(ui.find('[role="menuitem"]', 'Show all subtasks')).toBeNull();
  });

  it('checking a nested task updates the count on every task above it', async () => {
    await plan();
    await ui.click(expander('Party'));
    await ui.click(expander('Day of'));
    await ui.click(expander('At home'));
    await ui.click(row('Pies')!.querySelector('.check'));
    expect(row('Pies')!.classList.contains('done')).toBe(true);
    expect(row('Party')!.querySelector(':scope > .task-line .chips')!.textContent).toContain('☑ 1/6');
    expect(row('At home')!.querySelector(':scope > .task-line .chips')!.textContent).toContain('☑ 1/2');
    expect(row('Day of')!.querySelector(':scope > .task-line .chips')!.textContent).toContain('☑ 1/4');
  });

  it('does not offer to drag a nested row, only the tasks in the list itself', async () => {
    await plan();
    await ui.click(expander('Party'));
    expect(row('Party')!.querySelector(':scope > .task-line .handle')).toBeNull(); // hidden until asked for
    await menu('Reorder tasks');
    expect(row('Party')!.querySelector(':scope > .task-line .handle')).not.toBeNull();
    expect(row('Day of')!.querySelector('.handle')).toBeNull();
  });

  it('shows the star on a nested row only when it is set, so four levels are not a column of empty stars', async () => {
    const t = await plan();
    await ui.click(expander('Party'));
    expect(row('Party')!.querySelector(':scope > .task-line .star-btn')).not.toBeNull();
    expect(row('Day of')!.querySelector(':scope > .task-line .star-btn')).toBeNull();
    ui.app.engine!.setImportant(t.dayOf, true);
    await ui.settle();
    expect(row('Day of')!.querySelector(':scope > .task-line .star-btn.on')).not.toBeNull();
  });

  it('sorts each level on its own when the list is sorted A to Z', async () => {
    await plan();
    await ui.click(ui.$('button[aria-label="List options"]'));
    await ui.clickText('[role="menuitemradio"]', 'A → Z');
    await menu('Show all subtasks');
    expect(visibleTitles()).toEqual(['Other', 'Party', 'Before', 'Day of', 'At home', 'Napkins', 'Pies', 'At place']);
  });

  it('opening a nested task from a link opens the tasks above it, so closing it shows it in place', async () => {
    const t = await plan();
    await ui.go(`#/l/${t.list}/t/${t.pies}`);
    expect(ui.$('.sheet')).not.toBeNull();
    await ui.go(`#/l/${t.list}`);
    expect(visibleTitles()).toEqual(['Party', 'Day of', 'At home', 'Pies', 'Napkins', 'At place', 'Before', 'Other']);
  });
});

describe('the details of a nested task', () => {
  it('shows where it sits, each step a way back up', async () => {
    const t = await plan();
    await ui.go(`#/l/${t.list}/t/${t.pies}`);
    const crumbs = ui.$$('.crumbs .crumb').map((c) => c.textContent!.trim());
    expect(crumbs).toEqual(['Party', 'Day of', 'At home']);
    expect(ui.$('.crumbs .crumbs-label')!.textContent).toBe('Part of');
    await ui.click(ui.$$('.crumbs .crumb')[1]); // Day of
    expect(ui.$<HTMLInputElement>('.sheet .sheet-title')!.value).toBe('Day of');
    expect(ui.$$('.crumbs .crumb').map((c) => c.textContent!.trim())).toEqual(['Party']);
    await ui.click(ui.$('.crumbs .parent-link'));
    expect(ui.$<HTMLInputElement>('.sheet .sheet-title')!.value).toBe('Party');
    expect(ui.$('.crumbs')).toBeNull(); // a task in the list itself has nothing above it
  });

  it('shows its own subtasks, each with how much is under it, and the total across all levels', async () => {
    const t = await plan();
    await ui.go(`#/l/${t.list}/t/${t.party}`);
    expect(ui.$('.subs-section h2')!.textContent).toBe('Subtasks · 0/2');
    expect(ui.$('.subs-total')!.textContent).toBe('0 of 6 done, counting every level');
    const rows = ui.$$('.sheet li.sub');
    expect(rows.map((r) => r.querySelector('.sub-title')!.textContent!.trim())).toEqual(['Day of', 'Before']);
    expect(rows[0].querySelector('.chips')!.textContent).toContain('☑ 0/4');
    expect(rows[1].querySelector('.chips')).toBeNull();
  });

  it('opens a subtask in turn, all the way down', async () => {
    const t = await plan();
    await ui.go(`#/l/${t.list}/t/${t.party}`);
    await ui.click(ui.$('.sheet li.sub button[aria-label^="Details for “Day of”"]'));
    await ui.click(ui.$('.sheet li.sub button[aria-label^="Details for “At home”"]'));
    await ui.click(ui.$('.sheet li.sub button[aria-label^="Details for “Pies”"]'));
    expect(ui.$<HTMLInputElement>('.sheet .sheet-title')!.value).toBe('Pies');
    expect(ui.$$('.crumbs .crumb')).toHaveLength(3);
  });

  it('lets a subtask take subtasks of its own, up to the limit, then says why not', async () => {
    const t = await plan();
    await ui.go(`#/l/${t.list}/t/${t.atPlace}`); // level 3
    expect(ui.$('input[aria-label="New subtask"]')).not.toBeNull();
    await ui.add('New subtask', 'Tables'); // level 4
    await ui.click(ui.$('.sheet li.sub button[aria-label^="Details for “Tables”"]'));
    expect(ui.$<HTMLInputElement>('.sheet .sheet-title')!.value).toBe('Tables');
    expect(ui.$('input[aria-label="New subtask"]')).toBeNull();
    expect(ui.$('.deepest')!.textContent).toContain('as deep as tasks go (4 levels)');
    expect(ui.$('.deepest')!.textContent).toContain('beside this task');
  });

  it('Check all reaches every level under the task and says how many, and Undo puts them back', async () => {
    const t = await plan();
    await ui.go(`#/l/${t.list}/t/${t.party}`);
    await ui.clickText('.bulk .link-btn', 'Check all');
    expect(ui.$('.toast')!.textContent).toContain('Checked 6 subtasks');
    expect(ui.app.engine!.progress(t.party)).toEqual({ done: 6, total: 6 });
    expect(ui.app.engine!.task(t.party)!.completed).toBe(false); // not the task itself
    expect(ui.app.engine!.task(t.other)!.completed).toBe(false); // nor anything outside it
    await ui.click(ui.$('.toast .link'));
    expect(ui.app.engine!.progress(t.party).done).toBe(0);
  });

  it('deleting a task with things under it says how many go with it, and Undo brings them all back', async () => {
    const t = await plan();
    await ui.go(`#/l/${t.list}/t/${t.dayOf}`);
    await ui.click(ui.$('.trash-btn'));
    expect(ui.$('.toast')!.textContent).toContain('Deleted “Day of” and 4 subtasks');
    expect(ui.app.engine!.isVisible(t.pies)).toBe(false);
    expect(ui.app.engine!.progress(t.party).total).toBe(1); // only Before is left under Party
    await ui.click(ui.$('.toast .link'));
    expect(ui.app.engine!.isVisible(t.pies)).toBe(true);
    expect(ui.app.engine!.progress(t.party).total).toBe(6);
  });

  it('a task with nothing under it says the plain thing when deleted', async () => {
    const t = await plan();
    await ui.go(`#/l/${t.list}/t/${t.other}`);
    await ui.click(ui.$('.trash-btn'));
    expect(ui.$('.toast span')!.textContent).toBe('Task deleted');
  });

  it('moves a whole branch to another list, from the task in the list itself', async () => {
    const t = await plan();
    ui.app.engine!.createList('Elsewhere');
    await ui.go(`#/l/${t.list}/t/${t.party}`);
    await ui.click(ui.$('.move-btn'));
    await ui.click(ui.$('.move-target'));
    expect(ui.$('.toast')!.textContent).toContain('Moved to Elsewhere');
    expect(top()).toEqual(['Other']);
  });
});

describe('finding nested tasks elsewhere', () => {
  it('shows the path in search, Today and Reminders, cut to one line', async () => {
    const t = await plan();
    ui.app.engine!.setDue(t.pies, ui.app.today());
    ui.app.engine!.addReminder(t.napkins, new Date(Date.now() - 60_000).toISOString());
    await ui.go('#/search');
    await ui.type(ui.$('input[aria-label="Search"]'), 'pies');
    const chip = ui.$('ul.results li.task .chip-s.path')!;
    expect(chip.textContent!.trim()).toBe('Plans › Party › Day of › At home');
    expect(chip.getAttribute('title')).toBe('Plans › Party › Day of › At home');
    await ui.go('#/today');
    expect(ui.$('ul.results .chip-s.path')!.textContent).toContain('Plans › Party › Day of › At home');
    await ui.go('#/reminders');
    expect(ui.$('.reminder.due .what')!.textContent).toContain('Plans › Party › Day of › At home');
  });

  it('search finds a task by a word in the tasks above it', async () => {
    await plan();
    await ui.go('#/search');
    await ui.type(ui.$('input[aria-label="Search"]'), 'day of');
    const found = ui.$$('ul.results li.task .title').map((x) => x.textContent!.trim());
    expect(found).toEqual(expect.arrayContaining(['Day of', 'At home', 'Pies', 'Napkins', 'At place']));
  });

  it('what is under a deleted task is gone from search and the reminders bell', async () => {
    const t = await plan();
    ui.app.engine!.addReminder(t.pies, new Date(Date.now() - 60_000).toISOString());
    ui.app.engine!.deleteTask(t.party);
    await ui.settle();
    await ui.go('#/search');
    await ui.type(ui.$('input[aria-label="Search"]'), 'e'); // every title in the plan has one
    expect(ui.$$('ul.results li.task .title').map((x) => x.textContent!.trim())).toEqual(['Other']);
    expect(ui.app.engine!.dueCount()).toBe(0);
  });
});

describe('the list card on the home page', () => {
  it('counts overdue tasks at every level', async () => {
    const t = await plan();
    ui.app.engine!.setDue(t.pies, '2020-01-01');
    await ui.go('#/');
    expect(ui.$('a.list-card')!.textContent).toContain('1 overdue');
  });
});
