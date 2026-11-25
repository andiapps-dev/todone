// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
});

async function list(titles: string[]) {
  ui = await boot();
  await ui.add('New list name', 'Chores');
  for (const t of [...titles].reverse()) await ui.add('New task', t); // new tasks go to the top: add last-first to read in order
  const e = ui.app.engine!;
  const id = e.listIds()[0];
  return { e, id, task: (title: string) => e.tasks(id, null).find((t) => t.title === title)! };
}
const rowOf = (title: string) => ui.$$('li.task').find((li) => li.querySelector('.title')?.textContent === title)!;
async function rightClick(title: string) {
  rowOf(title).querySelector('.task-line')!.dispatchEvent(new MouseEvent('contextmenu', { bubbles: true, cancelable: true }));
  await ui.settle();
}
const action = (text: string) => ui.find('.action-list button', text);

describe('quick actions on a row', () => {
  it('open from a right-click, naming the task, and close with Escape', async () => {
    await list(['Dishes']);
    await rightClick('Dishes');
    expect(ui.$('.actions-title')!.textContent).toBe('Dishes');
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
    await ui.settle();
    expect(ui.$('.actions')).toBeNull();
  });

  it('also open from the ⋯ button', async () => {
    await list(['Dishes']);
    await ui.click(rowOf('Dishes').querySelector('.row-more'));
    expect(ui.$('.actions-title')!.textContent).toBe('Dishes');
  });

  it('schedule the task, with Undo', async () => {
    const { task } = await list(['Dishes']);
    await rightClick('Dishes');
    await ui.clickText('[aria-label="Schedule"] .chip-btn', 'Tomorrow');
    expect(task('Dishes').due).not.toBeNull();
    expect(ui.$('.actions')).toBeNull();
    await ui.click(ui.$('.toast button'));
    expect(task('Dishes').due).toBeNull();
  });

  it('star it, tick it, and copy it', async () => {
    const { e, id, task } = await list(['Dishes']);
    await rightClick('Dishes');
    await ui.click(action('Mark as important'));
    expect(task('Dishes').important).toBe(true);
    await rightClick('Dishes');
    await ui.click(action('Mark done'));
    expect(task('Dishes').completed).toBe(true);
    // A finished task moves down into the collapsed Done group, so open its actions from the app instead.
    ui.app.openActions(task('Dishes').id);
    await ui.settle();
    await ui.click(action('Duplicate'));
    expect(e.tasks(id, null).map((t) => [t.title, t.completed])).toEqual([['Dishes', true], ['Dishes', false]]);
  });

  it('delete it, and say how many went with it', async () => {
    const { e, id, task } = await list(['Party']);
    e.addTask(id, 'Cake', { parent: task('Party').id });
    await ui.settle();
    await rightClick('Party');
    await ui.click(action('Delete'));
    expect(e.tasks(id, null)).toHaveLength(0);
    expect(ui.$('.toast')!.textContent).toContain('and 1 subtask');
    await ui.click(ui.$('.toast button'));
    expect(e.tasks(id, null)).toHaveLength(1);
  });

  it('Move… within its own list: put it under another task, and back to the top level', async () => {
    const { e, id, task } = await list(['Party', 'Cake']);
    await rightClick('Cake');
    await ui.click(action('Move…'));
    const here = ui.$$('[aria-label="Move to"] button').map((b) => b.textContent!.trim());
    expect(here).toHaveLength(1); // only the list it is in: moving within it is allowed
    expect(here[0]).toContain('(this list)');
    await ui.click(action('(this list)'));
    // At the top level already, so there is no "top level" choice; the other task is the one place to go.
    expect(ui.$$('[aria-label^="Place in"] button').map((b) => b.textContent!.trim())).toEqual(['Party']);
    await ui.click(action('Party'));
    expect(e.tasks(id, null).map((t) => t.title)).toEqual(['Party']);
    expect(e.tasks(id, task('Party').id).map((t) => t.title)).toEqual(['Cake']);
    // Now it is a subtask: the way back out is offered.
    const cake = e.tasks(id, task('Party').id)[0];
    ui.app.openActions(cake.id);
    await ui.settle();
    await ui.click(action('Move…'));
    await ui.click(action('(this list)'));
    await ui.click(action('Top level'));
    expect(e.tasks(id, null).map((t) => t.title).sort()).toEqual(['Cake', 'Party']);
  });

  it('move it to another list', async () => {
    const { e, id } = await list(['Dishes']);
    const other = e.createList('Garage');
    await ui.settle();
    await rightClick('Dishes');
    await ui.click(action('Move…'));
    await ui.click(action('Garage'));
    await ui.click(action('Top of Garage'));
    expect(e.tasks(id, null)).toHaveLength(0);
    expect(e.tasks(other, null).map((t) => t.title)).toEqual(['Dishes']);
  });

  it('are not offered on a list that is view-only', async () => {
    ui = await boot();
    const stamp = '0000000000001-0000-srv';
    const list = '11111111-1111-4111-8111-1111111111ab';
    const task = '22222222-2222-4222-8222-2222222222ab';
    const me = ui.app.user!;
    ui.server.on('/api/sync/pull', () => ({
      json: {
        lists: [{ id: list, owner: { userId: 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa', username: 'olga', displayName: 'Olga', role: 'owner' }, role: 'viewer', version: 1, members: [{ userId: me.id, username: me.username, displayName: me.displayName, role: 'viewer' }] }],
        entities: [
          { type: 'list', id: list, listId: list, fields: { name: { value: 'Shared', stamp } }, rev: 1 },
          { type: 'task', id: task, listId: list, fields: { list_id: { value: list, stamp }, parent_id: { value: null, stamp }, title: { value: 'Look only', stamp }, position: { value: 'V', stamp } }, rev: 2 },
        ],
        removed: [],
      },
    }));
    await ui.app.engine!.sync();
    await ui.settle();
    await ui.go(`#/l/${list}`);
    await rightClick('Look only');
    expect(ui.$('.actions')).toBeNull();
    expect(ui.$('.row-more')).toBeNull();
  });

  it('are reached from the task details too', async () => {
    await list(['Dishes']);
    await ui.openDetails(rowOf('Dishes'));
    await ui.clickText('.sheet-foot .link-btn', 'Task actions');
    expect(ui.$('.actions-title')!.textContent).toBe('Dishes');
    expect(action('Duplicate')).not.toBeNull();
    expect(action('Open details')).toBeNull(); // these are the details
  });
});

describe('picking several tasks', () => {
  async function selecting(titles: string[], pick: string[]) {
    const ctx = await list(titles);
    await rightClick(pick[0]);
    await ui.click(action('Select several'));
    for (const t of pick.slice(1)) await ui.click(rowOf(t).querySelector('.task-main'));
    return ctx;
  }

  it('starts from the task that was pressed, hides the add bar, and counts', async () => {
    await selecting(['A', 'B', 'C'], ['A', 'B']);
    expect(ui.$('.select-bar .count')!.textContent).toBe('2 selected');
    expect(ui.$('form.composer')).toBeNull();
    expect(ui.$$('li.task.selected')).toHaveLength(2);
    await ui.click(rowOf('B').querySelector('.task-main')); // tapping again un-picks it
    expect(ui.$('.select-bar .count')!.textContent).toBe('1 selected');
  });

  it('a tap picks instead of opening the task', async () => {
    await selecting(['A', 'B'], ['A', 'B']);
    expect(ui.$('.sheet')).toBeNull();
    expect(location.hash).not.toContain('/t/');
  });

  it('marks them done together, with one Undo', async () => {
    const { e, id } = await selecting(['A', 'B', 'C'], ['A', 'B']);
    await ui.click(ui.$('.select-bar button[aria-label="Mark the selected done"]'));
    expect(e.tasks(id, null).map((t) => [t.title, t.completed])).toEqual([['A', true], ['B', true], ['C', false]]);
    expect(ui.$('.select-bar')).toBeNull(); // finished
    expect(ui.$('form.composer')).not.toBeNull();
    await ui.click(ui.$('.toast button'));
    expect(e.tasks(id, null).every((t) => !t.completed)).toBe(true);
  });

  it('schedules them together', async () => {
    const { e, id } = await selecting(['A', 'B', 'C'], ['A', 'B']);
    await ui.click(ui.$('.select-bar button[aria-label="Schedule the selected tasks"]'));
    await ui.clickText('[role="menuitem"]', 'Tomorrow');
    expect(e.tasks(id, null).map((t) => t.due !== null)).toEqual([true, true, false]);
    expect(ui.$('.toast')!.textContent).toContain('Scheduled 2 tasks');
  });

  it('stars them together, then unstars when they are all starred', async () => {
    const { e, id } = await selecting(['A', 'B'], ['A', 'B']);
    await ui.click(ui.$('.select-bar button[aria-label="Mark the selected as important"]'));
    expect(e.tasks(id, null).every((t) => t.important)).toBe(true);
    ui.app.startSelect(e.tasks(id, null)[0].id);
    await ui.settle();
    expect(ui.$('.select-bar button[aria-label="Remove the selected from Important"]')).not.toBeNull();
  });

  it('moves them to another list together', async () => {
    const { e, id } = await selecting(['A', 'B', 'C'], ['A', 'B']);
    const other = e.createList('Garage');
    await ui.settle();
    await ui.click(ui.$('.select-bar button[aria-label="Move the selected tasks to another list"]'));
    await ui.clickText('[role="menuitem"]', 'Garage');
    await ui.click(action('Top of Garage'));
    expect(e.tasks(id, null).map((t) => t.title)).toEqual(['C']);
    expect(e.tasks(other, null).map((t) => t.title)).toEqual(['A', 'B']);
    await ui.click(ui.$('.toast button'));
    expect(e.tasks(id, null).map((t) => t.title)).toEqual(['A', 'B', 'C']);
  });

  it('deletes them together, with Undo', async () => {
    const { e, id } = await selecting(['A', 'B', 'C'], ['A', 'C']);
    await ui.click(ui.$('.select-bar button[aria-label="Delete the selected tasks"]'));
    expect(e.tasks(id, null).map((t) => t.title)).toEqual(['B']);
    expect(ui.$('.toast')!.textContent).toContain('Deleted 2 tasks');
    await ui.click(ui.$('.toast button'));
    expect(e.tasks(id, null)).toHaveLength(3);
  });

  it('can be cancelled, by the button or Escape, and ends when the list is left', async () => {
    const { e } = await selecting(['A', 'B'], ['A']);
    await ui.click(ui.$('.select-bar button[aria-label="Cancel selecting"]'));
    expect(ui.$('.select-bar')).toBeNull();
    expect(ui.app.selecting).toBe(false);
    ui.app.startSelect(e.tasks(e.listIds()[0], null)[0].id);
    await ui.settle();
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
    await ui.settle();
    expect(ui.app.selecting).toBe(false);
    ui.app.startSelect(e.tasks(e.listIds()[0], null)[0].id);
    await ui.go('#/');
    expect(ui.app.selecting).toBe(false);
  });

  it('offers a move when a subtask is among the picked, and it lands at the top level', async () => {
    const { e, id, task } = await list(['Party']);
    const cake = e.addTask(id, 'Cake', { parent: task('Party').id })!;
    const other = e.createList('Garage');
    await ui.settle();
    ui.app.startSelect(cake);
    await ui.settle();
    await ui.click(ui.$('.select-bar button[aria-label="Move the selected tasks to another list"]'));
    await ui.clickText('[role="menuitem"]', 'Garage');
    await ui.click(action('Top of Garage'));
    expect(e.tasks(other, null).map((t) => t.title)).toEqual(['Cake']);
  });
});

describe('tapping a task', () => {
  it('opens the details of one with nothing under it, and the page of one with subtasks', async () => {
    const { e, id } = await list(['Plan', 'Eggs']);
    const [plan] = e.tasks(id, null);
    e.addTask(id, 'Step', { parent: plan.id });
    await ui.settle();
    await ui.click(rowOf('Eggs').querySelector('.task-main'));
    expect(ui.$<HTMLTextAreaElement>('.sheet .sheet-title')!.value).toBe('Eggs');
    expect(ui.$('.zoom-head')).toBeNull(); // over the list, not a page of its own
    await ui.go(`#/l/${id}`);
    await ui.click(rowOf('Plan').querySelector('.task-main'));
    expect(ui.$('.zoom-title')!.textContent).toBe('Plan');
    expect(ui.$('.sheet')).toBeNull();
  });
});
