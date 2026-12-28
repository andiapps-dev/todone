// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

// The extension's popup, run for real in jsdom against a fake `chrome` and a fake ToDone server.
// It is plain JavaScript that does its work as soon as it is loaded, so each test sets the world up and imports it.

interface World {
  stored: Record<string, unknown>;
  targets: unknown;
  posts: { path: string; body: Record<string, unknown> }[];
  captureReply: () => { status: number; json: unknown };
  tab: { id: number; url: string; title: string } | null;
  created: string[];
}

let w: World;
const closeWindow = vi.fn();

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
  closeWindow.mockClear();
  window.close = closeWindow as unknown as typeof window.close;
  document.body.innerHTML = '<main id="app"></main>';
  w = {
    stored: { server: 'https://todone.test', token: 'tdn_secret' },
    targets: { lists: [{ id: 'a', name: 'Reading', role: 'owner' }, { id: 'b', name: 'Watch later', role: 'owner' }], defaultList: '', ask: false },
    posts: [],
    captureReply: () => ({ status: 201, json: { listId: 'b', listName: 'Watch later', taskId: 't1', duplicate: false } }),
    tab: { id: 1, url: 'https://example.com/post', title: 'A post' },
    created: [],
  };
  const get = async (keys: string | string[]) => {
    const ks = typeof keys === 'string' ? [keys] : keys;
    return Object.fromEntries(ks.filter((k) => k in w.stored).map((k) => [k, w.stored[k]]));
  };
  vi.stubGlobal('chrome', {
    storage: { local: { get, set: async (o: object) => void Object.assign(w.stored, o), remove: async (k: string[]) => void k.forEach((x) => delete w.stored[x]) } },
    tabs: { query: async () => (w.tab ? [w.tab] : []), create: (o: { url: string }) => void w.created.push(o.url) },
    scripting: { executeScript: async () => [{ result: { title: 'A post', url: 'https://example.com/post', description: 'About the post', selection: '' } }] },
    runtime: { getURL: (p: string) => p, getManifest: () => ({ version: '1.2.0' }) },
    permissions: { request: async () => true },
  });
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string, init: RequestInit = {}) => {
      const path = String(url).replace('https://todone.test', '');
      const reply = (status: number, json: unknown) => new Response(JSON.stringify(json), { status, headers: { 'Content-Type': 'application/json' } });
      if (path === 'config.json') throw new Error('no config');
      if (path === '/extension/manifest.json') return reply(200, { version: '1.2.0' });
      if (path === '/api/capture/targets') return reply(200, w.targets);
      if (path === '/api/capture' && init.method === 'POST') {
        w.posts.push({ path, body: JSON.parse(String(init.body)) });
        const r = w.captureReply();
        return reply(r.status, r.json);
      }
      return reply(404, { error: 'not found' });
    }),
  );
});
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

/** Load the popup and let it finish what it does at start-up. */
async function open() {
  vi.resetModules();
  await import('../../public/extension/popup.js');
  for (let i = 0; i < 20; i++) await vi.advanceTimersByTimeAsync(0);
}
const text = () => document.getElementById('app')!.textContent!.replace(/\s+/g, ' ');
const selected = () => (document.getElementById('list') as HTMLSelectElement).selectedOptions[0].textContent;

describe('the popup with a default list', () => {
  it('saves straight to it, says so, and closes by itself', async () => {
    w.targets = { ...(w.targets as object), defaultList: 'b', ask: false };
    await open();
    expect(w.posts).toHaveLength(1);
    expect(w.posts[0].body).toEqual({ url: 'https://example.com/post', title: 'A post', summary: 'About the post', listId: 'b' });
    expect(text()).toContain('Saved to “Watch later” ✓');
    expect(document.getElementById('list')).toBeNull(); // no picker
    expect(closeWindow).not.toHaveBeenCalled();
    await vi.advanceTimersByTimeAsync(1600);
    expect(closeWindow).toHaveBeenCalledTimes(1);
  });

  it('says when it was already there, and does not pretend it added it', async () => {
    w.targets = { ...(w.targets as object), defaultList: 'b' };
    w.captureReply = () => ({ status: 200, json: { listId: 'b', listName: 'Watch later', taskId: 't1', duplicate: true } });
    await open();
    expect(text()).toContain('Already in “Watch later”.');
    expect(text()).not.toContain('✓');
  });

  it('holds still while the pointer is over it, so the link can be reached', async () => {
    w.targets = { ...(w.targets as object), defaultList: 'b' };
    await open();
    document.getElementById('app')!.dispatchEvent(new Event('mouseenter'));
    await vi.advanceTimersByTimeAsync(5000);
    expect(closeWindow).not.toHaveBeenCalled();
    document.getElementById('app')!.dispatchEvent(new Event('mouseleave'));
    await vi.advanceTimersByTimeAsync(1600);
    expect(closeWindow).toHaveBeenCalledTimes(1);
  });

  it('opens the ToDone settings from the link on the saved screen', async () => {
    w.targets = { ...(w.targets as object), defaultList: 'b' };
    await open();
    const link = [...document.querySelectorAll('button')].find((b) => b.textContent === 'Change where saved things go')!;
    link.click();
    expect(w.created).toEqual(['https://todone.test/#/connect']);
  });

  it('falls back to the form, with the reason, when it could not save', async () => {
    w.targets = { ...(w.targets as object), defaultList: 'b' };
    w.captureReply = () => ({ status: 400, json: { error: 'choose a list you can add to' } });
    await open();
    await vi.advanceTimersByTimeAsync(10);
    expect(document.getElementById('list')).not.toBeNull();
    expect(text()).toContain('Could not save it straight to your default list: choose a list you can add to');
    expect(selected()).toBe('Watch later'); // the default is still the one chosen
    expect(closeWindow).not.toHaveBeenCalled();
  });

  it('asks for a new connection code when the old one stopped working', async () => {
    w.targets = { ...(w.targets as object), defaultList: 'b' };
    w.captureReply = () => ({ status: 401, json: { error: 'not signed in' } });
    await open();
    expect(text()).toContain('This connection code no longer works.');
    expect(document.getElementById('code')).not.toBeNull();
  });
});

describe('the popup when it should ask', () => {
  it('shows the picker with the default chosen, when told to ask each time', async () => {
    w.targets = { ...(w.targets as object), defaultList: 'b', ask: true };
    await open();
    expect(w.posts).toHaveLength(0); // nothing saved until the person presses Save
    expect(selected()).toBe('Watch later');
  });

  it('starts from the list used last time when there is no default', async () => {
    w.stored.lastList = 'a';
    await open();
    expect(selected()).toBe('Reading');
    expect(w.posts).toHaveLength(0);
  });

  it('saves to the picked list, and closes after a moment', async () => {
    await open();
    const pick = document.getElementById('list') as HTMLSelectElement;
    pick.value = 'b';
    [...document.querySelectorAll('button')].find((b) => b.textContent === 'Save')!.click();
    await vi.advanceTimersByTimeAsync(10);
    expect(w.posts[0].body.listId).toBe('b');
    expect(w.stored.lastList).toBe('b');
    expect(text()).toContain('Saved to “Watch later”');
    await vi.advanceTimersByTimeAsync(1300);
    expect(closeWindow).toHaveBeenCalled();
  });
});

describe('the popup on a page it cannot save', () => {
  it('says so and saves nothing, even with a default list', async () => {
    w.targets = { ...(w.targets as object), defaultList: 'b' };
    w.tab = { id: 1, url: 'chrome://extensions', title: 'Extensions' };
    await open();
    expect(text()).toContain('can’t be saved');
    expect(w.posts).toHaveLength(0);
  });

  it('asks to connect when it has no connection code yet', async () => {
    w.stored = {};
    await open();
    expect(document.getElementById('code')).not.toBeNull();
    expect(w.posts).toHaveLength(0);
  });
});

describe('the popup with categories', () => {
  const inbox = { id: 'i', name: 'Inbox', role: 'owner', categories: [{ id: 'r', name: 'To review', color: 'teal' }, { id: 'l', name: 'Look at later', color: 'blue' }] };
  const category = () => document.getElementById('category') as HTMLSelectElement;

  it('saves straight into Look at later and says so', async () => {
    w.targets = { lists: [inbox], defaultList: 'i', ask: false };
    w.captureReply = () => ({ status: 201, json: { listId: 'i', listName: 'Inbox', taskId: 't1', duplicate: false, category: 'Look at later' } });
    await open();
    expect(w.posts[0].body).toMatchObject({ listId: 'i', categoryId: 'l' });
    expect(text()).toContain('Saved to “Inbox” · Look at later ✓');
  });

  it('offers the list’s categories, starting in Look at later, and remembers a different choice', async () => {
    w.targets = { lists: [inbox, { id: 'p', name: 'Plain', role: 'owner', categories: [] }], defaultList: 'i', ask: true };
    w.captureReply = () => ({ status: 201, json: { listId: 'i', listName: 'Inbox', taskId: 't1', duplicate: false } });
    await open();
    expect(category().selectedOptions[0].textContent).toBe('Look at later');
    expect([...category().options].map((o) => o.textContent)).toEqual(['No category', 'To review', 'Look at later']);
    category().value = 'r';
    [...document.querySelectorAll('button')].find((b) => b.textContent === 'Save')!.click();
    for (let i = 0; i < 10; i++) await vi.advanceTimersByTimeAsync(0);
    expect(w.posts[0].body).toMatchObject({ listId: 'i', categoryId: 'r' });
    expect(w.stored.lastCategories).toEqual({ i: 'r' });
    // next time it starts where the last save went
    document.body.innerHTML = '<main id="app"></main>';
    w.posts = [];
    await open();
    expect(category().selectedOptions[0].textContent).toBe('To review');
  });

  it('hides the category choice for a list without categories and for a new list', async () => {
    w.targets = { lists: [inbox, { id: 'p', name: 'Plain', role: 'owner', categories: [] }], defaultList: '', ask: false };
    await open();
    const pick = document.getElementById('list') as HTMLSelectElement;
    pick.value = 'p';
    pick.dispatchEvent(new Event('change'));
    expect((category().closest('.row') as HTMLElement).hidden).toBe(true);
    pick.value = 'i';
    pick.dispatchEvent(new Event('change'));
    expect((category().closest('.row') as HTMLElement).hidden).toBe(false);
  });
});

describe('the popup on an email open in Outlook on the web', () => {
  it('reads the subject from the page and saves the link that opens that message', async () => {
    const href = 'https://outlook.live.com/mail/inbox/id/AAkA%2Fid%2BX?deeplink=mail%2F';
    w.tab = { id: 1, url: href, title: 'Inbox - Sam - Outlook' };
    w.targets = { ...(w.targets as object), defaultList: 'b', ask: false };
    // Run the page-side function for real, against a page that looks like Outlook's reading pane.
    document.title = 'Inbox - Sam - Outlook';
    document.body.insertAdjacentHTML('beforeend', '<div role="heading">Navigation pane</div><div role="heading">Inbox</div><div role="heading">Invoice 42 is due</div><div role="heading">Billing &lt;bill@example.com&gt;</div><div role="heading">Mon 1/5/2026 9:00 AM</div>');
    vi.stubGlobal('location', { hostname: 'outlook.live.com', href });
    const chromeStub = (globalThis as unknown as { chrome: { scripting: { executeScript: unknown } } }).chrome;
    chromeStub.scripting.executeScript = async (o: { func: () => unknown }) => [{ result: o.func() }];
    await open();
    expect(w.posts).toHaveLength(1);
    expect(w.posts[0].body).toEqual({
      url: 'https://outlook.live.com/owa/?ItemID=AAkA%2Fid%2BX&exvsurl=1&viewmodel=ReadMessageItem',
      title: 'Inbox: Invoice 42 is due',
      summary: 'From Billing <bill@example.com> · Mon 1/5/2026 9:00 AM',
      listId: 'b',
    });
  });

  it('collects no headings on any other site (nothing is read that is not needed)', async () => {
    w.targets = { ...(w.targets as object), defaultList: 'b', ask: false };
    document.body.insertAdjacentHTML('beforeend', '<h1>Private page</h1>');
    const chromeStub = (globalThis as unknown as { chrome: { scripting: { executeScript: unknown } } }).chrome;
    let seen: Record<string, unknown> = {};
    chromeStub.scripting.executeScript = async (o: { func: () => Record<string, unknown> }) => [{ result: (seen = o.func()) }];
    await open();
    expect(seen.headings).toBeUndefined();
  });

  it('reads a Reddit post\'s own title when the page title is only the site', async () => {
    const href = 'https://www.reddit.com/r/newjersey/comments/1yv8jjx/norovirus_going_around/';
    w.tab = { id: 1, url: href, title: 'reddit.com' };
    w.targets = { ...(w.targets as object), defaultList: 'b', ask: false };
    document.title = 'reddit.com';
    document.body.insertAdjacentHTML('beforeend', '<shreddit-post post-title="Norovirus going around"></shreddit-post><h1>Something else</h1>');
    vi.stubGlobal('location', { hostname: 'www.reddit.com', href });
    const chromeStub = (globalThis as unknown as { chrome: { scripting: { executeScript: unknown } } }).chrome;
    chromeStub.scripting.executeScript = async (o: { func: () => unknown }) => [{ result: o.func() }];
    await open();
    expect(w.posts[0].body).toMatchObject({ url: href, title: 'Norovirus going around', listId: 'b' });
  });

  it('ignores a canonical link left pointing at the site\'s root, and keeps one that names the page', async () => {
    const href = 'https://www.reddit.com/r/newjersey/comments/1yv8jjx/norovirus_going_around/';
    const link = document.head.appendChild(Object.assign(document.createElement('link'), { rel: 'canonical', href: 'https://www.reddit.com/' }));
    vi.stubGlobal('location', { hostname: 'www.reddit.com', origin: 'https://www.reddit.com', pathname: '/r/newjersey/comments/1yv8jjx/norovirus_going_around/', href });
    const chromeStub = (globalThis as unknown as { chrome: { scripting: { executeScript: unknown } } }).chrome;
    const seen: string[] = [];
    chromeStub.scripting.executeScript = async (o: { func: () => { url: string } }) => {
      const result = o.func();
      seen.push(result.url);
      return [{ result }];
    };
    await open();
    link.href = 'https://www.reddit.com/r/newjersey/comments/1yv8jjx/';
    await open();
    link.remove();
    expect(seen).toEqual([href, 'https://www.reddit.com/r/newjersey/comments/1yv8jjx/']);
  });
});
