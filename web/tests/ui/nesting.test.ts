// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { MAX_TASK_DEPTH } from '../../src/lib/schema';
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
  const add = (title: string, parent: string | null = null) => e.addTask(list, title, { parent, index: -1 })!; // appended, so the fixture reads in order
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
/** Titles of the rows on the page now: the list's own tasks, or the subtasks of the task zoomed into. */
/** A chain of tasks in its own list down to the nesting limit: the ids, shallowest first. */
function chainToLimit(): { list: string; ids: string[] } {
  const e = ui.app.engine!;
  const list = e.createList('Deep');
  const ids: string[] = [];
  for (let d = 1; d <= MAX_TASK_DEPTH; d++) ids.push(e.addTask(list, `Level ${d}`, { parent: ids[d - 2] ?? null, index: -1 })!);
  return { list, ids };
}
const top = () => ui.$$('ul.tasks > li.task > .task-line .title').map((x) => x.textContent!.trim());
const row = (title: string) => ui.$$('li.task').find((li) => li.querySelector(':scope > .task-line .title')?.textContent?.trim() === title) as HTMLElement | undefined;
const goInto = (title: string) => ui.click(row(title)?.querySelector(':scope > .task-line .task-main') ?? null);
const arrow = (title: string) => row(title)?.querySelector<HTMLElement>(':scope > .task-line .zoom-go') ?? null;
/** The count inside the ring on a task's row, or null when its row has no ring. */
const ring = (title: string) => row(title)?.querySelector(':scope > .task-line .ring b')?.textContent ?? null;
const crumbs = () => ui.$$('.zoom-crumbs a').map((a) => a.textContent!.trim());
const heading = () => ui.$('.zoom-title')?.textContent?.trim() ?? null;
const menu = async (item: string) => {
  await ui.click(ui.$('button[aria-label="List options"]'));
  await ui.clickText('[role="menuitem"]', item);
};

describe('seeing the tree in a list', () => {
  it('shows only the tasks in the list at first, with a count of everything beneath each', async () => {
    await plan();
    expect(top()).toEqual(['Party', 'Other']);
    expect(ring('Party')).toBe('0/6'); // every level counted
    expect(row('Party')!.querySelector(':scope > .task-line .chips')).toBeNull(); // the ring says it, not a chip
    expect(row('Other')!.querySelector('.chips')).toBeNull();
    expect(ui.$('.zoom-head')).toBeNull(); // the list itself has no header of this kind
  });

  it('has a › only on tasks that have something under them, and no nesting anywhere on the page', async () => {
    await plan();
    expect(arrow('Party')).not.toBeNull();
    expect(arrow('Other')).toBeNull();
    expect(row('Party')!.querySelector('.task-main')!.getAttribute('aria-label')).toBe('Go into “Party”, 2 subtasks, 0 of 6 done');
    expect(row('Other')!.querySelector('.task-main')!.getAttribute('aria-label')).toBe('Open “Other”');
    expect(ui.$('ul.subtree, .expander')).toBeNull(); // nothing expands in place
    ui.close();
    ui = await boot();
    await ui.add('New list name', 'Groceries');
    await ui.add('New task', 'Milk');
    expect(ui.$('.zoom-go')).toBeNull(); // a plain list is exactly as it was
  });

  it('goes into a task to show only what is directly under it, one level at a time', async () => {
    const t = await plan();
    await goInto('Party');
    expect(location.hash).toBe(`#/l/${t.list}/z/${t.party}`);
    expect(heading()).toBe('Party');
    expect(top()).toEqual(['Day of', 'Before']); // Day of's own children are not shown
    expect(crumbs()).toEqual(['All tasks']);
    await goInto('Day of');
    expect(heading()).toBe('Day of');
    expect(top()).toEqual(['At home', 'At place']);
    expect(crumbs()).toEqual(['All tasks', 'Party']);
    await goInto('At home');
    expect(heading()).toBe('At home');
    expect(top()).toEqual(['Pies', 'Napkins']);
    expect(crumbs()).toEqual(['All tasks', 'Party', 'Day of']);
    expect(location.hash).toBe(`#/l/${t.list}/z/${t.atHome}`);
  });

  it('the header says how much under the task is done, counting every level, and how much is left', async () => {
    const t = await plan();
    await ui.go(`#/l/${t.list}/z/${t.party}`);
    expect(ui.$('.zoom-stats')!.textContent).toContain('0 of 6 done, counting every level');
    expect(ui.$('.zoom-stats')!.textContent).toContain('6 left');
    expect(ui.$('.zoom-head .bar')!.getAttribute('aria-label')).toBe('0 percent done');
    ui.app.engine!.setCompleted(t.pies, true);
    await ui.settle();
    expect(ui.$('.zoom-stats')!.textContent).toContain('1 of 6 done');
    expect(ui.$('.zoom-head .bar')!.getAttribute('aria-label')).toBe('17 percent done');
  });

  it('the trail at the top takes you back up to any level, and “All tasks” to the top of the list', async () => {
    const t = await plan();
    await ui.go(`#/l/${t.list}/z/${t.atHome}`);
    expect(crumbs()).toEqual(['All tasks', 'Party', 'Day of']);
    expect(ui.$$('.zoom-crumbs a').map((a) => a.getAttribute('href'))).toEqual([`#/l/${t.list}`, `#/l/${t.list}/z/${t.party}`, `#/l/${t.list}/z/${t.dayOf}`]);
    await ui.go(ui.$$('.zoom-crumbs a')[2].getAttribute('href')!); // jsdom does not follow links, so follow it as the browser would
    expect(heading()).toBe('Day of');
    await ui.go(ui.$$('.zoom-crumbs a')[0].getAttribute('href')!);
    expect(ui.$('.zoom-head')).toBeNull();
    expect(top()).toEqual(['Party', 'Other']);
  });

  it('the back arrow at the top goes up one level, and from the top of the list to the lists', async () => {
    const t = await plan();
    await ui.go(`#/l/${t.list}/z/${t.atHome}`);
    expect(ui.$('.back-btn')!.getAttribute('href')).toBe(`#/l/${t.list}/z/${t.dayOf}`);
    await ui.go(`#/l/${t.list}/z/${t.party}`);
    expect(ui.$('.back-btn')!.getAttribute('href')).toBe(`#/l/${t.list}`);
    await ui.go(`#/l/${t.list}`);
    expect(ui.$('.back-btn')!.getAttribute('href')).toBe('#/');
  });

  it('a task with nothing under it is a page too: empty, with the add bar ready, and its details one tap away', async () => {
    const t = await plan();
    await ui.go(`#/l/${t.list}/z/${t.dayOf}`);
    await goInto('At place'); // level 3, nothing under it
    expect(location.hash).toBe(`#/l/${t.list}/z/${t.atPlace}`);
    expect(heading()).toBe('At place');
    expect(top()).toEqual([]);
    expect(ui.$('.empty-state')!.textContent).toContain('Nothing under this yet');
    expect(ui.$<HTMLInputElement>('input[aria-label="New task under “At place”"]')).not.toBeNull(); // add the first subtask right away
    expect(ui.$('.sheet')).toBeNull(); // the details are not in the way
    await ui.click(ui.$('.zoom-details'));
    expect(ui.$<HTMLInputElement>('.sheet .sheet-title')!.value).toBe('At place');
    expect(location.hash).toBe(`#/l/${t.list}/z/${t.atPlace}/t/${t.atPlace}`);
  });

  it('adding the first subtask from its page turns a plain task into a parent, with a ring and a ›', async () => {
    const t = await plan();
    await ui.go(`#/l/${t.list}/z/${t.dayOf}`);
    expect(ring('At place')).toBeNull(); // nothing under it yet
    await goInto('At place');
    await ui.add('New task under “At place”', 'Tables');
    expect(top()).toEqual(['Tables']);
    await ui.go(`#/l/${t.list}/z/${t.dayOf}`);
    expect(ring('At place')).toBe('0/1');
    expect(arrow('At place')).not.toBeNull();
  });

  it('a task at the deepest level is a page as well: its details are one tap away and nothing can be added', async () => {
    await plan();
    const c = chainToLimit();
    await ui.go(`#/l/${c.list}/z/${c.ids[MAX_TASK_DEPTH - 2]}`);
    await goInto(`Level ${MAX_TASK_DEPTH}`);
    expect(heading()).toBe(`Level ${MAX_TASK_DEPTH}`);
    expect(ui.$('input[aria-label^="New task"]')).toBeNull();
    expect(ui.$('.empty-state')!.textContent).toContain('this is the deepest');
    expect(ui.$('.zoom-details')).not.toBeNull();
  });

  it('the Details button opens the task you are in, without leaving its level', async () => {
    const t = await plan();
    await ui.go(`#/l/${t.list}/z/${t.dayOf}`);
    await ui.click(ui.$('.zoom-details'));
    expect(ui.$<HTMLInputElement>('.sheet .sheet-title')!.value).toBe('Day of');
    expect(heading()).toBe('Day of');
    expect(top()).toEqual(['At home', 'At place']);
  });

  it('the ⋯ on a task that can be gone into still opens its details', async () => {
    const t = await plan();
    await ui.click(row('Party')!.querySelector('.row-more'));
    await ui.clickText('.action-list button', 'Open details');
    expect(ui.$<HTMLInputElement>('.sheet .sheet-title')!.value).toBe('Party');
    expect(location.hash).toBe(`#/l/${t.list}/t/${t.party}`);
  });

  it('adds new tasks under the task you are in, and says so', async () => {
    const t = await plan();
    await ui.go(`#/l/${t.list}/z/${t.dayOf}`);
    expect(ui.$<HTMLInputElement>('input[aria-label="New task under “Day of”"]')!.placeholder).toBe('Add under “Day of”');
    await ui.add('New task under “Day of”', 'Balloons');
    expect(top()).toEqual(['At home', 'At place', 'Balloons']);
    expect(ui.app.engine!.task(ui.app.engine!.tasks(t.list, t.dayOf).at(-1)!.id)!.parentId).toBe(t.dayOf);
    expect(ui.$('.zoom-stats')!.textContent).toContain('0 of 5 done'); // the header counts it
    await ui.go(`#/l/${t.list}`);
    expect(ui.$<HTMLInputElement>('input[aria-label="New task"]')!.placeholder).toBe('Add a task');
    await ui.add('New task', 'Fourth');
    expect(top()).toEqual(['Fourth', 'Party', 'Other']); // at the top of the list a new task goes first (under a task, last: see above)
  });

  it('plain-words dates work when adding under a task too', async () => {
    const t = await plan();
    await ui.go(`#/l/${t.list}/z/${t.party}`);
    await ui.add('New task under “Party”', 'Call caterer tomorrow');
    const made = ui.app.engine!.tasks(t.list, t.party).find((x) => x.title === 'Call caterer')!;
    expect(made.parentId).toBe(t.party);
    expect(made.due).not.toBeNull();
  });

  it('at the deepest level there is nowhere to add, and it says why', async () => {
    await plan();
    const c = chainToLimit();
    await ui.go(`#/l/${c.list}/z/${c.ids[MAX_TASK_DEPTH - 1]}`); // the last level: tasks stop here
    expect(ui.$('input[aria-label^="New task"]')).toBeNull();
    expect(ui.$('.empty-state')!.textContent).toContain('this is the deepest');
    await menu('List appearance…'); // the menu is still there
    expect(ui.find('[role="menuitem"]', 'Add several…')).toBeNull();
  });

  it('checking a nested task updates the count on every task above it', async () => {
    const t = await plan();
    await ui.go(`#/l/${t.list}/z/${t.atHome}`);
    await ui.click(row('Pies')!.querySelector('.check'));
    expect(ui.app.engine!.task(t.pies)!.completed).toBe(true);
    expect(ui.$('.zoom-stats')!.textContent).toContain('1 of 2 done');
    await ui.go(`#/l/${t.list}/z/${t.dayOf}`);
    expect(ring('At home')).toBe('1/2');
    await ui.go(`#/l/${t.list}/z/${t.party}`);
    expect(ring('Day of')).toBe('1/4');
    await ui.go(`#/l/${t.list}`);
    expect(ring('Party')).toBe('1/6');
  });

  it('reorders the tasks of whichever level you are on, by the handles that are always there', async () => {
    const t = await plan();
    await ui.go(`#/l/${t.list}/z/${t.party}`);
    expect(ui.$$('.task-line .handle')).toHaveLength(2);
    ui.app.engine!.reorder(t.before, 0);
    await ui.settle();
    expect(top()).toEqual(['Before', 'Day of']);
  });

  it('puts a star on every row that can have one, at every level', async () => {
    const t = await plan();
    await ui.go(`#/l/${t.list}/z/${t.party}`);
    expect(row('Day of')!.querySelector(':scope > .task-line .star-btn')).not.toBeNull();
    ui.app.engine!.setImportant(t.dayOf, true);
    await ui.settle();
    expect(row('Day of')!.querySelector(':scope > .task-line .star-btn.on')).not.toBeNull();
  });

  it('sorts each level on its own when the list is sorted A to Z', async () => {
    const t = await plan();
    await ui.click(ui.$('button[aria-label="List options"]'));
    await ui.clickText('[role="menuitemradio"]', 'A → Z');
    expect(top()).toEqual(['Other', 'Party']);
    await ui.go(`#/l/${t.list}/z/${t.party}`);
    expect(top()).toEqual(['Before', 'Day of']);
    await ui.go(`#/l/${t.list}/z/${t.atHome}`);
    expect(top()).toEqual(['Napkins', 'Pies']);
  });

  it('opening a nested task from a link lands on the level it is in, and closing its details keeps you there', async () => {
    const t = await plan();
    await ui.go(`#/l/${t.list}/t/${t.pies}`);
    expect(ui.$('.sheet')).not.toBeNull();
    expect(heading()).toBe('At home'); // behind the details
    expect(top()).toEqual(['Pies', 'Napkins']);
    await ui.click(ui.$('.sheet .close, .sheet [aria-label="Close"]'));
    expect(location.hash).toBe(`#/l/${t.list}/z/${t.atHome}`);
    expect(ui.$('.sheet')).toBeNull();
    expect(heading()).toBe('At home');
  });

  it('opening a subtask from a task\'s details leaves the list behind them where it was', async () => {
    const t = await plan();
    await goInto('Party'); // zoomed into Party; its details open from the Details button
    await ui.click(ui.$('.zoom-details'));
    ui.app.openTask(t.list, t.dayOf); // from the details of Party to the details of Day of
    await ui.settle();
    expect(ui.$<HTMLInputElement>('.sheet .sheet-title')!.value).toBe('Day of');
    expect(heading()).toBe('Party'); // not jumped to the level Day of lives in
    expect(location.hash).toBe(`#/l/${t.list}/z/${t.party}/t/${t.dayOf}`);
  });

  it('the same from the top of the list: no level is chosen for you while you move between details', async () => {
    const t = await plan();
    await ui.click(row('Party')!.querySelector('.row-more'));
    await ui.clickText('.action-list button', 'Open details'); // Party's details over the top of the list
    ui.app.openTask(t.list, t.dayOf);
    await ui.settle();
    expect(ui.$<HTMLInputElement>('.sheet .sheet-title')!.value).toBe('Day of');
    expect(ui.$('.zoom-head')).toBeNull(); // the list behind is still the top
    expect(location.hash).toBe(`#/l/${t.list}/t/${t.dayOf}`);
    ui.app.closeTask(t.list, null);
  });

  it('a link to a task in the list itself stays at the top of the list', async () => {
    const t = await plan();
    await ui.go(`#/l/${t.list}/t/${t.other}`);
    expect(ui.$('.zoom-head')).toBeNull();
    expect(top()).toEqual(['Party', 'Other']);
  });

  it('a level that no longer exists shows the list instead', async () => {
    const t = await plan();
    await ui.go(`#/l/${t.list}/z/${t.dayOf}`);
    expect(heading()).toBe('Day of');
    ui.app.engine!.deleteTask(t.dayOf);
    await ui.settle();
    expect(ui.$('.zoom-head')).toBeNull();
    expect(top()).toEqual(['Party', 'Other']);
    await ui.go(`#/l/${t.list}/z/00000000-0000-4000-8000-000000000000`); // never existed
    expect(top()).toEqual(['Party', 'Other']);
    await ui.go(`#/l/${t.list}/z/${t.other}`); // exists, but is not a zoom you can reach by tapping: still a valid level
    expect(heading()).toBe('Other');
  });

  it('deleting the task you are in from its details puts you back at the list', async () => {
    const t = await plan();
    await ui.go(`#/l/${t.list}/z/${t.dayOf}`);
    await ui.click(ui.$('.zoom-details'));
    await ui.click(ui.$('.trash-btn'));
    await ui.settle();
    expect(ui.$('.sheet')).toBeNull();
    expect(ui.$('.zoom-head')).toBeNull();
    expect(top()).toEqual(['Party', 'Other']);
    await ui.click(ui.$('.toast .link')); // Undo puts the branch back, and you with it
    expect(heading()).toBe('Day of');
    expect(top()).toEqual(['At home', 'At place']);
  });

  it('keeps the list menu honest: importing is offered inside a task too (as “here”), and there is no show-all / hide-all', async () => {
    const t = await plan();
    await ui.click(ui.$('button[aria-label="List options"]'));
    expect(ui.find('[role="menuitem"]', 'Import a checklist…')).not.toBeNull();
    expect(ui.find('[role="menuitem"]', 'Show all subtasks')).toBeNull();
    expect(ui.find('[role="menuitem"]', 'Hide all subtasks')).toBeNull();
    await ui.click(ui.$('button[aria-label="List options"]')); // close it again
    await ui.go(`#/l/${t.list}/z/${t.party}`);
    await ui.click(ui.$('button[aria-label="List options"]'));
    expect(ui.find('[role="menuitem"]', 'Import here…')).not.toBeNull();
    expect(ui.find('[role="menuitem"]', 'Add several…')).not.toBeNull();
  });

  it('keeps a done task where it is under the task you are in, struck through, with no Done section', async () => {
    const t = await plan();
    ui.app.engine!.setCompleted(t.dayOf, true);
    await ui.go(`#/l/${t.list}/z/${t.party}`);
    expect(top()).toEqual(['Day of', 'Before']); // still first, where it was
    expect(ui.$$('ul.tasks > li.task.done .title').map((x) => x.textContent!.trim())).toEqual(['Day of']);
    expect(ui.$('.group-head')).toBeNull();
  });
});

describe('the details of a nested task', () => {
  it('shows where it sits: the last two tasks above it, each a way back up, with earlier ones folded into a "…"', async () => {
    const t = await plan();
    await ui.go(`#/l/${t.list}/t/${t.pies}`); // three tasks above it: Party > Day of > At home
    const names = () => ui.$$('.crumbs .crumb').map((c) => c.textContent!.trim());
    expect(names()).toEqual(['Day of', 'At home']);
    expect(ui.$('.crumbs .crumb-more')!.textContent).toBe('…');
    expect(ui.$('.crumbs .crumb-more')!.getAttribute('title')).toBe('Party'); // what the "…" stands for
    expect(ui.$('.crumbs .crumbs-label')!.textContent).toBe('Part of');
    await ui.click(ui.$$('.crumbs .crumb')[0]); // Day of
    expect(ui.$<HTMLInputElement>('.sheet .sheet-title')!.value).toBe('Day of');
    expect(names()).toEqual(['Party']); // nothing is folded when there are only one or two
    expect(ui.$('.crumbs .crumb-more')).toBeNull();
    await ui.click(ui.$('.crumbs .parent-link'));
    expect(ui.$<HTMLInputElement>('.sheet .sheet-title')!.value).toBe('Party');
    expect(ui.$('.crumbs')).toBeNull(); // a task in the list itself has nothing above it
  });

  it('the nearest task above it is marked as its parent, wherever the trail is folded', async () => {
    const t = await plan();
    await ui.go(`#/l/${t.list}/t/${t.pies}`);
    expect(ui.$('.crumbs .parent-link')!.textContent!.trim()).toBe('At home');
    await ui.go(`#/l/${t.list}/t/${t.atHome}`); // two above it: nothing folded
    expect(ui.$$('.crumbs .crumb').map((c) => c.textContent!.trim())).toEqual(['Party', 'Day of']);
    expect(ui.$('.crumbs .parent-link')!.textContent!.trim()).toBe('Day of');
  });

  it('says how far along its subtasks are, counting every level, and leaves listing them to its own page', async () => {
    const t = await plan();
    await ui.go(`#/l/${t.list}/t/${t.party}`);
    expect(ui.$('.sheet .subs-link')!.textContent).toContain('0 of 6 done');
    expect(ui.$('.sheet li.sub')).toBeNull();
    await ui.click(ui.$('.sheet .subs-link'));
    expect(location.hash).toBe(`#/l/${t.list}/z/${t.party}`);
    const rows = ui.$$('ul.tasks > li.task .title').map((r) => r.textContent!.trim());
    expect(rows).toEqual(['Day of', 'Before']);
  });

  it('opens a subtask in turn, all the way down', async () => {
    const t = await plan();
    await ui.go(`#/l/${t.list}/t/${t.party}`);
    await ui.go(`#/l/${t.list}/t/${t.dayOf}`);
    await ui.go(`#/l/${t.list}/t/${t.atHome}`);
    await ui.go(`#/l/${t.list}/t/${t.pies}`);
    expect(ui.$<HTMLInputElement>('.sheet .sheet-title')!.value).toBe('Pies');
    expect(ui.$$('.crumbs .crumb')).toHaveLength(2); // the last two; the first is folded into a "…"
  });

  it('lets a subtask take subtasks of its own, up to the limit, then says why not', async () => {
    await plan();
    const c = chainToLimit();
    await ui.go(`#/l/${c.list}/z/${c.ids[MAX_TASK_DEPTH - 2]}`); // one above the last level
    const above = ui.app.engine!.task(c.ids[MAX_TASK_DEPTH - 2])!.title;
    expect(ui.$('input[aria-label^="New task under"]')).not.toBeNull();
    await ui.add(`New task under “${above}”`, 'Tables'); // the last level
    const tables = ui.app.engine!.tasks(c.list, c.ids[MAX_TASK_DEPTH - 2]).find((x) => x.title === 'Tables')!.id;
    await ui.go(`#/l/${c.list}/z/${tables}`);
    expect(ui.$('input[aria-label^="New task under"]')).toBeNull(); // nowhere deeper to go
    expect(ui.text()).toContain(`Tasks go ${MAX_TASK_DEPTH} levels deep, and this is the deepest.`);
  });

  it("Check all, in the menu of the task's own page, reaches every level under it, says how many, and Undo puts them back", async () => {
    const t = await plan();
    await ui.go(`#/l/${t.list}/z/${t.party}`);
    await ui.click(ui.$('button[aria-label="List options"]'));
    expect(ui.find('[role="menuitem"]', 'Check all')!.textContent).toContain('Check all (6)');
    await ui.clickText('[role="menuitem"]', 'Check all');
    expect(ui.$('.toast')!.textContent).toContain('Checked 6 subtasks');
    expect(ui.app.engine!.progress(t.party)).toEqual({ done: 6, total: 6 });
    expect(ui.app.engine!.task(t.party)!.completed).toBe(false); // not the task itself
    expect(ui.app.engine!.task(t.other)!.completed).toBe(false); // nor anything outside it
    await ui.click(ui.$('.toast .link'));
    expect(ui.app.engine!.progress(t.party).done).toBe(0);
  });

  it('Check all is only offered where there is something to check', async () => {
    const t = await plan();
    ui.app.engine!.setAllSubtasks(t.party, true);
    await ui.go(`#/l/${t.list}/z/${t.party}`);
    await ui.click(ui.$('button[aria-label="List options"]'));
    const items = ui.$$('[role="menuitem"]').map((b) => b.textContent!.trim());
    expect(items.some((t) => t.startsWith('Check all'))).toBe(false);
    expect(items).toContain('Uncheck all');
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
    await ui.click(ui.$('.action-list[aria-label="Move to"] button'));
    await ui.click(ui.find('.action-list button', 'Top of Elsewhere'));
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
