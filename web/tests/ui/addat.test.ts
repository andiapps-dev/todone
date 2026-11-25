// @vitest-environment jsdom
// Asked for: a control by the add box that says whether a new task goes up (the default) or down, and adds it there.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

vi.setConfig({ testTimeout: 20_000 });

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => ui?.close());

async function groceries() {
  ui = await boot();
  const e = ui.app.engine!;
  const list = e.createList('Groceries');
  e.addTask(list, 'Bread');
  e.addTask(list, 'Milk');
  await ui.go(`#/l/${list}`);
  return { e, list, titles: (parent: string | null = null) => e.tasks(list, parent).map((t) => t.title) };
}
const where = () => ui.$<HTMLButtonElement>('.composer-where');
const send = () => ui.$('.composer-send')!.textContent;

describe('the button in the add box', () => {
  it('starts on top, in place of the ＋', async () => {
    const t = await groceries();
    expect(where()!.getAttribute('aria-label')).toBe('New tasks go to the top. Change');
    expect(ui.$('.composer-plus')).toBeNull();
    expect(send()).toBe('↑');
    await ui.add('New task', 'Eggs');
    expect(t.titles()).toEqual(['Eggs', 'Milk', 'Bread']);
  });

  it('flips to the bottom, says so, and turns the send arrow', async () => {
    const t = await groceries();
    await ui.click(where());
    expect(where()!.getAttribute('aria-label')).toBe('New tasks go to the bottom. Change');
    expect(ui.$('.composer-told')!.textContent).toBe('New tasks go to the bottom');
    expect(send()).toBe('↓');
    await ui.add('New task', 'Eggs');
    await ui.add('New task', 'Rice');
    expect(t.titles()).toEqual(['Milk', 'Bread', 'Eggs', 'Rice']);
    await ui.click(where());
    expect(ui.$('.composer-told')!.textContent).toBe('New tasks go to the top');
    await ui.add('New task', 'Tea');
    expect(t.titles()[0]).toBe('Tea');
  });

  it('goes below ticked tasks too: the bottom is the very end', async () => {
    const t = await groceries();
    t.e.setCompleted(t.e.tasks(t.list, null)[1].id, true);
    await ui.click(where());
    await ui.add('New task', 'Eggs');
    expect(t.titles()).toEqual(['Milk', 'Bread', 'Eggs']);
  });

  it('is remembered for each list separately, as a setting of the account', async () => {
    const t = await groceries();
    await ui.click(where());
    const other = t.e.createList('Packing');
    await ui.go(`#/l/${other}`);
    expect(send()).toBe('↑');
    await ui.go('#/');
    expect(where()).toBeNull(); // the box for a new list has no such choice
    await ui.go(`#/l/${t.list}`);
    expect(send()).toBe('↓');
    expect(t.e.prefs(t.list).addBottom).toBe(true);
    expect(t.e.prefs(other).addBottom).toBe(false);
  });

  it('follows a change made on another device while the list is open', async () => {
    const t = await groceries();
    t.e.setPrefs(t.list, { addBottom: true }); // as arriving from the other device
    await ui.settle();
    expect(send()).toBe('↓');
    await ui.add('New task', 'Eggs');
    expect(t.titles().at(-1)).toBe('Eggs');
  });

  it('holds on a task\'s own page, for its subtasks', async () => {
    const t = await groceries();
    const milk = t.e.tasks(t.list, null)[0].id;
    t.e.addTask(t.list, 'Oat', { parent: milk });
    await ui.click(where());
    await ui.go(`#/l/${t.list}/z/${milk}`);
    await ui.add('New task under “Milk”', 'Soy');
    expect(t.titles(milk)).toEqual(['Oat', 'Soy']);
  });

  it('takes pasted lines to the bottom, in the order written', async () => {
    const t = await groceries();
    await ui.click(where());
    const paste = new Event('paste', { bubbles: true, cancelable: true });
    Object.defineProperty(paste, 'clipboardData', { value: { getData: () => 'One\nTwo\nThree' } });
    ui.$('form.composer input')!.dispatchEvent(paste);
    await ui.settle();
    await ui.clickText('.sheet button', 'Add 3 tasks');
    expect(t.titles()).toEqual(['Milk', 'Bread', 'One', 'Two', 'Three']);
  });

  it('covers “Add several…” from the menu too', async () => {
    const t = await groceries();
    await ui.click(where());
    await ui.click(ui.$('button[aria-label="List options"]'));
    await ui.clickText('[role="menuitem"]', 'Add several…');
    await ui.type(ui.$('textarea[aria-label="Tasks, one per line"]'), 'One\nTwo');
    await ui.clickText('.sheet button', 'Add 2 tasks');
    expect(t.titles()).toEqual(['Milk', 'Bread', 'One', 'Two']);
  });

  it('does not take the cursor, so the keyboard stays up', async () => {
    await groceries();
    const down = new MouseEvent('mousedown', { bubbles: true, cancelable: true });
    where()!.dispatchEvent(down);
    expect(down.defaultPrevented).toBe(true);
  });

  it('is left out of a sorted list, where position is not what is seen', async () => {
    const t = await groceries();
    t.e.setSortMode(t.list, 'alpha');
    await ui.settle();
    expect(where()).toBeNull();
  });
});

