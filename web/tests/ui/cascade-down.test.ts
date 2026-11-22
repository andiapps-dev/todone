// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
});

/** Party > (Prep > (Cake, Balloons), Day of);  Solo. All shown open in the list. */
async function party() {
  ui = await boot();
  await ui.add('New list name', 'Plans');
  await ui.add('New task', 'Party');
  await ui.add('New task', 'Solo');
  const e = ui.app.engine!;
  const list = e.listIds()[0];
  const top = (title: string) => e.tasks(list, null).find((t) => t.title === title)!.id;
  const party = top('Party');
  const prep = e.addTask(list, 'Prep', { parent: party })!;
  const cake = e.addTask(list, 'Cake', { parent: prep })!;
  const balloons = e.addTask(list, 'Balloons', { parent: prep })!;
  const dayOf = e.addTask(list, 'Day of', { parent: party })!;
  await ui.settle();
  return { e, list, party, prep, cake, balloons, dayOf, solo: top('Solo') };
}
const rowOf = (title: string) => ui.$$('li.task').find((li) => li.querySelector(':scope > .task-line .title')?.textContent === title)!;
const boxOf = (title: string) => rowOf(title).querySelector<HTMLInputElement>(':scope > .task-line input.check')!;
/** Finish a task that has things under it. Its row has a ring, not a checkbox, so this goes through its quick actions. */
async function finish(title: string) {
  rowOf(title).querySelector(':scope > .task-line')!.dispatchEvent(new MouseEvent('contextmenu', { bubbles: true, cancelable: true }));
  await ui.settle();
  await ui.clickText('.action-list button', 'Mark done');
}
/** Go into a task (its subtasks become the page). */
async function into(title: string) {
  await ui.click(rowOf(title).querySelector(':scope > .task-line .task-main'));
}
const state = (e: Awaited<ReturnType<typeof party>>['e'], ids: string[]) => ids.map((id) => e.task(id)!.completed);

describe('ticking a task on screen', () => {
  it('ticks everything under it, and the toast says how many, with Undo', async () => {
    const t = await party();
    await finish('Party');
    expect(state(t.e, [t.party, t.prep, t.cake, t.balloons, t.dayOf, t.solo])).toEqual([true, true, true, true, true, false]);
    expect(ui.$('.toast')!.textContent).toContain('4 subtasks also done');
    await ui.click(ui.$('.toast button'));
    expect(state(t.e, [t.party, t.prep, t.cake, t.balloons, t.dayOf])).toEqual([false, false, false, false, false]);
  });

  it('shows the subtasks ticked when you go into the task', async () => {
    const t = await party();
    await into('Party');
    t.e.setCompleted(t.cake, false);
    await finish('Prep'); // done now: go into it by address
    await ui.go(`#/l/${t.list}/z/${t.prep}`);
    expect(ui.$('.zoom-stats')!.textContent).toContain('2 of 2 done'); // Cake and Balloons, both ticked
    expect(boxOf('Cake').checked).toBe(true);
    expect(boxOf('Balloons').checked).toBe(true);
    await ui.go(`#/l/${t.list}/z/${t.party}`);
    expect(boxOf('Day of').checked).toBe(false); // a sibling branch is untouched
    expect(t.e.task(t.party)!.completed).toBe(false);
  });

  it('shows a task ticked from where you are standing, in the level above too', async () => {
    const t = await party();
    await into('Party');
    await into('Prep');
    await ui.click(boxOf('Cake'));
    await ui.go(`#/l/${t.list}/z/${t.party}`);
    expect(rowOf('Prep').querySelector('.ring b')!.textContent).toBe('1/2');
  });

  it('finishes the parent as well when that was the last open branch, naming both effects', async () => {
    const t = await party();
    t.e.setCompleted(t.dayOf, true);
    await into('Party');
    await finish('Prep');
    expect(t.e.task(t.party)!.completed).toBe(true);
    expect(ui.$('.toast')!.textContent).toContain('2 subtasks also done');
    expect(ui.$('.toast')!.textContent).toContain('“Party” also done');
  });

  it('says nothing extra for a plain task', async () => {
    await party();
    await ui.click(boxOf('Solo'));
    expect(ui.$('.toast')).toBeNull();
  });

  it('works from the details sheet checkbox, too', async () => {
    const t = await party();
    await ui.go(`#/l/${t.list}/t/${t.prep}`);
    await ui.click(ui.$('.sheet-title-row input.check'));
    expect(state(t.e, [t.prep, t.cake, t.balloons])).toEqual([true, true, true]);
    expect(ui.$('.toast')!.textContent).toContain('2 subtasks also done');
  });

  it('works from the quick actions', async () => {
    const t = await party();
    rowOf('Party').querySelector(':scope > .task-line')!.dispatchEvent(new MouseEvent('contextmenu', { bubbles: true, cancelable: true }));
    await ui.settle();
    await ui.clickText('.action-list button', 'Mark done');
    expect(state(t.e, [t.party, t.prep, t.cake, t.balloons, t.dayOf])).toEqual([true, true, true, true, true]);
    expect(ui.$('.toast')!.textContent).toContain('4 subtasks also done');
  });

  it('works from Select several', async () => {
    const t = await party();
    ui.app.startSelect(t.party);
    await ui.settle();
    await ui.click(ui.$('.select-bar button[aria-label="Mark the selected done"]'));
    expect(state(t.e, [t.party, t.prep, t.cake, t.balloons, t.dayOf])).toEqual([true, true, true, true, true]);
  });
});

describe('unticking a task on screen', () => {
  it('unticks everything under it, with a toast and Undo that ticks them again', async () => {
    const t = await party();
    ui.app.toggleDone(t.party, true);
    ui.app.dismissToast();
    ui.app.toggleDone(t.party, false);
    await ui.settle();
    expect(state(t.e, [t.party, t.prep, t.cake, t.balloons, t.dayOf])).toEqual([false, false, false, false, false]);
    expect(ui.$('.toast')!.textContent).toContain('4 subtasks also unticked');
    await ui.click(ui.$('.toast button'));
    expect(state(t.e, [t.party, t.prep, t.cake, t.balloons, t.dayOf])).toEqual([true, true, true, true, true]);
  });

  it('unticking a subtask reopens its parents but leaves its siblings as they were', async () => {
    const t = await party();
    ui.app.toggleDone(t.party, true);
    ui.app.dismissToast();
    ui.app.toggleDone(t.cake, false);
    await ui.settle();
    expect(state(t.e, [t.cake, t.prep, t.party])).toEqual([false, false, false]);
    expect(state(t.e, [t.balloons, t.dayOf])).toEqual([true, true]);
    expect(ui.$('.toast')!.textContent).toContain('reopened');
  });
});

describe('a repeating task', () => {
  it('moves on when ticked, and its subtasks start again instead of being ticked', async () => {
    const t = await party();
    t.e.setRepeat(t.prep, 'daily', 1, [], ui.app.today());
    t.e.setCompleted(t.cake, true);
    await ui.settle();
    ui.app.toggleDone(t.prep, true);
    await ui.settle();
    expect(state(t.e, [t.prep, t.cake, t.balloons])).toEqual([false, false, false]);
    expect(ui.$('.toast')!.textContent).toContain('Done. Next:');
  });
});

describe('a list you can only view', () => {
  it('changes nothing', async () => {
    ui = await boot();
    const stamp = '0000000000001-0000-srv';
    const list = '11111111-1111-4111-8111-1111111111cd';
    const parent = '22222222-2222-4222-8222-2222222222c1';
    const kid = '22222222-2222-4222-8222-2222222222c2';
    const me = ui.app.user!;
    const f = (o: Record<string, unknown>) => Object.fromEntries(Object.entries(o).map(([k, v]) => [k, { value: v, stamp }]));
    ui.server.on('/api/sync/pull', () => ({
      json: {
        lists: [{ id: list, owner: { userId: 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa', username: 'olga', displayName: 'Olga', role: 'owner' }, role: 'viewer', version: 1, members: [{ userId: me.id, username: me.username, displayName: me.displayName, role: 'viewer' }] }],
        entities: [
          { type: 'list', id: list, listId: list, fields: f({ name: 'Shared' }), rev: 1 },
          { type: 'task', id: parent, listId: list, fields: f({ list_id: list, parent_id: null, title: 'Parent', position: 'V' }), rev: 2 },
          { type: 'task', id: kid, listId: list, fields: f({ list_id: list, parent_id: parent, title: 'Kid', position: 'V' }), rev: 3 },
        ],
        removed: [],
      },
    }));
    await ui.app.engine!.sync();
    await ui.settle();
    ui.app.toggleDone(parent, true);
    await ui.settle();
    expect(ui.app.engine!.task(parent)!.completed).toBe(false);
    expect(ui.app.engine!.task(kid)!.completed).toBe(false);
    expect(ui.$('.toast')).not.toBeNull(); // it explains that the list is read-only
  });
});
