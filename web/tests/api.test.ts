import { describe, expect, it } from 'vitest';
import { Api, AuthError, HttpError, NetworkError } from '../src/lib/api';

type Call = { url: string; method: string; body: unknown; headers: Record<string, string> };

/** An Api whose server is a function: records every request and answers with whatever `reply` returns. */
function fake(reply: (c: Call) => Response | Promise<Response> | Error) {
  const calls: Call[] = [];
  const api = new Api({
    base: 'https://todone.test',
    headers: { 'X-Test': '1' },
    fetch: (async (url: string, init: RequestInit = {}) => {
      const c: Call = {
        url,
        method: init.method ?? 'GET',
        body: init.body ? JSON.parse(String(init.body)) : undefined,
        headers: init.headers as Record<string, string>,
      };
      calls.push(c);
      const r = reply(c);
      if (r instanceof Error) throw r;
      return r;
    }) as typeof fetch,
  });
  return { api, calls };
}

const json = (v: unknown, status = 200) => new Response(JSON.stringify(v), { status, headers: { 'Content-Type': 'application/json' } });

describe('how the client classifies what the server says', () => {
  it('treats a failed connection as being offline', async () => {
    const { api } = fake(() => new TypeError('Failed to fetch'));
    await expect(api.me()).rejects.toBeInstanceOf(NetworkError);
  });
  it('treats an empty connection error message as a network error too', async () => {
    const { api } = fake(() => Object.assign(new Error(''), { message: '' }));
    await expect(api.me()).rejects.toThrow('network error');
  });
  it('reads 401 as "sign in again", never as a refusal', async () => {
    const { api } = fake(() => json({ error: 'not signed in' }, 401));
    await expect(api.me()).rejects.toBeInstanceOf(AuthError);
  });
  it('treats every 5xx as the server being unwell (retry later), not a refusal', async () => {
    for (const status of [500, 502, 503, 504]) {
      const { api } = fake(() => json({ error: 'internal error' }, status));
      await expect(api.me(), String(status)).rejects.toBeInstanceOf(NetworkError);
    }
  });
  it('still says what the server said when it asks for later (429) or is unwell (5xx), but never shows a proxy\'s page', async () => {
    const busy = fake(() => json({ error: 'too many tries, wait a few minutes' }, 429)).api;
    const a = await busy.changePassword('x', 'y').catch((x) => x);
    expect(a).toBeInstanceOf(NetworkError);
    expect(a.message).toBe('server busy (429): too many tries, wait a few minutes');
    const sick = fake(() => json({ error: 'could not change the password' }, 500)).api;
    expect(((await sick.changePassword('x', 'y').catch((x) => x)) as Error).message).toBe('server error 500: could not change the password');
    // A gateway's HTML page, or a body with no "error", adds nothing: the short fixed text is what is shown.
    const html = fake(() => new Response('<html>502 Bad Gateway</html>', { status: 502 })).api;
    expect(((await html.me().catch((x) => x)) as Error).message).toBe('server error 502');
    const other = fake(() => json({ detail: 'x' }, 503)).api;
    expect(((await other.me().catch((x) => x)) as Error).message).toBe('server error 503');
    const slow = fake(() => new Response('', { status: 408 })).api;
    expect(((await slow.me().catch((x) => x)) as Error).message).toBe('server busy (408)');
  });
  it('turns a 4xx into an HttpError carrying the server\'s own words', async () => {
    const { api } = fake(() => json({ error: 'role must be editor or viewer' }, 400));
    const e = await api.share('l', 'kim', 'editor').catch((x) => x);
    expect(e).toBeInstanceOf(HttpError);
    expect(e.status).toBe(400);
    expect(e.message).toBe('role must be editor or viewer');
  });
  it('keeps the body when a 4xx is not JSON, and falls back to it when JSON has no error', async () => {
    let body = 'plain refusal';
    const { api } = fake(() => new Response(body, { status: 403 }));
    expect(((await api.me().catch((x) => x)) as HttpError).message).toBe('plain refusal');
    body = '{"detail":"x"}';
    expect(((await api.me().catch((x) => x)) as HttpError).message).toBe('{"detail":"x"}');
  });
  it('treats an unreadable success body as a bad network response', async () => {
    const { api } = fake(() => new Response('<html>captive portal</html>', { status: 200 }));
    await expect(api.me()).rejects.toThrow('invalid response from server');
  });
  it('returns nothing for 204', async () => {
    const { api } = fake(() => new Response(null, { status: 204 }));
    expect(await api.logout()).toBeUndefined();
  });
});

describe('every call goes to the documented route with the documented body', () => {
  const cases: { name: string; run: (a: Api) => Promise<unknown>; method: string; path: string; body?: unknown; reply?: unknown }[] = [
    { name: 'me', run: (a) => a.me(), method: 'GET', path: '/api/me', reply: { id: 'u' } },
    { name: 'push', run: (a) => a.push([]), method: 'POST', path: '/api/sync/push', body: { changes: [] }, reply: { results: [] } },
    { name: 'pull', run: (a) => a.pull({ l: 3 }), method: 'POST', path: '/api/sync/pull', body: { cursors: { l: 3 } }, reply: { lists: [] } },
    { name: 'serverVersion', run: (a) => a.serverVersion(), method: 'GET', path: '/api/version', reply: { version: '0.8.0' } },
    { name: 'members', run: (a) => a.members('l1'), method: 'GET', path: '/api/lists/l1/members', reply: { members: [] } },
    { name: 'share (name is escaped)', run: (a) => a.share('l1', 'a b/c', 'viewer'), method: 'PUT', path: '/api/lists/l1/members/a%20b%2Fc', body: { role: 'viewer' }, reply: {} },
    { name: 'reportZone', run: (a) => a.reportZone('UTC'), method: 'PUT', path: '/api/settings/zone', body: { tz: 'UTC' }, reply: { changed: true } },
    { name: 'people (query is escaped)', run: (a) => a.people('k&m'), method: 'GET', path: '/api/people?q=k%26m', reply: { people: [] } },
    { name: 'getSettings', run: (a) => a.getSettings(), method: 'GET', path: '/api/settings', reply: {} },
    { name: 'saveSettings', run: (a) => a.saveSettings({ pushEnabled: true, quietStart: '', quietEnd: '', tz: 'UTC', snoozeMinutes: 10, nagOff: false, nagMinutes: 60, digestEnabled: true, digestTime: '07:00' }), method: 'PUT', path: '/api/settings', body: { pushEnabled: true, quietStart: '', quietEnd: '', tz: 'UTC', snoozeMinutes: 10, nagOff: false, nagMinutes: 60, digestEnabled: true, digestTime: '07:00' }, reply: {} },
    { name: 'shareSettings', run: (a) => a.shareSettings(), method: 'GET', path: '/api/settings/share', reply: { listId: '', ask: false } },
    { name: 'saveShareSettings', run: (a) => a.saveShareSettings({ listId: 'l1', ask: false }), method: 'PUT', path: '/api/settings/share', body: { listId: 'l1', ask: false }, reply: {} },
    { name: 'unshare', run: (a) => a.unshare('l1', 'u2'), method: 'DELETE', path: '/api/lists/l1/members/u2', reply: {} },
    { name: 'conflicts', run: (a) => a.conflicts(), method: 'GET', path: '/api/conflicts', reply: { conflicts: [] } },
    { name: 'dismissConflict', run: (a) => a.dismissConflict(7), method: 'POST', path: '/api/conflicts/7/dismiss', reply: {} },
    { name: 'undoSay', run: (a) => a.undoSay('s1'), method: 'POST', path: '/api/capture/say/s1/undo', reply: { removed: 1 } },
    { name: 'say', run: (a) => a.say({ text: 'add milk', id: 's1' }), method: 'POST', path: '/api/capture/say', body: { text: 'add milk', id: 's1' }, reply: {} },
    { name: 'tokens', run: (a) => a.tokens(), method: 'GET', path: '/api/v1/keys', reply: { tokens: [] } },
    { name: 'createToken', run: (a) => a.createToken('ext'), method: 'POST', path: '/api/v1/keys', body: { label: 'ext', scopes: ['capture'] }, reply: {} },
    { name: 'deleteToken', run: (a) => a.deleteToken(4), method: 'DELETE', path: '/api/v1/keys/4', reply: {} },
    { name: 'pushConfig', run: (a) => a.pushConfig(), method: 'GET', path: '/api/push/config', reply: { enabled: false } },
    { name: 'pushSubscribe', run: (a) => a.pushSubscribe({ endpoint: 'e', keys: { p256dh: 'p', auth: 'a' }, label: 'x' }), method: 'POST', path: '/api/push/subscribe', body: { endpoint: 'e', keys: { p256dh: 'p', auth: 'a' }, label: 'x' }, reply: {} },
    { name: 'pushUnsubscribe', run: (a) => a.pushUnsubscribe('e'), method: 'POST', path: '/api/push/unsubscribe', body: { endpoint: 'e' }, reply: {} },
    { name: 'pushTest', run: (a) => a.pushTest(), method: 'POST', path: '/api/push/test', body: {}, reply: {} },
    { name: 'logout', run: (a) => a.logout(), method: 'POST', path: '/auth/logout', reply: {} },
  ];
  for (const c of cases) {
    it(c.name, async () => {
      const { api, calls } = fake(() => json(c.reply ?? {}));
      await c.run(api);
      expect(calls).toHaveLength(1);
      expect(calls[0].method).toBe(c.method);
      expect(calls[0].url).toBe('https://todone.test' + c.path);
      expect(calls[0].body).toEqual(c.body);
      expect(calls[0].headers['X-Test']).toBe('1'); // the configured headers ride along on every call
    });
  }

  it('unwraps the list-shaped answers', async () => {
    const { api } = fake((c) => json(c.url.endsWith('/api/people?q=') ? { people: [{ userId: 'u', username: 'kim', displayName: 'Kim' }] } : { results: [{ type: 'task', id: 't', ok: true }] }));
    expect((await api.people())[0].username).toBe('kim');
    expect((await api.push([]))[0].ok).toBe(true);
  });

  it('only sends a Content-Type when there is a body', async () => {
    const { api, calls } = fake(() => json({}));
    await api.me();
    await api.pull({});
    expect(calls[0].headers['Content-Type']).toBeUndefined();
    expect(calls[1].headers['Content-Type']).toBe('application/json');
  });

  it('defaults to the page\'s own origin and the global fetch', async () => {
    const orig = globalThis.fetch;
    let seen = '';
    globalThis.fetch = (async (u: string) => ((seen = u), json({ id: 'u' }))) as typeof fetch;
    try {
      await new Api().me();
    } finally {
      globalThis.fetch = orig;
    }
    expect(seen).toBe('/api/me');
  });
});
