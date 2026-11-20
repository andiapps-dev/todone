// Turning notifications on and off for this device. The browser, not us,
// decides whether notifications can work here; this reports honestly why not.

import type { Api } from './api';

export type Support = { kind: 'ok' } | { kind: 'needs-install' } | { kind: 'unsupported'; reason: string };

export function isIOS(): boolean {
  return /iPad|iPhone|iPod/.test(navigator.userAgent) || (navigator.platform === 'MacIntel' && navigator.maxTouchPoints > 1);
}

export function isStandalone(): boolean {
  return window.matchMedia('(display-mode: standalone)').matches || (navigator as unknown as { standalone?: boolean }).standalone === true;
}

export function detect(): Support {
  if (!('serviceWorker' in navigator)) return { kind: 'unsupported', reason: "This browser can't run the background part that notifications need." };
  if (!('PushManager' in window) || !('Notification' in window)) {
    // iPhones only offer notifications to an app added to the Home Screen.
    if (isIOS() && !isStandalone()) return { kind: 'needs-install' };
    return { kind: 'unsupported', reason: "This browser can't show notifications from a web app." };
  }
  return { kind: 'ok' };
}

export interface PushState {
  support: Support;
  permission: NotificationPermission | 'n/a';
  subscribed: boolean;
  serverEnabled: boolean;
}

async function registration(): Promise<ServiceWorkerRegistration | null> {
  if (!('serviceWorker' in navigator)) return null;
  // `ready` never resolves when no worker is registered (development), so don't wait forever.
  return Promise.race([navigator.serviceWorker.ready, new Promise<null>((r) => setTimeout(() => r(null), 2500))]);
}

export async function currentState(api: Api): Promise<PushState> {
  const support = detect();
  let serverEnabled = false;
  try {
    serverEnabled = (await api.pushConfig()).enabled;
  } catch {
    /* offline: unknown */
  }
  if (support.kind !== 'ok') return { support, permission: 'n/a', subscribed: false, serverEnabled };
  const reg = await registration();
  const sub = reg ? await reg.pushManager.getSubscription() : null;
  return { support, permission: Notification.permission, subscribed: !!sub && Notification.permission === 'granted', serverEnabled };
}

function keyBytes(b64: string): Uint8Array {
  const pad = '='.repeat((4 - (b64.length % 4)) % 4);
  const raw = atob((b64 + pad).replace(/-/g, '+').replace(/_/g, '/'));
  return Uint8Array.from(raw, (c) => c.charCodeAt(0));
}

const sameKey = (a: ArrayBuffer | null, b: Uint8Array): boolean => {
  if (!a) return false;
  const x = new Uint8Array(a);
  return x.length === b.length && x.every((v, i) => v === b[i]);
};

/** Ask permission, subscribe this browser, and register it with the server. Must run from a tap. */
export async function enable(api: Api, label: string): Promise<void> {
  const cfg = await api.pushConfig();
  if (!cfg.enabled || !cfg.publicKey) throw new Error('Notifications are not set up on the server yet.');

  const perm = await Notification.requestPermission(); // needs a user gesture on iOS
  if (perm === 'denied') throw new Error('Notifications are blocked for ToDone. Allow them in your phone or browser settings, then try again.');
  if (perm !== 'granted') throw new Error('Permission was not granted.');

  const reg = await registration();
  if (!reg) throw new Error('The app is not ready for notifications yet. Reload and try again.');
  const key = keyBytes(cfg.publicKey);
  let sub = await reg.pushManager.getSubscription();
  // A subscription made with a different server key (an earlier version of this
  // app) cannot be reused, and subscribing over it throws: replace it.
  if (sub && !sameKey(sub.options.applicationServerKey, key)) {
    await sub.unsubscribe();
    sub = null;
  }
  sub ??= await reg.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: key as BufferSource });
  const j = sub.toJSON();
  if (!j.endpoint || !j.keys?.p256dh || !j.keys.auth) throw new Error('The browser returned an incomplete subscription.');
  await api.pushSubscribe({ endpoint: j.endpoint, keys: { p256dh: j.keys.p256dh, auth: j.keys.auth }, label });
}

/** Turn reminders off on this device (and tell the server, so it stops sending). */
export async function disable(api: Api): Promise<void> {
  const reg = await registration();
  const sub = reg ? await reg.pushManager.getSubscription() : null;
  if (!sub) return;
  try {
    await api.pushUnsubscribe(sub.endpoint);
  } catch {
    /* offline: the browser-side unsubscribe below still stops delivery to this device */
  }
  await sub.unsubscribe();
}

export function deviceLabel(): string {
  if (isIOS()) return 'iPhone or iPad';
  if (/Android/.test(navigator.userAgent)) return 'Android phone';
  return 'Computer';
}
