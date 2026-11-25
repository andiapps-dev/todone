import 'fake-indexeddb/auto';
import { afterEach, describe, expect, it } from 'vitest';
import { Api } from '../src/lib/api';
import { Engine } from '../src/lib/engine';
import { before, between, valid } from '../src/lib/fracindex';

let n = 0;
const live: Engine[] = [];
async function offline(): Promise<Engine> {
  const api = new Api({ base: 'http://127.0.0.1:1', fetch: () => Promise.reject(new TypeError('offline')) });
  const e = await Engine.open({ api, dbName: `place-${process.pid}-${Date.now()}-${n++}`, userId: 'u' });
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

const order = (e: Engine, list: string, parent: string | null = null) => e.tasks(list, parent, 'manual').map((t) => t.title);

describe('where a new task goes', () => {
  it('to the top at the top level of a list: newest first', async () => {
    const e = await offline();
    const list = e.createList('L');
    for (const t of ['one', 'two', 'three']) e.addTask(list, t);
    expect(order(e, list)).toEqual(['three', 'two', 'one']);
  });

  it('to the top under a task too, at every level', async () => {
    const e = await offline();
    const list = e.createList('L');
    const party = e.addTask(list, 'Party')!;
    for (const t of ['book', 'invite', 'cook']) e.addTask(list, t, { parent: party });
    expect(order(e, list, party)).toEqual(['cook', 'invite', 'book']);
    const book = e.tasks(list, party, 'manual')[2].id;
    e.addTask(list, 'first', { parent: book });
    e.addTask(list, 'second', { parent: book });
    expect(order(e, list, book)).toEqual(['second', 'first']);
  });

  it('where it is told to go, when it is told', async () => {
    const e = await offline();
    const list = e.createList('L');
    e.addTask(list, 'a', { index: -1 });
    e.addTask(list, 'b', { index: -1 });
    e.addTask(list, 'mid', { index: 1 });
    e.addTask(list, 'end', { index: -1 });
    expect(order(e, list)).toEqual(['a', 'mid', 'b', 'end']);
  });

  it('is the same whatever the list is for, and whether or not the list has anything in it yet', async () => {
    const e = await offline();
    const a = e.createList('empty');
    expect(e.addTask(a, 'first')).not.toBeNull();
    expect(order(e, a)).toEqual(['first']);
    const b = e.createList('with done tasks');
    const x = e.addTask(b, 'x')!;
    e.setCompleted(x, true);
    e.addTask(b, 'y');
    expect(order(e, b)).toEqual(['y', 'x']); // above the finished one, which stays where it was
  });

  it('does not change a sorted list: A to Z and by date do not use the order a task was placed in', async () => {
    const e = await offline();
    const list = e.createList('L');
    for (const t of ['pear', 'apple']) e.addTask(list, t);
    expect(e.tasks(list, null, 'alpha').map((t) => t.title)).toEqual(['apple', 'pear']);
  });
});

describe('adding several at once', () => {
  it('puts the block at the top in the order given, above what was there', async () => {
    const e = await offline();
    const list = e.createList('L');
    e.addTask(list, 'Existing');
    const ids = e.addMany(list, ['Milk', 'Eggs', 'Bread']);
    expect(order(e, list)).toEqual(['Milk', 'Eggs', 'Bread', 'Existing']);
    expect(ids.map((id) => e.task(id)!.title)).toEqual(['Milk', 'Eggs', 'Bread']); // and the ids come back in that order too
  });

  it('puts subtasks on top of the others too, still in the order given', async () => {
    const e = await offline();
    const list = e.createList('L');
    const p = e.addTask(list, 'Trip')!;
    e.addTask(list, 'Already', { parent: p });
    const ids = e.addMany(list, ['Passport', 'Tickets'], { parent: p });
    expect(order(e, list, p)).toEqual(['Passport', 'Tickets', 'Already']);
    expect(ids.map((id) => e.task(id)!.title)).toEqual(['Passport', 'Tickets']);
  });

  it('puts an outline imported under a task on top there, every level in the order written', async () => {
    const e = await offline();
    const list = e.createList('L');
    const p = e.addTask(list, 'Trip')!;
    e.addTask(list, 'Already', { parent: p });
    e.addOutline(list, [
      { title: 'Bags', done: false, children: [{ title: 'Big', done: true, children: [] }, { title: 'Small', done: false, children: [] }] },
      { title: 'Car', done: false, children: [] },
    ], p);
    expect(order(e, list, p)).toEqual(['Bags', 'Car', 'Already']);
    const bags = e.tasks(list, p, 'manual')[0];
    expect(order(e, list, bags.id)).toEqual(['Big', 'Small']);
    expect(e.tasks(list, bags.id, 'manual').map((t) => t.completed)).toEqual([true, false]);
    expect(e.task(bags.id)!.completed).toBe(false); // one of its two is still open
  });

  it('puts an imported outline at the top as a block in its own order, with its subtasks in theirs', async () => {
    const e = await offline();
    const list = e.createList('L');
    e.addTask(list, 'Existing');
    const ids = e.addOutline(list, [
      { title: 'Boxes', done: false, children: [{ title: 'Kitchen', done: false, children: [] }, { title: 'Books', done: false, children: [] }] },
      { title: 'Truck', done: false, children: [] },
    ]);
    expect(order(e, list)).toEqual(['Boxes', 'Truck', 'Existing']);
    const boxes = e.tasks(list, null, 'manual')[0];
    expect(order(e, list, boxes.id)).toEqual(['Kitchen', 'Books']);
    expect(ids).toHaveLength(4);
  });

  it('many at once keep their order and still undo as one', async () => {
    const e = await offline();
    const list = e.createList('L');
    const titles = Array.from({ length: 40 }, (_, i) => `t${i}`);
    const ids = e.addMany(list, titles);
    expect(order(e, list)).toEqual(titles);
    e.deleteMany(ids);
    expect(order(e, list)).toEqual([]);
  });
});

describe('moving and copying', () => {
  it('a task moved to another list arrives at the top there', async () => {
    const e = await offline();
    const a = e.createList('A');
    const b = e.createList('B');
    e.addTask(b, 'already');
    const t = e.addTask(a, 'moving')!;
    e.moveTask(t, b);
    expect(order(e, b)).toEqual(['moving', 'already']);
  });

  it('a task put under another goes to the top of its subtasks; one brought back to the top level goes to the top', async () => {
    const e = await offline();
    const list = e.createList('L');
    const p = e.addTask(list, 'P')!;
    e.addTask(list, 'existing', { parent: p });
    const x = e.addTask(list, 'X')!;
    e.moveUnder(x, p);
    expect(order(e, list, p)).toEqual(['X', 'existing']);
    const moved = e.tasks(list, p, 'manual')[0].id;
    e.moveUnder(moved, null);
    expect(order(e, list)).toEqual(['X', 'P']);
  });

  it('a copy sits right after the original, wherever that is', async () => {
    const e = await offline();
    const list = e.createList('L');
    for (const t of ['a', 'b', 'c']) e.addTask(list, t); // c, b, a
    const b = e.tasks(list, null, 'manual')[1].id;
    e.duplicate(b);
    expect(order(e, list)).toEqual(['c', 'b', 'b', 'a']);
  });
});

describe('order keys for the top of a list', () => {
  const rnd = (seed: number) => () => ((seed = (seed * 1664525 + 1013904223) >>> 0) / 2 ** 32);
  const DIGITS = '0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz';
  const key = (r: () => number): string => {
    let k = '';
    const len = 1 + Math.floor(r() * 6);
    for (let i = 0; i < len; i++) k += DIGITS[Math.floor(r() * 62)];
    while (k.endsWith('0')) k = k.slice(0, -1) || '5';
    return k;
  };

  it('is always a valid key that sorts before the one it was given', () => {
    const r = rnd(7);
    for (let i = 0; i < 3000; i++) {
      const b = key(r);
      const a = before(b);
      expect(valid(a), `${b} -> ${a}`).toBe(true);
      expect(a < b, `${a} < ${b}`).toBe(true);
    }
  });

  it('covers the awkward starts: 0, 1 and a lone digit', () => {
    for (const b of ['1', '01', '0V', '000V', '1z', '2', 'z', 'V']) {
      const a = before(b);
      expect(valid(a)).toBe(true);
      expect(a < b).toBe(true);
    }
  });

  it('can be used again and again on its own result, and the keys keep falling', () => {
    let k = 'V';
    let last = k;
    for (let i = 0; i < 5000; i++) {
      k = before(k);
      expect(valid(k)).toBe(true);
      expect(k < last).toBe(true);
      last = k;
    }
  });

  it('grows far more slowly than halving the room (a character about every 30 additions, not 5)', () => {
    let slow = 'V';
    let halving = 'V';
    for (let i = 0; i < 600; i++) {
      slow = before(slow);
      halving = between('', halving);
    }
    expect(slow.length).toBeLessThan(halving.length / 3);
    expect(slow.length).toBeLessThanOrEqual(25);
  });

  it('refuses a key that is not one', () => {
    expect(() => before('')).toThrow();
    expect(() => before('10')).toThrow(); // keys never end in 0
    expect(() => before('a-b')).toThrow();
  });

  it('a list that only ever gets new tasks at the top keeps working, in order, for hundreds of them', async () => {
    const e = await offline();
    const list = e.createList('L');
    for (let i = 0; i < 300; i++) e.addTask(list, `t${i}`);
    const got = order(e, list);
    expect(got).toEqual(Array.from({ length: 300 }, (_, i) => `t${299 - i}`));
    const longest = Math.max(...e.tasks(list, null, 'manual').map((t) => t.position.length));
    expect(longest).toBeLessThan(30);
  });
});
