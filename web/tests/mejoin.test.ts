// "Me" is worked out twice: by the app (what is on screen and counted) and by the server (what the morning summary
// holds). This drives the real client against the real API and scheduler (see ../test-web.sh) and holds the two to
// the same answer as lists are shared, tasks handed over and people removed.
import 'fake-indexeddb/auto';
import { afterEach, describe, expect, it } from 'vitest';
import { Api } from '../src/lib/api';
import { Engine } from '../src/lib/engine';
import { overdueItems, todayItems } from '../src/lib/views';

const BASE = process.env.TODONE_TEST_BASE ?? '';
const USERS: Record<string, { id: string; token: string }> = process.env.TODONE_TEST_USERS ? JSON.parse(process.env.TODONE_TEST_USERS) : {};
const it_ = BASE && USERS.mia ? it : it.skip;

let n = 0;
const live: Engine[] = [];
async function device(user: string) {
  const api = new Api({ base: BASE, headers: { Cookie: `todone_session=${USERS[user].token}` } });
  const e = await Engine.open({ api, dbName: `mejoin-${process.pid}-${Date.now()}-${n++}`, userId: USERS[user].id });
  live.push(e);
  return { e, api, user };
}
type Device = Awaited<ReturnType<typeof device>>;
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

/** What Today shows under Me on this device, counting overdue, for a given day. */
const mineOn = (d: Device, day: string) => {
  const items = d.e.searchIndex().filter((i) => i.mine);
  return [...todayItems(items, day), ...overdueItems(items, day)].map((i) => i.title).sort();
};

/** Run the scheduler at 07:00 UTC on a day and return the summary title each of these people got ('' for none). */
async function summaries(day: string, people: string[]): Promise<string[]> {
  const res = await fetch(`${BASE}/__test/pass?now=${day}T07:00:00Z`, { method: 'POST' });
  expect(res.status).toBe(200);
  const sent = ((await res.json()) as { sent: { user: string; title: string; id: string }[] }).sent;
  return people.map((p) => sent.find((s) => s.user === p && s.id === '')?.title ?? '');
}
const titled = (count: number) => (count === 0 ? '' : count === 1 ? '1 task due today' : `${count} tasks due today`);

describe('Me in the app and the morning summary on the server', () => {
  it_('say the same for everyone, as sharing and assignment change', async () => {
    const mia = await device('mia');
    const max = await device('max');
    for (const d of [mia, max]) {
      await d.api.saveSettings({ ...(await d.api.getSettings()), tz: 'UTC', digestEnabled: true, digestTime: '07:00' });
    }

    const own = mia.e.createList('Mia alone');
    const house = mia.e.createList('House');
    const tasks = {
      private: mia.e.addTask(own, 'private')!,
      nobody: mia.e.addTask(house, 'nobody')!,
      mias: mia.e.addTask(house, 'mias')!,
      maxes: mia.e.addTask(house, 'maxes')!,
    };
    await mia.e.sync();
    await mia.api.share(house, 'max', 'editor');
    await mia.e.sync();
    mia.e.setAssignee(tasks.mias, USERS.mia.id);
    mia.e.setAssignee(tasks.maxes, USERS.max.id);

    // A new day for every step: one summary goes out per person per day. The days are long past on purpose: running the
    // scheduler "at" a day sends every reminder due by then, for everyone on the server the test files share. A day in
    // the future took other files' reminders from under them.
    let dayOfMonth = 1;
    async function step(what: string, wantMia: string[], wantMax: string[]) {
      const day = `2019-03-${String(dayOfMonth++).padStart(2, '0')}`;
      for (const id of Object.values(tasks)) if (mia.e.task(id)) mia.e.setDue(id, day);
      await mia.e.sync();
      await max.e.sync();
      expect(mineOn(mia, day), `${what}: Mia's Me`).toEqual(wantMia);
      expect(mineOn(max, day), `${what}: Max's Me`).toEqual(wantMax);
      expect(await summaries(day, ['mia', 'max']), `${what}: the summaries`).toEqual([titled(wantMia.length), titled(wantMax.length)]);
    }

    await step('as set up', ['mias', 'private'], ['maxes']);

    mia.e.setAssignee(tasks.nobody, USERS.max.id);
    await step('after a task is handed to Max', ['mias', 'private'], ['maxes', 'nobody']);

    mia.e.setAssignee(tasks.nobody, null);
    mia.e.setAssignee(tasks.maxes, null);
    await step('after both are handed back', ['mias', 'private'], []);

    await mia.api.share(own, 'max', 'viewer');
    await mia.e.sync();
    await step('after the private list is shared, even just to look', ['mias'], []);

    await mia.api.unshare(own, USERS.max.id);
    await mia.e.sync();
    await step('after it is private again', ['mias', 'private'], []);

    await mia.api.unshare(house, USERS.max.id);
    await mia.e.sync();
    await step('after Max leaves the house list', ['maxes', 'mias', 'nobody', 'private'], []);
  });
});
