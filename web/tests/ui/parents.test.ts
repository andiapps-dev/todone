// @vitest-environment jsdom
// On screen: what is said when a parent is finished along with a delete or "Check all", and the checkbox a task gets
// if it is open with nothing left to do under it (it would otherwise be a full ring that cannot be ticked).
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
});

async function party() {
  ui = await boot();
  const e = ui.app.engine!;
  const list = e.createList('Plans');
  const parent = e.addTask(list, 'Day After Party')!;
  const done = e.addTask(list, 'done one', { parent })!;
  const open = e.addTask(list, 'open one', { parent })!;
  e.complete(done, true, '2026-11-30');
  await ui.go(`#/l/${list}`);
  return { e, list, parent, done, open };
}
const line = () => ui.$$('li.task').find((li) => li.querySelector(':scope > .task-line .title')?.textContent?.trim() === 'Day After Party')!.querySelector(':scope > .task-line')!;
const ring = () => line().querySelector('.ring-btn');
const box = () => line().querySelector<HTMLInputElement>('input.check');
const toast = () => ui.$('.toast')!.textContent!;
const key = async (k: string) => {
  line().querySelector<HTMLElement>('.task-main')!.dispatchEvent(new KeyboardEvent('keydown', { key: k, bubbles: true, cancelable: true }));
  await ui.settle();
};

describe('a parent finished along with something else', () => {
  it('is named after deleting the open subtask, and Undo reopens it', async () => {
    const t = await party();
    ui.app.deleteTask(t.open);
    await ui.settle();
    expect(toast()).toContain('Deleted “open one”. “Day After Party” also done');
    expect(box()!.checked).toBe(true);
    await ui.click(ui.$('.toast .link'));
    expect(t.e.task(t.parent)!.completed).toBe(false);
    expect(ring()).not.toBeNull();
  });

  it('is named after deleting with several picked', async () => {
    const t = await party();
    await ui.go(`#/l/${t.list}/z/${t.parent}`);
    ui.app.startSelect(t.open);
    await ui.settle();
    await ui.click(ui.$('button[aria-label="Delete the selected tasks"]'));
    expect(toast()).toContain('Deleted 1 task. “Day After Party” also done');
    await ui.click(ui.$('.toast .link'));
    expect(t.e.task(t.parent)!.completed).toBe(false);
  });

  it('is named after Check all', async () => {
    const t = await party();
    await ui.go(`#/l/${t.list}/z/${t.parent}`);
    await ui.click(ui.$('button[aria-label="List options"]'));
    await ui.clickText('[role="menuitem"]', 'Check all');
    expect(toast()).toContain('Checked 1 subtask. “Day After Party” also done');
    expect(t.e.task(t.parent)!.completed).toBe(true);
    await ui.click(ui.$('.toast .link'));
    expect(t.e.task(t.parent)!.completed).toBe(false);
    expect(t.e.task(t.open)!.completed).toBe(false);
  });
});

describe('an open task with everything under it done', () => {
  /** As two devices that disagreed can leave it. */
  async function stuck() {
    const t = await party();
    t.e.setCompleted(t.open, true); // only that task: nothing above it is looked at
    await ui.settle();
    expect(t.e.task(t.parent)!.completed).toBe(false);
    return t;
  }

  it('has a checkbox, not a full ring, and ticking it finishes it', async () => {
    const t = await stuck();
    expect(ring()).toBeNull();
    expect(box()!.checked).toBe(false);
    await ui.click(box());
    expect(t.e.task(t.parent)!.completed).toBe(true);
  });

  it('can be ticked with the keyboard', async () => {
    const t = await stuck();
    await key('x');
    expect(t.e.task(t.parent)!.completed).toBe(true);
  });

  it('still has a ring while something is open', async () => {
    await party();
    expect(ring()).not.toBeNull();
    expect(box()).toBeNull();
  });
});
