// @vitest-environment jsdom
// "Keep on top" on screen: the menus that set it, the icon, and the keyboard.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
});

async function three() {
  ui = await boot();
  const e = ui.app.engine!;
  const list = e.createList('Plans');
  const c = e.addTask(list, 'C')!;
  const b = e.addTask(list, 'B')!;
  const a = e.addTask(list, 'A')!;
  await ui.go(`#/l/${list}`);
  return { e, list, a, b, c };
}
const titles = () => ui.$$('ul.tasks > li.task > .task-line .title').map((t) => t.textContent!.trim()).join('');
const marked = () => ui.$$('ul.tasks > li.task').filter((li) => li.querySelector('.kept')).map((li) => li.querySelector('.title')!.textContent!.trim());
const toast = () => ui.$('.toast')!.textContent!;
const quick = async (id: string) => {
  ui.app.openActions(id);
  await ui.settle();
};
const action = (label: string) => ui.find('.action-list button', label) ?? null;

describe('the quick actions menu', () => {
  it('keeps a task on top, marks it with an icon only, and Undo puts it back', async () => {
    const t = await three();
    await quick(t.c);
    await ui.click(action('Keep on top'));
    expect(titles()).toBe('CAB');
    expect(marked()).toEqual(['C']);
    expect(ui.$('.kept')!.textContent!.trim()).toBe('');
    expect(ui.$('.kept')!.getAttribute('aria-label')).toBe('Kept on top');
    expect(toast()).toContain('Kept on top');
    await ui.click(ui.$('.toast .link'));
    expect(titles()).toBe('ABC');
    expect(marked()).toEqual([]);
  });

  it('offers to stop, and offers nothing for a finished task', async () => {
    const t = await three();
    t.e.setOnTop(t.c, true);
    await quick(t.c);
    await ui.click(action('Stop keeping on top'));
    expect(t.e.task(t.c)!.onTop).toBe(false);
    t.e.complete(t.b, true, '2026-12-01');
    await quick(t.b);
    expect(ui.$('.action-list')!.textContent).not.toContain('on top');
  });
});

describe('inside a task', () => {
  it('the "This task" menu sets it', async () => {
    const t = await three();
    t.e.addTask(t.list, 'under', { parent: t.b });
    await ui.go(`#/l/${t.list}/z/${t.b}`);
    await ui.click(ui.$('button[aria-label="List options"]'));
    await ui.clickText('[role="menuitem"]', 'Task actions…');
    await ui.clickText('.action-list button', 'Keep on top');
    expect(t.e.task(t.b)!.onTop).toBe(true);
    await ui.click(ui.$('button[aria-label="List options"]'));
    await ui.clickText('[role="menuitem"]', 'Task actions…');
    await ui.clickText('.action-list button', 'Stop keeping on top');
    expect(t.e.task(t.b)!.onTop).toBe(false);
  });
});

describe('selecting several', () => {
  it('keeps them all on top, then releases them all, with one Undo', async () => {
    const t = await three();
    const pick = async () => {
      ui.app.startSelect(t.b);
      ui.app.toggleSelect(t.c);
      await ui.settle();
    };
    await pick();
    await ui.click(ui.$('.select-bar button[aria-label="On top: keep the selected tasks on top"]'));
    expect(titles()).toBe('BCA');
    expect(toast()).toContain('Kept 2 tasks on top');
    await pick();
    await ui.click(ui.$('.select-bar button[aria-label="Not on top: stop keeping the selected on top"]'));
    expect(titles()).toBe('ABC');
    await ui.click(ui.$('.toast .link'));
    expect(titles()).toBe('BCA');
  });
});

describe('the keyboard', () => {
  it('moves a task within its group and not across into the other', async () => {
    const t = await three();
    t.e.setOnTop(t.b, true);
    t.e.setOnTop(t.c, true); // shown: B C | A
    await ui.settle();
    const press = async (title: string, key: string) => {
      const row = ui.$$('li.task').find((li) => li.querySelector('.title')?.textContent?.trim() === title)!;
      row.querySelector<HTMLElement>('.task-main')!.dispatchEvent(new KeyboardEvent('keydown', { key, shiftKey: true, bubbles: true, cancelable: true }));
      await ui.settle();
    };
    await press('C', 'ArrowUp');
    expect(titles()).toBe('CBA');
    await press('B', 'ArrowDown'); // A is not kept on top
    expect(titles()).toBe('CBA');
  });
});

describe('on pages across lists', () => {
  it('shows no mark, since there is no top there', async () => {
    const t = await three();
    t.e.setOnTop(t.c, true);
    t.e.setDue(t.c, ui.app.today());
    await ui.go('#/today');
    expect(ui.text()).toContain('C');
    expect(ui.$('.kept')).toBeNull();
  });
});
