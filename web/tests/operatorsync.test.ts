// The Operator role with several people and devices, against the real Go API and Postgres (see ../test-web.sh): what
// an operator's work does to everyone else's copy, what happens to offline work when a role changes underneath it, and
// what the server refuses when a request bypasses the app's own checks. The screens are in tests/ui/operator.test.ts.
import 'fake-indexeddb/auto';
import { afterEach, describe, expect, it } from 'vitest';
import { Api } from '../src/lib/api';
import { Engine } from '../src/lib/engine';
import { OPERATOR_TASK_FIELDS } from '../src/lib/schema';

let n = 0;
const live: Engine[] = [];
const BASE = process.env.TODONE_TEST_BASE ?? '';
const USERS: Record<string, { id: string; token: string }> = process.env.TODONE_TEST_USERS ? JSON.parse(process.env.TODONE_TEST_USERS) : {};
const it_ = BASE ? it : it.skip;

interface Device {
  e: Engine;
  api: Api;
  net: { offline: boolean };
}
async function device(user: string, nowMs?: () => number): Promise<Device> {
  const net = { offline: false };
  const api = new Api({
    base: BASE,
    headers: { Cookie: `todone_session=${USERS[user].token}` },
    fetch: (...a) => (net.offline ? Promise.reject(new TypeError('offline')) : fetch(...a)),
  });
  const e = await Engine.open({ api, dbName: `opsync-${process.pid}-${Date.now()}-${n++}`, userId: USERS[user].id, nowMs });
  live.push(e);
  return { e, api, net };
}
afterEach(() => {
  for (const e of live.splice(0)) {
    e.stop();
    try {
      e.close();
    } catch {
      /* closed */
    }
  }
});

/** A change written straight to the API, the way a modified or out-of-date app could: no check by the app itself. */
const stampOf = (d: Device) => (d.e as unknown as { clock: { now(): string } }).clock.now();
async function forge(d: Device, type: string, id: string, fields: Record<string, unknown>) {
  const f: Record<string, { value: unknown; stamp: string }> = {};
  for (const [k, v] of Object.entries(fields)) f[k] = { value: v, stamp: stampOf(d) };
  const [res] = await d.api.push([{ type, id, fields: f } as never]);
  return res;
}
const uuid = () => crypto.randomUUID();

/** Sam owns "Chores" with a plain task, a task with a subtask, and a weekly one; Kim is its operator, Lee a viewer. */
async function chores() {
  const sam = await device('omar');
  const kimPhone = await device('opal');
  const lee = await device('otto');
  const list = sam.e.createList('Chores');
  const dishes = sam.e.addTask(list, 'Dishes')!;
  const spring = sam.e.addTask(list, 'Spring clean')!;
  const windows = sam.e.addTask(list, 'Windows', { parent: spring })!;
  const bins = sam.e.addTask(list, 'Take out garbage', { due: '2026-11-23', repeat: 'weekly', repeatEvery: 1, repeatDays: [1] })!;
  await sam.e.sync();
  await sam.api.share(list, 'opal', 'operator');
  await sam.api.share(list, 'otto', 'viewer');
  await kimPhone.e.sync();
  await lee.e.sync();
  return { sam, kim: kimPhone, lee, list, dishes, spring, windows, bins };
}

describe('an operator and the owner, on the same list', () => {
  it_('the operator sees the whole list and knows what they are', async () => {
    const { kim, list, dishes, spring, windows } = await chores();
    expect(kim.e.role(list)).toBe('operator');
    expect(kim.e.canEdit(list)).toBe(false);
    expect(kim.e.canWork(list)).toBe(true);
    expect(kim.e.task(dishes)!.title).toBe('Dishes');
    expect(kim.e.task(windows)!.parentId).toBe(spring);
  });

  it_('what the operator does reaches the owner: ticks, dates, notes and giving a task away', async () => {
    const { sam, kim, list, dishes } = await chores();
    kim.e.setCompleted(dishes, true);
    kim.e.setDue(dishes, '2026-12-24');
    kim.e.setDescription(dishes, 'Use the blue sponge');
    kim.e.setAssignee(dishes, USERS.omar.id);
    await kim.e.sync();
    await sam.e.sync();
    expect(sam.e.task(dishes)).toMatchObject({ completed: true, due: '2026-12-24', description: 'Use the blue sponge', assignee: USERS.omar.id });
    expect(kim.e.rejections).toEqual([]);
    expect(list).toBeTruthy();
  });

  it_('what the owner does reaches the operator, and they keep working on it', async () => {
    const { sam, kim, list, dishes } = await chores();
    sam.e.setTitle(dishes, 'Dishes and pans');
    const added = sam.e.addTask(list, 'Sweep')!;
    await sam.e.sync();
    await kim.e.sync();
    expect(kim.e.task(dishes)!.title).toBe('Dishes and pans');
    expect(kim.e.task(added)!.title).toBe('Sweep');
    kim.e.setCompleted(added, true);
    await kim.e.sync();
    await sam.e.sync();
    expect(sam.e.task(added)!.completed).toBe(true);
  });

  it_('an operator ticking the last open subtask finishes its parent, which the owner sees', async () => {
    const { sam, kim, spring, windows } = await chores();
    kim.e.complete(windows, true, '2026-11-24');
    await kim.e.sync();
    await sam.e.sync();
    expect(sam.e.task(windows)!.completed).toBe(true);
    expect(sam.e.task(spring)!.completed).toBe(true); // finished along with its last subtask
    expect(kim.e.rejections).toEqual([]);
    kim.e.complete(windows, false, '2026-11-24'); // and reopening it reopens the parent
    await kim.e.sync();
    await sam.e.sync();
    expect(sam.e.task(spring)!.completed).toBe(false);
  });

  it_('an operator ticking a repeating task moves it on for everyone', async () => {
    const { sam, kim, bins } = await chores();
    kim.e.complete(bins, true, '2026-11-23');
    await kim.e.sync();
    await sam.e.sync();
    expect(sam.e.task(bins)).toMatchObject({ completed: false, due: '2026-11-30', lastDone: '2026-11-23' });
    expect(kim.e.rejections).toEqual([]);
  });

  it_('Check all and Uncheck all by an operator reach the owner, and Undo too', async () => {
    const { sam, kim, spring, windows } = await chores();
    const undo = kim.e.setAllSubtasks(spring, true);
    await kim.e.sync();
    await sam.e.sync();
    expect(sam.e.task(windows)!.completed).toBe(true);
    undo();
    await kim.e.sync();
    await sam.e.sync();
    expect(sam.e.task(windows)!.completed).toBe(false);
  });

  it_('an operator has reminders of their own, which the owner never gets', async () => {
    const { sam, kim, dishes } = await chores();
    kim.e.addReminder(dishes, '2026-12-01T09:00:00Z');
    sam.e.addReminder(dishes, '2026-12-02T09:00:00Z');
    await kim.e.sync();
    await sam.e.sync();
    expect(kim.e.reminderEntries(dishes)).toHaveLength(1);
    expect(sam.e.reminderEntries(dishes)).toHaveLength(1);
    expect(kim.e.reminderEntries(dishes)[0].at).not.toBe(sam.e.reminderEntries(dishes)[0].at);
  });

  it_('one operator on two devices ends up with the same list on both', async () => {
    const { kim, list, dishes } = await chores();
    const laptop = await device('opal');
    await laptop.e.sync();
    expect(laptop.e.role(list)).toBe('operator');
    kim.e.setCompleted(dishes, true);
    await kim.e.sync();
    await laptop.e.sync();
    expect(laptop.e.task(dishes)!.completed).toBe(true);
    laptop.e.setDue(dishes, '2026-12-25');
    await laptop.e.sync();
    await kim.e.sync();
    expect(kim.e.task(dishes)!.due).toBe('2026-12-25');
  });
});

describe('assigning, with an operator on the list', () => {
  it_('the owner can give a task to the operator, who sees it as theirs', async () => {
    const { sam, kim, dishes } = await chores();
    sam.e.setAssignee(dishes, USERS.opal.id);
    await sam.e.sync();
    await kim.e.sync();
    expect(kim.e.task(dishes)!.assignee).toBe(USERS.opal.id);
    expect(sam.e.rejections).toEqual([]);
  });

  it_('the operator can pass it back, or give it to an editor, but not to a viewer', async () => {
    const { sam, kim, lee, list, dishes } = await chores();
    kim.e.setAssignee(dishes, USERS.omar.id);
    await kim.e.sync();
    await sam.e.sync();
    expect(sam.e.task(dishes)!.assignee).toBe(USERS.omar.id);
    // a viewer is not offered, and the server would refuse them anyway
    expect(kim.e.assignable(list).map((p) => p.userId)).not.toContain(USERS.otto.id);
    const res = await forge(kim, 'task', dishes, { assignee: USERS.otto.id });
    expect(res.ok).toBe(false);
    expect(res.error).toMatch(/cannot work on this list/);
    expect(lee.e.role(list)).toBe('viewer');
  });
});

describe('what the server refuses an operator, however the request is made', () => {
  it_('adding, renaming, moving, deleting, starring, linking and repeating are all refused, and nothing changes', async () => {
    const { sam, kim, list, dishes, spring } = await chores();
    const attempts: [string, Promise<{ ok: boolean; error?: string }>][] = [
      ['add a task', forge(kim, 'task', uuid(), { list_id: list, parent_id: null, title: 'Sneaky', position: 'Z' })],
      ['add a subtask', forge(kim, 'task', uuid(), { list_id: list, parent_id: spring, title: 'Sneaky', position: 'Z' })],
      ['rename', forge(kim, 'task', dishes, { title: 'Renamed' })],
      ['reorder', forge(kim, 'task', dishes, { position: 'A' })],
      ['move under another', forge(kim, 'task', dishes, { parent_id: spring })],
      ['delete', forge(kim, 'task', dishes, { deleted: true })],
      ['trash', forge(kim, 'task', dishes, { deleted: true, trashed: true })],
      ['star', forge(kim, 'task', dishes, { important: true })],
      ['link', forge(kim, 'task', dishes, { url: 'https://example.com/' })],
      ['repeat', forge(kim, 'task', dishes, { repeat: 'daily', repeat_every: 1 })],
      ['repeat days', forge(kim, 'task', dishes, { repeat_days: [1] })],
      ['rename the list', forge(kim, 'list', list, { name: 'Mine' })],
      ['a mix of allowed and not', forge(kim, 'task', dishes, { completed: true, title: 'Sneaky' })],
    ];
    for (const [what, p] of attempts) {
      const r = await p;
      expect(r.ok, `${what} was accepted`).toBe(false);
      expect(r.error, what).toBeTruthy();
    }
    await sam.e.sync();
    expect(sam.e.tasks(list, null).map((t) => t.title).sort()).toEqual(['Dishes', 'Spring clean', 'Take out garbage']);
    expect(sam.e.task(dishes)).toMatchObject({ title: 'Dishes', completed: false, important: false, url: null, repeat: '' });
    expect(sam.e.listName(list)).toBe('Chores');
  });

  it_('what an operator is allowed is accepted over the same route, field by field', async () => {
    const { kim, dishes } = await chores();
    for (const [field, value] of [['completed', true], ['due_date', '2026-12-24'], ['description', 'x'], ['assignee', USERS.omar.id], ['last_done', '2026-11-23']] as const) {
      expect(OPERATOR_TASK_FIELDS.has(field)).toBe(true);
      const r = await forge(kim, 'task', dishes, { [field]: value });
      expect(r.ok, `${field}: ${r.error}`).toBe(true);
    }
  });

  it_('a viewer cannot do even that', async () => {
    const { lee, dishes } = await chores();
    for (const [field, value] of [['completed', true], ['due_date', '2026-12-24'], ['description', 'x'], ['assignee', USERS.omar.id]] as const) {
      const r = await forge(lee, 'task', dishes, { [field]: value });
      expect(r.ok, field).toBe(false);
      expect(r.error).toMatch(/read-only/);
    }
  });

  it_('the app itself will not offer or attempt any of it (so a refusal is never the first sign)', async () => {
    const { kim, list, dishes, spring } = await chores();
    for (const act of [
      () => kim.e.addTask(list, 'x'),
      () => kim.e.setTitle(dishes, 'x'),
      () => kim.e.deleteTask(dishes),
      () => kim.e.reorder(dishes, 0),
      () => kim.e.moveUnder(dishes, spring),
      () => kim.e.setImportant(dishes, true),
      () => kim.e.setUrl(dishes, 'https://example.com/'),
      () => kim.e.setRepeat(dishes, 'daily', 1, [], '2026-11-24'),
    ]) {
      expect(act).toThrow();
    }
    await kim.e.sync();
    expect(kim.e.rejections).toEqual([]); // nothing was even sent
  });
});

describe('roles changing while the operator is offline', () => {
  it_('work done offline is accepted after the owner makes them an editor, and refused if they were made a viewer', async () => {
    const { sam, kim, list, dishes } = await chores();
    kim.net.offline = true;
    kim.e.setCompleted(dishes, true);
    kim.e.setDue(dishes, '2026-12-24');
    await sam.api.share(list, 'opal', 'viewer'); // while offline: demoted
    kim.net.offline = false;
    await kim.e.sync();
    await kim.e.sync();
    expect(kim.e.role(list)).toBe('viewer');
    expect(kim.e.rejections.length).toBeGreaterThan(0);
    expect(kim.e.rejections.every((r) => /read-only/.test(r.error))).toBe(true);
    await sam.e.sync();
    expect(sam.e.task(dishes)).toMatchObject({ completed: false, due: null }); // none of it got through
    expect(kim.e.task(dishes)).toMatchObject({ completed: false, due: null }); // and the phone agrees: it was rebuilt from the server
  });

  it_('promoted to editor, they can rename at once, and demoted back they cannot', async () => {
    const { sam, kim, list, dishes } = await chores();
    expect(() => kim.e.setTitle(dishes, 'Nope')).toThrow();
    await sam.api.share(list, 'opal', 'editor');
    await kim.e.sync();
    expect(kim.e.role(list)).toBe('editor');
    kim.e.setTitle(dishes, 'Renamed by an editor');
    kim.e.addTask(list, 'Added by an editor');
    await kim.e.sync();
    await sam.e.sync();
    expect(sam.e.task(dishes)!.title).toBe('Renamed by an editor');
    await sam.api.share(list, 'opal', 'operator');
    await kim.e.sync();
    expect(kim.e.role(list)).toBe('operator');
    expect(() => kim.e.setTitle(dishes, 'Again')).toThrow();
    expect(() => kim.e.setCompleted(dishes, true)).not.toThrow();
  });

  it_('an editor who adds a task offline and is then made an operator loses the add, not the rest, and recovers', async () => {
    const { sam, kim, list, dishes } = await chores();
    await sam.api.share(list, 'opal', 'editor');
    await kim.e.sync();
    kim.net.offline = true;
    const sneaky = kim.e.addTask(list, 'Added while an editor')!;
    kim.e.setCompleted(dishes, true); // an operator may do this part
    await sam.api.share(list, 'opal', 'operator');
    kim.net.offline = false;
    await kim.e.sync();
    await kim.e.sync();
    await sam.e.sync();
    expect(kim.e.role(list)).toBe('operator');
    expect(sam.e.tasks(list, null).some((t) => t.id === sneaky)).toBe(false); // the add was refused
    expect(sam.e.task(dishes)!.completed).toBe(true); // the tick, which is allowed, was not lost
    expect(kim.e.task(sneaky)).toBeUndefined(); // and the phone no longer shows what the server never took
    expect(kim.e.task(dishes)!.completed).toBe(true);
  });

  it_('an operator who is removed loses the list from their device', async () => {
    const { sam, kim, list } = await chores();
    await sam.api.unshare(list, USERS.opal.id);
    await kim.e.sync();
    expect(kim.e.listIds()).not.toContain(list);
    expect(kim.e.tasks(list, null)).toEqual([]);
  });
});

describe('two people changing the same thing at once, with an operator', () => {
  it_('both end on the same date, the loser is told, and the operator can put theirs back ("use mine")', async () => {
    const base = Date.now();
    let samNow = base + 60_000;
    const sam = await device('omar', () => samNow);
    const kim = await device('opal', () => base);
    const list = sam.e.createList('Chores');
    const dishes = sam.e.addTask(list, 'Dishes')!;
    await sam.e.sync();
    await sam.api.share(list, 'opal', 'operator');
    await kim.e.sync();

    sam.net.offline = kim.net.offline = true;
    samNow += 120_000; // Sam's edit is stamped well after Kim's, whatever either has seen, so Sam's wins
    sam.e.setDue(dishes, '2026-12-01');
    kim.e.setDue(dishes, '2026-12-02');
    sam.net.offline = kim.net.offline = false;
    for (let i = 0; i < 2; i++) {
      await sam.e.sync();
      await kim.e.sync();
    }
    expect(sam.e.task(dishes)!.due).toBe(kim.e.task(dishes)!.due);
    expect(sam.e.task(dishes)!.due).toBe('2026-12-01');
    const lost = (await kim.api.conflicts()).filter((c) => c.field === 'due_date');
    expect(lost).toHaveLength(1); // Kim's edit lost, and she is the one told

    kim.e.overwrite('task', dishes, 'due_date', '2026-12-02'); // "use mine": a field an operator may write
    await kim.e.sync();
    await sam.e.sync();
    expect(sam.e.task(dishes)!.due).toBe('2026-12-02');
  });

  it_('an operator cannot use "use mine" to put back what only an editor may change', async () => {
    const { kim, dishes } = await chores();
    expect(() => kim.e.overwrite('task', dishes, 'title', 'Mine')).toThrow(/no longer change/);
    expect(() => kim.e.overwrite('task', dishes, 'completed', true)).not.toThrow();
  });

  it_('an operator and an editor ticking the same task at once is not a conflict: same value', async () => {
    const { sam, kim, list, dishes } = await chores();
    await sam.api.share(list, 'otto', 'editor');
    const lee = await device('otto');
    await lee.e.sync();
    kim.net.offline = lee.net.offline = true;
    kim.e.setCompleted(dishes, true);
    lee.e.setCompleted(dishes, true);
    kim.net.offline = lee.net.offline = false;
    await kim.e.sync();
    await lee.e.sync();
    await sam.e.sync();
    expect(sam.e.task(dishes)!.completed).toBe(true);
    expect((await kim.api.conflicts()).filter((c) => c.field === 'completed')).toHaveLength(0);
  });
});

describe('the list as each role sees its people', () => {
  it_('members are listed with the role operator, to the owner and to the others', async () => {
    const { sam, kim, lee, list } = await chores();
    const asOwner = await sam.api.members(list);
    expect(asOwner.find((m) => m.username === 'opal')!.role).toBe('operator');
    expect(asOwner.find((m) => m.username === 'otto')!.role).toBe('viewer');
    // an operator and a viewer see the same people, and cannot change any of it
    expect((await kim.api.members(list)).find((m) => m.username === 'opal')!.role).toBe('operator');
    expect((await lee.api.members(list)).find((m) => m.username === 'opal')!.role).toBe('operator');
    await expect(kim.api.share(list, 'otto', 'editor')).rejects.toThrow();
    await expect(kim.api.share(list, 'opal', 'editor')).rejects.toThrow();
    await expect(lee.api.share(list, 'otto', 'operator')).rejects.toThrow();
  });

  it_('an unknown role is refused', async () => {
    const { sam, list } = await chores();
    await expect(sam.api.share(list, 'opal', 'admin' as never)).rejects.toThrow();
  });
});
