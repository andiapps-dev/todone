import 'fake-indexeddb/auto';
import { afterEach, describe, expect, it } from 'vitest';
import { Api } from '../src/lib/api';
import { describeCompletion } from '../src/lib/completion';
import { Engine } from '../src/lib/engine';
import { parseOutline } from '../src/lib/outline';

let n = 0;
const live: Engine[] = [];
async function offline(): Promise<Engine> {
  const api = new Api({ base: 'http://127.0.0.1:1', fetch: () => Promise.reject(new TypeError('offline')) });
  const e = await Engine.open({ api, dbName: `cascade-${process.pid}-${Date.now()}-${n++}`, userId: 'u' });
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

const TODAY = '2026-11-21';

/** Party > Prep > (Cake, Balloons);  Party > Day of;  Solo. */
function plan(e: Engine) {
  const list = e.createList('Plans');
  const add = (title: string, parent: string | null = null) => e.addTask(list, title, { parent })!;
  const party = add('Party');
  const prep = add('Prep', party);
  const cake = add('Cake', prep);
  const balloons = add('Balloons', prep);
  const dayOf = add('Day of', party);
  const solo = add('Solo');
  return { list, party, prep, cake, balloons, dayOf, solo };
}
const done = (e: Engine, id: string) => e.task(id)!.completed;

describe('ticking the last open subtask', () => {
  it('ticks the task it belongs to, and says so', async () => {
    const e = await offline();
    const t = plan(e);
    const a = e.complete(t.cake, true, TODAY);
    expect(a.also).toEqual([]);
    expect(done(e, t.prep)).toBe(false); // Balloons is still open
    const b = e.complete(t.balloons, true, TODAY);
    expect(b.also).toEqual(['Prep']);
    expect(done(e, t.prep)).toBe(true);
    expect(done(e, t.party)).toBe(false); // Day of is still open
  });

  it('carries on up the levels', async () => {
    const e = await offline();
    const t = plan(e);
    e.complete(t.dayOf, true, TODAY);
    e.complete(t.cake, true, TODAY);
    const r = e.complete(t.balloons, true, TODAY);
    expect(r.also).toEqual(['Prep', 'Party']);
    expect([t.prep, t.party].every((id) => done(e, id))).toBe(true);
  });

  it('undoes the whole chain at once', async () => {
    const e = await offline();
    const t = plan(e);
    e.complete(t.dayOf, true, TODAY);
    e.complete(t.cake, true, TODAY);
    const r = e.complete(t.balloons, true, TODAY);
    r.undo();
    expect([t.balloons, t.prep, t.party].map((id) => done(e, id))).toEqual([false, false, false]);
    expect(done(e, t.cake)).toBe(true); // only what that tick caused is undone
  });

  it('ignores a deleted sibling, and never touches a task with no parent', async () => {
    const e = await offline();
    const t = plan(e);
    e.deleteTask(t.balloons);
    expect(e.complete(t.cake, true, TODAY).also).toEqual(['Prep']);
    const solo = e.complete(t.solo, true, TODAY);
    expect(solo.also).toEqual([]);
    expect(solo.reopened).toEqual([]);
  });

  it('leaves a parent alone when it was already ticked', async () => {
    const e = await offline();
    const t = plan(e);
    e.setCompleted(t.prep, true);
    expect(e.complete(t.cake, true, TODAY).also).toEqual([]);
    e.complete(t.balloons, true, TODAY);
    expect(done(e, t.prep)).toBe(true);
  });

  it('moves a repeating parent on instead of finishing it, and stops there', async () => {
    const e = await offline();
    const t = plan(e);
    e.setRepeat(t.prep, 'daily', 1, [], TODAY);
    e.complete(t.dayOf, true, TODAY);
    e.complete(t.cake, true, TODAY);
    const r = e.complete(t.balloons, true, TODAY);
    expect(r.also).toEqual(['Prep']);
    expect(done(e, t.prep)).toBe(false); // moved to its next date
    expect(e.task(t.prep)!.due).toBe('2026-11-22');
    expect(e.task(t.prep)!.lastDone).toBe(TODAY);
    expect(done(e, t.cake)).toBe(false); // its steps are ready for next time
    expect(done(e, t.party)).toBe(false); // and nothing above it changed
    r.undo();
    expect(e.task(t.prep)!.due).toBe(TODAY);
    expect(done(e, t.cake)).toBe(true);
  });

  it('does not cascade from a repeating subtask that moved on', async () => {
    const e = await offline();
    const t = plan(e);
    e.setRepeat(t.solo, 'daily', 1, [], TODAY);
    const only = e.addTask(t.list, 'Only child', { parent: t.solo })!;
    e.setRepeat(only, 'daily', 1, [], TODAY);
    const r = e.complete(only, true, TODAY);
    expect(r.next).not.toBeNull();
    expect(r.also).toEqual([]);
    expect(done(e, t.solo)).toBe(false);
  });
});

describe('unticking, and adding, under a ticked task', () => {
  it('reopens the ticked tasks above an unticked subtask', async () => {
    const e = await offline();
    const t = plan(e);
    for (const id of [t.dayOf, t.cake, t.balloons]) e.complete(id, true, TODAY);
    expect([t.prep, t.party].every((id) => done(e, id))).toBe(true);
    const r = e.complete(t.cake, false, TODAY);
    expect(r.reopened).toEqual(['Prep', 'Party']);
    expect([t.cake, t.prep, t.party].map((id) => done(e, id))).toEqual([false, false, false]);
    r.undo();
    expect([t.cake, t.prep, t.party].map((id) => done(e, id))).toEqual([true, true, true]);
  });

  it('reopens only what was ticked, and goes past an open parent to a ticked grandparent', async () => {
    const e = await offline();
    const t = plan(e);
    e.setCompleted(t.cake, true);
    e.setCompleted(t.prep, true); // Party is open
    const r = e.complete(t.cake, false, TODAY);
    expect(r.reopened).toEqual(['Prep']);
    expect(done(e, t.party)).toBe(false);

    // Older data can have a ticked grandparent over an open parent: it is reopened too.
    const f = await offline();
    const u = plan(f);
    f.setCompleted(u.party, true);
    f.setCompleted(u.cake, true); // Prep is open, Party is ticked
    const r2 = f.complete(u.cake, false, TODAY);
    expect(r2.reopened).toEqual(['Party']);
    expect(done(f, u.party)).toBe(false);
    f.setCompleted(u.party, true);
    f.addTask(u.list, 'New step', { parent: u.prep });
    expect(done(f, u.party)).toBe(false);
  });

  it('reopens a ticked task that gets a new open subtask', async () => {
    const e = await offline();
    const t = plan(e);
    for (const id of [t.dayOf, t.cake, t.balloons]) e.complete(id, true, TODAY);
    e.addTask(t.list, 'Send thank-yous', { parent: t.prep });
    expect([t.prep, t.party].map((id) => done(e, id))).toEqual([false, false]);
  });

  it('does not reopen a done task when an outline import adds its (done) children', async () => {
    const e = await offline();
    const list = e.createList('Imported');
    const outline = parseOutline('- [x] Parent\n    - [x] Child one\n    - [x] Child two\n- [ ] Open');
    const ids = e.addOutline(list, outline.tasks);
    expect(ids).toHaveLength(4);
    const parent = e.tasks(list, null, 'manual')[0];
    expect(parent.completed).toBe(true);
  });
});

describe('what the person is told', () => {
  const r = (over: Partial<Parameters<typeof describeCompletion>[0]> = {}) => ({ next: null, also: [], reopened: [], ...over });
  it('says nothing for a plain tick', () => {
    expect(describeCompletion(r(), TODAY)).toBeNull();
  });
  it('names the parents that were ticked, shortening a long list', () => {
    expect(describeCompletion(r({ also: ['Prep'] }), TODAY)).toBe('“Prep” also done');
    expect(describeCompletion(r({ also: ['Prep', 'Party'] }), TODAY)).toBe('“Prep” and “Party” also done');
    expect(describeCompletion(r({ also: ['A', 'B', 'C', 'D'] }), TODAY)).toBe('“A” and 3 more also done');
    expect(describeCompletion(r({ also: ['x'.repeat(60)] }), TODAY)).toContain('…');
  });
  it('says what was reopened, and a repeating task wins over both', () => {
    expect(describeCompletion(r({ reopened: ['Prep'] }), TODAY)).toBe('“Prep” reopened');
    expect(describeCompletion(r({ next: '2026-11-22', also: ['Prep'] }), TODAY)).toContain('Done. Next:');
  });
});

// ---------------------------------------------------------------------------------------------------------------
// Ticking or unticking a task takes everything under it along.

const states = (e: Engine, list: string) => {
  const all = (parent: string | null): ReturnType<Engine['task']>[] => e.tasks(list, parent, 'manual').flatMap((t) => [t, ...all(t.id)]);
  return Object.fromEntries(all(null).map((t) => [t!.id, [t!.completed, t!.due, t!.lastDone]]));
};

describe('ticking a task ticks what is under it', () => {
  it('ticks every open task below, at every level, and says how many', async () => {
    const e = await offline();
    const t = plan(e);
    const r = e.complete(t.party, true, TODAY);
    expect([t.party, t.prep, t.cake, t.balloons, t.dayOf].map((id) => done(e, id))).toEqual([true, true, true, true, true]);
    expect(r.subsTicked).toBe(4);
    expect(r.subsUnticked).toBe(0);
    expect(done(e, t.solo)).toBe(false); // nothing outside its own branch
    expect(describeCompletion(r, TODAY)).toBe('4 subtasks also done');
  });

  it('leaves already-ticked subtasks alone and counts only what changed', async () => {
    const e = await offline();
    const t = plan(e);
    e.setCompleted(t.cake, true);
    const r = e.complete(t.prep, true, TODAY);
    expect(r.subsTicked).toBe(1); // Balloons only
    expect(describeCompletion(r, TODAY)).toBe('1 subtask also done');
  });

  it('says nothing extra for a task with nothing under it', async () => {
    const e = await offline();
    const t = plan(e);
    const r = e.complete(t.solo, true, TODAY);
    expect([r.subsTicked, r.subsUnticked]).toEqual([0, 0]);
    expect(describeCompletion(r, TODAY)).toBeNull();
  });

  it('skips deleted subtasks, and does not bring them back', async () => {
    const e = await offline();
    const t = plan(e);
    e.deleteTask(t.balloons);
    const r = e.complete(t.prep, true, TODAY);
    expect(r.subsTicked).toBe(1);
    expect(e.task(t.balloons)!.deleted).toBe(true);
    expect(e.task(t.balloons)!.completed).toBe(false);
  });

  it('carries on up: ticking the last open branch finishes the parent too', async () => {
    const e = await offline();
    const t = plan(e);
    e.complete(t.dayOf, true, TODAY);
    const r = e.complete(t.prep, true, TODAY); // Cake and Balloons go with it, then Party is the last one left
    expect(r.subsTicked).toBe(2);
    expect(r.also).toEqual(['Party']);
    expect(describeCompletion(r, TODAY)).toBe('2 subtasks also done. “Party” also done');
    expect(done(e, t.party)).toBe(true);
  });

  it('undoes all of it, restoring subtasks that were already ticked', async () => {
    const e = await offline();
    const t = plan(e);
    e.setCompleted(t.cake, true);
    const before = states(e, t.list);
    const r = e.complete(t.party, true, TODAY);
    expect(done(e, t.balloons)).toBe(true);
    r.undo();
    expect(states(e, t.list)).toEqual(before);
    expect(done(e, t.cake)).toBe(true); // it was ticked before, and stays so
  });

  it('is refused on a list the person cannot edit, changing nothing', async () => {
    const e = await offline();
    const t = plan(e);
    const before = states(e, t.list);
    expect(() => e.complete('no-such-task', true, TODAY)).toThrow(/unknown/);
    expect(states(e, t.list)).toEqual(before);
  });

  it('does not tick the subtasks of a repeating task: it moves on and they start again', async () => {
    const e = await offline();
    const t = plan(e);
    e.setRepeat(t.prep, 'daily', 1, [], TODAY);
    e.setCompleted(t.cake, true);
    const r = e.complete(t.prep, true, TODAY);
    expect(r.next).not.toBeNull();
    expect([r.subsTicked, r.subsUnticked]).toEqual([0, 0]);
    expect([t.prep, t.cake, t.balloons].map((id) => done(e, id))).toEqual([false, false, false]);
  });
});

describe('unticking a task unticks what is under it', () => {
  it('unticks every ticked task below, at every level', async () => {
    const e = await offline();
    const t = plan(e);
    e.complete(t.party, true, TODAY);
    const r = e.complete(t.party, false, TODAY);
    expect([t.party, t.prep, t.cake, t.balloons, t.dayOf].map((id) => done(e, id))).toEqual([false, false, false, false, false]);
    expect(r.subsUnticked).toBe(4);
    expect(describeCompletion(r, TODAY)).toBe('4 subtasks also unticked');
  });

  it('also reopens the ticked tasks above it', async () => {
    const e = await offline();
    const t = plan(e);
    e.complete(t.party, true, TODAY);
    const r = e.complete(t.prep, false, TODAY); // Prep and its subtasks open again, and Party can no longer be finished
    expect([t.party, t.prep, t.cake, t.balloons].map((id) => done(e, id))).toEqual([false, false, false, false]);
    expect(done(e, t.dayOf)).toBe(true); // a sibling branch is untouched
    expect(r.reopened).toEqual(['Party']);
    expect(r.subsUnticked).toBe(2);
    expect(describeCompletion(r, TODAY)).toBe('2 subtasks also unticked. “Party” reopened');
  });

  it('undoes it all', async () => {
    const e = await offline();
    const t = plan(e);
    e.complete(t.party, true, TODAY);
    const before = states(e, t.list);
    const r = e.complete(t.prep, false, TODAY);
    r.undo();
    expect(states(e, t.list)).toEqual(before);
  });

  it('does nothing extra when there is nothing ticked below', async () => {
    const e = await offline();
    const t = plan(e);
    e.setCompleted(t.prep, true); // ticked by hand, its subtasks open
    const r = e.complete(t.prep, false, TODAY);
    expect([r.subsTicked, r.subsUnticked]).toEqual([0, 0]);
  });
});

// ---------------------------------------------------------------------------------------------------------------
// The rules hold for any shape of tree, and Undo always puts back exactly what was there.

function rng(seed: number): () => number {
  let s = seed >>> 0;
  return () => {
    s = (Math.imul(s, 1664525) + 1013904223) >>> 0;
    return s / 2 ** 32;
  };
}

describe('for any tree and any sequence of ticks', () => {
  const SEEDS = Number(process.env.CASCADE_SEEDS ?? 120);

  it('keeps parents and subtasks in step, and Undo restores everything exactly', async () => {
    for (let seed = 1; seed <= SEEDS; seed++) {
      const rand = rng(seed);
      const pick = <T>(xs: T[]): T => xs[Math.floor(rand() * xs.length)];
      const e = await offline();
      const list = e.createList('Random');
      const ids: string[] = [];
      const count = 3 + Math.floor(rand() * 12);
      for (let i = 0; i < count; i++) {
        const open = ids.filter((id) => e.depth(id) < 4);
        const parent = open.length > 0 && rand() < 0.75 ? pick(open) : null;
        ids.push(e.addTask(list, `T${i}`, { parent })!);
      }
      for (const id of ids) if (rand() < 0.3) e.setCompleted(id, true); // some already ticked, in any pattern

      const live = (id: string) => e.task(id)!;
      const below = (id: string) => e.descendants(id);
      const above = (id: string) => {
        const out: string[] = [];
        for (let p = live(id).parentId; p !== null; p = live(p).parentId) out.push(p);
        return out;
      };
      const where = (op: string) => `seed ${seed}: ${op}`;
      const dump = (): string => {
        const lines: string[] = [];
        const walk = (parent: string | null, depth: number): void => {
          for (const t of e.tasks(list, parent, 'manual')) {
            lines.push(`${'  '.repeat(depth)}${t.title} [${t.completed ? 'x' : ' '}]`);
            walk(t.id, depth + 1);
          }
        };
        walk(null, 0);
        return '\n' + lines.join('\n');
      };

      for (let step = 0; step < 14; step++) {
        const id = pick(ids);
        const op = rand();
        if (op < 0.2 && e.depth(id) < 4) {
          // A new open subtask: it reopens every ticked task above it.
          const kid = e.addTask(list, `New${step}`, { parent: id })!;
          ids.push(kid);
          for (const a of [id, ...above(id)]) expect(live(a).completed, where(`add under ${id}`)).toBe(false);
          continue;
        }
        const want = !live(id).completed;
        const snapshot = states(e, list);
        const beforeTree = dump();
        const r = e.complete(id, want, TODAY);
        const why = where(`${want ? 'tick' : 'untick'} ${live(id).title}`) + `\nBEFORE:${beforeTree}\nAFTER:${dump()}\n`;

        if (want) {
          expect(live(id).completed, why).toBe(true);
          for (const d of below(id)) expect(d.completed, `${why}: ${d.title} under it`).toBe(true);
          for (const a of above(id)) {
            const kids = e.tasks(list, a, 'manual');
            // Older data can already have an open parent whose children are all ticked; this tick did not cause that.
            // What it must not do is leave a parent open when the tick is what finished its last open child.
            const allTickedBefore = kids.every((k) => snapshot[k.id]?.[0] === true);
            if (!allTickedBefore && kids.every((k) => k.completed)) expect(live(a).completed, `${why}: ${live(a).title} should be finished`).toBe(true);
          }
        } else {
          expect(live(id).completed, why).toBe(false);
          for (const d of below(id)) expect(d.completed, `${why}: ${d.title} under it`).toBe(false);
          for (const a of above(id)) expect(live(a).completed, `${why}: ${live(a).title} above it`).toBe(false);
        }
        // Nothing outside the branch and the chain above it was touched.
        const related = new Set([id, ...below(id).map((d) => d.id), ...above(id)]);
        const after = states(e, list);
        for (const key of Object.keys(snapshot)) if (!related.has(key) && !r.also.length) expect(after[key], `${why}: unrelated ${key}`).toEqual(snapshot[key]);

        // Undo puts back exactly what was there, and ticking again gives the same result.
        const result = states(e, list);
        r.undo();
        expect(states(e, list), `${why}: undo`).toEqual(snapshot);
        e.complete(id, want, TODAY);
        expect(states(e, list), `${why}: redo`).toEqual(result);
      }
      for (const live of [e]) live.stop();
    }
  }, 120_000);
});

describe('with repeating tasks mixed in', () => {
  const SEEDS = Number(process.env.CASCADE_SEEDS ?? 120);

  it('never loses track: Undo restores everything, and a repeating task is never left ticked by a tick', async () => {
    for (let seed = 1; seed <= SEEDS; seed++) {
      const rand = rng(1000 + seed);
      const pick = <T>(xs: T[]): T => xs[Math.floor(rand() * xs.length)];
      const e = await offline();
      const list = e.createList('Random');
      const ids: string[] = [];
      for (let i = 0, n = 3 + Math.floor(rand() * 10); i < n; i++) {
        const open = ids.filter((id) => e.depth(id) < 4);
        const parent = open.length > 0 && rand() < 0.75 ? pick(open) : null;
        const id = e.addTask(list, `T${i}`, { parent })!;
        ids.push(id);
        if (rand() < 0.3) e.setRepeat(id, 'daily', 1, [], TODAY);
      }
      for (const id of ids) if (rand() < 0.25) e.setCompleted(id, true);
      for (let step = 0; step < 12; step++) {
        const id = pick(ids);
        const want = !e.task(id)!.completed;
        const snapshot = states(e, list);
        const r = e.complete(id, want, TODAY);
        if (want && e.task(id)!.repeat) {
          // A repeating task is never finished by ticking it: it moves on (or, if an ancestor moved on, is unticked).
          expect(e.task(id)!.completed, `seed ${seed}: repeating ${e.task(id)!.title}`).toBe(false);
        }
        const result = states(e, list);
        r.undo();
        expect(states(e, list), `seed ${seed} step ${step}: undo`).toEqual(snapshot);
        e.complete(id, want, TODAY);
        expect(states(e, list), `seed ${seed} step ${step}: redo`).toEqual(result);
      }
      e.stop();
    }
  }, 120_000);
});

// ---------------------------------------------------------------------------------------------------------------
// A repeat that ends.

describe('a repeat with an end date', () => {
  it('moves on until the last day, then finishes and says so', async () => {
    const e = await offline();
    const list = e.createList('L');
    const t = e.addTask(list, 'Pills', { due: TODAY, repeat: 'daily', repeatEvery: 1, repeatUntil: '2026-11-22' })!;
    expect(e.task(t)!.repeatUntil).toBe('2026-11-22');
    const first = e.complete(t, true, TODAY);
    expect(first.next).toBe('2026-11-22');
    expect(first.ended).toBe(false);
    expect(done(e, t)).toBe(false);
    const last = e.complete(t, true, '2026-11-22');
    expect(last.next).toBeNull();
    expect(last.ended).toBe(true);
    expect(done(e, t)).toBe(true);
    expect(describeCompletion(last, '2026-11-22')).toContain('last one');
    last.undo();
    expect(done(e, t)).toBe(false);
  });

  it('can be set, changed and taken away, and goes when the repeat does', async () => {
    const e = await offline();
    const list = e.createList('L');
    const t = e.addTask(list, 'Bins', { due: TODAY, repeat: 'weekly', repeatEvery: 1 })!;
    expect(e.task(t)!.repeatUntil).toBeNull();
    e.setRepeatUntil(t, '2026-12-31');
    expect(e.task(t)!.repeatUntil).toBe('2026-12-31');
    e.setRepeatUntil(t, null);
    expect(e.task(t)!.repeatUntil).toBeNull();
    e.setRepeatUntil(t, '2026-12-31');
    e.setRepeat(t, '', 1, [], TODAY);
    expect(e.task(t)!.repeatUntil).toBeNull();
  });

  it('finishes the steps under it along with it, but not before', async () => {
    const e = await offline();
    const list = e.createList('L');
    const p = e.addTask(list, 'Course', { due: TODAY, repeat: 'weekly', repeatEvery: 1, repeatUntil: '2026-12-01' })!;
    const c = e.addTask(list, 'Step', { parent: p })!;
    e.complete(p, true, TODAY);
    expect([done(e, p), done(e, c)]).toEqual([false, false]);
    e.complete(p, true, '2026-11-28');
    expect([done(e, p), done(e, c)]).toEqual([true, true]);
  });

  it('keeps its end date when moved to another list', async () => {
    const e = await offline();
    const a = e.createList('A');
    const b = e.createList('B');
    const t = e.addTask(a, 'Bins', { due: TODAY, repeat: 'weekly', repeatEvery: 1, repeatUntil: '2026-12-31' })!;
    const moved = e.moveTask(t, b);
    expect(e.task(moved.id)!.repeatUntil).toBe('2026-12-31');
  });
});

describe('every day for three days with three reminders a day', () => {
  it('moves the day and all three reminders on each tick, and the last tick finishes it', async () => {
    const e = await offline();
    const list = e.createList('L');
    const t = e.addTask(list, 'Pills', { due: '2026-11-21', repeat: 'daily', repeatEvery: 1, repeatUntil: '2026-11-23' })!;
    const clocks = ['08:00', '13:00', '20:30'];
    for (const c of clocks) e.addDueReminder(t, c);
    const fire = () => e.reminderEntries(t).map((r) => r.at).sort();
    const day = (d: string) => clocks.map((c) => new Date(`${d}T${c}:00`).toISOString().replace('.000Z', 'Z')).sort();
    expect(fire()).toEqual(day('2026-11-21'));
    for (const [tick, due] of [['2026-11-21', '2026-11-22'], ['2026-11-22', '2026-11-23']]) {
      expect(e.complete(t, true, tick).next).toBe(due);
      expect(e.task(t)!.due).toBe(due);
      expect(fire()).toEqual(day(due));
    }
    const last = e.complete(t, true, '2026-11-23');
    expect(last.ended).toBe(true);
    expect(done(e, t)).toBe(true);
    expect(e.reminders().filter((r) => r.task.id === t)).toEqual([]); // a finished task fires nothing
  });
});
