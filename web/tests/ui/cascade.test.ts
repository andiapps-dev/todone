// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
});

async function party() {
  ui = await boot();
  await ui.add('New list name', 'Plans');
  await ui.add('New task', 'Party');
  const e = ui.app.engine!;
  const list = e.listIds()[0];
  const party = e.tasks(list, null)[0].id;
  const cake = e.addTask(list, 'Cake', { parent: party })!;
  const balloons = e.addTask(list, 'Balloons', { parent: party })!;
  await ui.settle();
  return { e, list, party, cake, balloons };
}
const tick = (id: string) => ui.app.toggleDone(id, true);

describe('ticking the last subtask on screen', () => {
  it('ticks the parent too, says so, and Undo puts both back', async () => {
    const t = await party();
    tick(t.cake);
    await ui.settle();
    expect(ui.$('.toast')).toBeNull(); // nothing extra happened, so nothing to say
    tick(t.balloons);
    await ui.settle();
    expect(t.e.task(t.party)!.completed).toBe(true);
    expect(ui.$('.toast')!.textContent).toContain('“Party” also done');
    await ui.click(ui.$('.toast button'));
    expect(t.e.task(t.party)!.completed).toBe(false);
    expect(t.e.task(t.balloons)!.completed).toBe(false);
    expect(t.e.task(t.cake)!.completed).toBe(true);
  });

  it('works from the details sheet checkbox of a subtask', async () => {
    const t = await party();
    tick(t.cake);
    await ui.go(`#/l/${t.list}/t/${t.balloons}`);
    await ui.click(ui.$('.sheet-title-row input.check'));
    expect(t.e.task(t.party)!.completed).toBe(true);
    expect(ui.$('.toast')!.textContent).toContain('also done');
  });

  it('reopens the parent when a subtask is unticked, and says so', async () => {
    const t = await party();
    tick(t.cake);
    tick(t.balloons);
    ui.app.dismissToast();
    ui.app.toggleDone(t.cake, false);
    await ui.settle();
    expect(t.e.task(t.party)!.completed).toBe(false);
    expect(ui.$('.toast')!.textContent).toContain('“Party” reopened');
  });

  it('reopens a ticked task when a new subtask is added to it', async () => {
    const t = await party();
    tick(t.cake);
    tick(t.balloons);
    expect(t.e.task(t.party)!.completed).toBe(true);
    await ui.go(`#/l/${t.list}/z/${t.party}`);
    await ui.add(`New task under “${t.e.task(t.party)!.title}”`, 'Send thank-yous'); // on the task's own page
    expect(t.e.tasks(t.list, t.party).map((x) => x.title)).toContain('Send thank-yous');
    expect(t.e.task(t.party)!.completed).toBe(false);
  });

  it('a selection of the last two open subtasks finishes the parent too', async () => {
    const t = await party();
    ui.app.startSelect(t.cake);
    ui.app.toggleSelect(t.balloons);
    await ui.settle();
    await ui.click(ui.$('.select-bar button[aria-label="Mark the selected done"]'));
    expect(t.e.task(t.party)!.completed).toBe(true);
  });
});
