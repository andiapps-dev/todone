// Changes that will never reach the server are kept in words until the person dismisses them.
import 'fake-indexeddb/auto';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { Api } from '../src/lib/api';
import { Engine } from '../src/lib/engine';
import type { Change } from '../src/lib/types';
import { combine, describe as inWords, plainReason, UNSAVED_MAX } from '../src/lib/unsaved';

const BASE = process.env.TODONE_TEST_BASE ?? '';
const USERS: Record<string, { id: string; token: string }> = process.env.TODONE_TEST_USERS ? JSON.parse(process.env.TODONE_TEST_USERS) : {};
const live_ = BASE ? describe : describe.skip;
let n = 0;
const live: Engine[] = [];

afterEach(() => {
  for (const e of live.splice(0)) {
    e.stop();
    e.close();
  }
});

const change = (type: string, fields: Record<string, unknown>): Change => ({ type, id: 'x', fields: Object.fromEntries(Object.entries(fields).map(([k, v]) => [k, { value: v, stamp: 's' }])) });

describe('putting a refused change into words', () => {
  const now: Record<string, unknown> = { title: 'Milk', name: 'Shopping', task_id: 't1' };
  const words = (type: string, fields: Record<string, unknown>, held = now) => inWords(change(type, fields), (f) => held[f], (id) => (id === 't1' ? 'Milk' : ''))?.what;

  it.each([
    ['task', { list_id: 'l', title: 'Eggs' }, 'New task “Eggs”'],
    ['task', { deleted: true }, 'Deleting “Milk”'],
    ['task', { title: 'Oat milk' }, 'Renaming a task to “Oat milk”'],
    ['task', { completed: true }, 'Ticking off “Milk”'],
    ['task', { completed: false }, 'Unticking “Milk”'],
    ['task', { description: 'two' }, 'Notes on “Milk”'],
    ['task', { due_date: '2026-12-01' }, 'Due date of “Milk”'],
    ['task', { important: true }, 'A change to “Milk”'],
    ['list', { name: 'Food' }, 'List name “Food”'],
    ['list', { deleted: true }, 'Deleting the list “Shopping”'],
    ['list', { color: 'red' }, 'A change to the list “Shopping”'],
    ['reminder', { remind_at: '2026-12-01T09:00:00Z' }, 'A reminder on “Milk”'],
  ])('%s %j', (type, fields, want) => expect(words(type, fields)).toBe(want));

  it('manages with nothing to name things by', () => {
    expect(words('task', { completed: true }, {})).toBe('Ticking off (no name)');
    expect(words('reminder', { deleted: true }, {})).toBe('A reminder on a task');
  });

  it('keeps what was typed, and says nothing about display settings', () => {
    expect(inWords(change('task', { title: 'Eggs', description: 'brown ones', url: null }), () => undefined, () => '')?.text).toEqual(['Eggs', 'brown ones']);
    expect(inWords(change('listpref', { pinned: true }), () => undefined, () => '')).toBeNull();
  });

  it('gives the reason in plain words', () => {
    expect(plainReason('this list is read-only for you')).toContain('not allowed');
    expect(plainReason('a helper cannot add tasks')).toContain('not allowed');
    expect(plainReason('list not found')).toContain('no longer have access');
    expect(plainReason('stamp is too far in the future')).toBe('The server did not accept it: stamp is too far in the future.');
  });

  it('adds later refusals of the same thing to what is there', () => {
    const first = { id: 'task/x', at: 1, what: 'New task “Eggs”', list: 'Shopping', why: 'a', text: ['Eggs'] };
    expect(combine(first, { id: 'task/x', at: 2, what: 'Notes on “Eggs”', list: '', why: 'b', text: ['Eggs', 'brown'] })).toEqual({
      id: 'task/x',
      at: 2,
      what: 'New task “Eggs”',
      list: 'Shopping',
      why: 'b',
      text: ['Eggs', 'brown'],
    });
    expect(combine(undefined, first)).toBe(first);
  });
});

live_('changes that cannot be saved', () => {
  async function open(user: string, db = `unsaved-${process.pid}-${Date.now()}-${n++}`) {
    const net = { offline: false };
    const api = new Api({
      base: BASE,
      headers: { Cookie: `todone_session=${USERS[user].token}` },
      fetch: (...a) => (net.offline ? Promise.reject(new TypeError('offline')) : fetch(...a)),
    });
    const e = await Engine.open({ api, dbName: db, userId: USERS[user].id });
    live.push(e);
    return { e, api, net, db };
  }

  /** Sam's list, shared with Kim, who has it and is now offline. */
  async function shared(role = 'editor') {
    const sam = await open('sol');
    const kim = await open('sky');
    const list = sam.e.createList('Shared');
    await sam.e.sync();
    await sam.api.share(list, 'sky', role as 'editor');
    await kim.e.sync();
    kim.net.offline = true;
    return { sam, kim, list };
  }

  it('keeps what was typed when the person has been removed from the list', async () => {
    const { sam, kim, list } = await shared();
    const task = kim.e.addTask(list, 'written on the train')!;
    kim.e.setDescription(task, 'with a long note');
    await sam.api.unshare(list, USERS.sky.id);
    kim.net.offline = false;
    await kim.e.sync();
    expect(kim.e.status.pending).toBe(0);
    expect(kim.e.listIds()).not.toContain(list);
    expect(kim.e.unsaved()).toEqual([expect.objectContaining({ what: 'New task “written on the train”', list: 'Shared', text: ['written on the train', 'with a long note'] })]);
    expect(kim.e.unsaved()[0].why).toContain('no longer have access');
  });

  it('keeps it when the person can now only view', async () => {
    const { sam, kim, list } = await shared();
    kim.e.addTask(list, 'too late');
    await sam.api.share(list, 'sky', 'viewer');
    kim.net.offline = false;
    await kim.e.sync();
    expect(kim.e.unsaved()).toEqual([expect.objectContaining({ what: 'New task “too late”', why: expect.stringContaining('not allowed') })]);
  });

  it('still has it after the app is closed, until dismissed', async () => {
    const { sam, kim, list } = await shared();
    kim.e.addTask(list, 'remember me');
    await sam.api.unshare(list, USERS.sky.id);
    kim.net.offline = false;
    await kim.e.sync();
    for (const e of live.splice(0)) e.close();
    const again = await open('sky', kim.db);
    expect(again.e.unsaved().map((u) => u.text)).toEqual([['remember me']]);
    again.e.dismissUnsaved(again.e.unsaved().map((u) => u.id));
    expect(again.e.unsaved()).toEqual([]);
    await again.e.flush();
    again.e.close();
    live.pop();
    expect((await open('sky', kim.db)).e.unsaved()).toEqual([]);
  });

  it('shows in another window of the app too', async () => {
    const { sam, kim, list } = await shared();
    const other = await open('sky', kim.db);
    kim.e.addTask(list, 'seen in both');
    await sam.api.unshare(list, USERS.sky.id);
    kim.net.offline = false;
    await kim.e.sync();
    await vi.waitFor(() => expect(other.e.unsaved().map((u) => u.text)).toEqual([['seen in both']]));
  });

  it('catches edits made between sending and hearing that the list is gone', async () => {
    const { sam, kim, list } = await shared();
    const real = kim.api.pull.bind(kim.api);
    kim.api.pull = async (cursors) => {
      kim.api.pull = real;
      kim.e.addTask(list, 'typed while syncing');
      await sam.api.unshare(list, USERS.sky.id);
      return real(cursors);
    };
    kim.net.offline = false;
    await kim.e.sync();
    expect(kim.e.unsaved().map((u) => u.text)).toEqual([['typed while syncing']]);
  });

  it('says nothing when everything was accepted', async () => {
    const { kim, list } = await shared();
    kim.e.addTask(list, 'fine');
    kim.net.offline = false;
    await kim.e.sync();
    expect(kim.e.unsaved()).toEqual([]);
  });

  it(`keeps no more than ${UNSAVED_MAX}, the latest`, async () => {
    const { sam, kim, list } = await shared();
    for (let i = 0; i < UNSAVED_MAX + 5; i++) kim.e.addTask(list, `task ${i}`, { index: -1 });
    await sam.api.unshare(list, USERS.sky.id);
    kim.net.offline = false;
    await kim.e.sync();
    await kim.e.flush();
    expect(kim.e.unsaved()).toHaveLength(UNSAVED_MAX);
    expect(kim.e.unsaved().at(-1)!.text).toEqual([`task ${UNSAVED_MAX + 4}`]);
  });
});

// A sign-in that has run out must not cost the person what they had not sent yet.
live_('when the sign-in has run out', () => {
  it('keeps the unsent changes and sends them after signing in again', async () => {
    const db = `expired-${process.pid}-${Date.now()}`;
    const session = { token: USERS.sol.token };
    const api = new Api({ base: BASE, fetch: (url, init) => fetch(url, { ...init, headers: { ...(init?.headers as Record<string, string>), Cookie: `todone_session=${session.token}` } }) });
    const e = await Engine.open({ api, dbName: db, userId: USERS.sol.id });
    live.push(e);
    session.token = 'expired';
    const list = e.createList('Typed while signed out');
    await e.sync();
    expect([e.status.state, e.status.pending > 0, e.unsaved()]).toEqual(['signedOut', true, []]);
    session.token = USERS.sol.token;
    await e.sync();
    expect([e.status.state, e.status.pending]).toEqual(['idle', 0]);
    expect(e.listIds()).toContain(list);
  });
});
