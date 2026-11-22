// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
});

async function listWith(name: string, tasks: string[]) {
  ui = await boot();
  await ui.add('New list name', name);
  for (const t of [...tasks].reverse()) await ui.add('New task', t); // new tasks go to the top, so add them last-first to read in order
  return ui;
}
const menu = async (item: string) => {
  await ui.click(ui.$('button[aria-label="List options"]'));
  await ui.clickText('[role="menuitem"], [role="menuitemradio"], [role="menuitemcheckbox"]', item);
};
const titles = () => ui.$$('ul.tasks > li.task .title').map((t) => t.textContent!.trim());
const doneTitles = () => ui.$$('ul.tasks > li.task.done .title').map((t) => t.textContent!.trim());
const rowOf = (name: string) => ui.$$('li.task').find((li) => li.querySelector('.title')?.textContent === name)!;
const tick = async (...names: string[]) => {
  for (const n of names) await ui.click(rowOf(n).querySelector('.check'));
};
/** What the list menu offers, opened fresh each time. */
const items = async () => {
  await ui.click(ui.$('button[aria-label="List options"]'));
  const out = ui.$$('[role="menuitem"], [role="menuitemcheckbox"], [role="menuitemradio"]').map((b) => b.textContent!.replace(/\s+/g, ' ').trim());
  await ui.click(ui.$('button[aria-label="List options"]')); // close it again
  return out;
};

describe('done tasks stay where they were ticked', () => {
  it('ticking a task leaves it in place, struck through, with no Done section', async () => {
    await listWith('Groceries', ['Milk', 'Eggs', 'Bread']);
    await tick('Eggs');
    expect(titles()).toEqual(['Milk', 'Eggs', 'Bread']); // the order did not change
    expect(doneTitles()).toEqual(['Eggs']);
    expect(ui.$('.group-head')).toBeNull();
    expect(ui.$('ul.tasks.completed')).toBeNull();
    await tick('Eggs'); // and unticking is one tap, where it is
    expect(doneTitles()).toEqual([]);
  });

  it('says so when everything is done, with the tasks still shown', async () => {
    await listWith('Groceries', ['Milk', 'Eggs']);
    await tick('Milk', 'Eggs');
    expect(ui.$('.empty-state.slim')!.textContent).toContain('All done');
    expect(titles()).toEqual(['Milk', 'Eggs']);
  });

  it('shows no done-task actions until there is something done to act on', async () => {
    await listWith('Groceries', ['Milk']);
    expect((await items()).some((i) => /Hide done|Uncheck all|Clear done|Move done/.test(i))).toBe(false);
  });
});

describe('hiding done tasks', () => {
  it('hides them on request, says how many, remembers it on this device, and shows them again', async () => {
    const t = await listWith('Groceries', ['Milk', 'Eggs', 'Bread']);
    await tick('Eggs');
    await menu('Hide done (1)');
    expect(titles()).toEqual(['Milk', 'Bread']);
    expect(ui.$('.hidden-note')!.textContent).toMatch(/1 done task hidden/);
    const id = t.app.engine!.listIds()[0];
    expect(localStorage.getItem(`todone.hidedone.${id}`)).toBe('1');
    const saved = Object.fromEntries(Object.entries(localStorage));
    const user = t.app.user!;
    await ui.settle(10);
    ui.close();
    ui = await boot({ user, before: () => Object.entries(saved).forEach(([k, v]) => localStorage.setItem(k, v)) });
    await ui.go(`#/l/${id}`);
    expect(titles()).toEqual(['Milk', 'Bread']); // still hidden after coming back
    await ui.click(ui.$('.hidden-note .link-btn'));
    expect(titles()).toEqual(['Milk', 'Eggs', 'Bread']);
    expect(localStorage.getItem(`todone.hidedone.${id}`)).toBeNull();
  });

  it('is only how this device looks at the list: nothing changes for anyone else', async () => {
    const t = await listWith('Groceries', ['Milk', 'Eggs']);
    await tick('Eggs');
    await t.app.engine!.sync();
    const before = t.app.engine!.status.pending;
    await menu('Hide done (1)');
    expect(t.app.engine!.status.pending).toBe(before); // no change was made to send
    expect(t.app.engine!.tasks(t.app.engine!.listIds()[0], null).map((x) => x.title)).toEqual(['Milk', 'Eggs']);
  });

  it('can still be switched back off when the last done task is unticked elsewhere (the switch does not vanish)', async () => {
    const t = await listWith('Groceries', ['Milk', 'Eggs']);
    await tick('Eggs');
    await menu('Hide done (1)');
    t.app.engine!.setCompleted(t.app.engine!.tasks(t.app.engine!.listIds()[0], null)[1].id, false);
    await ui.settle();
    const got = await items();
    expect(got.some((i) => i.includes('Show done'))).toBe(true); // still offered, so it can be turned off
  });

  it('turns reordering off, and does not offer it while done tasks are hidden', async () => {
    await listWith('Groceries', ['Milk', 'Eggs', 'Bread']);
    await tick('Eggs');
    expect(await items()).toContain('Reorder tasks');
    await menu('Reorder tasks');
    expect(ui.$('.reorder-bar')).not.toBeNull();
    await menu('Hide done (1)');
    expect(ui.$('.reorder-bar')).toBeNull();
    expect(await items()).not.toContain('Reorder tasks');
  });
});

describe('tidying up', () => {
  it('Move done to bottom puts them after the open ones, in their order, and Undo puts them back', async () => {
    await listWith('Groceries', ['A', 'B', 'C', 'D']);
    await tick('A', 'C');
    expect(titles()).toEqual(['A', 'B', 'C', 'D']);
    await menu('Move done to bottom');
    expect(titles()).toEqual(['B', 'D', 'A', 'C']);
    expect(ui.$('.toast')!.textContent).toContain('Moved 2 done tasks to the bottom');
    await ui.click(ui.$('.toast .link'));
    expect(titles()).toEqual(['A', 'B', 'C', 'D']);
  });

  it('offers Move done to bottom only when it would change something, and only in your own order', async () => {
    await listWith('Groceries', ['A', 'B', 'C']);
    await tick('C');
    expect(await items()).not.toContain('Move done to bottom'); // already last
    await tick('A');
    expect(await items()).toContain('Move done to bottom'); // A is done with B open after it
    await ui.click(ui.$('button[aria-label="List options"]'));
    await ui.clickText('[role="menuitemradio"]', 'A → Z'); // a sorted list has no order of its own to change
    expect(await items()).not.toContain('Move done to bottom');
  });

  it('Uncheck all and Clear done each report what they did and can be undone', async () => {
    await listWith('Groceries', ['Rice', 'Beans']);
    await tick('Rice', 'Beans');
    await menu('Uncheck all');
    expect(doneTitles()).toEqual([]);
    expect(ui.$('.toast')!.textContent).toContain('Unchecked');
    await tick('Rice', 'Beans');
    await menu('Clear done');
    expect(ui.text()).toContain('Cleared');
    expect(titles()).toEqual([]);
    await ui.click(ui.$('.toast .link'));
    expect(titles()).toEqual(['Rice', 'Beans']);
  });

  it('acts on the level you are in: clearing done under a task leaves the rest of the list alone', async () => {
    ui = await boot();
    const e = ui.app.engine!;
    const list = e.createList('Plans');
    const party = e.addTask(list, 'Party')!;
    const a = e.addTask(list, 'Cake', { parent: party })!;
    e.addTask(list, 'Balloons', { parent: party });
    const top = e.addTask(list, 'Top task')!;
    e.setCompleted(a, true);
    e.setCompleted(top, true);
    await ui.go(`#/l/${list}/z/${party}`);
    await menu('Clear done (1)');
    expect(titles()).toEqual(['Balloons']);
    expect(e.task(top)!.deleted).toBe(false); // the top of the list was not touched
    expect(ui.$('.toast')!.textContent).toContain('Cleared 1 done task');
  });

  it('Move done to bottom acts on the level you are in', async () => {
    ui = await boot();
    const e = ui.app.engine!;
    const list = e.createList('Plans');
    const party = e.addTask(list, 'Party')!;
    const a = e.addTask(list, 'Cake', { parent: party })!;
    e.addTask(list, 'Balloons', { parent: party });
    e.setCompleted(a, true);
    await ui.go(`#/l/${list}/z/${party}`);
    await menu('Move done to bottom');
    expect(titles()).toEqual(['Balloons', 'Cake']);
  });

  it('Uncheck all under a task reopens it and everything beneath it, and nothing outside', async () => {
    ui = await boot();
    const e = ui.app.engine!;
    const list = e.createList('Plans');
    const party = e.addTask(list, 'Party')!;
    const cake = e.addTask(list, 'Cake', { parent: party })!;
    const other = e.addTask(list, 'Other')!;
    for (const id of [party, cake, other]) e.setCompleted(id, true);
    await ui.go(`#/l/${list}/z/${party}`);
    await menu('Uncheck all');
    expect(e.task(party)!.completed).toBe(false);
    expect(e.task(cake)!.completed).toBe(false);
    expect(e.task(other)!.completed).toBe(true);
  });
});

describe('a list you can only view', () => {
  it('can hide done tasks for itself but is not offered the tidy-up actions', async () => {
    ui = await boot({ user: { id: 'bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbb02', username: 'sam', displayName: 'Sam' } });
    const OLGA = 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa1';
    const LIST = '11111111-1111-4111-8111-1111111111f8';
    const stamp = '0000000000001-0000-srv';
    const f = (o: Record<string, unknown>) => Object.fromEntries(Object.entries(o).map(([k, v]) => [k, { value: v, stamp, by: OLGA }]));
    const task = (n: number, title: string, done: boolean) => ({
      type: 'task', id: `22222222-2222-4222-8222-2222222222${n}0`, listId: LIST, rev: 2,
      fields: f({ list_id: LIST, parent_id: null, title, position: `V${n}`, ...(done ? { completed: true } : {}) }),
    });
    ui.server.on('/api/sync/pull', () => ({
      json: {
        lists: [{ id: LIST, owner: { userId: OLGA, username: 'olga', displayName: 'Olga', role: 'owner' }, role: 'viewer', version: 2, members: [] }],
        entities: [{ type: 'list', id: LIST, listId: LIST, fields: f({ name: 'Family' }), rev: 1 }, task(1, 'Milk', false), task(2, 'Eggs', true)],
        removed: [],
      },
    }));
    await ui.app.engine!.sync();
    await ui.settle();
    await ui.go(`#/l/${LIST}`);
    expect(ui.app.engine!.canEdit(LIST)).toBe(false);
    const got = await items();
    expect(got).toContain('Hide done (1)');
    expect(got.some((i) => /Uncheck all|Clear done|Move done/.test(i))).toBe(false);
    await menu('Hide done (1)');
    expect(titles()).toEqual(['Milk']);
  });
});
