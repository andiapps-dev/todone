// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
});

async function oneTask() {
  ui = await boot();
  await ui.add('New list name', 'Home');
  await ui.add('New task', 'Water plants');
  const e = ui.app.engine!;
  return { e, id: e.tasks(e.listIds()[0], null)[0].id };
}

describe('a repeating task', () => {
  it('is set from the details once it has a date to count from', async () => {
    const { e, id } = await oneTask();
    await ui.openDetails(ui.$('li.task'));
    expect(ui.$<HTMLButtonElement>('.repeat-row')!.disabled).toBe(true); // nothing to count from yet
    expect(ui.$('.repeat-row')!.textContent).toContain('Needs a date');
    e.setDue(id, ui.app.today());
    await ui.settle();
    await ui.click(ui.$('.repeat-row'));
    const sel = ui.$<HTMLSelectElement>('select[aria-label="Repeat"]')!;
    sel.value = 'weekly';
    sel.dispatchEvent(new Event('change', { bubbles: true }));
    await ui.settle();
    const t = e.task(id)!;
    expect(t.repeat).toBe('weekly');
    expect(t.due).toBe(ui.app.today());
    await ui.clickText('.weekdays .chip-btn', 'Tue');
    expect(e.task(id)!.repeatDays).toEqual([2]);
    expect(ui.text()).toContain('Every Tue');
  });

  it('moves to its next date when ticked, instead of finishing, and Undo puts it back', async () => {
    const { e, id } = await oneTask();
    e.setDue(id, ui.app.today());
    e.setRepeat(id, 'daily', 1, []);
    ui.app.toggleDone(id, true);
    await ui.settle();
    const t = e.task(id)!;
    expect(t.completed).toBe(false);
    expect(t.due! > ui.app.today()).toBe(true);
    expect(t.lastDone).toBe(ui.app.today());
    expect(ui.$('.toast')!.textContent).toContain('Done. Next:');
    await ui.click(ui.$('.toast button'));
    expect(e.task(id)!.due).toBe(ui.app.today());
    expect(e.task(id)!.lastDone).toBeNull();
  });

  it('unticks its subtasks ready for next time, and Undo ticks them again', async () => {
    const { e, id } = await oneTask();
    const sub = e.addTask(e.listIds()[0], 'Fern', { parent: id })!;
    e.setCompleted(sub, true);
    e.setRepeat(id, 'weekly', 1, [], ui.app.today());
    const { undo } = e.complete(id, true, ui.app.today());
    expect(e.task(sub)!.completed).toBe(false);
    undo();
    expect(e.task(sub)!.completed).toBe(true);
  });

  it('a plain task still just finishes, and unticking a repeating one does not advance it', async () => {
    const { e, id } = await oneTask();
    expect(e.complete(id, true, ui.app.today()).next).toBeNull();
    expect(e.task(id)!.completed).toBe(true);
    e.setRepeat(id, 'daily', 1, [], ui.app.today());
    expect(e.complete(id, false, ui.app.today()).next).toBeNull();
    expect(e.task(id)!.completed).toBe(false);
  });

  it('shows a repeat mark on the row', async () => {
    const { e, id } = await oneTask();
    e.setRepeat(id, 'monthly', 1, [], ui.app.today());
    await ui.settle();
    expect(ui.$('li.task .chip-s')!.textContent).toContain('↻');
  });
});
