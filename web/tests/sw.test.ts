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
  const self = {
    addEventListener: (type: string, h: (e: unknown) => void) => (handlers[type] = h),
    location: { origin: 'https://todone.test' },
    clients: { matchAll: async () => windows, openWindow: async (u: string) => void opened.push(u), claim: async () => {} },
    registration: { showNotification: async () => {} },
    skipWaiting: async () => {},
  };
  const source = readFileSync('sw.template.js', 'utf8').replace('__PRECACHE__', '[]');
  const fetch = async (u: string) => (calls.push(u), { ok: true, status: 200 });
  new Function('self', 'caches', 'fetch', source)(self, {}, fetch);
  return {
    opened,
    calls,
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
