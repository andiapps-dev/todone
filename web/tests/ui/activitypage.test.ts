// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { format } from '../../src/lib/hlc';
import { boot } from './harness';

vi.setConfig({ testTimeout: 20_000 });

let ui: Awaited<ReturnType<typeof boot>>;
// The sample activity is dated "today, a few seconds after midnight" and "N days back". Run on the real clock, those
// moments are still in the future for the first minute after midnight, and the page then sorts and groups them
// differently (this failed a release run at 00:01 UTC). Pin the date, and only the date, to the middle of the day.
beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date'] });
  const noon = new Date();
  noon.setHours(12, 0, 0, 0);
  vi.setSystemTime(noon);
});
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

const OLGA = 'dddddddd-dddd-4ddd-8ddd-ddddddddddd1';
let n = 0;
let ME = '';
let CHORES = '';
let PARTY = '';
let T: string[] = [];

/** A moment just after midnight, today or some days back: always in the past and on that day. */
const at = (daysAgo: number, minutes: number) => {
  const d = new Date();
  d.setHours(0, 0, 0, 0);
  d.setDate(d.getDate() - daysAgo);
  return d.getTime() + minutes * 1000;
};

/**
 * Two lists shared with me by Olga. In Chores: Olga added Dishes yesterday, ticked it today, and gave Bins to me
 * today; I added Mop today. In Party: Olga added Cake today.
 */
async function household(by = OLGA) {
  n++;
  const tail = String(n).padStart(2, '0');
  ME = `dddddddd-dddd-4ddd-8ddd-ddddddddd0${tail}`;
  CHORES = `77777777-7777-4777-8777-7777777777${tail}`;
  PARTY = `77777777-7777-4777-8777-7777777778${tail}`;
  T = [1, 2, 3, 4].map((k) => `88888888-8888-4888-8888-888888${String(k).padStart(4, '0')}${tail}`);
  ui = await boot({ user: { id: ME, username: 'sam', displayName: 'Sam' } });
  const person = (userId: string, name: string, role: string) => ({ userId, username: name.toLowerCase(), displayName: name, role });
  const list = (id: string) => ({ id, owner: person(OLGA, 'Olga', 'owner'), role: 'editor', version: 1, members: [person(ME, 'Sam', 'editor')] });
  const f = (value: unknown, ms: number, by: string) => ({ value, stamp: format(ms, 0, 'x'), by });
  const task = (id: string, listId: string, title: string, made: number, by: string, extra: Record<string, unknown> = {}) => ({
    type: 'task',
    id,
    listId,
    rev: 2,
    fields: { list_id: f(listId, made, by), parent_id: f(null, made, by), title: f(title, made, by), position: f('V', made, by), ...extra },
  });
  ui.server.on('/api/sync/pull', () => ({
    json: {
      lists: [list(CHORES), list(PARTY)],
      entities: [
        { type: 'list', id: CHORES, listId: CHORES, fields: { name: { value: 'Chores', stamp: format(1, 0, 'x') } }, rev: 1 },
        { type: 'list', id: PARTY, listId: PARTY, fields: { name: { value: 'Party', stamp: format(1, 0, 'x') } }, rev: 1 },
        task(T[0], CHORES, 'Dishes', at(1, 60), by, { completed: f(true, at(0, 40), by) }),
        task(T[1], CHORES, 'Bins', at(3, 60), by, { assignee: f(ME, at(0, 30), by) }),
        task(T[2], CHORES, 'Mop', at(0, 20), ME),
        task(T[3], PARTY, 'Cake', at(0, 10), by),
      ],
      removed: [],
    },
  }));
  await ui.app.engine!.sync();
  await ui.settle();
}

const headings = () => ui.$$('h2.section').map((h) => h.textContent!.trim());
const lines = () => ui.$$('ul.activity > li').map((li) => li.textContent!.replace(/\s+/g, ' ').trim().replace(/ \d{1,2}:\d{2}( [AP]M)?$/, '').replace(/ ·$/, ''));
/** Choose from one of the filters. */
async function pick(label: string, option: string) {
  if (!ui.$(`select[aria-label="${label}"]`)) await ui.click(ui.find('.search-box .btn', 'Filters'));
  const sel = ui.$<HTMLSelectElement>(`select[aria-label="${label}"]`)!;
  sel.value = [...sel.options].find((o) => o.textContent!.trim() === option)!.value;
  sel.dispatchEvent(new Event('change', { bubbles: true }));
  await ui.settle();
}

describe('the Activity page', () => {
  it('shows what everyone else did across lists, newest first, by day, saying which list', async () => {
    await household();
    await ui.go('#/activity');
    expect(headings().slice(0, 2)).toEqual(['Today', 'Yesterday']);
    expect(lines()).toEqual([
      'Olga completed “Dishes” Chores',
      'Olga gave “Bins” to you Chores',
      'Olga added “Cake” Party',
      'Olga added “Dishes” Chores',
      'Olga added “Bins” Chores',
    ]);
    expect(ui.text()).not.toContain('Mop'); // mine
  });

  it('does not blame a filter when nobody else has done anything', async () => {
    await household(`dddddddd-dddd-4ddd-8ddd-ddddddddd0${String(n + 1).padStart(2, '0')}`); // everything here is mine
    await ui.go('#/activity');
    expect(ui.text()).toContain('Nothing from anyone else yet');
    expect(ui.text()).not.toContain('Nothing matches');
    expect(ui.find('.link-btn', 'Show everything')).toBeNull();
    await ui.clickText('.link-btn', 'Include mine');
    expect(lines().length).toBeGreaterThan(0);
  });

  it('can show everyone, only me, or one person', async () => {
    await household();
    await ui.go('#/activity');
    await pick('Whose changes', 'Everyone');
    expect(lines()).toContain('You added “Mop” Chores');
    expect(lines()).toHaveLength(6);
    await pick('Whose changes', 'Me');
    expect(lines()).toEqual(['You added “Mop” Chores']);
    await pick('Whose changes', 'Olga');
    expect(lines()).toHaveLength(5);
  });

  it('can be narrowed to a list and to a kind of change, together', async () => {
    await household();
    await ui.go('#/activity');
    await pick('Which list', 'Party');
    expect(lines()).toEqual(['Olga added “Cake”']); // one list chosen: no need to repeat its name
    await pick('Which list', 'All lists');
    await pick('Kind of change', 'Added');
    expect(lines()).toHaveLength(3);
    await pick('Kind of change', 'Assigned');
    expect(lines()).toEqual(['Olga gave “Bins” to you Chores']);
    await pick('Which list', 'Party');
    expect(ui.text()).toContain('Nothing matches');
    await ui.clickText('.link-btn', 'Show everything');
    expect(lines()).toHaveLength(6);
  });

  it('can be limited to one list, without repeating its name on every line', async () => {
    await household();
    await ui.go(`#/activity/${PARTY}`);
    expect(ui.text()).toContain('Recent activity · Party');
    await ui.click(ui.find('.search-box .btn', 'Filters'));
    expect(ui.$('select[aria-label="Which list"]')).toBeNull();
    expect(lines()).toEqual(['Olga added “Cake”']);
    expect(ui.$('a.back-btn')!.getAttribute('href')).toBe(`#/l/${PARTY}`);
  });

  it('opens the task a line is about', async () => {
    await household();
    await ui.go('#/activity');
    await ui.click(ui.find('ul.activity a', 'Cake'));
    expect(location.hash).toBe(`#/l/${PARTY}/t/${T[3]}`);
  });

  it('shows a change as it is made', async () => {
    await household();
    await ui.go('#/activity');
    await pick('Whose changes', 'Everyone');
    ui.app.engine!.setCompleted(T[3], true);
    await ui.settle();
    expect(lines()[0]).toBe('You completed “Cake” Party');
  });

  it('sends a line about a deleted task to its list', async () => {
    await household();
    ui.app.engine!.deleteTask(T[3]);
    await ui.go('#/activity');
    await pick('Whose changes', 'Everyone');
    expect(ui.find('ul.activity a', 'deleted')!.getAttribute('href')).toBe(`#/l/${PARTY}`);
  });

  it('leaves archived lists out of the page for all lists, but not out of their own', async () => {
    await household();
    ui.app.engine!.setPrefs(PARTY, { archived: true });
    await ui.go('#/activity');
    expect(ui.text()).not.toContain('Cake');
    await ui.go(`#/activity/${PARTY}`);
    expect(ui.text()).toContain('Cake');
  });

  it('offers no choice, and shows my changes, when nothing is shared', async () => {
    ui = await boot();
    const e = ui.app.engine!;
    const list = e.createList('Private');
    e.addTask(list, 'Passport');
    await ui.go('#/activity');
    await ui.click(ui.find('.search-box .btn', 'Filters'));
    expect(ui.$('select[aria-label="Whose changes"]')).toBeNull();
    expect(ui.text()).toContain('You added “Passport”');
  });

  it('says when there is nothing', async () => {
    ui = await boot();
    await ui.go('#/activity');
    expect(ui.text()).toContain('Nothing yet');
    expect(ui.$('.link-btn')).toBeNull();
  });

  it('says so for a list that is not there', async () => {
    ui = await boot();
    await ui.go('#/activity/99999999-9999-4999-8999-999999999999');
    expect(ui.text()).toContain("This list isn't available");
  });
});

describe('the filters', () => {
  const button = () => ui.find('.search-box .btn', 'Filters')!;

  it('are folded away behind a button, which says when some are in force', async () => {
    await household();
    await ui.go('#/activity');
    expect(ui.$('.act-filters')).toBeNull();
    expect(button().textContent).toBe('Filters');
    await pick('Kind of change', 'Added');
    await ui.click(button()); // fold away again
    expect(ui.$('.act-filters')).toBeNull();
    expect(button().textContent).toBe('Filters •');
    expect(lines()).toHaveLength(3); // and it still applies
  });

  it('say that mine are left out, with a way to include them', async () => {
    await household();
    await ui.go('#/activity');
    expect(ui.$('.act-note')!.textContent).toContain('What everyone else did');
    await ui.clickText('.act-note .link-btn', 'Include mine');
    expect(lines()).toContain('You added “Mop” Chores');
    expect(ui.$('.act-note')).toBeNull();
  });
});

describe('time and text', () => {
  const type = (value: string) => ui.type(ui.$('input[aria-label="Filter by task name"]'), value);

  it('narrows to a time', async () => {
    await household();
    await ui.go('#/activity');
    await pick('When', 'Today');
    expect(headings()).toEqual(['Today']);
    expect(lines()).toHaveLength(3);
    await pick('When', 'Yesterday');
    expect(headings()).toEqual(['Yesterday']);
    expect(lines()).toEqual(['Olga added “Dishes” Chores']);
    await pick('When', 'Last 7 days');
    expect(lines()).toHaveLength(5);
  });

  it('narrows by the task\'s name as it is typed, together with the rest, and clears with Show everything', async () => {
    await household();
    await ui.go('#/activity');
    await type('dish');
    expect(lines()).toEqual(['Olga completed “Dishes” Chores', 'Olga added “Dishes” Chores']);
    await pick('Kind of change', 'Added');
    expect(lines()).toEqual(['Olga added “Dishes” Chores']);
    await type('nothing like it');
    expect(ui.text()).toContain('Nothing matches');
    await ui.clickText('.link-btn', 'Show everything');
    expect(ui.$<HTMLInputElement>('input[aria-label="Filter by task name"]')!.value).toBe('');
    expect(lines()).toHaveLength(6);
  });
});

describe('the ways in', () => {
  it('are the account menu, for every list, and a list\'s menu, for that one', async () => {
    await household();
    await ui.go('#/');
    await ui.click(ui.$('button[aria-label="Account"]'));
    await ui.click(ui.find('[role="menuitem"]', 'Recent activity'));
    expect(location.hash).toBe('#/activity');
    await ui.go(`#/l/${CHORES}`);
    await ui.click(ui.$('button[aria-label="List options"]'));
    await ui.click(ui.find('[role="menuitem"]', 'Recent activity'));
    expect(location.hash).toBe(`#/activity/${CHORES}`);
  });

  it('are menus only: nothing on the home page, in the sidebar or on the list itself', async () => {
    await household();
    await ui.go('#/');
    expect(ui.$('a[href^="#/activity"]')).toBeNull();
    await ui.go(`#/l/${CHORES}`);
    expect(ui.$('a[href^="#/activity"]')).toBeNull();
  });
});

describe('many alike in a row', () => {
  it('are one line that opens to the tasks, each leading to its task', async () => {
    await household();
    const e = ui.app.engine!;
    for (const t of ['Milk', 'Eggs', 'Bread', 'Rice']) e.addTask(CHORES, t);
    await ui.go('#/activity');
    await pick('Whose changes', 'Me');
    const rows = ui.$$('ul.activity > li');
    expect(rows[0].querySelector('summary')!.textContent).toContain('You added 4 tasks'); // Mop, just after midnight, was another occasion
    await ui.click(rows[0].querySelector('summary'));
    expect([...rows[0].querySelectorAll('.act-folded a')].map((a) => a.textContent)).toContain('Milk');
    expect(rows[0].querySelector('.act-folded a')!.getAttribute('href')).toMatch(/\/t\//);
  });

  it('leave room for what others did, however many there are', async () => {
    await household();
    const e = ui.app.engine!;
    for (let i = 0; i < 230; i++) e.addTask(CHORES, `mine ${i}`);
    await ui.go('#/activity');
    await pick('Whose changes', 'Everyone');
    expect(lines().join('|')).toContain('added 230 tasks');
    expect(lines()).toContain('Olga added “Cake” Party');
  });
});
