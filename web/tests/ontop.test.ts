// "Keep on top": the order it gives, and that dragging, adding, copying and moving respect it.
import 'fake-indexeddb/auto';
import { afterEach, describe, expect, it } from 'vitest';
import { Api } from '../src/lib/api';
import { Engine } from '../src/lib/engine';
import { moveTasks, topWouldMove } from '../src/lib/moves';

let e: Engine;
let n = 0;
afterEach(() => e?.close());

/** A list reading A, B, C, D, E from the top. */
async function five() {
  const api = new Api({ base: 'http://x.test', fetch: () => Promise.reject(new TypeError('offline')) });
  e = await Engine.open({ api, dbName: `ontop-${n++}-${Date.now()}`, userId: 'u' });
  const list = e.createList('L');
  const id: Record<string, string> = {};
  for (const t of ['E', 'D', 'C', 'B', 'A']) id[t] = e.addTask(list, t)!;
  return { list, id };
}
const order = (list: string, parent: string | null = null) => e.tasks(list, parent).map((t) => t.title).join('');
const keep = (...ids: string[]) => ids.forEach((i) => e.setOnTop(i, true));

describe('keeping tasks on top', () => {
  it('puts several first, in their own order, and releasing one returns it to its place', async () => {
    const { list, id } = await five();
    keep(id.D, id.B);
    expect(order(list)).toBe('BDACE');
    e.setOnTop(id.D, false);
    expect(order(list)).toBe('BACDE');
  });

  it('keeps new tasks below the group, whether they are added at the top or the bottom', async () => {
    const { list, id } = await five();
    keep(id.C);
    e.addTask(list, 'n');
    e.addTask(list, 'z', { index: -1 });
    expect(order(list)).toBe('CnABDEz');
  });

  it('drops one that is ticked and takes it back when unticked, but a repeating one stays', async () => {
    const { list, id } = await five();
    keep(id.C);
    e.complete(id.C, true, '2026-12-01');
    expect(order(list)).toBe('ABCDE');
    e.complete(id.C, false, '2026-12-01');
    expect(order(list)).toBe('CABDE');
    e.setDue(id.C, '2026-12-01');
    e.setRepeat(id.C, 'daily');
    e.complete(id.C, true, '2026-12-01');
    expect(order(list)).toBe('CABDE');
  });

  it('comes first under every sort, sorted the same way among itself', async () => {
    const { list, id } = await five();
    keep(id.D, id.B);
    e.setDue(id.D, '2026-12-01');
    e.setDue(id.E, '2026-12-02');
    e.setSortMode(list, 'alpha');
    expect(order(list)).toBe('BDACE');
    e.setSortMode(list, 'due');
    expect(order(list)).toBe('DBEAC');
  });

  it('works for subtasks within their parent', async () => {
    const { list, id } = await five();
    const two = e.addTask(list, '2', { parent: id.A })!;
    e.addTask(list, '1', { parent: id.A });
    keep(two);
    expect(order(list, id.A)).toBe('21');
    expect(order(list)).toBe('ABCDE');
  });
});

describe('dragging with some kept on top', () => {
  // The index is the row it is dropped on, as shown. Shown to begin with: B D | A C E.
  const cases: [string, string, number, string][] = [
    ['within the group', 'D', 0, 'DBACE'],
    ['down within the group', 'B', 1, 'DBACE'],
    ['a kept one dragged below the others stops at the end of the group', 'B', 4, 'DBACE'],
    ['within the rest', 'E', 2, 'BDEAC'],
    ['to the end of the rest', 'A', 4, 'BDCEA'],
    ['one of the rest dragged above the group stops at its top', 'E', 0, 'BDEAC'],
  ];
  it.each(cases)('%s', async (_name, what, to, want) => {
    const { list, id } = await five();
    keep(id.B, id.D);
    expect(e.reorder(id[what], to)).toBe(true);
    expect(order(list)).toBe(want);
  });

  it('is nothing to do for one alone in its group, and no error', async () => {
    const { list, id } = await five();
    keep(id.C);
    expect(e.reorder(id.C, 4)).toBe(true);
    expect(order(list)).toBe('CABDE');
  });

  it('"top" means the top of the group a task is in', async () => {
    const { list, id } = await five();
    keep(id.B, id.D);
    expect(e.placeInGroup(id.A)).toBe(0);
    expect(topWouldMove(e, [id.A], list)).toBe(false);
    expect(moveTasks(e, [id.A], list)).toBeNull();
    const r = moveTasks(e, [id.E], list)!;
    expect(order(list)).toBe('BDEAC');
    r.undo();
    expect(order(list)).toBe('BDACE');
  });
});

describe('copies keep the setting', () => {
  it('on duplicating a task, which lands right after the original', async () => {
    const { list, id } = await five();
    keep(id.B, id.D);
    const copy = e.duplicate(id.B).id;
    expect(e.task(copy)!.onTop).toBe(true);
    expect(order(list)).toBe('BBDACE');
  });

  it('on moving to another list and duplicating a list', async () => {
    const { list, id } = await five();
    const other = e.createList('M');
    keep(id.C);
    const moved = e.moveTask(id.C, other).id;
    expect(e.task(moved)!.onTop).toBe(true);
    keep(id.D);
    const copy = e.duplicateList(list, 'copy');
    expect(order(copy)).toBe('DABE');
    expect(e.tasks(copy, null)[0].onTop).toBe(true);
  });
});
