// A reminder made for someone else on a shared list, against the real Go API and Postgres (see ../test-web.sh): who it
// reaches, what each person sees of it, what happens when the task changes hands or moves, and what the server refuses.
// The popup and the task's details are in tests/ui/remindfor.test.ts.
import 'fake-indexeddb/auto';
import { afterEach, describe, expect, it } from 'vitest';
import { Api } from '../src/lib/api';
import { Engine } from '../src/lib/engine';

let n = 0;
const live: Engine[] = [];
const BASE = process.env.TODONE_TEST_BASE ?? '';
const USERS: Record<string, { id: string; token: string }> = process.env.TODONE_TEST_USERS ? JSON.parse(process.env.TODONE_TEST_USERS) : {};
const it_ = BASE ? it : it.skip;

interface Device {
  e: Engine;
  api: Api;
}
async function device(user: string): Promise<Device> {
  const api = new Api({ base: BASE, headers: { Cookie: `todone_session=${USERS[user].token}` }, fetch: (...a) => fetch(...a) });
  const e = await Engine.open({ api, dbName: `remindfor-${process.pid}-${Date.now()}-${n++}`, userId: USERS[user].id });
  live.push(e);
  return { e, api };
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

/** The Reminders screen's items for one task: every test makes its own list, and the same people are on all of them. */
const onTask = (d: Device, task: string) => d.e.reminders().filter((r) => r.task.id === task);

const SOON = new Date(Date.now() + 3600_000).toISOString();

/** Sam (ana) owns "Meds"; Ben is an editor, Cai a viewer. "Amoxicillin" is given to Ben. */
async function meds() {
  const sam = await device('rhea');
  const ben = await device('remy');
  const cai = await device('rory');
  const list = sam.e.createList('Meds');
  const task = sam.e.addTask(list, 'Amoxicillin')!;
  await sam.e.sync();
  await sam.api.share(list, 'remy', 'editor');
  await sam.api.share(list, 'rory', 'viewer');
  sam.e.setAssignee(task, USERS.remy.id);
  await sam.e.sync();
  await ben.e.sync();
  await cai.e.sync();
  return { sam, ben, cai, list, task };
}

describe('a reminder made for the person a task is given to', () => {
  it_('reaches them, says who it is from, and is not Sam\'s own any more', async () => {
    const { sam, ben, task } = await meds();
    sam.e.addReminder(task, SOON, '', [], 'follow', USERS.remy.id);
    await sam.e.sync();
    await ben.e.sync();

    const theirs = ben.e.reminderEntries(task);
    expect(theirs).toHaveLength(1);
    expect(theirs[0]).toMatchObject({ forUser: USERS.remy.id, fromUser: USERS.rhea.id, mine: true, at: SOON });
    expect(onTask(ben, task).map((r) => r.id)).toEqual([theirs[0].id]); // on their Reminders screen, and counted as due
    expect(ben.e.reminderCount(task)).toBe(1);

    // Sam made it, so Sam sees it on the task, labelled as going to Ben, but it does not count as Sam's
    const shown = sam.e.reminderEntriesShown(task);
    expect(shown).toHaveLength(1);
    expect(shown[0]).toMatchObject({ forUser: USERS.remy.id, fromUser: null, mine: false });
    expect(sam.e.reminderEntries(task)).toEqual([]);
    expect(onTask(sam, task)).toEqual([]);
    expect(sam.e.reminderCount(task)).toBe(0);
  });

  it_('follows the task: to its next person, back to the setter if they take it, and to nobody in between', async () => {
    const { sam, ben, task } = await meds();
    sam.e.addReminder(task, SOON, '', [], 'follow', USERS.remy.id);
    const own = sam.e.addReminder(task, SOON); // for nobody else: this one never moves
    await sam.e.sync();
    await ben.e.sync();
    expect(ben.e.reminderEntries(task)).toHaveLength(1);

    sam.e.setAssignee(task, USERS.rhea.id); // Sam takes the task: the reminder made for Ben is Sam's now
    await sam.e.sync();
    await ben.e.sync();
    await sam.e.sync(); // the server has re-pointed it; this is Sam's copy of that
    expect(sam.e.reminderEntries(task)).toHaveLength(2);
    expect(onTask(sam, task)).toHaveLength(2);
    expect(ben.e.reminderEntries(task)).toEqual([]); // of no use to Ben now, and not listed for him
    expect(ben.e.reminderEntriesShown(task)).toEqual([]);
    expect(onTask(ben, task)).toEqual([]);

    sam.e.setAssignee(task, null); // nobody has it: still Sam's, and not lost
    await sam.e.sync();
    expect(sam.e.reminderEntries(task)).toHaveLength(2);

    sam.e.setAssignee(task, USERS.remy.id); // and given to Ben again: it goes to Ben, the one for nobody stays Sam's
    await sam.e.sync();
    await ben.e.sync();
    await sam.e.sync();
    expect(ben.e.reminderEntries(task)).toHaveLength(1);
    expect(sam.e.reminderEntries(task).map((r) => r.id)).toEqual([own]);
    expect(sam.e.reminderEntriesShown(task)).toHaveLength(2);
  });

  it_('is brought up to date for the next person even if it was removed while it was someone else\'s', async () => {
    const { sam, ben, task } = await meds();
    const id = sam.e.addReminder(task, SOON, '', [], 'follow', USERS.remy.id);
    await sam.e.sync();
    await ben.e.sync();
    sam.e.setAssignee(task, USERS.rhea.id);
    await sam.e.sync();
    sam.e.removeReminder(id); // while Ben is away from it, so Ben never hears
    await sam.e.sync();
    sam.e.setAssignee(task, USERS.remy.id);
    await sam.e.sync();
    await ben.e.sync();
    expect(ben.e.reminderEntries(task)).toEqual([]); // not a reminder that is gone
    expect(onTask(ben, task)).toEqual([]);
  });

  it_('can be answered by the person it is for: marked seen, removed, and Sam sees it gone', async () => {
    const { sam, ben, task } = await meds();
    sam.e.addReminder(task, SOON, '', [], 'follow', USERS.remy.id);
    sam.e.addReminder(task, new Date(Date.now() + 7200_000).toISOString(), '', [], 'follow', USERS.remy.id);
    await sam.e.sync();
    await ben.e.sync();
    const [first, second] = ben.e.reminderEntries(task);
    ben.e.acknowledge(first.id, first.at!);
    ben.e.removeReminder(second.id);
    await ben.e.sync();
    await sam.e.sync();
    expect(ben.e.rejections).toEqual([]);
    expect(sam.e.reminderEntriesShown(task).map((r) => r.id)).toEqual([first.id]);
    expect(sam.e.reminderEntriesShown(task)[0].ackedFor).toBe(first.at);
  });

  it_('can be moved by the person it is for, and Sam sees the new time', async () => {
    const { sam, ben, task } = await meds();
    const id = sam.e.addReminder(task, SOON, '', [], 'follow', USERS.remy.id);
    await sam.e.sync();
    await ben.e.sync();
    const later = new Date(Date.now() + 4 * 3600_000).toISOString();
    ben.e.updateReminder(id, { at: later });
    await ben.e.sync();
    await sam.e.sync();
    expect(ben.e.rejections).toEqual([]);
    expect(sam.e.reminderEntriesShown(task)[0]).toMatchObject({ id, at: later, forUser: USERS.remy.id, fromUser: null });
    expect(ben.e.reminderEntries(task)[0]).toMatchObject({ id, at: later, fromUser: USERS.rhea.id });
  });

  it_('the person it is for cannot hand it on, and others on the list never see it', async () => {
    const { sam, ben, cai, task } = await meds();
    const id = sam.e.addReminder(task, SOON, '', [], 'follow', USERS.remy.id);
    await sam.e.sync();
    await ben.e.sync();
    await cai.e.sync();
    expect(cai.e.reminderEntriesShown(task)).toEqual([]);

    // Ben's app never offers to hand it on; a forged change is refused
    const [res] = await ben.api.push([{ type: 'reminder', id, fields: { for_user: { value: USERS.rory.id, stamp: '9999999999999-0000-ben' } } } as never]);
    expect(res.ok).toBe(false);
    expect(res.error).toMatch(/someone else/);
  });

  it_('is refused for a viewer, for oneself in disguise, and for a viewer made the recipient', async () => {
    const { sam, ben, cai, task } = await meds();
    // a viewer may remind themselves, not someone else
    cai.e.addReminder(task, SOON);
    cai.e.addReminder(task, SOON, '', [], 'follow', USERS.rhea.id);
    await cai.e.sync();
    expect(cai.e.rejections.map((r) => r.error).join('|')).toMatch(/read-only/);
    // a reminder for a viewer
    sam.e.addReminder(task, SOON, '', [], 'follow', USERS.rory.id);
    await sam.e.sync();
    expect(sam.e.rejections.map((r) => r.error).join('|')).toMatch(/cannot work/);
    // for oneself, with nobody having the task, it is recorded as "whoever has this task", and accepted
    const mine = ben.e.addReminder(task, SOON, '', [], 'follow', USERS.remy.id);
    await ben.e.sync();
    expect(ben.e.rejections).toEqual([]);
    expect(ben.e.reminderEntries(task).find((r) => r.id === mine)).toMatchObject({ forUser: USERS.remy.id, fromUser: null });
  });

  it_('made while nobody has the task goes to whoever is given it, from the one who made it', async () => {
    const { sam, ben, list } = await meds();
    const t = sam.e.addTask(list, 'Probiotic')!;
    sam.e.addReminder(t, SOON); // nobody has it: no one is chosen
    await sam.e.sync();
    await ben.e.sync();
    expect(onTask(ben, t)).toEqual([]); // not Ben's yet
    sam.e.setAssignee(t, USERS.remy.id);
    await sam.e.sync();
    await ben.e.sync();
    expect(sam.e.rejections).toEqual([]);
    expect(ben.e.reminderEntries(t)).toHaveLength(1);
    expect(ben.e.reminderEntries(t)[0]).toMatchObject({ forUser: USERS.remy.id, fromUser: expect.any(String) });
    expect(sam.e.reminderEntries(t)).toEqual([]);
    sam.e.setAssignee(t, USERS.rhea.id); // and back to Sam
    await sam.e.sync();
    await ben.e.sync();
    expect(sam.e.reminderEntries(t)).toHaveLength(1);
    expect(ben.e.reminderEntries(t)).toEqual([]);
    expect(ben.e.reminderEntriesShown(t)).toEqual([]);
  });

  it_('moves with the task to a list where its person can still work, and falls back to the setter where they cannot', async () => {
    const { sam, ben, list, task } = await meds();
    const kept = sam.e.createList('Meds 2');
    const lost = sam.e.createList('Just me');
    await sam.e.sync();
    await sam.api.share(kept, 'remy', 'editor');
    await sam.e.sync();
    sam.e.addReminder(task, SOON, '', [], 'follow', USERS.remy.id);
    await sam.e.sync();

    const toKept = sam.e.moveTask(task, kept).id;
    await sam.e.sync();
    await ben.e.sync();
    expect(sam.e.reminderEntriesShown(toKept)).toHaveLength(1);
    expect(sam.e.reminderEntriesShown(toKept)[0]).toMatchObject({ forUser: USERS.remy.id });
    expect(ben.e.reminderEntries(toKept)).toHaveLength(1);

    const toLost = sam.e.moveTask(toKept, lost).id;
    await sam.e.sync();
    await ben.e.sync();
    expect(sam.e.task(toLost)!.assignee).toBeNull(); // Ben is not on that list, so the task is not given to him there
    expect(sam.e.reminderEntries(toLost)).toHaveLength(1);
    expect(sam.e.reminderEntries(toLost)[0].forUser).toBeNull();
    expect(sam.e.rejections).toEqual([]);
    expect(list).toBeTruthy();
  });

  it_('follows the due date when it is set for the due day', async () => {
    const { sam, ben, task } = await meds();
    sam.e.setDue(task, '2031-05-05');
    sam.e.addDueReminder(task, '07:00', USERS.remy.id);
    await sam.e.sync();
    await ben.e.sync();
    const before = ben.e.reminderEntries(task)[0].at;
    sam.e.setDue(task, '2031-05-09');
    await sam.e.sync();
    await ben.e.sync();
    expect(ben.e.reminderEntries(task)[0].at).not.toBe(before);
    expect(new Date(ben.e.reminderEntries(task)[0].at!).getDate()).toBe(9);
  });
});
