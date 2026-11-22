// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { setShowOthersDone } from '../../src/lib/othersdone';
import { boot } from './harness';

vi.setConfig({ testTimeout: 20_000 }); // the first screen test in a file also pays for starting the app

let ui: Awaited<ReturnType<typeof boot>>;
beforeEach(() => {
  run++;
  const tail = String(run).padStart(2, '0');
  ME = `aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaa${tail}`;
  LIST = `11111111-1111-4111-8111-11111111${tail}e1`;
  T = (n: number) => `22222222-2222-4222-8222-22222222${tail}0${n}`;
});
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
});

// The fake browser database outlives a test, so every test gets its own person, list and tasks.
let run = 0;
let ME = '';
let LIST = '';
let T = (n: number): string => `${n}`;
const OLGA = 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa1';
const KIM = 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa2';
const SAM = 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa3';
const OLD = '0000000000001-0000-srv';
let stampN = 1;
const later = () => `00000000000${String(++stampN + 1).padStart(2, '0')}-0000-srv`;

type Done = { by?: string };
/** What the server sends about one task: a title, and whether (and by whom) it was finished. */
const task = (n: number, title: string, done: boolean | Done, stamp = OLD, parent: string | null = null, to?: { who: string; by: string; stamp: string }) => {
  const completed = typeof done === 'boolean' ? done : true;
  const by = typeof done === 'boolean' ? OLGA : (done.by ?? OLGA);
  return {
    type: 'task',
    id: T(n),
    listId: LIST,
    rev: stampN,
    fields: {
      list_id: { value: LIST, stamp: OLD, by: OLGA },
      parent_id: { value: parent, stamp: OLD, by: OLGA },
      title: { value: title, stamp: OLD, by: OLGA },
      position: { value: 'V' + 'abcdefgh'[n], stamp: OLD, by: OLGA },
      ...(completed ? { completed: { value: true, stamp, by } } : {}),
      ...(to ? { assignee: { value: to.who, stamp: to.stamp, by: to.by } } : {}),
    },
  };
};

/** A shared list ("Chores", owned by Olga, with me, Kim and Sam on it) whose server contents the test controls. */
async function shared(initial: ReturnType<typeof task>[]) {
  ui = await boot({ user: { id: ME, username: 'sam', displayName: 'Me' } });
  const person = (userId: string, name: string, role: string) => ({ userId, username: name.toLowerCase(), displayName: name, role });
  let entities = initial;
  let version = 1;
  ui.server.on('/api/sync/pull', () => ({
    json: {
      lists: [{ id: LIST, owner: person(OLGA, 'Olga', 'owner'), role: 'editor', version, members: [person(ME, 'Me', 'editor'), person(KIM, 'Kim', 'editor'), person(SAM, 'Sam', 'editor')] }],
      entities: [{ type: 'list', id: LIST, listId: LIST, fields: { name: { value: 'Chores', stamp: OLD, by: OLGA } }, rev: 1 }, ...entities],
      removed: [],
    },
  }));
  const arrives = async (next: ReturnType<typeof task>[]) => {
    entities = next;
    version++;
    await ui.app.engine!.sync();
    await ui.settle();
  };
  await ui.app.engine!.sync();
  await ui.settle();
  const firstToast = toast(); // what the very first fetch of the list said (it must be nothing)
  ui.app.dismissToast();
  return { arrives, e: ui.app.engine!, firstToast };
}
const toast = () => (ui.$('.toast')?.textContent ?? '').trim();

describe('when someone else finishes a task on a shared list', () => {
  it('says who, what and where', async () => {
    const s = await shared([task(1, 'Dishes', false), task(2, 'Bins', false)]);
    await s.arrives([task(1, 'Dishes', { by: KIM }, later()), task(2, 'Bins', false)]);
    expect(toast()).toBe('Kim finished “Dishes” in Chores');
  });

  it('turns several at once into one message', async () => {
    const s = await shared([task(1, 'Dishes', false), task(2, 'Bins', false), task(3, 'Laundry', false)]);
    await s.arrives([task(1, 'Dishes', { by: KIM }, later()), task(2, 'Bins', { by: KIM }, later()), task(3, 'Laundry', { by: KIM }, later())]);
    expect(toast()).toBe('Kim finished 3 tasks in Chores');
  });

  it('names two people', async () => {
    const s = await shared([task(1, 'Dishes', false), task(2, 'Bins', false)]);
    await s.arrives([task(1, 'Dishes', { by: KIM }, later()), task(2, 'Bins', { by: SAM }, later())]);
    expect(toast()).toBe('Kim and Sam finished 2 tasks in Chores');
  });

  it('counts a finished parent and its subtasks as the tasks they are', async () => {
    const s = await shared([task(1, 'Party', false), task(2, 'Cake', false, OLD, T(1))]);
    await s.arrives([task(1, 'Party', { by: KIM }, later()), task(2, 'Cake', { by: KIM }, later(), T(1))]);
    expect(toast()).toBe('Kim finished 2 tasks in Chores');
  });

  it('has no Undo, since it is not something you did', async () => {
    const s = await shared([task(1, 'Dishes', false)]);
    await s.arrives([task(1, 'Dishes', { by: KIM }, later())]);
    expect(ui.$('.toast button')).toBeNull();
  });
});

describe('and when it should stay quiet', () => {
  it('says nothing the first time a list arrives, even if tasks in it are already done', async () => {
    const s = await shared([task(1, 'Dishes', { by: KIM }, OLD), task(2, 'Bins', false)]);
    expect(s.firstToast).toBe('');
    expect(s.e.task(T(1))!.completed).toBe(true);
  });

  it('says nothing about my own edits coming back from the server', async () => {
    const s = await shared([task(1, 'Dishes', false)]);
    await s.arrives([task(1, 'Dishes', { by: ME }, later())]);
    expect(toast()).toBe('');
  });

  it('says nothing about a change the server made on its own, with no author (such as the repair of finished parents)', async () => {
    const s = await shared([task(1, 'Dishes', false), task(2, 'Party', false)]);
    const repaired = task(2, 'Party', { by: KIM }, later());
    delete (repaired.fields as Record<string, { by?: string }>).completed.by; // the server's own change carries no author
    await s.arrives([task(1, 'Dishes', false), repaired]);
    expect(s.e.task(T(2))!.completed).toBe(true); // it did arrive...
    expect(toast()).toBe(''); // ...without telling anyone someone finished it
  });

  it('says nothing for a task that was already finished, or that is unticked', async () => {
    const s = await shared([task(1, 'Dishes', { by: OLGA }, OLD), task(2, 'Bins', false)]);
    await s.arrives([task(1, 'Dishes', { by: KIM }, later()), task(2, 'Bins', false)]); // a later tick of a done task
    expect(toast()).toBe('');
  });

  it('says nothing when this device has turned it off', async () => {
    const s = await shared([task(1, 'Dishes', false)]);
    setShowOthersDone(false);
    await s.arrives([task(1, 'Dishes', { by: KIM }, later())]);
    expect(toast()).toBe('');
  });

  it('does not replace a message that offers Undo', async () => {
    const s = await shared([task(1, 'Dishes', false), task(2, 'Bins', false)]);
    ui.app.say('Deleted “Eggs”', () => {});
    await s.arrives([task(1, 'Dishes', { by: KIM }, later()), task(2, 'Bins', false)]);
    expect(toast()).toContain('Deleted “Eggs”');
  });

  it('does nothing for a task that was never there before (it arrives already finished)', async () => {
    const s = await shared([task(1, 'Dishes', false)]);
    await s.arrives([task(1, 'Dishes', false), task(2, 'Brand new', { by: KIM }, later())]);
    expect(toast()).toBe('');
  });
});

describe('the switch on the Notifications screen', () => {
  it('turns the message off and on for this device', async () => {
    ui = await boot({ hash: '#/notifications' });
    const box = () => ui.$$<HTMLInputElement>('section[aria-label="Notification preferences"] input[type="checkbox"]').at(-1)!;
    expect(box().checked).toBe(true);
    box().checked = false;
    box().dispatchEvent(new Event('change', { bubbles: true }));
    await ui.settle();
    expect(localStorage.getItem('todone.othersDoneToast')).toBe('off');
    box().checked = true;
    box().dispatchEvent(new Event('change', { bubbles: true }));
    await ui.settle();
    expect(localStorage.getItem('todone.othersDoneToast')).toBeNull();
  });
});

describe('when someone gives me a task on a shared list', () => {
  const give = (n: number, title: string, who: string, by: string) => task(n, title, false, OLD, null, { who, by, stamp: later() });

  it('says who gave it to me, what and where', async () => {
    const s = await shared([task(1, 'Dishes', false)]);
    await s.arrives([give(1, 'Dishes', ME, KIM)]);
    expect(toast()).toBe('Kim gave you “Dishes” in Chores');
  });

  it('says so for a brand new task that arrives with me on it', async () => {
    const s = await shared([task(1, 'Dishes', false)]);
    await s.arrives([task(1, 'Dishes', false), give(2, 'Bins', ME, SAM)]);
    expect(toast()).toBe('Sam gave you “Bins” in Chores');
  });

  it('turns several into one message', async () => {
    const s = await shared([task(1, 'A', false), task(2, 'B', false), task(3, 'C', false)]);
    await s.arrives([give(1, 'A', ME, KIM), give(2, 'B', ME, KIM), give(3, 'C', ME, KIM)]);
    expect(toast()).toBe('Kim gave you 3 tasks in Chores');
  });

  it('stays quiet for tasks given to someone else, to nobody, or to me by me', async () => {
    const s = await shared([task(1, 'A', false), task(2, 'B', false), task(3, 'C', false)]);
    await s.arrives([give(1, 'A', SAM, KIM), task(2, 'B', false), give(3, 'C', ME, ME)]);
    expect(toast()).toBe('');
  });

  it('stays quiet the first time a list arrives, even with tasks already on me', async () => {
    const s = await shared([give(1, 'Dishes', ME, KIM), task(2, 'Bins', false)]);
    expect(s.firstToast).toBe('');
  });

  it('does not say it again when it is already mine', async () => {
    const s = await shared([give(1, 'Dishes', ME, KIM)]);
    await s.arrives([give(1, 'Dishes', ME, SAM)]); // still mine: someone else re-assigned it to me, but it was mine already
    expect(toast()).toBe('');
  });

  it('stays quiet when this device has it switched off', async () => {
    const s = await shared([task(1, 'Dishes', false)]);
    setShowOthersDone(false);
    await s.arrives([give(1, 'Dishes', ME, KIM)]);
    expect(toast()).toBe('');
  });

  it('does not replace a message that offers Undo', async () => {
    const s = await shared([task(1, 'Dishes', false)]);
    ui.app.say('Deleted “Eggs”', () => {});
    await s.arrives([give(1, 'Dishes', ME, KIM)]);
    expect(toast()).toContain('Deleted “Eggs”');
  });
});
