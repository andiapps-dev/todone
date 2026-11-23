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
  it('has This task, Subtasks of it (adding, importing, done tasks) and Whole list, so nothing is a guess', async () => {
    const t = await plan();
    await ui.go(`#/l/${t.list}/z/${t.todone}`);
    await openMenu();
    const m = menuTexts();
    const inTask = m.indexOf('# Subtasks of “ToDone”');
    const whole = m.indexOf('# Whole list “Tech Projects”');
    expect(inTask).toBeGreaterThanOrEqual(0);
    expect(whole).toBeGreaterThan(inTask);
    const level = m.slice(inTask, whole);
    expect(level).toContain('Add several…');
    expect(level).toContain('Import here…');
    expect(level).toContain('Clear done (2)'); // the two done subtasks of ToDone, not the list's three
    const rest = m.slice(whole);
    for (const x of ['Share & people', 'Copy list', 'Pin to top', 'Archive list', 'Delete list']) expect(rest).toContain(x);
    expect(rest.some((x) => x.startsWith('Clear done'))).toBe(false);
  });

  it('Task actions… opens the quick actions for the task you are in: move it, duplicate it, delete it', async () => {
    const t = await plan();
    await ui.go(`#/l/${t.list}/z/${t.todone}`);
    await openMenu();
    const m = menuTexts();
    expect(m.indexOf('# This task: “ToDone”')).toBeLessThan(m.indexOf('# Subtasks of “ToDone”'));
    await ui.click(ui.find('[role="menuitem"]', 'Task actions…'));
    expect(ui.$('.actions-title')!.textContent).toBe('ToDone');
    expect(ui.find('.action-list button', 'Move…')).not.toBeNull();
    expect(ui.find('.action-list button', 'Delete')).not.toBeNull();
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
    expect(m).toContain('Clear done (1)'); // just Other, the one done task on this level
  });
});
