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
  it('has no drag handles until asked, so titles get the whole row', async () => {
    await listWith(['Milk', 'Eggs', 'Bread']);
    expect(ui.$('.handle')).toBeNull();
    expect(ui.$('.reorder-bar')).toBeNull();
  });

  it('Reorder tasks shows the handles and a bar, and Done (or the menu) hides them again', async () => {
    await listWith(['Milk', 'Eggs', 'Bread']);
    await menu('Reorder tasks');
    expect(ui.$$('li.task .handle')).toHaveLength(3);
    expect(ui.$('.reorder-bar')!.textContent).toContain('to put tasks in order');
    await ui.click(ui.$('.reorder-bar .btn'));
    expect(ui.$('.handle')).toBeNull();
    await menu('Reorder tasks');
    await menu('Done reordering');
    expect(ui.$('.handle')).toBeNull();
  });

  it('is only offered when it makes sense: two or more tasks, in My order', async () => {
    await listWith(['Only one']);
    await ui.click(ui.$('button[aria-label="List options"]'));
    expect(ui.find('[role="menuitem"]', 'Reorder tasks')).toBeNull();
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
    await ui.settle();
    await ui.add('New task', 'Second');
    await ui.click(ui.$('button[aria-label="List options"]'));
    expect(ui.find('[role="menuitem"]', 'Reorder tasks')).not.toBeNull();
    await ui.clickText('[role="menuitemradio"]', 'A → Z'); // sorted another way: dragging would not mean anything
    await ui.click(ui.$('button[aria-label="List options"]'));
    expect(ui.find('[role="menuitem"]', 'Reorder tasks')).toBeNull();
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
    await ui.click(ui.$('li.task .task-main'));
    expect(ui.$('.when-body')).toBeNull(); // the Due date & reminders section is still closed
    const chips = ui.$$('.due-quick .chip-btn').map((b) => b.textContent);
    expect(chips).toEqual(['Today', 'Tomorrow', 'This weekend', 'Next week']);
    await ui.clickText('.due-quick .chip-btn', 'Tomorrow');
    const id = ui.app.engine!.tasks(ui.app.engine!.listIds()[0], null)[0].id;
    expect(ui.app.engine!.task(id)!.due).not.toBeNull();
    expect(ui.$('.due-quick .chip-btn.on')!.textContent).toBe('Tomorrow');
    expect(ui.$('.when-summary')!.textContent).toContain('Tomorrow');
  });

  it('offers No date once there is one, and clears it', async () => {
    await listWith(['Pay vet bill']);
    await ui.click(ui.$('li.task .task-main'));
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
