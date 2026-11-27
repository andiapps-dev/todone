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
  await ui.click(ui.$('button[aria-label="Move the selected tasks"]'));
};
const top = () => ui.$<HTMLButtonElement>('.place-first')!;

describe('Move… within the list the tasks are already in', () => {
  it('opens on that list, and moves several subtasks up a level in one go', async () => {
    const t = await nested();
    ui.app.startSelect(t.a);
    await ui.settle();
    await ui.click(ui.find('button', 'Select all'));
    expect(ui.app.selected).toHaveLength(2);
    await openMove();
    expect(ui.$('.place-top')!.textContent).toContain('Home');
    await ui.click(action('Project')); // the task above their parent: one level up
    await ui.settle();
    expect(t.e.tasks(t.list, t.proj, 'manual').map((x) => x.title)).toEqual(['Draft', 'Review', 'Phase 1']); // on top there, in the order they had
    expect(ui.$('.toast')!.textContent).toContain('Moved 2 tasks under “Project”');
    await ui.click(ui.$('.toast button')); // Undo
    expect(t.e.tasks(t.list, t.phase, 'manual').map((x) => x.title)).toEqual(['Draft', 'Review']);
  });

  it('can send them to the top level, and says so; it cannot be chosen when they are already at the top', async () => {
    const t = await nested();
    ui.app.startSelect(t.a);
    await ui.settle();
    await ui.click(ui.find('button', 'Select all'));
    await openMove();
    expect(top().textContent).toContain('Top of this list');
    await ui.click(top());
    await ui.settle();
    expect(t.e.tasks(t.list, null, 'manual').map((x) => x.title)).toEqual(['Draft', 'Review', 'Project']);
    expect(ui.$('.toast')!.textContent).toContain('Moved 2 tasks to the top level');
    await ui.go(`#/l/${t.list}`);
    ui.app.startSelect(t.e.tasks(t.list, null, 'manual')[0].id); // already first in the list
    await ui.settle();
    await openMove();
    expect(top().disabled).toBe(true);
  });

  it('never offers a place inside what is being moved, or the one it is already in', async () => {
    const t = await nested();
    ui.app.startSelect(t.phase);
    await ui.settle();
    await openMove();
    const places = ui.$$<HTMLButtonElement>('[aria-label^="Place in"] button').filter((b) => !b.disabled).map((b) => b.textContent!.trim());
    expect(places).not.toContain('Draft');
    expect(places).not.toContain('Phase 1');
    expect(places.join()).not.toContain('Project'); // it is already directly under Project
  });

  it("from one task's menu too: Move…, then the top", async () => {
    const t = await nested();
    ui.app.openActions(t.a);
    await ui.settle();
    await ui.click(action('Move…'));
    await ui.click(top());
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
    const row = ui.find('.place-list button', 'Phase 1') as HTMLButtonElement;
    expect(row.textContent).toContain('it is in here now');
    expect(row.disabled).toBe(true);
    expect((ui.find('.place-list button', 'Project') as HTMLButtonElement).disabled).toBe(false);
  });
});
