// Two windows (or tabs) of the app on one device share one database. Needs the test server (../test-web.sh).
import 'fake-indexeddb/auto';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { Api } from '../src/lib/api';
import type { Db } from '../src/lib/db';
import { Engine } from '../src/lib/engine';

const BASE = process.env.TODONE_TEST_BASE ?? '';
const USERS: Record<string, { id: string; token: string }> = process.env.TODONE_TEST_USERS ? JSON.parse(process.env.TODONE_TEST_USERS) : {};
let n = 0;
const live: Engine[] = [];
// Without the server (as in build.sh's `npm test`) these are skipped, like the engine's server tests.
const live_ = BASE ? describe : describe.skip;
const dbName = () => `windows-${process.pid}-${Date.now()}-${n++}`;

interface Win {
  e: Engine;
  net: { offline: boolean; pushing: number; most: number };
  db: string;
}

async function open(db = dbName()): Promise<Win> {
  const net = { offline: false, pushing: 0, most: 0 };
  const api = new Api({
    base: BASE,
    headers: { Cookie: `todone_session=${USERS.wes.token}` },
    fetch: async (url, init) => {
      if (net.offline) throw new TypeError('offline');
      const push = String(url).endsWith('/api/sync/push');
      if (push) net.most = Math.max(net.most, ++net.pushing);
      try {
        return await fetch(url, init);
      } finally {
        if (push) net.pushing--;
      }
    },
  });
  const e = await Engine.open({ api, dbName: db, userId: USERS.wes.id });
  live.push(e);
  return { e, net, db };
}

const titles = (e: Engine, list: string) =>
  e
    .tasks(list, null, 'manual')
    .map((t) => t.title)
    .sort();

/** What a fresh start on this device, and then the server, hold. */
async function reopen(db: string): Promise<Win> {
  for (const e of live.splice(0)) e.close();
  await new Promise((r) => setTimeout(r, 0)); // locks are released a moment later
  return open(db);
}

async function onServer(list: string): Promise<Engine> {
  const other = await open();
  await other.e.sync();
  expect(other.e.listIds()).toContain(list);
  return other.e;
}

/** A synced list, then two windows on the same database. */
async function twoWindows(): Promise<{ a: Win; b: Win; list: string; db: string }> {
  const first = await open();
  const list = first.e.createList('Windows');
  await first.e.sync();
  first.e.close();
  await new Promise((r) => setTimeout(r, 0));
  const a = await open(first.db);
  const b = await open(first.db);
  return { a, b, list, db: first.db };
}

/** Enough of the Web Locks API (Node 22, which the tests run on, has none). */
function fakeLocks() {
  const tail = new Map<string, Promise<unknown>>();
  const held = new Set<string>();
  return {
    request(name: string, opts: LockGrantedCallback<unknown> | LockOptions, cb?: LockGrantedCallback<unknown>) {
      const o = typeof opts === 'function' ? {} : opts;
      const work = (typeof opts === 'function' ? opts : cb)!;
      if (o.ifAvailable && held.has(name)) return Promise.resolve(work(null));
      const run = (tail.get(name) ?? Promise.resolve()).then(async () => {
        held.add(name);
        try {
          return await work({ name, mode: 'exclusive' } as Lock);
        } finally {
          held.delete(name);
        }
      });
      if (o.ifAvailable) held.add(name);
      tail.set(
        name,
        run.catch(() => {}),
      );
      return run;
    },
  };
}

afterEach(() => {
  for (const e of live.splice(0)) {
    e.stop();
    e.close();
  }
  vi.unstubAllGlobals();
});

live_.each([
  ['with Web Locks', true],
  ['without Web Locks', false],
])('two windows on one device, %s', (_, locks) => {
  const setUp = () => {
    if (locks) vi.stubGlobal('navigator', { onLine: true, locks: fakeLocks() });
    return twoWindows();
  };

  it('keeps what each added offline, and sends both', async () => {
    const { a, b, list, db } = await setUp();
    a.net.offline = b.net.offline = true;
    a.e.addTask(list, 'typed in A');
    b.e.addTask(list, 'typed in B');
    await a.e.flush();
    await b.e.flush();
    const again = await reopen(db);
    expect(again.e.status.pending).toBe(2);
    await again.e.sync();
    expect(titles(await onServer(list), list)).toEqual(['typed in A', 'typed in B']);
  });

  it('shows in each what the other saved, with no server', async () => {
    const { a, b, list } = await setUp();
    a.net.offline = b.net.offline = true;
    a.e.addTask(list, 'typed in A');
    await vi.waitFor(() => expect(titles(b.e, list)).toEqual(['typed in A']));
    expect(b.e.status.pending).toBe(1);
  });

  it('still shows what the other saved when it saves something itself while catching up', async () => {
    const { a, b, list } = await setUp();
    a.net.offline = b.net.offline = true;
    const db = (b.e as unknown as { db: Db }).db;
    const real = db.load.bind(db);
    db.load = async () => {
      const snap = await real();
      db.load = real;
      b.e.addTask(list, 'typed in B meanwhile'); // what was just read is now out of date and must be read again
      return snap;
    };
    a.e.addTask(list, 'typed in A');
    await vi.waitFor(() => expect(titles(b.e, list)).toEqual(['typed in A', 'typed in B meanwhile']));
  });

  it('does not let a window that has not caught up overwrite what the other saved', async () => {
    const { a, b, list, db } = await setUp();
    const task = a.e.addTask(list, 'start')!;
    await a.e.sync();
    await vi.waitFor(() => expect(b.e.task(task)).toBeTruthy());
    a.net.offline = b.net.offline = true;
    a.e.setTitle(task, 'renamed in A');
    b.e.setDescription(task, 'noted in B'); // in the same instant: B has not heard about the title
    await a.e.flush();
    await b.e.flush();
    const again = await reopen(db);
    expect(again.e.task(task)).toMatchObject({ title: 'renamed in A', description: 'noted in B' });
  });

  it('agrees in the end about a task both edited in the same millisecond', async () => {
    const { a, b, list } = await setUp();
    const task = a.e.addTask(list, 'start')!;
    await a.e.sync();
    await vi.waitFor(() => expect(b.e.task(task)).toBeTruthy());
    const when = Date.now() + 50;
    for (const w of [a, b]) (w.e.clock as unknown as { nowMs: () => number }).nowMs = () => when;
    a.e.setTitle(task, 'from A');
    b.e.setTitle(task, 'from B');
    for (const w of [a, b, a, b]) await w.e.sync();
    const server = (await onServer(list)).task(task)!.title;
    expect([a.e.task(task)!.title, b.e.task(task)!.title]).toEqual([server, server]);
  });

  it('does not send again what the other window has already sent', async () => {
    const { a, b, list } = await setUp();
    a.net.offline = true;
    a.e.addTask(list, 'once');
    await vi.waitFor(() => expect(b.e.status.pending).toBe(1));
    await b.e.sync();
    a.net.offline = false;
    await vi.waitFor(() => expect(a.e.status.pending).toBe(0));
    expect(titles(await onServer(list), list)).toEqual(['once']);
  });
});

live_('with Web Locks', () => {
  it('only one window syncs at a time', async () => {
    vi.stubGlobal('navigator', { onLine: true, locks: fakeLocks() });
    const { a, b, list } = await twoWindows();
    const shared = { pushing: 0, most: 0 };
    for (const w of [a, b]) Object.defineProperty(w.net, 'pushing', { get: () => shared.pushing, set: (v: number) => void (shared.pushing = v) });
    a.e.addTask(list, 'A');
    b.e.addTask(list, 'B');
    await Promise.all([a.e.sync(), b.e.sync()]);
    expect(Math.max(a.net.most, b.net.most)).toBe(1);
    expect([a.e.status.state, b.e.status.state]).toEqual(['idle', 'idle']);
  });

  it('the device keeps its id across restarts, and a second window gets its own', async () => {
    vi.stubGlobal('navigator', { onLine: true, locks: fakeLocks() });
    const { a, b, db } = await twoWindows();
    const device = a.e.node;
    expect(b.e.node).not.toBe(device);
    expect((await reopen(db)).e.node).toBe(device);
  });
});
