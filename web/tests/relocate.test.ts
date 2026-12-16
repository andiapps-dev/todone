import 'fake-indexeddb/auto';
import { afterEach, describe, expect, it } from 'vitest';
import { Api } from '../src/lib/api';
import { Engine } from '../src/lib/engine';
import { MAX_TASK_DEPTH } from '../src/lib/schema';

let n = 0;
const live: Engine[] = [];
async function offline(): Promise<Engine> {
  const api = new Api({ base: 'http://127.0.0.1:1', fetch: () => Promise.reject(new TypeError('offline')) });
  const e = await Engine.open({ api, dbName: `reloc-${process.pid}-${Date.now()}-${n++}`, userId: 'u' });
  live.push(e);
  return e;
}
afterEach(() => {
  for (const e of live.splice(0)) {
    e.stop();
    try {
      e.close();
    } catch {
      /* already closed */
    }
  }
});

/** Party > Day of > At home > (Pies, Napkins);  Party > Before;  Other;  Errands. */
function plan(e: Engine) {
  const list = e.createList('Plans');
  const add = (title: string, parent: string | null = null) => e.addTask(list, title, { parent, index: -1 })!; // appended, so the fixture reads in order
  const party = add('Party');
  const dayOf = add('Day of', party);
  const atHome = add('At home', dayOf);
  const pies = add('Pies', atHome);
  const napkins = add('Napkins', atHome);
  const before = add('Before', party);
  const other = add('Other');
  const errands = add('Errands');
  return { list, party, dayOf, atHome, pies, napkins, before, other, errands };
}
/** Adds tasks under `from` until the branch reaches the nesting limit; returns the one at the bottom. */
function deepen(e: Engine, list: string, from: string): string {
  let id = from;
  while (e.depth(id) < MAX_TASK_DEPTH) id = e.addTask(list, `Level ${e.depth(id) + 1}`, { parent: id, index: -1 })!;
  return id;
}
const titles = (e: Engine, list: string, parent: string | null) => e.tasks(list, parent, 'manual').map((t) => t.title);

describe('putting a task under another', () => {
  it('moves a task, with everything beneath it, under another task, and undoes it', async () => {
    const e = await offline();
    const t = plan(e);
    e.setDue(t.other, '2026-12-01');
    e.setImportant(t.other, true);
    const { id, undo } = e.moveUnder(t.other, t.before);
    expect(titles(e, t.list, null)).toEqual(['Party', 'Errands']);
    expect(titles(e, t.list, t.before)).toEqual(['Other']);
    expect(e.task(id)).toMatchObject({ parentId: t.before, due: '2026-12-01', important: true });
    undo();
    expect(titles(e, t.list, null)).toEqual(['Party', 'Other', 'Errands']);
    expect(titles(e, t.list, t.before)).toEqual([]);
  });

  it('brings the whole branch, and its own reminders', async () => {
    const e = await offline();
    const t = plan(e);
    e.addReminder(t.atHome, '2026-12-23T09:00:00Z');
    const { id } = e.moveUnder(t.dayOf, t.errands);
    expect(titles(e, t.list, id)).toEqual(['At home']);
    const home = e.tasks(t.list, id, 'manual')[0];
    expect(titles(e, t.list, home.id)).toEqual(['Pies', 'Napkins']);
    expect(e.reminderAt(home.id)).toBe('2026-12-23T09:00:00Z');
    expect(titles(e, t.list, t.party)).toEqual(['Before']); // gone from where it was
  });

  it('can bring a task back to the top level', async () => {
    const e = await offline();
    const t = plan(e);
    e.moveUnder(t.atHome, null);
    expect(titles(e, t.list, null)).toEqual(['At home', 'Party', 'Other', 'Errands']); // at the top, like any task added to the top level
    expect(titles(e, t.list, t.dayOf)).toEqual([]);
  });

  it('refuses a place inside itself, where it already is, or too deep', async () => {
    const e = await offline();
    const t = plan(e);
    expect(() => e.moveUnder(t.party, t.pies)).toThrow(/under itself/);
    expect(() => e.moveUnder(t.party, t.party)).toThrow(/under itself/);
    expect(() => e.moveUnder(t.pies, t.atHome)).toThrow(/already/);
    expect(() => e.moveUnder(t.other, null)).toThrow(/already/);
    // Make Party's branch as deep as tasks go: moving Party under Errands would then go one level too far.
    deepen(e, t.list, t.pies);
    expect(() => e.moveUnder(t.party, t.errands)).toThrow(/at most/);
    expect(() => e.moveUnder(t.other, 'nope')).toThrow(/not available/);
  });

  it('offers only the places that work, parents before their children', async () => {
    const e = await offline();
    const t = plan(e);
    // Other has nothing under it, so it fits anywhere that leaves room.
    expect(e.moveUnderTargets(t.other).map((x) => x.title)).toEqual(['Party', 'Day of', 'At home', 'Pies', 'Napkins', 'Before', 'Errands']);
    const bottom = deepen(e, t.list, t.pies); // Party's branch now reaches the limit, and nothing fits under the bottom task
    expect(e.moveUnderTargets(t.other).map((x) => x.id)).not.toContain(bottom);
    // Party's branch is as deep as tasks go: it fits under nothing.
    expect(e.moveUnderTargets(t.party)).toEqual([]);
    // At home is under Day of already, so that is left out, as are itself and its own subtasks.
    expect(e.moveUnderTargets(t.atHome).map((x) => x.title)).toEqual(['Party', 'Before', 'Other', 'Errands']);
  });

  it('is refused on a list that is read-only to this person', async () => {
    const e = await offline();
    expect(() => e.moveUnder('nope', null)).toThrow(/unknown/);
  });
});

describe('duplicating a task', () => {
  it('makes a copy right after it, with its branch, unticked and without reminders', async () => {
    const e = await offline();
    const t = plan(e);
    e.setCompleted(t.pies, true);
    e.setCompleted(t.atHome, true);
    e.addReminder(t.atHome, '2026-12-23T09:00:00Z');
    e.setDue(t.atHome, '2026-12-24');
    const { id, undo } = e.duplicate(t.atHome);
    expect(titles(e, t.list, t.dayOf)).toEqual(['At home', 'At home']);
    expect(e.tasks(t.list, t.dayOf, 'manual')[1].id).toBe(id); // right after the original
    const copy = e.task(id)!;
    expect(copy).toMatchObject({ completed: false, due: '2026-12-24', parentId: t.dayOf });
    expect(e.tasks(t.list, id, 'manual').map((x) => [x.title, x.completed])).toEqual([['Pies', false], ['Napkins', false]]);
    expect(e.reminderAt(id)).toBeNull();
    expect(e.task(t.atHome)!.completed).toBe(true); // the original is untouched
    expect(e.reminderAt(t.atHome)).toBe('2026-12-23T09:00:00Z');
    undo();
    expect(titles(e, t.list, t.dayOf)).toEqual(['At home']);
  });

  it('puts a copy of a top-level task right after it too', async () => {
    const e = await offline();
    const t = plan(e);
    const { id } = e.duplicate(t.party);
    expect(e.tasks(t.list, null, 'manual').map((x) => x.title)).toEqual(['Party', 'Party', 'Other', 'Errands']);
    expect(e.tasks(t.list, null, 'manual')[1].id).toBe(id);
  });

  it('keeps the link, star and repeat', async () => {
    const e = await offline();
    const t = plan(e);
    e.setUrl(t.other, 'https://example.com/a');
    e.setImportant(t.other, true);
    e.setRepeat(t.other, 'monthly', 2, [], '2026-12-01');
    const { id } = e.duplicate(t.other);
    const a = e.task(t.other)!;
    const b = e.task(id)!;
    for (const k of ['title', 'url', 'important', 'repeat', 'repeatEvery', 'due'] as const) expect(b[k], k).toEqual(a[k]);
  });
});

describe('putting something open under a task that was finished', () => {
  const finish = (e: Engine, ids: string[]) => ids.forEach((id) => e.setCompleted(id, true));

  it('reopens the task, and every finished one above it, and undo finishes them again', async () => {
    const e = await offline();
    const t = plan(e);
    finish(e, [t.pies, t.napkins, t.atHome, t.dayOf, t.before, t.party]);
    expect(e.task(t.party)!.completed).toBe(true);
    const { undo } = e.moveUnder(t.other, t.atHome);
    for (const id of [t.atHome, t.dayOf, t.party]) expect(e.task(id)!.completed, e.task(id)!.title).toBe(false);
    expect(e.task(t.pies)!.completed).toBe(true); // what was done stays done
    undo();
    for (const id of [t.atHome, t.dayOf, t.party]) expect(e.task(id)!.completed, e.task(id)!.title).toBe(true);
  });

  it('leaves it finished when what goes under it is finished too', async () => {
    const e = await offline();
    const t = plan(e);
    finish(e, [t.other, t.party, t.before, t.dayOf, t.atHome, t.pies, t.napkins]);
    e.moveUnder(t.other, t.dayOf);
    expect(e.task(t.dayOf)!.completed).toBe(true);
    expect(e.task(t.party)!.completed).toBe(true);
  });

  it('does not touch a parent that is still open, and a copy under a finished one reopens it', async () => {
    const e = await offline();
    const t = plan(e);
    const { id } = e.moveUnder(t.other, t.before);
    expect(e.task(t.party)!.completed).toBe(false);
    finish(e, [id]);
    finish(e, [t.before]);
    e.duplicate(id); // an unticked copy lands beside it, under the finished "Before"
    expect(e.task(t.before)!.completed).toBe(false);
  });
});

// The server carries a task's history over a move by the name the copy gives of the task it was (see store.History).
describe('a move says which task it was', () => {
  const movedFrom = (e: Engine, id: string) => [...(e as unknown as { rows: Map<string, { id: string; fields: Record<string, { value: unknown }> }> }).rows.values()].find((r) => r.id === id)!.fields.moved_from?.value;

  it('for the task and everything under it, between lists and within one', async () => {
    const e = await offline();
    const t = plan(e);
    const nested = e.moveUnder(t.dayOf, t.other);
    expect(movedFrom(e, nested.id)).toBe(t.dayOf);
    expect(e.descendants(nested.id).map((d) => movedFrom(e, d.id)).sort()).toEqual([t.atHome, t.pies, t.napkins].sort());
    const elsewhere = e.createList('Elsewhere');
    const moved = e.moveTask(nested.id, elsewhere);
    expect(movedFrom(e, moved.id)).toBe(nested.id);
  });

  it('but a duplicate is a new task', async () => {
    const e = await offline();
    const t = plan(e);
    const { id } = e.duplicate(t.party);
    expect(movedFrom(e, id)).toBeUndefined();
    expect(e.descendants(id).map((d) => movedFrom(e, d.id)).filter(Boolean)).toEqual([]);
  });
});
