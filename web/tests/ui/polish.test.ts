// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
});

async function listWith(tasks: string[], name = 'Groceries') {
  ui = await boot();
  await ui.add('New list name', name);
  for (const t of tasks) await ui.add('New task', t);
}
const menu = async (item: string) => {
  await ui.click(ui.$('button[aria-label="List options"]'));
  await ui.clickText('[role="menuitem"]', item);
};

describe('reordering a list', () => {
  it('has a drag handle on every task, with nothing to switch on first', async () => {
    await listWith(['Milk', 'Eggs', 'Bread']);
    expect(ui.$$('li.task .handle')).toHaveLength(3);
    expect(ui.$('.reorder-bar')).toBeNull(); // the old reorder mode is gone
    await ui.click(ui.$('button[aria-label="List options"]'));
    expect(ui.find('[role="menuitem"]', 'Reorder tasks')).toBeNull();
  });

  it('is there only when it makes sense: two or more tasks, in My order', async () => {
    await listWith(['Only one']);
    expect(ui.$('.handle')).toBeNull();
    await ui.add('New task', 'Second');
    expect(ui.$$('li.task .handle')).toHaveLength(2);
    await ui.click(ui.$('button[aria-label="List options"]'));
    await ui.clickText('[role="menuitemradio"]', 'A → Z'); // sorted another way: dragging would not mean anything
    expect(ui.$('.handle')).toBeNull();
    await ui.click(ui.$('button[aria-label="List options"]'));
    await ui.clickText('[role="menuitemradio"]', 'My order');
    expect(ui.$$('li.task .handle')).toHaveLength(2);
  });

  it('is not there while picking several tasks, which have their own checkboxes', async () => {
    await listWith(['Milk', 'Eggs']);
    ui.app.startSelect(ui.app.engine!.tasks(ui.app.engine!.listIds()[0], null)[0].id);
    await ui.settle();
    expect(ui.$('.handle')).toBeNull();
  });

  it('still lets press-and-hold open the actions, since a drag starts only from the handle', async () => {
    await listWith(['Milk', 'Eggs']);
    ui.$('li.task .task-line')!.dispatchEvent(new MouseEvent('contextmenu', { bubbles: true, cancelable: true }));
    await ui.settle();
    expect(ui.$('.actions-title')).not.toBeNull();
  });
});

describe('a long list name', () => {
  it('is allowed to wrap onto a second line, at a smaller size, instead of being cut off', async () => {
    await listWith([], 'The 50th birthday party plan');
    const title = ui.$('.bar-title')!;
    expect(title.textContent).toBe('The 50th birthday party plan'); // the whole name is on the page
    expect(title.classList.contains('long')).toBe(true);
    await ui.click(ui.$('a.back-btn'));
    await ui.add('New list name', 'Short');
    expect(ui.$('.bar-title')!.classList.contains('long')).toBe(false);
  });
});

describe('setting a due date', () => {
  it('has Today, Tomorrow, This weekend and Next week right on the details, without opening anything', async () => {
    await listWith(['Pay vet bill']);
    await ui.openDetails(ui.$('li.task'));
    expect(ui.$('.repeat-more')).toBeNull(); // the repeat details are folded until the Repeat row is tapped
    const chips = ui.$$('.due-quick .chip-btn').map((b) => b.textContent);
    expect(chips).toEqual(['Today', 'Tomorrow', 'This weekend', 'Next week', 'Pick date…']);
    await ui.clickText('.due-quick .chip-btn', 'Tomorrow');
    const id = ui.app.engine!.tasks(ui.app.engine!.listIds()[0], null)[0].id;
    expect(ui.app.engine!.task(id)!.due).not.toBeNull();
    expect(ui.$('.due-quick .chip-btn.on')!.textContent).toBe('Tomorrow');
    expect(ui.$<HTMLSelectElement>('.repeat-row select')!.selectedOptions[0].textContent).toBe('Never'); // once there is a date, repeat is available
  });

  it('offers No date once there is one, and clears it', async () => {
    await listWith(['Pay vet bill']);
    await ui.openDetails(ui.$('li.task'));
    expect(ui.find('.due-quick .chip-btn', 'No date')).toBeNull();
    await ui.clickText('.due-quick .chip-btn', 'Today');
    await ui.clickText('.due-quick .chip-btn', 'No date');
    const id = ui.app.engine!.tasks(ui.app.engine!.listIds()[0], null)[0].id;
    expect(ui.app.engine!.task(id)!.due).toBeNull();
  });

  it('is not offered to someone who can only view the list', async () => {
    ui = await boot();
    const stamp = '0000000000001-0000-srv';
    const id = '11111111-1111-4111-8111-111111111111';
    const task = '22222222-2222-4222-8222-222222222222';
    const me = ui.app.user!;
    ui.server.on('/api/sync/pull', () => ({
      json: {
        lists: [{ id, owner: { userId: 'u-o', username: 'olga', displayName: 'Olga', role: 'owner' }, role: 'viewer', version: 1, members: [{ userId: me.id, username: me.username, displayName: me.displayName, role: 'viewer' }] }],
        entities: [
          { type: 'list', id, listId: id, fields: { name: { value: 'Shared', stamp } }, rev: 1 },
          { type: 'task', id: task, listId: id, fields: { list_id: { value: id, stamp }, parent_id: { value: null, stamp }, title: { value: 'Look only', stamp }, position: { value: 'V', stamp } }, rev: 2 },
        ],
        removed: [],
      },
    }));
    await ui.app.engine!.sync();
    await ui.settle();
    await ui.go(`#/l/${id}/t/${task}`);
    expect(ui.$('.sheet')).not.toBeNull();
    expect(ui.$('.due-quick')).toBeNull();
  });
});
