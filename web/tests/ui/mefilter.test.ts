// @vitest-environment jsdom
// Everyone / Me / a person, past the happy path: every page that has it, what is added while it is on, and above all
// that nothing done to "the tasks here" touches one the person cannot see.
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
const OLGA = 'cccccccc-cccc-4ccc-8ccc-ccccccccccc1';
const KIM = 'cccccccc-cccc-4ccc-8ccc-ccccccccccc2';
let n = 0;
let ME = '';
let LIST = '';
let ids: Record<string, string> = {};

interface Spec {
  name: string;
  who?: 'me' | 'kim';
  parent?: string;
  done?: boolean;
  extra?: Record<string, unknown>;
}

/** A list Olga shares with me (editor) and Kim, holding the tasks given, in that order. */
async function shared(tasks: Spec[], role = 'editor') {
  n++;
  const tail = String(n).padStart(2, '0');
  ME = `cccccccc-cccc-4ccc-8ccc-ccccccccc0${tail}`;
  LIST = `55555555-5555-4555-8555-5555555555${tail}`;
  ids = Object.fromEntries(tasks.map((t, i) => [t.name, `66666666-6666-4666-8666-66666666${String(i).padStart(2, '0')}${tail}`]));
  ui = await boot({ user: { id: ME, username: 'sam', displayName: 'Sam' } });
  const person = (userId: string, name: string, r: string) => ({ userId, username: name.toLowerCase(), displayName: name, role: r });
  const entity = (t: Spec, i: number) => ({
    type: 'task',
    id: ids[t.name],
    listId: LIST,
    rev: 2,
    fields: Object.fromEntries(
      Object.entries({
        list_id: LIST,
        parent_id: t.parent ? ids[t.parent] : null,
        title: t.name,
        position: `V${String.fromCharCode(97 + i)}`,
        ...(t.who ? { assignee: t.who === 'me' ? ME : KIM } : {}),
        ...(t.done ? { completed: true } : {}),
        ...t.extra,
      }).map(([k, v]) => [k, { value: v, stamp }]),
    ),
  });
  ui.server.on('/api/sync/pull', () => ({
    json: {
      lists: [{ id: LIST, owner: person(OLGA, 'Olga', 'owner'), role, version: 1, members: [person(ME, 'Sam', role), person(KIM, 'Kim', 'editor')] }],
      entities: [{ type: 'list', id: LIST, listId: LIST, fields: { name: { value: 'Chores', stamp } }, rev: 1 }, ...tasks.map(entity)],
      removed: [],
    },
  }));
  const e = ui.app.engine!;
  await e.sync();
  await ui.settle();
  return e;
}

const tab = (name: string) => ui.find('.seg > button', name)!;
const rows = () => ui.$$('ul.tasks li.task .title').map((t) => t.textContent!.trim()).sort();
const listMenu = async () => ui.click(ui.$('button[aria-label="List options"]'));
const menuItem = (text: string) => ui.find('[role="menu"] [role="menuitem"]', text);
const gone = (name: string) => !ui.app.engine!.task(ids[name]) || ui.app.engine!.task(ids[name])!.deleted;
const done = (name: string) => ui.app.engine!.task(ids[name])!.completed;

const FINISHED: Spec[] = [
  { name: 'Mine done', who: 'me', done: true },
  { name: 'Kims done', who: 'kim', done: true },
  { name: 'Nobodys done', done: true },
  { name: 'Mine open', who: 'me' },
  { name: 'Kims open', who: 'kim' },
];

describe('acting on "the done tasks" while only some are showing', () => {
  async function inList(filter: 'Me' | 'Kim') {
    const e = await shared(FINISHED);
    await ui.go(`#/l/${LIST}`);
    await ui.click(tab(filter));
    return e;
  }

  it('Clear done removes only the ones counted, which are the ones showing', async () => {
    await inList('Me');
    expect(rows()).toEqual(['Mine done', 'Mine open']);
    await listMenu();
    expect(menuItem('Clear done')!.textContent!.trim()).toBe('Clear done (1)');
    await ui.click(menuItem('Clear done'));
    expect(gone('Mine done')).toBe(true);
    expect(gone('Kims done')).toBe(false);
    expect(gone('Nobodys done')).toBe(false);
  });

  it('Clear done with a person showing removes only theirs', async () => {
    await inList('Kim');
    await listMenu();
    await ui.click(menuItem('Clear done'));
    expect(gone('Kims done')).toBe(true);
    expect(gone('Mine done')).toBe(false);
    expect(gone('Nobodys done')).toBe(false);
  });

  it('Clear done leaves a finished task that is only showing because something under it is mine', async () => {
    await shared([
      { name: 'Kims trip', who: 'kim', done: true },
      { name: 'My ticket', who: 'me', done: true, parent: 'Kims trip' },
      { name: 'Mine done', who: 'me', done: true },
    ]);
    await ui.go(`#/l/${LIST}`);
    await ui.click(tab('Me'));
    expect(rows()).toEqual(['Kims trip', 'Mine done']);
    await listMenu();
    expect(menuItem('Clear done')!.textContent!.trim()).toBe('Clear done (1)');
    await ui.click(menuItem('Clear done'));
    expect(gone('Mine done')).toBe(true);
    expect(gone('Kims trip')).toBe(false);
    expect(gone('My ticket')).toBe(false);
  });

  it('does not offer what would change tasks that are not showing', async () => {
    await inList('Me');
    await listMenu();
    expect(menuItem('Uncheck all')).toBeNull();
    expect(menuItem('Move done to bottom')).toBeNull();
    expect(menuItem('Hide done')).not.toBeNull(); // only changes what this device shows
  });

  it('offers everything again, for the whole list, with Everyone', async () => {
    await inList('Me');
    await ui.click(tab('Everyone'));
    await listMenu();
    expect(menuItem('Uncheck all')).not.toBeNull();
    expect(menuItem('Clear done')!.textContent!.trim()).toBe('Clear done (3)');
    await ui.click(menuItem('Clear done'));
    expect(['Mine done', 'Kims done', 'Nobodys done'].map(gone)).toEqual([true, true, true]);
  });

  it('does not offer Check all inside a task while filtered', async () => {
    await shared([
      { name: 'Trip', who: 'me' },
      { name: 'My ticket', who: 'me', parent: 'Trip' },
      { name: 'Kims ticket', who: 'kim', parent: 'Trip' },
    ]);
    await ui.go(`#/l/${LIST}/z/${ids['Trip']}`);
    await listMenu();
    expect(menuItem('Check all')).not.toBeNull();
    await ui.click(ui.$('button[aria-label="List options"]'));
    await ui.click(tab('Me'));
    expect(rows()).toEqual(['My ticket']);
    await listMenu();
    expect(menuItem('Check all')).toBeNull();
  });
});

describe('selecting while only some are showing', () => {
  async function inList() {
    const e = await shared(FINISHED);
    await ui.go(`#/l/${LIST}`);
    return e;
  }
  const picked = () => ui.app.selected.map((id) => ui.app.engine!.task(id)!.title).sort();

  it('Select all picks only what is showing', async () => {
    await inList();
    await ui.click(tab('Me'));
    ui.app.startSelect(ids['Mine open']);
    await ui.settle();
    await ui.clickText('.select-bar .link-btn', 'Select all');
    expect(picked()).toEqual(['Mine done', 'Mine open']);
  });

  it('Select all picks the whole level with Everyone', async () => {
    await inList();
    ui.app.startSelect(ids['Mine open']);
    await ui.settle();
    await ui.clickText('.select-bar .link-btn', 'Select all');
    expect(picked()).toHaveLength(5);
  });

  it('ends a selection when what is showing changes, so nothing hidden stays picked', async () => {
    await inList();
    ui.app.startSelect(ids['Kims open']);
    await ui.settle();
    await ui.click(tab('Me'));
    expect(ui.app.selecting).toBe(false);
    expect(ui.app.selected).toEqual([]);
  });
});

describe('adding several at once while filtered', () => {
  const titled = (title: string) => ui.app.engine!.tasks(LIST, null).find((t) => t.title === title)!;
  async function inList(filter: 'Me' | 'Kim') {
    await shared([{ name: 'Mine open', who: 'me' }, { name: 'Kims open', who: 'kim' }]);
    await ui.go(`#/l/${LIST}`);
    await ui.click(tab(filter));
  }

  it('through "Add several" gives them to whoever is showing', async () => {
    await inList('Kim');
    await listMenu();
    await ui.click(menuItem('Add several'));
    await ui.type(ui.$('textarea[aria-label="Tasks, one per line"]'), 'Milk\nEggs');
    await ui.clickText('.btn.primary', 'Add');
    expect([titled('Milk').assignee, titled('Eggs').assignee]).toEqual([KIM, KIM]);
    expect(rows()).toEqual(['Eggs', 'Kims open', 'Milk']);
  });

  it('through an imported checklist gives every level to whoever is showing', async () => {
    await inList('Me');
    await listMenu();
    await ui.click(menuItem('Import a checklist'));
    await ui.type(ui.$('textarea[aria-label="Outline to import"]'), '- Garage\n  - Shelves');
    await ui.clickText('.btn.primary', 'Import');
    const top = titled('Garage');
    expect(top.assignee).toBe(ME);
    expect(ui.app.engine!.tasks(LIST, top.id)[0].assignee).toBe(ME);
  });

  it('under a task gives them to whoever is showing', async () => {
    await shared([{ name: 'Trip', who: 'me' }, { name: 'Kims ticket', who: 'kim', parent: 'Trip' }]);
    await ui.go(`#/l/${LIST}/z/${ids['Trip']}`);
    await ui.click(tab('Kim'));
    await ui.add('New task under “Trip”', 'Visa');
    expect(ui.app.engine!.tasks(LIST, ids['Trip']).find((t) => t.title === 'Visa')!.assignee).toBe(KIM);
  });
});

describe('what a role may do is not changed by filtering', () => {
  it('a viewer sees nothing under Me and has no add box', async () => {
    await shared([{ name: 'Kims open', who: 'kim' }], 'viewer');
    await ui.go(`#/l/${LIST}`);
    await ui.click(tab('Me'));
    expect(rows()).toEqual([]);
    expect(ui.text()).toContain('Nothing here is assigned to you');
    expect(ui.$('form.composer')).toBeNull();
  });

  it('a helper sees their own under Me and still has no add box', async () => {
    await shared([{ name: 'Mine open', who: 'me' }, { name: 'Kims open', who: 'kim' }], 'helper');
    await ui.go(`#/l/${LIST}`);
    await ui.click(tab('Me'));
    expect(rows()).toEqual(['Mine open']);
    expect(ui.$('form.composer')).toBeNull();
  });
});

describe('Me on Upcoming and Important', () => {
  const results = () => ui.$$('ul.results li.task .title').map((t) => t.textContent!.trim()).sort();
  const EACH: Spec[] = [{ name: 'Mine', who: 'me' }, { name: 'Kims', who: 'kim' }, { name: 'Nobodys' }];

  it('shows only mine on Important', async () => {
    await shared(EACH.map((t) => ({ ...t, extra: { important: true } })));
    await ui.go('#/important');
    expect(results()).toEqual(['Kims', 'Mine', 'Nobodys']);
    await ui.click(tab('Me'));
    expect(results()).toEqual(['Mine']);
  });

  it('shows only mine on Upcoming, and keeps the choice from another page', async () => {
    const e = await shared(EACH);
    const d = new Date(`${ui.app.today()}T12:00:00`);
    d.setDate(d.getDate() + 2);
    const soon = `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
    for (const t of EACH) e.setDue(ids[t.name], soon);
    ui.app.chooseWhose('me');
    await ui.go('#/upcoming');
    expect(results()).toEqual(['Mine']);
    expect(ui.$('a[href="#/upcoming"] .side-count')!.textContent).toBe('1');
  });

  it('follows a task being handed over while the page is open', async () => {
    const e = await shared(EACH.map((t) => ({ ...t, extra: { important: true } })));
    await ui.go('#/important');
    await ui.click(tab('Me'));
    e.setAssignee(ids['Kims'], ME);
    await ui.settle();
    expect(results()).toEqual(['Kims', 'Mine']);
    e.setAssignee(ids['Mine'], KIM);
    await ui.settle();
    expect(results()).toEqual(['Kims']);
    expect(ui.$('a[href="#/important"] .side-count')!.textContent).toBe('1');
  });
});
