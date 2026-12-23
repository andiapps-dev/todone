// Files on tasks with several devices, against the real Go API and Postgres (see ../test-web.sh): adding one (online and
// offline), what the other devices get, the limits, turning a picture, what is kept on the device and for how long.
import 'fake-indexeddb/auto';
import { afterEach, describe, expect, it } from 'vitest';
import { Api, NetworkError } from '../src/lib/api';
import { sha256Hex, type ImageOps } from '../src/lib/attachments';
import { CACHE_HOURS } from '../src/lib/files';
import { Engine } from '../src/lib/engine';

let n = 0;
const live: Engine[] = [];
const BASE = process.env.TODONE_TEST_BASE ?? '';
const USERS: Record<string, { id: string; token: string }> = process.env.TODONE_TEST_USERS ? JSON.parse(process.env.TODONE_TEST_USERS) : {};
const it_ = BASE ? it : it.skip;
const HOUR = 3_600_000;

interface Device {
  e: Engine;
  api: Api;
  net: { offline: boolean };
  fetched: string[];
  db: string;
}
async function device(user: string, opts: { db?: string; nowMs?: () => number } = {}): Promise<Device> {
  const net = { offline: false };
  const fetched: string[] = [];
  const api = new Api({
    base: BASE,
    headers: { Cookie: `todone_session=${USERS[user].token}` },
    fetch: (...a) => {
      if (net.offline) return Promise.reject(new TypeError('offline'));
      const [url, init] = a as [string, RequestInit?];
      if (!init?.method || init.method === 'GET') if (String(url).includes('/attachments/')) fetched.push(String(url).replace(BASE, ''));
      return fetch(...a);
    },
  });
  const db = opts.db ?? `att-${process.pid}-${Date.now()}-${n++}`;
  const e = await Engine.open({ api, dbName: db, userId: USERS[user].id, nowMs: opts.nowMs });
  e.attachmentLimits = (await api.me()).attachments ?? null;
  e.imageOps = pictureTools();
  live.push(e);
  return { e, api, net, fetched, db };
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

/** Stand-ins for the browser's picture tools: every picture is 100 pixels wide, and a thumbnail is a (tiny) real PNG. */
function pictureTools(): ImageOps {
  return { decode: async () => ({ width: 100, height: 100 }), draw: async (_b, side) => (side <= 320 ? new Blob([PNG], { type: 'image/png' }) : null) };
}

// a 1x1 PNG
const PNG = new Uint8Array([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, 0x0d, 0x49, 0x48, 0x44, 0x52, 0, 0, 0, 1, 0, 0, 0, 1, 8, 6, 0, 0, 0, 0x1f, 0x15, 0xc4, 0x89,
  0, 0, 0, 0x0d, 0x49, 0x44, 0x41, 0x54, 0x78, 0x9c, 0x63, 0xf8, 0xff, 0xff, 0x3f, 0, 5, 0xfe, 2, 0xfe, 0xa7, 0x35, 0x81, 0x84, 0, 0, 0, 0, 0x49, 0x45, 0x4e, 0x44, 0xae, 0x42, 0x60, 0x82]);
const png = (name = 'shot.png') => new File([PNG], name, { type: 'image/png' });
const text = (s: string, name = 'notes.txt') => new File([s], name, { type: 'text/plain' });

/** Sam owns a list with a task; Kim is an editor of it and Lee a viewer. */
async function shared() {
  const sam = await device('ana');
  const kim = await device('ben');
  const lee = await device('cai');
  const list = sam.e.createList('Trip');
  const task = sam.e.addTask(list, 'Book flights')!;
  await sam.e.sync();
  await sam.api.share(list, 'ben', 'editor');
  await sam.api.share(list, 'cai', 'viewer');
  await kim.e.sync();
  await lee.e.sync();
  return { sam, kim, lee, list, task };
}

describe('attaching a file to a task', () => {
  it_('goes up at the next sync and shows on every device, with its picture and its thumbnail', async () => {
    const { sam, kim, lee, task } = await shared();
    expect(await sam.e.attach(task, png())).toBeNull();
    expect(sam.e.pendingFiles(task)).toHaveLength(1); // kept on the device until it is sent
    expect(sam.e.attachmentCount(task)).toBe(1);
    await sam.e.sync();
    expect(sam.e.pendingFiles(task)).toHaveLength(0);
    const [a] = sam.e.attachments(task);
    expect(a.addedBy).toBe(USERS.ana.id); // not "Someone" on the device that added it
    expect(a).toMatchObject({ name: 'shot.png', mime: 'image/png', size: PNG.length, hasThumb: true, rotation: 0, taskId: task });
    expect(a.sha).toBe(await sha256Hex(new Blob([PNG])));
    for (const who of [kim, lee]) {
      await who.e.sync();
      const seen = who.e.attachments(task);
      expect(seen.map((x) => x.id)).toEqual([a.id]);
      const bytes = new Uint8Array(await (await who.e.attachmentFile(seen[0])).arrayBuffer());
      expect([...bytes]).toEqual([...PNG]);
      expect([...new Uint8Array(await (await who.e.attachmentFile(seen[0], true)).arrayBuffer())]).toEqual([...PNG]);
    }
    expect(sam.e.rejections).toEqual([]);
  });

  it_('can be added with no connection, and goes when there is one', async () => {
    const { sam, kim, task } = await shared();
    sam.net.offline = true;
    expect(await sam.e.attach(task, text('packing list'))).toBeNull();
    await sam.e.sync();
    expect(sam.e.pendingFiles(task)).toHaveLength(1); // still waiting
    expect(sam.e.attachments(task)).toHaveLength(0);
    sam.net.offline = false;
    await sam.e.sync();
    expect(sam.e.pendingFiles(task)).toHaveLength(0);
    await kim.e.sync();
    expect(kim.e.attachments(task).map((a) => a.name)).toEqual(['notes.txt']);
    expect(await (await kim.e.attachmentFile(kim.e.attachments(task)[0])).text()).toBe('packing list');
  });

  it_('is still waiting after the app is closed and opened again', async () => {
    const { sam, task } = await shared();
    sam.net.offline = true;
    await sam.e.attach(task, text('survives a restart'));
    sam.e.stop();
    sam.e.close();
    const again = await device('ana', { db: sam.db });
    expect(again.e.pendingFiles(task).map((p) => p.name)).toEqual(['notes.txt']);
    await again.e.sync();
    expect(again.e.attachments(task).map((a) => a.name)).toEqual(['notes.txt']);
    expect(again.e.pendingFiles(task)).toHaveLength(0);
  });

  it_('is refused when the task is full, the file too big or empty, or attachments are not offered', async () => {
    const { sam, task } = await shared();
    const max = sam.e.attachmentLimits!.maxPerTask;
    expect(max).toBe(5);
    for (let i = 0; i < max - 1; i++) expect(await sam.e.attach(task, text(`file ${i}`, `f${i}.txt`))).toBeNull();
    await sam.e.sync();
    expect(await sam.e.attach(task, text('the last one', 'last.txt'))).toBeNull();
    expect(sam.e.attachRoom(task)).toBe(0); // counting the one still waiting
    expect(await sam.e.attach(task, text('one too many', 'x.txt'))).toMatch(/at most 5/);
    // freeing a place frees room
    sam.e.removeAttachment(sam.e.attachments(task)[0].id);
    expect(sam.e.attachRoom(task)).toBe(1);

    const big = new File([new Uint8Array(sam.e.attachmentLimits!.maxBytes + 1)], 'huge.bin');
    const other = sam.e.addTask(sam.e.task(task)!.listId, 'Another')!;
    expect(await sam.e.attach(other, big)).toMatch(/too big/);
    expect(await sam.e.attach(other, new File([], 'empty.txt'))).toMatch(/empty/);
    expect(await sam.e.attach('00000000-0000-4000-8000-000000000000', text('x'))).toMatch(/not there/);
    sam.e.attachmentLimits = null;
    expect(await sam.e.attach(other, text('x'))).toMatch(/not available/);
  });

  it_('is dropped, and said so, when the server will not take it (a viewer)', async () => {
    const { lee, task } = await shared();
    expect(await lee.e.attach(task, text('not allowed'))).toBeNull(); // the app checks the role in its screens, not here
    await lee.e.sync();
    expect(lee.e.pendingFiles(task)).toHaveLength(0);
    expect(lee.e.attachments(task)).toHaveLength(0);
    expect(lee.e.unsaved().some((u) => u.what.includes('notes.txt') && /allowed|read-only/.test(u.why))).toBe(true);
  });

  it_('waits while its task is in the Trash, and goes with the task if it is brought back', async () => {
    const { sam, kim, task } = await shared();
    sam.net.offline = true;
    await sam.e.attach(task, text('not too late'));
    const undo = sam.e.deleteTask(task);
    sam.net.offline = false;
    await sam.e.sync();
    expect(sam.e.pendingFiles(task)).toHaveLength(1); // not thrown away: the task can come back
    expect(sam.e.unsaved()).toEqual([]);
    undo();
    await sam.e.sync();
    expect(sam.e.pendingFiles(task)).toHaveLength(0);
    await kim.e.sync();
    expect(kim.e.attachments(task).map((a) => a.name)).toEqual(['notes.txt']);
  });

  it_('follows its task when the task is moved before the file has gone', async () => {
    const { sam, task } = await shared();
    const other = sam.e.createList('Elsewhere');
    sam.net.offline = true;
    await sam.e.attach(task, text('went along'));
    const { id } = sam.e.moveTask(task, other);
    sam.net.offline = false;
    await sam.e.sync();
    expect(sam.e.pendingFiles(id)).toHaveLength(0);
    expect(sam.e.attachments(id).map((a) => a.name)).toEqual(['notes.txt']);
    expect(sam.e.attachments(task)).toHaveLength(0);
  });

  it_('does not hold up everyone\'s edits when the upload fails on the server', async () => {
    const { sam, kim, list, task } = await shared();
    await sam.e.attach(task, text('will not go'));
    const real = sam.api.putBlob.bind(sam.api);
    sam.api.putBlob = async () => {
      throw new NetworkError('server error 500');
    };
    sam.e.addTask(list, 'Written meanwhile');
    await sam.e.sync();
    await kim.e.sync();
    expect(kim.e.tasks(list, null, 'manual').map((t) => t.title)).toContain('Written meanwhile'); // it still went up
    expect(sam.e.pendingFiles(task)).toHaveLength(1); // and the file waits for next time
    sam.api.putBlob = real;
    await sam.e.sync();
    expect(sam.e.pendingFiles(task)).toHaveLength(0);
  });

  it_('can be opened with no connection straight after it was added', async () => {
    const { sam, task } = await shared();
    await sam.e.attach(task, png());
    await sam.e.sync();
    sam.net.offline = true;
    const [a] = sam.e.attachments(task);
    expect(await sam.e.hasFile(a)).toBe(true);
    expect(await sam.e.hasFile(a, true)).toBe(true);
  });

  it_('can be given up on while it waits', async () => {
    const { sam, task } = await shared();
    sam.net.offline = true;
    await sam.e.attach(task, text('changed my mind'));
    await sam.e.discardPending(sam.e.pendingFiles(task)[0].id);
    expect(sam.e.attachmentCount(task)).toBe(0);
    sam.net.offline = false;
    await sam.e.sync();
    expect(sam.e.attachments(task)).toHaveLength(0);
  });
});

describe('changing an attachment', () => {
  it_('turns it a quarter at a time, for everyone, and remembers', async () => {
    const { sam, kim, task } = await shared();
    await sam.e.attach(task, png());
    await sam.e.sync();
    const id = sam.e.attachments(task)[0].id;
    expect(sam.e.rotateAttachment(id, 90)).toBe(90);
    expect(sam.e.rotateAttachment(id, 90)).toBe(180);
    expect(sam.e.rotateAttachment(id, -90)).toBe(90);
    expect(sam.e.rotateAttachment(id, -90)).toBe(0);
    expect(sam.e.rotateAttachment(id, -90)).toBe(270); // round the other way
    expect(sam.e.rotateAttachment(id, 90)).toBe(0);
    sam.e.rotateAttachment(id, 90);
    await sam.e.sync();
    await kim.e.sync();
    expect(kim.e.attachments(task)[0].rotation).toBe(90);
    // and Kim turning it is seen by Sam
    kim.e.rotateAttachment(id, 90);
    await kim.e.sync();
    await sam.e.sync();
    expect(sam.e.attachments(task)[0].rotation).toBe(180);
    // a fresh device that has never seen it gets the turn too
    const fresh = await device('ana');
    await fresh.e.sync();
    expect(fresh.e.attachments(task)[0].rotation).toBe(180);
    expect(() => sam.e.rotateAttachment('00000000-0000-4000-8000-000000000000', 90)).toThrow();
  });

  it_('can be renamed, and removed with Undo', async () => {
    const { sam, kim, task } = await shared();
    await sam.e.attach(task, text('hello', 'old.txt'));
    await sam.e.sync();
    const id = sam.e.attachments(task)[0].id;
    sam.e.renameAttachment(id, '  Flight times.txt ');
    sam.e.renameAttachment(id, '   '); // nothing: a name cannot be empty
    expect(sam.e.attachmentById(id)!.name).toBe('Flight times.txt');
    const undo = sam.e.removeAttachment(id);
    expect(sam.e.attachments(task)).toHaveLength(0);
    expect(sam.e.attachmentById(id)).toBeUndefined();
    undo();
    expect(sam.e.attachments(task).map((a) => a.name)).toEqual(['Flight times.txt']);
    sam.e.removeAttachment(id);
    await sam.e.sync();
    await kim.e.sync();
    expect(kim.e.attachments(task)).toHaveLength(0);
    expect(sam.e.rejections).toEqual([]);
    sam.e.removeAttachment('00000000-0000-4000-8000-000000000000')(); // nothing there: nothing happens
  });

  it_('keeps them in the order they were added', async () => {
    const { sam, task } = await shared();
    for (const name of ['c.txt', 'a.txt', 'b.txt']) {
      await sam.e.attach(task, text(name, name));
      await new Promise((r) => setTimeout(r, 5));
    }
    await sam.e.sync();
    expect(sam.e.attachments(task).map((a) => a.name)).toEqual(['c.txt', 'a.txt', 'b.txt']);
  });
});

describe('what a device keeps of the files it has opened', () => {
  it_('fetches a file once, then has it, and opens it with no connection', async () => {
    const { sam, kim, task } = await shared();
    await sam.e.attach(task, text('cached text'));
    await sam.e.sync();
    await kim.e.sync();
    const a = kim.e.attachments(task)[0];
    expect(await kim.e.hasFile(a)).toBe(false);
    await kim.e.attachmentFile(a);
    await kim.e.attachmentFile(a);
    await Promise.all([kim.e.attachmentFile(a), kim.e.attachmentFile(a)]);
    expect(kim.fetched).toHaveLength(1);
    expect(await kim.e.hasFile(a)).toBe(true);
    kim.net.offline = true;
    expect(await (await kim.e.attachmentFile(a)).text()).toBe('cached text');
  });

  it_('says it is not available offline for what was never opened', async () => {
    const { sam, kim, task } = await shared();
    await sam.e.attach(task, text('never opened'));
    await sam.e.sync();
    await kim.e.sync();
    kim.net.offline = true;
    await expect(kim.e.attachmentFile(kim.e.attachments(task)[0])).rejects.toBeInstanceOf(NetworkError);
  });

  it_('forgets it a day after it was last opened, and not before; opening a task keeps its files another day', async () => {
    let now = Date.now(); // the server refuses a device whose clock is far from its own, so a fixed date would stop working
    const { sam, task } = await shared();
    await sam.e.attach(task, text('one'));
    await sam.e.attach(task, text('two', 'two.txt'));
    await sam.e.sync();
    const kim = await device('ben', { nowMs: () => now });
    await kim.e.sync();
    const [one, two] = kim.e.attachments(task);
    await kim.e.attachmentFile(one);
    await kim.e.attachmentFile(two);
    now += (CACHE_HOURS - 4) * HOUR;
    await kim.e.warmAttachments(task); // the task was opened: both last another day from now
    now += 8 * HOUR; // 28 hours since they were fetched, 8 since the task was opened
    expect(await kim.e.files.sweep(CACHE_HOURS)).toBe(0);
    expect(await kim.e.hasFile(one)).toBe(true);
    now += CACHE_HOURS * HOUR; // not opened for more than a day
    expect(await kim.e.files.sweep(CACHE_HOURS)).toBe(2);
    expect(await kim.e.hasFile(one)).toBe(false);
    // and it is simply fetched again
    expect(await (await kim.e.attachmentFile(one)).text()).toBe('one');
  });

  it_('fetches thumbnails and then pictures ahead when a task is opened', async () => {
    const { sam, kim, task } = await shared();
    await sam.e.attach(task, png('a.png'));
    await sam.e.attach(task, text('not a picture'));
    await sam.e.sync();
    await kim.e.sync();
    await kim.e.warmAttachments(task);
    const [pic, doc] = kim.e.attachments(task);
    expect([await kim.e.hasFile(pic, true), await kim.e.hasFile(pic), await kim.e.hasFile(doc)]).toEqual([true, true, false]); // a document is only fetched when opened
    kim.net.offline = true;
    await kim.e.warmAttachments(task); // offline: quietly nothing
  });

  it_('is wiped with the rest of what a person has on the device (their database goes, and so do their files)', async () => {
    const { sam, task } = await shared();
    await sam.e.attach(task, text('private'));
    await sam.e.sync();
    await sam.e.attachmentFile(sam.e.attachments(task)[0]);
    sam.e.stop();
    sam.e.close();
    await new Promise<void>((done) => {
      indexedDB.deleteDatabase(sam.db);
      const q = indexedDB.deleteDatabase(`${sam.db}-files`);
      q.onsuccess = () => done();
    });
    const again = await device('ana', { db: sam.db });
    expect(await again.e.files.cached()).toEqual({ files: 0, bytes: 0 });
    expect(again.e.pendingFiles(task)).toEqual([]);
  });
});

describe('emptying the Trash', () => {
  it_('empties a deleted task\u2019s attachments on this device too', async () => {
    let now = Date.now(); // the server refuses a device whose clock is far from its own, so a fixed date would stop working
    const { sam, task } = await shared();
    const mine = await device('ana', { nowMs: () => now });
    await mine.e.sync();
    await mine.e.attach(task, text('goes with the task'));
    await mine.e.sync();
    const id = mine.e.attachments(task)[0].id;
    mine.e.deleteTask(task);
    await mine.e.sync();
    mine.e.stop();
    mine.e.close();
    now += 31 * 24 * HOUR;
    const later = await device('ana', { db: mine.db, nowMs: () => now });
    const row = (later.e as unknown as { rows: Map<string, { fields: Record<string, unknown> }> }).rows.get(`attachment/${id}`)!;
    expect(row.fields.sha256).toBeUndefined();
    expect(row.fields.name).toBeUndefined();
    expect(row.fields.deleted).toBeTruthy();
    expect(later.e.attachments(task)).toEqual([]);
    expect(sam).toBeTruthy();
  });
});

describe('moving and copying a task that has files', () => {
  it_('a move takes the files, as they were turned, and the old task has none; undo puts them back', async () => {
    const { sam, kim, list, task } = await shared();
    const other = sam.e.createList('Elsewhere');
    await sam.e.attach(task, png('ticket.png'));
    await sam.e.sync();
    sam.e.rotateAttachment(sam.e.attachments(task)[0].id, 90);
    const { id, undo } = sam.e.moveTask(task, other);
    expect(sam.e.attachments(task)).toEqual([]);
    expect(sam.e.attachments(id)).toMatchObject([{ name: 'ticket.png', rotation: 90, listId: other }]);
    await sam.e.sync();
    expect(sam.e.rejections).toEqual([]);
    // The server is happy to have the same file on the new task, and the bytes are there to open.
    expect(await (await sam.e.attachmentFile(sam.e.attachments(id)[0])).arrayBuffer()).toHaveProperty('byteLength', PNG.length);
    undo();
    expect(sam.e.attachments(id)).toEqual([]);
    expect(sam.e.attachments(task).map((a) => a.name)).toEqual(['ticket.png']);
    await sam.e.sync();
    await kim.e.sync();
    expect(kim.e.attachments(task).map((a) => a.name)).toEqual(['ticket.png']);
    expect(list).not.toBe(other);
  });

  it_('a copy keeps the files on both tasks', async () => {
    const { sam, task } = await shared();
    await sam.e.attach(task, text('hello', 'a.txt'));
    await sam.e.sync();
    const { id } = sam.e.duplicate(task);
    expect(sam.e.attachments(id).map((a) => a.name)).toEqual(['a.txt']);
    expect(sam.e.attachments(task).map((a) => a.name)).toEqual(['a.txt']);
    await sam.e.sync();
    expect(sam.e.rejections).toEqual([]);
    expect(await (await sam.e.attachmentFile(sam.e.attachments(id)[0])).text()).toBe('hello');
  });
});
