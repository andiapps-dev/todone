// ToDone service worker (generated at build time: __VERSION__ is a hash of the
// built files, so every release gets its own cache and old ones are deleted).
//
// The app shell is served cache-first, which is what makes it start instantly
// and work with no connection. API and sign-in requests are never touched.

const VERSION = '__VERSION__';
const CACHE = 'todone-shell-' + VERSION;
const PRECACHE = __PRECACHE__;

self.addEventListener('install', (event) => {
  event.waitUntil(
    (async () => {
      const cache = await caches.open(CACHE);
      // cache:'reload' bypasses the HTTP cache so we never precache a stale file.
      await cache.addAll(PRECACHE.map((u) => new Request(u, { cache: 'reload' })));
      await self.skipWaiting();
    })(),
  );
});

self.addEventListener('activate', (event) => {
  event.waitUntil(
    (async () => {
      for (const key of await caches.keys()) {
        if (key.startsWith('todone-shell-') && key !== CACHE) await caches.delete(key);
      }
      await self.clients.claim();
    })(),
  );
});

const NETWORK_ONLY = ['/api/', '/auth/', '/healthz', '/signin', '/extension'];

// ---- the phone's share sheet -------------------------------------------------
// ToDone is a share target that takes files too, which only a POST can carry. The worker reads the form, keeps each file
// in a cache for the page to pick up, and answers with a redirect to /share (a GET), where the app asks where it goes.
// Without a worker the server answers the same POST (files dropped, words kept).
const SHARE_CACHE = 'todone-share-files';
async function takeShare(request) {
  // Another site can make a browser POST here with files in it. The browser says so (Sec-Fetch-Site); a share from the
  // phone's own share sheet comes with "none" (or nothing). Keep nothing from a cross-site post.
  if (request.headers.get('sec-fetch-site') === 'cross-site') return Response.redirect(new URL('/share', self.location.origin).href, 303);
  const form = await request.formData();
  const params = new URLSearchParams();
  for (const k of ['title', 'text', 'url']) {
    const v = form.get(k);
    if (typeof v === 'string' && v) params.set(k, v);
  }
  await caches.delete(SHARE_CACHE);
  const cache = await caches.open(SHARE_CACHE);
  let n = 0;
  for (const f of form.getAll('files')) {
    if (typeof f === 'string' || !f.size || n >= 10) continue;
    await cache.put('/__shared/' + n, new Response(f, { headers: { 'content-type': f.type || 'application/octet-stream', 'x-file-name': encodeURIComponent(f.name || 'file') } }));
    n++;
  }
  if (n > 0) params.set('files', String(n));
  return Response.redirect(new URL('/share?' + params.toString(), self.location.origin).href, 303);
}

self.addEventListener('fetch', (event) => {
  const req = event.request;
  if (req.method === 'POST' && new URL(req.url).pathname === '/share' && new URL(req.url).origin === self.location.origin) {
    event.respondWith(takeShare(req).catch(() => Response.redirect(new URL('/share', self.location.origin).href, 303)));
    return;
  }
  if (req.method !== 'GET') return;
  const url = new URL(req.url);
  if (url.origin !== self.location.origin) return;
  if (NETWORK_ONLY.some((p) => url.pathname === p || url.pathname.startsWith(p))) return;

  event.respondWith(
    (async () => {
      const cache = await caches.open(CACHE);
      // Every navigation gets the app shell (the app routes itself with the URL hash).
      if (req.mode === 'navigate') {
        const shell = await cache.match('/');
        if (shell) return shell;
        return fetch(req);
      }
      const hit = await cache.match(req, { ignoreSearch: true });
      if (hit) return hit;
      try {
        return await fetch(req);
      } catch {
        return Response.error();
      }
    })(),
  );
});

// ---- reminders (Web Push) ----------------------------------------------------
// The server sends {title, body, url, tag, id, snoozeLabel}. With an id the
// notification gets Done and Snooze buttons that act without opening the app
// (Android and desktop show them; iOS shows the notification and a tap opens the app).

self.addEventListener('push', (event) => {
  let d = { title: 'ToDone', body: '' };
  try {
    d = event.data.json();
  } catch {
    if (event.data) d.body = event.data.text();
  }
  const options = {
    body: d.body || '',
    icon: '/icons/icon-192.png',
    badge: '/icons/badge-96.png', // must be white-on-transparent or Android shows a blank icon
    tag: d.tag || undefined,
    vibrate: [200, 100, 200],
    requireInteraction: !!d.id, // a reminder stays until you act on it
    renotify: !!d.renotify && !!d.tag, // a repeat replaces the earlier notification but still alerts (needs a tag)
    data: { url: d.url || '/', id: d.id || '' },
  };
  if (d.id) {
    // A read-only list's task cannot be completed by its viewer, so no Done button.
    options.actions = [];
    if (!d.noDone) options.actions.push({ action: 'done', title: 'Done' });
    options.actions.push({ action: 'snooze', title: d.snoozeLabel || 'Snooze' });
  }
  event.waitUntil(self.registration.showNotification(d.title || 'ToDone', options));
});

async function tellPages(message) {
  for (const c of await self.clients.matchAll({ type: 'window', includeUncontrolled: true })) c.postMessage(message);
}

async function say(body) {
  await self.registration.showNotification('ToDone', { body, tag: 'action-result', icon: '/icons/icon-192.png', badge: '/icons/badge-96.png', data: { url: '/', id: '' } });
}

self.addEventListener('notificationclick', (event) => {
  event.notification.close();
  const { id, url } = event.notification.data || {};

  if ((event.action === 'done' || event.action === 'snooze') && id) {
    // The button acts straight from the worker: the app never opens.
    event.waitUntil(
      (async () => {
        try {
          const res = await fetch(`/api/reminders/${id}/${event.action}`, { method: 'POST', credentials: 'same-origin', keepalive: true });
          if (res.ok) {
            await tellPages({ type: 'sync' });
          } else if (res.status === 401) {
            await say('Sign in to ToDone to finish that.');
          } else {
            await say("That didn't work. Open ToDone to finish it.");
          }
        } catch {
          await say('No connection. Open ToDone to finish that when you are back online.');
        }
      })(),
    );
    return;
  }

  event.waitUntil(
    (async () => {
      const all = await self.clients.matchAll({ type: 'window', includeUncontrolled: true });
      for (const c of all) {
        if ('focus' in c) {
          await c.focus();
          if (url) {
            try {
              if (!('navigate' in c)) throw new Error('cannot redirect');
              await c.navigate(url);
            } catch {
              // Some browsers will not redirect a window that is already open (iPhones among them): ask the page to go.
              c.postMessage({ type: 'open', url });
            }
          }
          return;
        }
      }
      await self.clients.openWindow(url || '/');
    })(),
  );
});

// A browser may replace a push subscription on its own; register the new one.
function keyBytes(b64) {
  const pad = '='.repeat((4 - (b64.length % 4)) % 4);
  const raw = atob((b64 + pad).replace(/-/g, '+').replace(/_/g, '/'));
  return Uint8Array.from(raw, (c) => c.charCodeAt(0));
}

self.addEventListener('pushsubscriptionchange', (event) => {
  event.waitUntil(
    (async () => {
      try {
        const cfg = await (await fetch('/api/push/config', { credentials: 'same-origin' })).json();
        if (!cfg.enabled) return;
        const sub = await self.registration.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: keyBytes(cfg.publicKey) });
        const j = sub.toJSON();
        await fetch('/api/push/subscribe', {
          method: 'POST',
          credentials: 'same-origin',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ endpoint: j.endpoint, keys: j.keys, label: '(renewed)' }),
        });
      } catch {
        /* the person can turn reminders on again from the app */
      }
    })(),
  );
});

// The page asks us to take over immediately after an update.
self.addEventListener('message', (event) => {
  if (event.data === 'skipWaiting') self.skipWaiting();
});
