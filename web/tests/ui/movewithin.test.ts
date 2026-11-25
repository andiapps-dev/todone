// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

vi.setConfig({ testTimeout: 20_000 });

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
});

const action = (text: string) => ui.find('.action-list button', text);

async function nested() {
  ui = await boot();
  const e = ui.app.engine!;
  const list = e.createList('Home');
  const proj = e.addTask(list, 'Project', { index: -1 })!;
  const phase = e.addTask(list, 'Phase 1', { parent: proj, index: -1 })!;
  const a = e.addTask(list, 'Draft', { parent: phase, index: -1 })!;
  const b = e.addTask(list, 'Review', { parent: phase, index: -1 })!;
  await ui.go(`#/l/${list}/z/${phase}`);
  return { e, list, proj, phase, a, b };
}
const openMove = async () => {
  await ui.click(ui.$('button[aria-label="Move the selected tasks to another list"]'));
  await ui.click(ui.find('[role="menuitem"]', 'Home'));
};

describe('Move… within the list the tasks are already in', () => {
  it('offers the current list, marked, and moves several subtasks up a level in one go', async () => {
    const t = await nested();
    ui.app.startSelect(t.a);
    await ui.settle();
    await ui.click(ui.find('button', 'Select all'));
    expect(ui.app.selected).toHaveLength(2);
    await ui.click(ui.$('button[aria-label="Move the selected tasks to another list"]'));
    expect(ui.find('[role="menuitem"]', 'Home (this list)')).not.toBeNull();
    await ui.click(ui.find('[role="menuitem"]', 'Home'));
    await ui.click(action('Project')); // the task above their parent: one level up
    await ui.settle();
    expect(t.e.tasks(t.list, t.proj, 'manual').map((x) => x.title)).toEqual(['Draft', 'Review', 'Phase 1']); // on top there, in the order they had
    expect(ui.$('.toast')!.textContent).toContain('Moved 2 tasks under “Project”');
    await ui.click(ui.$('.toast button')); // Undo
    expect(t.e.tasks(t.list, t.phase, 'manual').map((x) => x.title)).toEqual(['Draft', 'Review']);
  });

  it('can send them to the top level, and says so; the choice is not there when they already are', async () => {
    const t = await nested();
    ui.app.startSelect(t.a);
    await ui.settle();
    await ui.click(ui.find('button', 'Select all'));
    await openMove();
    await ui.click(action('Top level of Home'));
    await ui.settle();
    expect(t.e.tasks(t.list, null, 'manual').map((x) => x.title)).toEqual(['Draft', 'Review', 'Project']);
    expect(ui.$('.toast')!.textContent).toContain('Moved 2 tasks to the top level');
    // Project is a top-level task: nothing to do for "top level", so it is not offered.
    ui.app.startSelect(t.proj);
    await ui.settle();
    await openMove();
    expect(ui.find('.action-list button', 'Top level of Home')).toBeNull();
  });

  it('never offers a place inside what is being moved, or the one it is already in', async () => {
    const t = await nested();
    ui.app.startSelect(t.phase);
    await ui.settle();
    await openMove();
    const places = ui.$$('[aria-label^="Place in"] button').map((b) => b.textContent!.trim());
    expect(places).toContain('Top level of Home');
    expect(places).not.toContain('Draft');
    expect(places).not.toContain('Phase 1');
    expect(places).not.toContain('Project'); // it is already directly under Project
  });

  it("from one task's menu too: Move…, then this list", async () => {
    const t = await nested();
    ui.app.openActions(t.a);
    await ui.settle();
    await ui.click(action('Move…'));
    await ui.click(action('(this list)'));
    await ui.click(action('Top level of Home'));
    await ui.settle();
    expect(t.e.task(t.a)!.deleted).toBe(true); // moved: it is a new task at the top level now
    expect(t.e.tasks(t.list, null, 'manual').map((x) => x.title)).toContain('Draft');
    expect(ui.$('.toast')!.textContent).toContain('Moved to the top level');
  });

  it("lists the task's current parent, marked and not pickable, instead of hiding it", async () => {
    const t = await nested();
    ui.app.openActions(t.a);
    await ui.settle();
    await ui.click(ui.find('.action-list button', 'Move…'));
    await ui.click(ui.find('.action-list button', 'Home'));
    const row = ui.find('.place-list button', 'Phase 1')!;
    expect(row).not.toBeNull();
    expect(row.textContent).toContain('where it is now');
    expect((row as HTMLButtonElement).disabled).toBe(true);
    expect((ui.find('.place-list button', 'Project') as HTMLButtonElement).disabled).toBe(false);
  });
});
