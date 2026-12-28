// @vitest-environment jsdom
// Asked for: things used often (a list, or a subtask such as Shoprite) within reach from the home screen and the left
// of a computer screen.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { MAX_PINS } from '../../src/lib/schema';
import { boot } from './harness';

vi.setConfig({ testTimeout: 20_000 });

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => ui?.close());

async function groceries() {
  ui = await boot();
  const e = ui.app.engine!;
  const list = e.createList('Groceries');
  const shop = e.addTask(list, 'Shoprite')!;
  const milk = e.addTask(list, 'Milk', { parent: shop })!;
  e.addTask(list, 'Eggs', { parent: shop });
  await ui.go(`#/l/${list}`);
  return { e, list, shop, milk };
}
const shortcuts = () => ui.$$('.quick-pins a.quick-pin');
const side = () => ui.$$('.side-shortcuts a');
const pinButton = () => ui.$$<HTMLButtonElement>('.action-list button').find((b) => /shortcut/i.test(b.textContent ?? ''))!;

describe('pinning a task', () => {
  it('from its actions puts it on the home screen and at the left, saying how much is left', async () => {
    const t = await groceries();
    ui.app.openActions(t.shop);
    await ui.settle();
    expect(pinButton().textContent).toContain('Pin as shortcut');
    await ui.click(pinButton());
    expect(t.e.isTaskPinned(t.shop)).toBe(true);
    await ui.go('#/');
    expect(shortcuts()).toHaveLength(1);
    expect(shortcuts()[0].textContent).toContain('Shoprite');
    expect(shortcuts()[0].textContent).toContain('Groceries · 2 left');
    expect(ui.$$('.group-label .label-text').map((l) => l.textContent)).toEqual(['Shortcuts', 'Lists']); // the lists are told apart from them
    expect(shortcuts()[0].getAttribute('href')).toBe(`#/l/${t.list}/z/${t.shop}`);
    expect(side().map((a) => a.getAttribute('href'))).toEqual([`#/l/${t.list}/z/${t.shop}`]);
    t.e.complete(t.milk, true, ui.app.today());
    await ui.settle();
    expect(shortcuts()[0].textContent).toContain('1 left');
  });

  it('can be undone from the same place, and from the menu on its page', async () => {
    const t = await groceries();
    t.e.setTaskPinned(t.shop, true);
    ui.app.openActions(t.shop);
    await ui.settle();
    expect(pinButton().textContent).toContain('Remove shortcut');
    await ui.click(pinButton());
    expect(t.e.isTaskPinned(t.shop)).toBe(false);
    await ui.go(`#/l/${t.list}/z/${t.shop}`);
    await ui.click(ui.$('button[aria-label="List options"]'));
    await ui.clickText('[role="menuitem"]', 'Task actions…');
    await ui.clickText('.action-list button', 'Pin as shortcut');
    expect(t.e.isTaskPinned(t.shop)).toBe(true);
    await ui.click(ui.$('button[aria-label="List options"]'));
    await ui.clickText('[role="menuitem"]', 'Task actions…');
    await ui.clickText('.action-list button', 'Remove shortcut');
    expect(t.e.isTaskPinned(t.shop)).toBe(false);
  });

  it('leaves no shortcut to something deleted, and none from an archived list', async () => {
    const t = await groceries();
    t.e.setTaskPinned(t.shop, true);
    t.e.setTaskPinned(t.milk, true);
    t.e.deleteTask(t.milk);
    expect(t.e.pinnedTasks().map((p) => p.title)).toEqual(['Shoprite']);
    t.e.setPrefs(t.list, { archived: true });
    expect(t.e.pinnedTasks()).toEqual([]);
    t.e.setPrefs(t.list, { archived: false });
    expect(t.e.pinnedTasks()).toHaveLength(1); // and it comes back with the list
  });

  it('keeps the order they were pinned in, and stops at the limit', async () => {
    const t = await groceries();
    t.e.setTaskPinned(t.milk, true);
    t.e.setTaskPinned(t.shop, true);
    expect(t.e.pinnedTasks().map((p) => p.title)).toEqual(['Milk', 'Shoprite']);
    for (let i = 0; i < MAX_PINS - 2; i++) t.e.setTaskPinned(t.e.addTask(t.list, `n${i}`)!, true);
    expect(() => t.e.setTaskPinned(t.e.addTask(t.list, 'one more')!, true)).toThrow(/at most/);
  });

  it('shows no Shortcuts heading until there is one', async () => {
    await groceries();
    await ui.go('#/');
    expect(ui.$('.quick-pins')).toBeNull();
    expect(ui.$('.side-shortcuts')).toBeNull();
  });
});
