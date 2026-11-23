// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

vi.setConfig({ testTimeout: 20_000 });

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
  try {
    localStorage.removeItem('todone.view.justme');
  } catch {
    /* none */
  }
});

const stamp = '0000000000001-0000-srv';
let ME = '';
const OLGA = 'bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbb1';
const KIM = 'bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbb2';
// Every test gets its own ids: the fake browser database outlives a test.
let n = 0;
let LIST = '', A = '', B = '', C = '', D = '', E = '';
const VERA = 'bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbb3';

/** A list shared with me: "Dishes" is nobody's, "Bins" is Kim's, "Laundry" is mine. All due today. */
async function plan(many = false) {
  n++;
  const tail = String(n).padStart(2, '0');
  ME = `bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbb0${tail}`;
  LIST = `33333333-3333-4333-8333-3333333333${tail}`;
  [D, E] = [4, 5].map((k) => `44444444-4444-4444-8444-444444444${k}${tail}`);
  [A, B, C] = [1, 2, 3].map((k) => `44444444-4444-4444-8444-444444444${k}${tail}`);
  ui = await boot({ user: { id: ME, username: 'sam', displayName: 'Sam' } });
  const person = (userId: string, name: string, role: string) => ({ userId, username: name.toLowerCase(), displayName: name, role });
  const task = (id: string, title: string, pos: string, f: Record<string, unknown> = {}) => ({
    type: 'task',
    id,
    listId: LIST,
    rev: 2,
    fields: Object.fromEntries(Object.entries({ list_id: LIST, parent_id: null, title, position: pos, ...f }).map(([k, v]) => [k, { value: v, stamp }])),
  });
  ui.server.on('/api/sync/pull', () => ({
    json: {
      lists: [{ id: LIST, owner: person(OLGA, 'Olga', 'owner'), role: 'editor', version: 1, members: [person(ME, 'Sam', 'editor'), person(KIM, 'Kim', 'editor'), person(VERA, 'Vera', 'editor')] }],
      entities: [
        { type: 'list', id: LIST, listId: LIST, fields: { name: { value: 'Chores', stamp } }, rev: 1 },
        task(A, 'Dishes', 'Va'),
        task(B, 'Bins', 'Vb', { assignee: KIM }),
        task(C, 'Laundry', 'Vc', { assignee: ME }),
        ...(many ? [task(D, 'Pictures', 'Vd', { assignee: OLGA }), task(E, 'Cake', 'Ve', { assignee: VERA })] : []),
      ],
      removed: [],
    },
  }));
  const e = ui.app.engine!;
  await e.sync();
  await ui.settle();
  const today = ui.app.today();
  for (const id of many ? [A, B, C, D, E] : [A, B, C]) e.setDue(id, today);
  await ui.go('#/today');
  return e;
}
const titles = () => ui.$$('ul.results:not(.done-list) li.task .title').map((t) => t.textContent!.trim()).sort();
const tab = (name: string) => ui.find('.seg > button', name)!;

describe('Everyone / Me on the Today page', () => {
  it('shows everything due today, with a name chip only on what is someone else\'s', async () => {
    await plan();
    expect(titles()).toEqual(['Bins', 'Dishes', 'Laundry']);
    const chip = (name: string) => [...ui.$$('li.task')].find((li) => li.textContent!.includes(name))!.textContent!;
    expect(chip('Bins')).toContain('Kim');
    expect(chip('Dishes')).not.toContain('👤'); // nobody's
    expect(chip('Laundry')).not.toContain('👤'); // mine: no need to say so
    expect(ui.text()).toContain('3 tasks');
  });

  it('Me hides what is assigned to someone else, keeps mine and nobody\'s, and is remembered', async () => {
    await plan();
    await ui.click(tab('Me'));
    expect(titles()).toEqual(['Dishes', 'Laundry']);
    expect(ui.text()).toContain('2 tasks');
    expect(localStorage.getItem('todone.view.justme')).toBe('1');
    await ui.click(tab('Everyone'));
    expect(titles()).toEqual(['Bins', 'Dishes', 'Laundry']);
  });

  it('is not offered when nothing on the page is someone else\'s', async () => {
    const e = await plan();
    e.setAssignee(B, null);
    await ui.settle();
    expect(ui.$('.seg')).toBeNull();
    expect(titles()).toEqual(['Bins', 'Dishes', 'Laundry']);
  });

  it('also narrows Overdue', async () => {
    const e = await plan();
    e.setDue(B, '2000-01-01');
    await ui.settle();
    expect(ui.$$('h2.section').map((h) => h.textContent!.replace(/\s+/g, ' ').trim())).toEqual(['Today 2', 'Overdue 1']);
    await ui.click(tab('Me'));
    expect(ui.$$('h2.section')).toHaveLength(0); // only Today is left, so no headings
    expect(titles()).toEqual(['Dishes', 'Laundry']);
  });

  it('with three other people each task shows the coloured initial and the name, matching the People menu', async () => {
    await plan(true);
    const rowOf = (t: string) => [...ui.$$('li.task')].find((li) => li.textContent!.includes(t))!;
    expect(rowOf('Cake').querySelector('.av')!.textContent).toBe('V');
    expect(rowOf('Cake').querySelector('.who-chip')!.textContent!.replace(/\s+/g, ' ').trim()).toBe('V Vera');
    expect(titles()).toEqual(['Bins', 'Cake', 'Dishes', 'Laundry', 'Pictures']);
    await ui.click(ui.$('.seg .seg-more'));
    expect([...ui.$$('[role="menuitem"].person')].map((b) => b.textContent!.replace(/\s+/g, ' ').trim())).toEqual(['K Kim1', 'O Olga1', 'V Vera1']);
    await ui.click(ui.find('[role="menuitem"].person', 'Vera'));
    expect(titles()).toEqual(['Cake']);
    expect(ui.$('.seg .more')!.textContent).toContain('Vera');
    await ui.click(ui.$('.seg .more')); // tapping the name clears it
    expect(titles()).toHaveLength(5);
  });

  it('with one other person they get a segment of their own instead of a menu, and names stay on the rows', async () => {
    await plan();
    expect(ui.$('.seg .seg-more')).toBeNull();
    expect([...ui.$$('li.task')].find((li) => li.textContent!.includes('Bins'))!.textContent).toContain('Kim');
    await ui.click(tab('Kim'));
    expect(titles()).toEqual(['Bins']);
    await ui.click(tab('Kim')); // tapping it again goes back to everyone
    expect(titles()).toEqual(['Bins', 'Dishes', 'Laundry']);
  });
});
