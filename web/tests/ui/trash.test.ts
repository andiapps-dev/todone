// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

vi.setConfig({ testTimeout: 20_000 });

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
});

async function plan() {
  ui = await boot();
  const e = ui.app.engine!;
  const list = e.createList('Home');
  const party = e.addTask(list, 'Party', { index: -1 })!;
  e.addTask(list, 'Cake', { parent: party, index: -1 });
  const garage = e.addTask(list, 'Garage', { index: -1 })!;
  await ui.go(`#/l/${list}`);
  return { e, list, party, garage };
}
const items = () => ui.$$('.trash-item');

describe('deleting from the app', () => {
  it('puts the task in the Trash, where Restore brings it back', async () => {
    const t = await plan();
    ui.app.deleteTask(t.garage);
    await ui.settle();
    expect(ui.$$('li.task .title').map((x) => x.textContent)).toEqual(['Party']);
    await ui.go('#/trash');
    expect(items()).toHaveLength(1);
    const text = items()[0].textContent!;
    expect(text).toContain('Garage');
    expect(text).toContain('In Home');
    expect(text).toContain('Deleted just now');
    expect(text).toContain('Removed for good in 30 days');
    await ui.click(ui.find('button', 'Restore'));
    expect(items()).toHaveLength(0);
    expect(ui.text()).toContain('The trash is empty');
    expect(ui.$('.toast')!.textContent).toContain('Restored “Garage”');
    expect(t.e.task(t.garage)!.deleted).toBe(false);
    await ui.click(ui.$('.toast button')); // Undo puts it back in the Trash
    expect(items()).toHaveLength(1);
  });

  it('says how many subtasks come back with a task, and a list shows as a list', async () => {
    const t = await plan();
    ui.app.deleteTask(t.party);
    t.e.deleteList(t.list);
    await ui.settle();
    await ui.go('#/trash');
    expect(items()).toHaveLength(1); // the list; its tasks are not listed on their own
    expect(items()[0].textContent).toContain('List · with 2 tasks');
    await ui.click(ui.find('button', 'Restore'));
    expect(ui.text()).toContain('Party'); // back, and now the list is there for its deleted task
    expect(items()[0].textContent).toContain('with 1 subtask');
  });

  it('is reached from the account menu', async () => {
    await plan();
    await ui.go('#/');
    await ui.click(ui.$('button[aria-label="Account"]'));
    await ui.click(ui.find('[role="menuitem"]', 'Trash'));
    expect(location.hash).toBe('#/trash');
    expect(ui.$('.topbar .bar-title')!.textContent).toBe('Trash');
  });

  it('does not list what Clear done removed as one clump, but each task; and the empty state says how long things stay', async () => {
    const t = await plan();
    await ui.go('#/trash');
    expect(ui.text()).toContain('The trash is empty');
    expect(ui.text()).toContain('30 days');
    t.e.setCompleted(t.garage, true);
    t.e.clearFinished(t.list);
    await ui.settle();
    expect(items().map((i) => i.querySelector('b')!.textContent)).toEqual(['Garage']);
  });
});
