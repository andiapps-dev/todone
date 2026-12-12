// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
  for (const k of ['serviceWorker']) delete (navigator as unknown as Record<string, unknown>)[k];
  delete (window as unknown as Record<string, unknown>).PushManager;
  delete (window as unknown as Record<string, unknown>).Notification;
});

/** What a browser with working push looks like: a registration holding at most one subscription. */
function pushSupport(opts: { permission?: NotificationPermission; subscribed?: boolean; request?: NotificationPermission } = {}) {
  const log = { subscribed: 0, unsubscribed: 0 };
  let sub: { endpoint: string; options: { applicationServerKey: null }; unsubscribe: () => Promise<void>; toJSON: () => unknown } | null = null;
  const mk = () => ({
    endpoint: 'https://push.example/e1',
    options: { applicationServerKey: null },
    unsubscribe: async () => {
      log.unsubscribed++;
      sub = null;
    },
    toJSON: () => ({ endpoint: 'https://push.example/e1', keys: { p256dh: 'P', auth: 'A' } }),
  });
  if (opts.subscribed) sub = mk();
  const reg = {
    pushManager: {
      getSubscription: async () => sub,
      subscribe: async () => {
        log.subscribed++;
        sub = mk();
        return sub;
      },
    },
  };
  Object.defineProperty(navigator, 'serviceWorker', { value: { ready: Promise.resolve(reg), addEventListener() {} }, configurable: true });
  (window as unknown as Record<string, unknown>).PushManager = class {};
  (window as unknown as Record<string, unknown>).Notification = { permission: opts.permission ?? 'default', requestPermission: async () => opts.request ?? 'granted' };
  vi.stubGlobal('Notification', (window as unknown as Record<string, unknown>).Notification);
  return log;
}

const serverPush = (enabled: boolean) => ui.server.on('/api/push/config', () => ({ json: { enabled, publicKey: 'AQID' } }));

describe('this device, in Settings', () => {
  it('explains when this browser cannot do notifications', async () => {
    ui = await boot({ hash: '#/settings' });
    expect(ui.text()).toContain('Not available on this device');
    expect(ui.$('a[href="#/reminders"]')).not.toBeNull();
  });

  it('asks an iPhone to be added to the Home Screen first', async () => {
    Object.defineProperty(navigator, 'userAgent', { value: 'Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X)', configurable: true });
    try {
      Object.defineProperty(navigator, 'serviceWorker', { value: { ready: Promise.resolve(null), addEventListener() {} }, configurable: true });
      ui = await boot({ hash: '#/settings' });
      expect(ui.text()).toContain('Add ToDone to your Home Screen first');
    } finally {
      Object.defineProperty(navigator, 'userAgent', { value: 'Mozilla/5.0 (jsdom)', configurable: true });
    }
  });

  it('says so when the server has not set notifications up', async () => {
    pushSupport();
    ui = await boot({ hash: '#/settings' });
    expect(ui.text()).toContain('Not set up yet');
  });

  it('explains how to unblock notifications, and re-checks when asked', async () => {
    pushSupport({ permission: 'denied' });
    ui = await boot({ hash: '#/settings' });
    // The server config is read when the screen opens, so enable it and re-check.
    serverPush(true);
    await ui.go('#/reminders');
    await ui.go('#/settings');
    expect(ui.text()).toContain('Notifications are blocked');
    await ui.clickText('.btn', 'I changed it');
    expect(ui.text()).toContain('Notifications are blocked');
  });

  it('turns reminders on with a named device, and tells the server', async () => {
    const log = pushSupport();
    ui = await boot({ hash: '#/settings' });
    serverPush(true);
    await ui.go('#/reminders');
    await ui.go('#/settings');
    expect(ui.text()).toContain('Get reminders as notifications');
    await ui.type(ui.$('input[aria-label="Device name"]'), 'Kitchen tablet');
    await ui.clickText('.btn.primary', 'Turn on reminders');
    expect(log.subscribed).toBe(1);
    const sent = ui.server.calls.find((c) => c.path === '/api/push/subscribe');
    expect(sent?.body).toMatchObject({ endpoint: 'https://push.example/e1', label: 'Kitchen tablet' });
    expect(ui.text()).toContain('Reminders are on for this device');
  });

  it('reports why it could not turn on', async () => {
    pushSupport({ request: 'denied' });
    ui = await boot({ hash: '#/settings' });
    serverPush(true);
    await ui.go('#/reminders');
    await ui.go('#/settings');
    await ui.clickText('.btn.primary', 'Turn on reminders');
    expect(ui.$('.notice-text[role="status"]')!.textContent).toContain('blocked');
  });

  it('sends a test, and says how many devices it reached', async () => {
    pushSupport({ permission: 'granted', subscribed: true });
    ui = await boot({ hash: '#/settings' });
    serverPush(true);
    await ui.go('#/reminders');
    await ui.go('#/settings');
    expect(ui.text()).toContain('Reminders are on for this device');
    ui.server.on('/api/push/test', () => ({ json: { devices: 2, sent: 2, failed: 0 } }));
    await ui.clickText('.btn', 'Send a test');
    expect(ui.text()).toContain('Sent to 2 devices');
    ui.server.on('/api/push/test', () => ({ json: { devices: 1, sent: 0, failed: 1 } }));
    await ui.clickText('.btn', 'Send a test');
    expect(ui.text()).toContain('could not be delivered');
    ui.server.on('/api/push/test', () => ({ status: 400, json: { error: 'nope' } }));
    await ui.clickText('.btn', 'Send a test');
    expect(ui.text()).toContain('nope');
  });

  it('turns reminders off for this device', async () => {
    const log = pushSupport({ permission: 'granted', subscribed: true });
    ui = await boot({ hash: '#/settings' });
    serverPush(true);
    await ui.go('#/reminders');
    await ui.go('#/settings');
    await ui.clickText('.btn', 'Turn off here');
    expect(log.unsubscribed).toBe(1);
    expect(ui.server.calls.some((c) => c.path === '/api/push/unsubscribe')).toBe(true);
    expect(ui.text()).toContain('Reminders are off for this device');
  });
});

describe('your day, in Settings', () => {
  const saved = () => ui.server.calls.filter((c) => c.method === 'PUT' && c.path === '/api/settings').map((c) => c.body);

  it('load the person\'s settings and save each change', async () => {
    ui = await boot({ hash: '#/settings' });
    const boxes = ui.$$<HTMLInputElement>('section[aria-label="Your day"] input[type="checkbox"]');
    expect(boxes).toHaveLength(4);
    expect(boxes[0].checked).toBe(true); // notifications on by default
    expect(ui.$<HTMLSelectElement>('select[aria-label="Snooze length"]')!.value).toBe('10');

    boxes[0].checked = false;
    boxes[0].dispatchEvent(new Event('change', { bubbles: true }));
    await ui.settle();
    expect(saved().at(-1)).toMatchObject({ pushEnabled: false });
    expect(ui.text()).toContain('Saved');

    const snooze = ui.$<HTMLSelectElement>('select[aria-label="Snooze length"]')!;
    snooze.value = '30';
    snooze.dispatchEvent(new Event('change', { bubbles: true }));
    await ui.settle();
    expect(saved().at(-1)).toMatchObject({ snoozeMinutes: 30 });
  });

  it('keep reminding until it is done: on by default, a gap to choose, and a switch to turn it off', async () => {
    ui = await boot({ hash: '#/settings' });
    ui.server.on('/api/settings', (body, method) => (method === 'PUT' ? { json: body } : undefined));
    const box = () => ui.$$<HTMLInputElement>('section[aria-label="Your day"] input[type="checkbox"]')[3];
    expect(ui.text()).toContain("Keep reminding me until it's done");
    expect(box().checked).toBe(true);
    const gap = () => ui.$<HTMLSelectElement>('select[aria-label="Remind me again every"]')!;
    expect(gap().value).toBe('60');
    expect([...gap().options].map((o) => o.text)).toEqual(['30 minutes', '1 hour', '2 hours', '4 hours']);

    gap().value = '240';
    gap().dispatchEvent(new Event('change', { bubbles: true }));
    await ui.settle();
    expect(saved().at(-1)).toMatchObject({ nagOff: false, nagMinutes: 240 });

    box().checked = false;
    box().dispatchEvent(new Event('change', { bubbles: true }));
    await ui.settle();
    expect(saved().at(-1)).toMatchObject({ nagOff: true, nagMinutes: 240 });
    expect(ui.$('select[aria-label="Remind me again every"]')).toBeNull(); // nothing to choose while it is off

    box().checked = true;
    box().dispatchEvent(new Event('change', { bubbles: true }));
    await ui.settle();
    expect(saved().at(-1)).toMatchObject({ nagOff: false });
    expect(gap().value).toBe('240'); // the choice is remembered while it was off
  });

  it('show a gap set by another app that is not one of the usual choices', async () => {
    ui = await boot({
      hash: '#/settings',
      setup: (server) => server.on('/api/settings', () => ({ json: { pushEnabled: true, quietStart: '', quietEnd: '', tz: '', snoozeMinutes: 10, nagOff: false, nagMinutes: 45, digestEnabled: true, digestTime: '07:00' } })),
    });
    const gap = ui.$<HTMLSelectElement>('select[aria-label="Remind me again every"]')!;
    expect(gap.value).toBe('45');
    expect([...gap.options].map((o) => o.text)).toEqual(['30 minutes', '45 minutes', '1 hour', '2 hours', '4 hours']);
  });

  it('have a morning summary that is on at 7am, can be moved, and can be switched off', async () => {
    ui = await boot({ hash: '#/settings' });
    ui.server.on('/api/settings', (body, method) => (method === 'PUT' ? { json: body } : undefined)); // like the real server: answers with what it saved
    const box = () => ui.$$<HTMLInputElement>('section[aria-label="Your day"] input[type="checkbox"]')[1];
    expect(box().checked).toBe(true);
    const time = ui.$<HTMLInputElement>('input[aria-label="Morning summary time"]')!;
    expect(time.value).toBe('07:00');
    time.value = '06:15';
    time.dispatchEvent(new Event('change', { bubbles: true }));
    await ui.settle();
    expect(saved().at(-1)).toMatchObject({ digestEnabled: true, digestTime: '06:15' });
    box().checked = false;
    box().dispatchEvent(new Event('change', { bubbles: true }));
    await ui.settle();
    expect(saved().at(-1)).toMatchObject({ digestEnabled: false, digestTime: '06:15' });
    expect(ui.$('input[aria-label="Morning summary time"]')).toBeNull(); // nothing to set while it is off
  });

  it('turn quiet hours on with sensible defaults, edit them, and turn them off', async () => {
    ui = await boot({ hash: '#/settings' });
    expect(ui.$('input[aria-label="Quiet hours start"]')).toBeNull();
    const quiet = ui.$$<HTMLInputElement>('section[aria-label="Your day"] input[type="checkbox"]')[2];
    quiet.checked = true;
    quiet.dispatchEvent(new Event('change', { bubbles: true }));
    await ui.settle();
    expect(saved().at(-1)).toMatchObject({ quietStart: '22:00', quietEnd: '07:00' });
    const start = ui.$<HTMLInputElement>('input[aria-label="Quiet hours start"]')!;
    start.value = '21:30';
    start.dispatchEvent(new Event('change', { bubbles: true }));
    await ui.settle();
    expect(saved().at(-1)).toMatchObject({ quietStart: '21:30' });
    const end = ui.$<HTMLInputElement>('input[aria-label="Quiet hours end"]')!;
    end.value = '06:00';
    end.dispatchEvent(new Event('change', { bubbles: true }));
    await ui.settle();
    expect(saved().at(-1)).toMatchObject({ quietEnd: '06:00' });
    const off = ui.$$<HTMLInputElement>('section[aria-label="Your day"] input[type="checkbox"]')[2];
    off.checked = false;
    off.dispatchEvent(new Event('change', { bubbles: true }));
    await ui.settle();
    expect(saved().at(-1)).toMatchObject({ quietStart: '', quietEnd: '' });
  });

  it('say so when they cannot be loaded or saved', async () => {
    ui = await boot();
    ui.server.on('/api/settings', () => ({ status: 503, json: { error: 'down' } })); // the server is unwell
    await ui.go('#/settings');
    expect(ui.$('[role="alert"]')!.textContent).toContain('need a connection');
    expect(ui.$('section[aria-label="Your day"] input[type="checkbox"]')).toBeNull();
  });

  it('show a refusal from the server when saving', async () => {
    ui = await boot({ hash: '#/settings' });
    ui.server.on('/api/settings', (_b, method) => (method === 'PUT' ? { status: 400, json: { error: 'quiet hours must be two times' } } : undefined));
    const box = ui.$$<HTMLInputElement>('section[aria-label="Your day"] input[type="checkbox"]')[0];
    box.checked = false;
    box.dispatchEvent(new Event('change', { bubbles: true }));
    await ui.settle();
    expect(ui.$('[role="alert"]')!.textContent).toContain('quiet hours must be two times');
  });
});
