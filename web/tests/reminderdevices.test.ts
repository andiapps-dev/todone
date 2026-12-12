// Reminders and repeating tasks across devices and people, against the real Go API and Postgres (see
// ../test-web.sh). The earlier tests of these features run one device with no server; what went wrong in
// production was between a task being ticked and another device (or the server) seeing the result.
import 'fake-indexeddb/auto';
import { afterEach, describe, expect, it } from 'vitest';
import { Api } from '../src/lib/api';
import { Engine } from '../src/lib/engine';
import { dueAt } from '../src/lib/when';

let n = 0;
const live: Engine[] = [];
const BASE = process.env.TODONE_TEST_BASE ?? '';
const USERS: Record<string, { id: string; token: string }> = process.env.TODONE_TEST_USERS ? JSON.parse(process.env.TODONE_TEST_USERS) : {};

interface Device {
  e: Engine;
  api: Api;
  net: { offline: boolean };
}
// Reminders repeat while their task is open (nagging). Most tests here are about WHICH reminders are announced after a
// task is ticked, so those people have the repeats switched off; the nagging tests at the end use their own person.
const quieted = new Set<string>();
async function device(user: string, opts: { nag?: boolean } = {}): Promise<Device> {
  const net = { offline: false };
  const api = new Api({
    base: BASE,
    headers: { Cookie: `todone_session=${USERS[user].token}` },
    fetch: (...a) => (net.offline ? Promise.reject(new TypeError('offline')) : fetch(...a)),
  });
  if (!opts.nag && !quieted.has(user)) {
    await api.saveSettings({ ...(await api.getSettings()), nagOff: true });
    quieted.add(user);
  }
  const e = await Engine.open({ api, dbName: `remdev-${process.pid}-${Date.now()}-${n++}`, userId: USERS[user].id });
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

const D1 = '2026-11-23';
const D2 = '2026-11-30';
const at = (day: string, clock = '19:00') => dueAt(day, clock)!;
const atNum = (day: string) => new Date(`${day}T19:00:00`).toISOString().replace(/\.\d{3}Z$/, 'Z');

/** A weekly Monday task with a one-off 7 pm reminder and an "on the due day" 7 am one, synced to the server. */
async function bins(a: Device) {
  const list = a.e.createList('Home');
  const t = a.e.addTask(list, 'Take out garbage', { due: D1, repeat: 'weekly', repeatEvery: 1, repeatDays: [1] })!;
  const oneOff = a.e.addReminder(t, atNum(D1));
  const onDue = a.e.addDueReminder(t, '07:00')!;
  await a.e.sync();
  return { list, t, oneOff, onDue };
}
const at_ = (e: Engine, t: string, id: string) => e.reminderEntries(t).find((x) => x.id === id)?.at;

const it_ = BASE ? it : it.skip;

describe('one person, two devices', () => {
  it_('ticking a repeating task on the phone moves the dates and both kinds of reminder on the laptop too', async () => {
    const phone = await device('rex');
    const laptop = await device('rex');
    const { t, oneOff, onDue } = await bins(phone);
    await laptop.e.sync();
    expect(at_(laptop.e, t, oneOff)).toBe(atNum(D1));

    phone.e.complete(t, true, D1);
    await phone.e.sync();
    await laptop.e.sync();

    expect(laptop.e.task(t)).toMatchObject({ completed: false, due: D2 });
    expect(at_(laptop.e, t, oneOff)).toBe(atNum(D2));
    expect(at_(laptop.e, t, onDue)).toBe(at(D2, '07:00'));
    // and nothing is left for the server to fire on the old day
    expect(at_(phone.e, t, oneOff)).toBe(at_(laptop.e, t, oneOff));
  });

  it_('both offline: one ticks the task, the other moves its reminder — they end up agreeing, with the task still due on the new date', async () => {
    const phone = await device('rex');
    const laptop = await device('rex');
    const { t, oneOff } = await bins(phone);
    await laptop.e.sync();
    phone.net.offline = laptop.net.offline = true;

    phone.e.complete(t, true, D1);
    laptop.e.setReminder(t, atNum('2026-11-24')); // "tomorrow instead" while the phone is ticking it
    phone.net.offline = laptop.net.offline = false;
    await phone.e.sync();
    await laptop.e.sync();
    await phone.e.sync();
    await laptop.e.sync();

    expect(phone.e.task(t)).toMatchObject({ completed: false, due: D2 });
    expect(laptop.e.task(t)).toMatchObject({ completed: false, due: D2 });
    expect(at_(phone.e, t, oneOff)).toBe(at_(laptop.e, t, oneOff)); // converged, whichever edit won
    expect(at_(laptop.e, t, oneOff)).toBeTruthy(); // and it was not lost
  });

  it_('both devices tick the same occurrence while offline: it moves on once, not twice', async () => {
    const phone = await device('rex');
    const laptop = await device('rex');
    const { t } = await bins(phone);
    await laptop.e.sync();
    phone.net.offline = laptop.net.offline = true;
    phone.e.complete(t, true, D1);
    laptop.e.complete(t, true, D1);
    phone.net.offline = laptop.net.offline = false;
    for (let i = 0; i < 2; i++) {
      await phone.e.sync();
      await laptop.e.sync();
    }
    expect(phone.e.task(t)!.due).toBe(laptop.e.task(t)!.due);
    expect(phone.e.task(t)!.due).toBe(D2);
    expect(phone.e.task(t)!.completed).toBe(false);
  });

  it_('removing a reminder on one device removes it on the other', async () => {
    const phone = await device('rex');
    const laptop = await device('rex');
    const { t, oneOff } = await bins(phone);
    await laptop.e.sync();
    phone.e.removeReminder(oneOff);
    await phone.e.sync();
    await laptop.e.sync();
    expect(laptop.e.reminderEntries(t).some((x) => x.id === oneOff)).toBe(false);
  });
});

describe('two people on one list', () => {
  async function shared() {
    const sam = await device('rex');
    const kim = await device('rita');
    const s = await bins(sam);
    await sam.api.share(s.list, 'rita', 'editor');
    await kim.e.sync();
    return { sam, kim, ...s };
  }

  it_('reminders are personal: the other person never gets them, even after syncing both ways', async () => {
    const { sam, kim, t } = await shared();
    kim.e.addReminder(t, atNum('2026-11-25'));
    await kim.e.sync();
    await sam.e.sync();
    await kim.e.sync();
    expect(kim.e.reminderEntries(t)).toHaveLength(1); // only her own
    expect(sam.e.reminderEntries(t)).toHaveLength(2); // only his own two
    expect(sam.e.reminderEntries(t).every((r) => r.at !== atNum('2026-11-25'))).toBe(true);
  });

  it_('when she ticks the repeating task, his "on the due day" reminder follows the new date but his one-off is left alone', async () => {
    const { sam, kim, t, oneOff, onDue } = await shared();
    kim.e.complete(t, true, D1);
    await kim.e.sync();
    await sam.e.sync();
    expect(sam.e.task(t)).toMatchObject({ completed: false, due: D2 });
    expect(at_(sam.e, t, onDue)).toBe(at(D2, '07:00')); // follows the date, wherever it came from
    expect(at_(sam.e, t, oneOff)).toBe(atNum(D1)); // her tick must not rewrite someone else's reminder
  });

  it_('a viewer can keep their own reminders on a list they cannot edit', async () => {
    const sam = await device('rex');
    const lee = await device('ruth');
    const { list, t } = await bins(sam);
    await sam.api.share(list, 'ruth', 'viewer');
    await lee.e.sync();
    lee.e.addReminder(t, atNum('2026-11-25'));
    await lee.e.sync();
    expect(lee.e.rejections).toEqual([]);
    const again = await device('ruth');
    await again.e.sync();
    expect(again.e.reminderEntries(t)).toHaveLength(1);
  });

  it_('when the list is unshared, her reminders on it go quiet rather than erroring', async () => {
    const { sam, kim, list, t } = await shared();
    kim.e.addReminder(t, atNum('2026-11-25'));
    await kim.e.sync();
    await sam.api.unshare(list, USERS.rita.id);
    await kim.e.sync();
    expect(kim.e.listIds()).not.toContain(list);
    expect(kim.e.reminderEntries(t)).toEqual([]);
  });
});

// What the SERVER then does about it. The test server (cmd/testserver) will run one scheduler pass "as if it were"
// a moment of our choosing and report who it would have notified, so a test can tick a task with the real client
// and ask the real scheduler whether the old occurrence's reminder still goes off.
interface Sent {
  user: string;
  title: string;
  id: string;
  repeat: boolean;
}
async function pass(local: string): Promise<Sent[]> {
  const now = new Date(local).toISOString().replace(/\.\d{3}Z$/, 'Z');
  const res = await fetch(`${BASE}/__test/pass?now=${now}`, { method: 'POST' });
  expect(res.status).toBe(200);
  return ((await res.json()) as { sent: Sent[] }).sent;
}
/** Which of these reminders were announced (other tests share the server, so only ours are looked at). */
const announced = (sent: Sent[], ...ids: string[]) => sent.filter((s) => ids.includes(s.id)).map((s) => s.id).sort();

describe('what the server notifies after a repeating task is ticked', () => {
  it_('a reminder that is simply due is announced (so a silent result below means something)', async () => {
    const sam = await device('rex');
    const list = sam.e.createList('Control');
    const t = sam.e.addTask(list, 'Control task', { due: D1 })!;
    const r = sam.e.addReminder(t, atNum(D1));
    await sam.e.sync();
    expect(announced(await pass(`${D1}T19:01:00`), r)).toEqual([r]);
    expect(announced(await pass(`${D1}T19:02:00`), r)).toEqual([]); // and only once
  });

  it_('ticked and synced before the time: the old day stays silent, the new day is announced', async () => {
    const phone = await device('rex');
    const { t, oneOff, onDue } = await bins(phone);
    phone.e.complete(t, true, D1);
    await phone.e.sync();

    expect(announced(await pass(`${D1}T07:30:00`), oneOff, onDue)).toEqual([]); // the due-day 7 am moved
    expect(announced(await pass(`${D1}T19:01:00`), oneOff, onDue)).toEqual([]); // the 7 pm one-off moved
    expect(announced(await pass(`${D2}T07:30:00`), oneOff, onDue)).toEqual([onDue]);
    expect(announced(await pass(`${D2}T19:01:00`), oneOff, onDue)).toEqual([oneOff]);
  });

  it_('ticked on one device, the other device still showing the old day is not a second source of notifications', async () => {
    const phone = await device('rex');
    const laptop = await device('rex');
    const { t, oneOff, onDue } = await bins(phone);
    await laptop.e.sync();
    phone.e.complete(t, true, D1);
    await phone.e.sync();
    await laptop.e.sync(); // the laptop catches up, and may fix reminders up locally
    await laptop.e.sync();
    expect(announced(await pass(`${D1}T19:01:00`), oneOff, onDue)).toEqual([]);
  });

  it_('ticked offline, so the server has not heard yet: it announces once; after the tick arrives the next occurrence is announced once, and not the old one again', async () => {
    const phone = await device('rex');
    const { t, oneOff } = await bins(phone);
    phone.net.offline = true;
    phone.e.complete(t, true, D1);

    expect(announced(await pass(`${D1}T19:01:00`), oneOff)).toEqual([oneOff]); // unavoidable: it cannot know yet
    phone.net.offline = false;
    await phone.e.sync();
    expect(announced(await pass(`${D1}T19:05:00`), oneOff)).toEqual([]); // not again
    expect(announced(await pass(`${D2}T19:01:00`), oneOff)).toEqual([oneOff]); // the new occurrence still announces
  });

  it_('once finished for good (no repeat), nothing is announced', async () => {
    const phone = await device('rex');
    const list = phone.e.createList('One-off');
    const t = phone.e.addTask(list, 'Single job', { due: D1 })!;
    const r = phone.e.addReminder(t, atNum(D1));
    await phone.e.sync();
    phone.e.complete(t, true, D1);
    await phone.e.sync();
    expect(announced(await pass(`${D1}T19:01:00`), r)).toEqual([]);
  });

  it_('with two people, each is notified only about their own reminder, and her tick leaves his one-off alone', async () => {
    const sam = await device('rex');
    const kim = await device('rita');
    const { list, t, oneOff } = await bins(sam);
    await sam.api.share(list, 'rita', 'editor');
    await kim.e.sync();
    const hers = kim.e.addReminder(t, atNum(D1));
    await kim.e.sync();

    kim.e.complete(t, true, D1);
    await kim.e.sync();
    await sam.e.sync();
    const sent = (await pass(`${D1}T19:01:00`)).filter((s) => s.id === oneOff || s.id === hers);
    // hers moved with her tick; his was not hers to move, so it still goes off for him, and only for him
    expect(sent).toEqual([expect.objectContaining({ id: oneOff, user: 'rex' })]);
  });
});

// Nagging, through the real client, server, database and scheduler: a reminder that went out and whose task is still
// open is announced again, and ticking the task off (on any device) ends it.
describe('reminders that keep asking until the task is done', () => {
  const when = (clock: string) => `${D1}T${clock}:00`;
  async function setup(dev: Device, title: string) {
    const list = dev.e.createList('Nagging');
    const t = dev.e.addTask(list, title, { due: D1 })!;
    const r = dev.e.addReminder(t, atNum(D1));
    await dev.e.sync();
    return { t, r };
  }
  const mine = (sent: Sent[], id: string) => sent.filter((s) => s.id === id).map((s) => (s.repeat ? 'repeat' : 'first'));

  it_('goes out again an hour later and says it is a repeat, then stops at the limit', async () => {
    const nell = await device('nell', { nag: true });
    expect(await nell.api.getSettings()).toMatchObject({ nagOff: false, nagMinutes: 60 }); // on by default
    const { r } = await setup(nell, 'Nag me');
    expect(mine(await pass(when("19:01")), r)).toEqual(['first']);
    expect(mine(await pass(when('19:30')), r)).toEqual([]);
    expect(mine(await pass(when('20:02')), r)).toEqual(['repeat']);
    expect(mine(await pass(when('21:03')), r)).toEqual(['repeat']);
    expect(mine(await pass(when('22:04')), r)).toEqual(['repeat']);
    expect(mine(await pass(when('23:05')), r)).toEqual([]); // the limit: three repeats
  });

  it_('ticking the task on another device ends it', async () => {
    const phone = await device('nell', { nag: true });
    const laptop = await device('nell', { nag: true });
    const { t, r } = await setup(phone, 'Tick me elsewhere');
    expect(mine(await pass(when('19:01')), r)).toEqual(['first']);
    await laptop.e.sync();
    laptop.e.complete(t, true, D1);
    await laptop.e.sync();
    expect(mine(await pass(when('20:02')), r)).toEqual([]);
  });

  it_('uses the gap the person chose, and none at all when they turn it off', async () => {
    const nell = await device('nell', { nag: true });
    await nell.api.saveSettings({ ...(await nell.api.getSettings()), nagMinutes: 30 });
    const a = await setup(nell, 'Half hourly');
    expect(mine(await pass(when('19:01')), a.r)).toEqual(['first']);
    expect(mine(await pass(when('19:32')), a.r)).toEqual(['repeat']);

    await nell.api.saveSettings({ ...(await nell.api.getSettings()), nagOff: true });
    expect(mine(await pass(when('20:03')), a.r)).toEqual([]);
    await nell.api.saveSettings({ ...(await nell.api.getSettings()), nagOff: false, nagMinutes: 60 });
  });
});
