// @vitest-environment jsdom
import { afterEach, describe, expect, it } from 'vitest';
import { boot } from './harness';

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => ui?.close());

/** A list with the given tasks, opened. */
async function listWith(name: string, tasks: string[]) {
  ui = await boot();
  await ui.add('New list name', name);
  for (const t of [...tasks].reverse()) await ui.add('New task', t); // new tasks go to the top: add last-first to read in order
  return ui;
}

describe('lists', () => {
  it('start empty, and creating one opens it ready for tasks', async () => {
    ui = await boot();
    expect(ui.text()).toContain('No lists yet');
    await ui.add('New list name', 'Groceries');
    expect(location.hash).toMatch(/^#\/l\//);
    expect(ui.text()).toContain('Groceries');
    expect(ui.$('input[aria-label="New task"]')).not.toBeNull();
  });

  it('show live counts on the home page', async () => {
    await listWith('Groceries', ['Milk', 'Eggs', 'Bread']);
    await ui.click(ui.$('a.back-btn'));
    expect(ui.text()).toContain('Groceries');
    expect(ui.text()).toContain('3 left');
  });

  it('put a new task at the top, and a task ticked off stays where it is', async () => {
    ui = await boot();
    await ui.add('New list name', 'Groceries');
    for (const t of ['Bread', 'Eggs', 'Milk']) await ui.add('New task', t); // each new one goes above the last
    expect(ui.titles()).toEqual(['Milk', 'Eggs', 'Bread']);
    await ui.click(ui.$('li.task .check'));
    expect(ui.titles()).toEqual(['Milk', 'Eggs', 'Bread']); // not moved anywhere
    expect(ui.$$('ul.tasks li.task.done .title').map((t) => t.textContent!.trim())).toEqual(['Milk']);
    expect(ui.$('.group-head')).toBeNull(); // there is no separate Done section
  });

  it('ignore an empty task and trim a padded one', async () => {
    await listWith('L', []);
    await ui.add('New task', '   ');
    expect(ui.titles()).toEqual([]);
    await ui.add('New task', '  Milk  ');
    expect(ui.titles()).toEqual(['Milk']);
  });

  it('a list with every task done moves to Completed on the home page, and comes back when one is unticked', async () => {
    await listWith('Finished', ['Only task']);
    await ui.click(ui.$('li.task .check'));
    await ui.click(ui.$('a.back-btn'));
    expect(ui.$$('ul.lists:not(.completed) .list-name')).toHaveLength(0);
    await ui.click(ui.find('.group-head', 'Completed'));
    expect(ui.$('ul.lists.completed')!.textContent).toContain('All 1 done');
    await ui.click(ui.$('ul.lists.completed a.list-card'));
    await ui.click(ui.$('ul.tasks li.task.done .check'));
    await ui.click(ui.$('a.back-btn'));
    expect(ui.$$('ul.lists:not(.completed) .list-name').map((n) => n.textContent)).toContain('Finished');
    expect(ui.$('.group-head')).toBeNull();
  });

  it('a pasted list of lines offers to add them as separate tasks', async () => {
    await listWith('L', []);
    const input = ui.$<HTMLInputElement>('input[aria-label="New task"]')!;
    const ev = new Event('paste', { bubbles: true, cancelable: true }) as Event & { clipboardData: unknown };
    ev.clipboardData = { getData: () => '- Rice\n- Beans\n- Salsa' };
    input.dispatchEvent(ev);
    await ui.settle();
    expect(ev.defaultPrevented).toBe(true);
    const go = ui.find('.sheet .btn.primary', 'Add 3 tasks');
    expect(go).not.toBeNull();
    await ui.click(go);
    expect(ui.titles()).toEqual(['Rice', 'Beans', 'Salsa']);
  });
});
