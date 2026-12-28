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
  const list = e.createList('Tech Projects');
  const other = e.addTask(list, 'Other', { index: -1 })!;
  const todone = e.addTask(list, 'ToDone', { index: -1 })!;
  const a = e.addTask(list, 'Trash', { parent: todone, index: -1 })!;
  const b = e.addTask(list, 'Admin page', { parent: todone, index: -1 })!;
  e.addTask(list, 'Depth', { parent: todone, index: -1 });
  e.setCompleted(a, true);
  e.setCompleted(b, true);
  e.setCompleted(other, true);
  return { e, list, other, todone, a, b };
}
const menuTexts = () =>
  ui.$$('[role="menu"] > *').map((el) => (el.matches('hr') ? '—' : el.matches('.menu-label') ? `# ${el.textContent!.trim()}` : el.textContent!.replace(/\s+/g, ' ').trim()));
const openMenu = () => ui.click(ui.$('button[aria-label="List options"]'));

describe('the list menu inside a task says what it acts on', () => {
  it('has one way to the task\'s own actions, then its subtasks, with the list\'s under List settings', async () => {
    const t = await plan();
    await ui.go(`#/l/${t.list}/z/${t.todone}`);
    await openMenu();
    const m = menuTexts();
    const task = m.indexOf('# This task: “ToDone”');
    const subs = m.indexOf('# Subtasks of “ToDone”');
    expect(task).toBe(0);
    expect(m.slice(task + 1, subs)).toEqual(['Task actions…', 'Share link']);
    expect(m.slice(subs + 1)).toEqual(['Add several…', 'Import here…', 'Select tasks', 'Copy tasks as text', 'Hide done (2)', 'Done tasks', '—', 'List settings']);
    await ui.click(ui.$('.menu [data-page="done"]'));
    expect(menuTexts()).toContain('Clear done (2)'); // the two done subtasks of ToDone, not the list's three
    await ui.click(ui.$('.menu [data-back]'));
    await ui.click(ui.$('.menu [data-page="settings"]'));
    const rest = menuTexts();
    expect(rest).toContain('# Whole list “Tech Projects”');
    for (const x of ['Share…', 'Copy as text', 'Pin to top', 'Archive list', 'Delete list']) expect(rest).toContain(x);
    expect(rest.some((x) => x.startsWith('Clear done'))).toBe(false);
  });

  const choose = async (name: string) => {
    await openMenu();
    await ui.clickText('[role="menuitem"]', 'Task actions…');
    await ui.click(ui.$$('.action-list button').find((b) => b.textContent!.trim() === name) ?? null);
  };

  it('does each of them to the task being looked at', async () => {
    const t = await plan();
    await ui.go(`#/l/${t.list}/z/${t.todone}`);
    await choose('Mark as important');
    expect(t.e.task(t.todone)!.important).toBe(true);
    await choose('Mark done');
    expect(t.e.task(t.todone)!.completed).toBe(true);
    await choose('Mark not done');
    expect(t.e.task(t.todone)!.completed).toBe(false);
    const before = t.e.tasks(t.list, null).length;
    await choose('Duplicate');
    expect(t.e.tasks(t.list, null)).toHaveLength(before + 1);
    await choose('Move…');
    expect(ui.$('.place-top')!.textContent).toContain('Tech Projects'); // straight to where it is
    expect(ui.$('.place-list')).not.toBeNull();
  });

  it('does not offer to pick the task whose page it is: it is not one of the rows', async () => {
    const t = await plan();
    await ui.go(`#/l/${t.list}/z/${t.todone}`);
    await openMenu();
    await ui.clickText('[role="menuitem"]', 'Task actions…');
    expect(ui.$$('.action-list button').map((b) => b.textContent!.trim())).not.toContain('Select tasks');
  });

  it('Delete steps back to the list, and Undo brings it back', async () => {
    const t = await plan();
    await ui.go(`#/l/${t.list}/z/${t.todone}`);
    await choose('Delete');
    expect(t.e.task(t.todone)!.deleted).toBe(true);
    expect(location.hash).toBe(`#/l/${t.list}`);
    await ui.clickText('.toast button', 'Undo');
    expect(t.e.task(t.todone)!.deleted).toBe(false);
  });

  it('Clear done there removes the done subtasks of this task and nothing elsewhere in the list', async () => {
    const t = await plan();
    await ui.go(`#/l/${t.list}/z/${t.todone}`);
    await openMenu();
    await ui.click(ui.find('[role="menuitem"]', 'Clear done'));
    expect(t.e.task(t.a)!.deleted).toBe(true);
    expect(t.e.task(t.b)!.deleted).toBe(true);
    expect(t.e.task(t.other)!.deleted).toBe(false); // a done task on the list's own level stays
  });

  it('at the top of the list there are no such headings: everything is the list\'s', async () => {
    const t = await plan();
    await ui.go(`#/l/${t.list}`);
    await openMenu();
    const m = menuTexts();
    expect(m.some((x) => x.startsWith('# Subtasks of') || x.startsWith('# This task'))).toBe(false);
    expect(m.some((x) => x.startsWith('# Whole list'))).toBe(false);
    await ui.click(ui.$('.menu [data-page="done"]'));
    expect(menuTexts()).toContain('Clear done (1)'); // just Other, the one done task on this level
  });
});
