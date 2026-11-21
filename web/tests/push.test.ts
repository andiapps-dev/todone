import { afterEach, describe, expect, it, vi } from 'vitest';
import { currentState, deviceLabel, detect, disable, enable, isIOS, isStandalone } from '../src/lib/push';
import type { Api } from '../src/lib/api';

afterEach(() => vi.unstubAllGlobals());

const env = (o: { ua?: string; platform?: string; touch?: number; sw?: boolean; push?: boolean; notif?: boolean; standalone?: boolean; navStandalone?: boolean } = {}) => {
  const nav: Record<string, unknown> = { userAgent: o.ua ?? 'Mozilla/5.0 (X11; Linux x86_64)', platform: o.platform ?? 'Linux', maxTouchPoints: o.touch ?? 0 };
  if (o.sw !== false) nav.serviceWorker = { ready: Promise.resolve(null) };
  if (o.navStandalone !== undefined) nav.standalone = o.navStandalone;
  vi.stubGlobal('navigator', nav);
  const win: Record<string, unknown> = { matchMedia: () => ({ matches: !!o.standalone }) };
  if (o.push !== false) win.PushManager = class {};
  vi.stubGlobal('window', win);
  if (o.notif !== false) vi.stubGlobal('Notification', { permission: 'default', requestPermission: async () => 'granted' });
  else vi.stubGlobal('Notification', undefined);
  // `'Notification' in window` is what detect() asks.
  if (o.notif !== false) win.Notification = {};
  return nav;
};

describe('what this device can do about notifications', () => {
  it('knows an iPhone, an iPad and an iPad that pretends to be a Mac', () => {
    env({ ua: 'Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X)' });
    expect(isIOS()).toBe(true);
    env({ ua: 'Mozilla/5.0 (iPad; CPU OS 17_0 like Mac OS X)' });
    expect(isIOS()).toBe(true);
    env({ ua: 'Mozilla/5.0 (Macintosh)', platform: 'MacIntel', touch: 5 });
    expect(isIOS()).toBe(true);
    env({ ua: 'Mozilla/5.0 (Macintosh)', platform: 'MacIntel', touch: 0 });
    expect(isIOS()).toBe(false);
  });
  it('notices an app added to the home screen, either way the browser says so', () => {
    env({ standalone: true });
    expect(isStandalone()).toBe(true);
    env({ standalone: false, navStandalone: true });
    expect(isStandalone()).toBe(true);
    env({ standalone: false });
    expect(isStandalone()).toBe(false);
  });
  it('says OK when everything is there', () => {
    env();
    expect(detect()).toEqual({ kind: 'ok' });
  });
  it('says why when the background worker is missing', () => {
    env({ sw: false });
    const d = detect();
    expect(d.kind).toBe('unsupported');
  });
  it('asks an iPhone to be added to the home screen first, but only if it has not been', () => {
    env({ ua: 'Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X)', push: false, notif: false });
    expect(detect()).toEqual({ kind: 'needs-install' });
    env({ ua: 'Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X)', push: false, notif: false, standalone: true });
    expect(detect().kind).toBe('unsupported');
  });
  it('says a desktop browser without push cannot show them', () => {
    env({ push: false });
    expect(detect().kind).toBe('unsupported');
  });
  it('labels the device for the list of places you get reminders', () => {
    env({ ua: 'Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X)' });
    expect(deviceLabel()).toBe('iPhone or iPad');
    env({ ua: 'Mozilla/5.0 (Linux; Android 14; Pixel)' });
    expect(deviceLabel()).toBe('Android phone');
    env();
    expect(deviceLabel()).toBe('Computer');
  });
});

/** A subscription and registration the tests can inspect. */
function browser(opts: { existing?: { key: number[] | null; endpoint?: string } | null; permission?: NotificationPermission; request?: NotificationPermission; reg?: boolean } = {}) {
  const log = { unsubscribed: 0, subscribed: 0 };
  const mk = (key: number[] | null, endpoint = 'https://push.example/e1') => ({
    endpoint,
    options: { applicationServerKey: key ? new Uint8Array(key).buffer : null },
    unsubscribe: async () => void log.unsubscribed++,
    toJSON: () => ({ endpoint, keys: { p256dh: 'P', auth: 'A' } }),
  });
  let sub = opts.existing ? mk(opts.existing.key, opts.existing.endpoint) : null;
  const reg = {
    pushManager: {
      getSubscription: async () => sub,
      subscribe: async (o: { applicationServerKey: BufferSource }) => {
        log.subscribed++;
        sub = mk(Array.from(new Uint8Array(o.applicationServerKey as ArrayBuffer)));
        return sub;
      },
    },
  };
  const nav = env();
  nav.serviceWorker = { ready: opts.reg === false ? new Promise(() => {}) : Promise.resolve(reg) };
  vi.stubGlobal('Notification', { permission: opts.permission ?? 'default', requestPermission: async () => opts.request ?? 'granted' });
  return log;
}

const apiWith = (o: Partial<Record<'pushConfig' | 'pushSubscribe' | 'pushUnsubscribe', unknown>> = {}) => {
  const calls: unknown[] = [];
  const api = {
    pushConfig: o.pushConfig ?? (async () => ({ enabled: true, publicKey: 'AQID' })), // bytes 1,2,3
    pushSubscribe: o.pushSubscribe ?? (async (s: unknown) => void calls.push(s)),
    pushUnsubscribe: o.pushUnsubscribe ?? (async (e: unknown) => void calls.push(e)),
  } as unknown as Api;
  return { api, calls };
};

describe('turning reminders on', () => {
  it('subscribes and registers the device with the server', async () => {
    const log = browser();
    const { api, calls } = apiWith();
    await enable(api, 'My phone');
    expect(log.subscribed).toBe(1);
    expect(calls).toEqual([{ endpoint: 'https://push.example/e1', keys: { p256dh: 'P', auth: 'A' }, label: 'My phone' }]);
  });
  it('refuses with a clear reason when the server has not set notifications up', async () => {
    browser();
    await expect(enable(apiWith({ pushConfig: async () => ({ enabled: false }) }).api, 'x')).rejects.toThrow('not set up on the server');
    await expect(enable(apiWith({ pushConfig: async () => ({ enabled: true }) }).api, 'x')).rejects.toThrow('not set up on the server');
  });
  it('says so when notifications are blocked, and when the question was dismissed', async () => {
    browser({ request: 'denied' });
    await expect(enable(apiWith().api, 'x')).rejects.toThrow('blocked');
    browser({ request: 'default' });
    await expect(enable(apiWith().api, 'x')).rejects.toThrow('not granted');
  });
  it('does not hang when the app has no background worker registered yet', async () => {
    vi.useFakeTimers();
    browser({ reg: false });
    const p = enable(apiWith().api, 'x');
    const done = expect(p).rejects.toThrow('not ready');
    await vi.advanceTimersByTimeAsync(3000);
    await done;
    vi.useRealTimers();
  });
  it('replaces a subscription made with a different server key (an older version of the app)', async () => {
    const log = browser({ existing: { key: [9, 9, 9] } });
    await enable(apiWith().api, 'x');
    expect(log.unsubscribed).toBe(1);
    expect(log.subscribed).toBe(1);
  });
  it('reuses a subscription that already has the right key', async () => {
    const log = browser({ existing: { key: [1, 2, 3] } });
    await enable(apiWith().api, 'x');
    expect(log.unsubscribed).toBe(0);
    expect(log.subscribed).toBe(0);
  });
  it('treats a subscription with no key at all as the wrong one', async () => {
    const log = browser({ existing: { key: null } });
    await enable(apiWith().api, 'x');
    expect(log.unsubscribed).toBe(1);
  });
});

describe('turning reminders off, and reporting the state', () => {
  it('unsubscribes this device, telling the server first', async () => {
    const log = browser({ existing: { key: [1, 2, 3], endpoint: 'https://push.example/e9' } });
    const { api, calls } = apiWith();
    await disable(api);
    expect(calls).toEqual(['https://push.example/e9']);
    expect(log.unsubscribed).toBe(1);
  });
  it('still stops delivery here when the server cannot be told (offline)', async () => {
    const log = browser({ existing: { key: [1, 2, 3] } });
    await disable(apiWith({ pushUnsubscribe: async () => { throw new Error('offline'); } }).api);
    expect(log.unsubscribed).toBe(1);
  });
  it('does nothing when there is nothing to turn off', async () => {
    const log = browser();
    await disable(apiWith().api);
    expect(log.unsubscribed).toBe(0);
  });
  it('reports subscribed only with permission granted', async () => {
    browser({ existing: { key: [1, 2, 3] }, permission: 'granted' });
    expect(await currentState(apiWith().api)).toMatchObject({ subscribed: true, serverEnabled: true, permission: 'granted' });
    browser({ existing: { key: [1, 2, 3] }, permission: 'denied' });
    expect((await currentState(apiWith().api)).subscribed).toBe(false);
  });
  it('reports "unknown" for the server when offline, and n/a when unsupported', async () => {
    browser({ permission: 'granted' });
    expect((await currentState(apiWith({ pushConfig: async () => { throw new Error('offline'); } }).api)).serverEnabled).toBe(false);
    env({ sw: false });
    expect(await currentState(apiWith().api)).toMatchObject({ permission: 'n/a', subscribed: false });
  });
});
