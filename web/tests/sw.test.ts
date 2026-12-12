// The service worker's handling of a tapped notification, run against a stand-in for the browser's worker globals.
import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';

interface Win {
  focus: () => Promise<void>;
  postMessage: (m: unknown) => void;
  navigate?: (u: string) => Promise<unknown>;
}

function worker(windows: Win[]) {
  const handlers: Record<string, (e: unknown) => void> = {};
  const opened: string[] = [];
  const calls: string[] = [];
  const shown: { title: string; options: Record<string, unknown> }[] = [];
  const self = {
    addEventListener: (type: string, h: (e: unknown) => void) => (handlers[type] = h),
    location: { origin: 'https://todone.test' },
    clients: { matchAll: async () => windows, openWindow: async (u: string) => void opened.push(u), claim: async () => {} },
    registration: { showNotification: async (title: string, options: Record<string, unknown>) => void shown.push({ title, options }) },
    skipWaiting: async () => {},
  };
  const source = readFileSync('sw.template.js', 'utf8').replace('__PRECACHE__', '[]');
  const fetch = async (u: string) => (calls.push(u), { ok: true, status: 200 });
  new Function('self', 'caches', 'fetch', source)(self, {}, fetch);
  return {
    opened,
    calls,
    shown,
    async push(data: unknown) {
      let done: Promise<unknown> = Promise.resolve();
      handlers['push']({ data: { json: () => data, text: () => '' }, waitUntil: (p: Promise<unknown>) => (done = p) });
      await done;
    },
    async tap(data: { url?: string; id?: string }, action = '') {
      let done: Promise<unknown> = Promise.resolve();
      handlers['notificationclick']({ notification: { data, close() {} }, action, waitUntil: (p: Promise<unknown>) => (done = p) });
      await done;
    },
  };
}

function win(how: 'redirects' | 'refuses' | 'cannot') {
  const log: unknown[] = [];
  const w: Win = { focus: async () => void log.push('focus'), postMessage: (m) => void log.push(m) };
  if (how === 'redirects') w.navigate = async (u) => void log.push(['navigate', u]);
  if (how === 'refuses') w.navigate = async () => Promise.reject(new TypeError('not controlled'));
  return { w, log };
}

const TASK = '/#/l/11111111-1111-4111-8111-111111111111/t/22222222-2222-4222-8222-222222222222';

describe('tapping a notification', () => {
  it('opens the app at the task when it is closed', async () => {
    const sw = worker([]);
    await sw.tap({ url: TASK });
    expect(sw.opened).toEqual([TASK]);
  });

  it('brings an open window forward and takes it to the task', async () => {
    const one = win('redirects');
    const sw = worker([one.w]);
    await sw.tap({ url: TASK });
    expect(one.log).toEqual(['focus', ['navigate', TASK]]);
    expect(sw.opened).toEqual([]);
  });

  for (const how of ['refuses', 'cannot'] as const) {
    it(`asks the page to go there itself when the browser ${how === 'refuses' ? 'refuses to redirect it' : 'cannot redirect at all'}`, async () => {
      const one = win(how);
      const sw = worker([one.w]);
      await sw.tap({ url: TASK });
      expect(one.log).toEqual(['focus', { type: 'open', url: TASK }]);
    });
  }

  it('does not open anything for its Done button', async () => {
    const one = win('redirects');
    const sw = worker([one.w]);
    await sw.tap({ url: TASK, id: 'r1' }, 'done');
    expect(sw.calls).toEqual(['/api/reminders/r1/done']);
    expect(sw.opened).toEqual([]);
    expect(one.log).not.toContain('focus');
  });
});

describe('a reminder notification', () => {
  const first = { title: 'Call the dentist', body: 'Chores', url: TASK, tag: 'reminder-r1', id: 'r1', snoozeLabel: 'Snooze 10m' };

  it('is shown once, with Done and Snooze, and stays until acted on', async () => {
    const sw = worker([]);
    await sw.push(first);
    expect(sw.shown).toHaveLength(1);
    const o = sw.shown[0].options;
    expect(o.tag).toBe('reminder-r1');
    expect(o.requireInteraction).toBe(true);
    expect(o.renotify).toBe(false); // the first announcement needs no special treatment
    expect((o.actions as { title: string }[]).map((a) => a.title)).toEqual(['Done', 'Snooze 10m']);
  });

  it('replaces the earlier one but alerts again when it is a repeat', async () => {
    const sw = worker([]);
    await sw.push({ ...first, renotify: true });
    const o = sw.shown[0].options;
    expect(o.tag).toBe('reminder-r1'); // same tag: the repeat takes the place of the first
    expect(o.renotify).toBe(true); // without this Android would swap it silently and nobody would notice
    expect((o.actions as { title: string }[]).map((a) => a.title)).toEqual(['Done', 'Snooze 10m']);
  });

  it('never asks to alert again without a tag (the browser refuses that combination)', async () => {
    const sw = worker([]);
    await sw.push({ ...first, tag: undefined, renotify: true });
    expect(sw.shown[0].options.renotify).toBe(false);
  });

  it('keeps the Done button off for someone who may only view the list', async () => {
    const sw = worker([]);
    await sw.push({ ...first, renotify: true, noDone: true });
    expect((sw.shown[0].options.actions as { title: string }[]).map((a) => a.title)).toEqual(['Snooze 10m']);
  });
});
