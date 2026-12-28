// A whole ToDone in jsdom: the real components, the real sync engine and the real app state, with a tiny
// in-memory stand-in for the server and fake-indexeddb for the device's database. It is how the Svelte
// screens get tested without a browser: a test boots the app, navigates by hash, clicks and types like a
// person, and reads what is on the page.
import 'fake-indexeddb/auto';
import { vi } from 'vitest';

// Svelte is imported after each module reset (see boot) so the components and `mount` share one runtime.
let sv: typeof import('svelte');

export interface FakeServer {
  calls: { method: string; path: string; body: unknown }[];
  /** Answer a path (a string match on the end of the path) differently. */
  on: (path: string, reply: (body: unknown, method: string) => { status?: number; json?: unknown } | undefined) => void;
  /** Change lists the server will hand out on the next pull. */
  signedIn: boolean;
  /** Headers added to every reply (for example the build the server says it is running). Changeable while a test runs. */
  headers: Record<string, string>;
}

let seq = 0;

export async function boot(opts: { user?: { id: string; username: string; displayName: string } | null; hash?: string; online?: boolean; before?: () => void; configure?: (app: typeof import('../../src/app.svelte').app) => void; setup?: (server: FakeServer) => void } = {}) {
  vi.resetModules();
  document.body.innerHTML = '<div id="app"></div>';
  location.hash = opts.hash ?? '';
  // jsdom delivers hashchange a moment later; let it land (on whatever listeners are still around) before the
  // app starts, or it would reach the new app mid-start-up and overwrite what it just restored.
  await new Promise((r) => setTimeout(r, 20));
  localStorage.clear();
  sessionStorage.clear();
  opts.before?.(); // set up anything the app reads while it starts (storage, the address)

  const me = opts.user === undefined ? { id: `00000000-0000-4000-8000-${String(++seq).padStart(12, '0')}`, username: 'sam', displayName: 'Sam' } : opts.user;
  const handlers = new Map<string, (body: unknown, method: string) => { status?: number; json?: unknown } | undefined>();
  const server: FakeServer = {
    calls: [],
    on: (p, f) => void handlers.set(p, f),
    signedIn: me !== null,
    headers: {},
  };
  const respond = (status: number, json?: unknown) =>
    new Response(json === undefined ? null : JSON.stringify(json), { status, headers: { 'Content-Type': 'application/json', ...server.headers } });

  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string, init: RequestInit = {}) => {
      const path = new URL(String(url), 'http://app.test').pathname + new URL(String(url), 'http://app.test').search;
      const method = init.method ?? 'GET';
      // A picture upload is a Blob, not JSON: pass it through as it is.
      const body = !init.body ? undefined : typeof init.body === 'string' ? JSON.parse(init.body) : init.body;
      server.calls.push({ method, path, body });
      if (opts.online === false) throw new TypeError('offline');
      for (const [p, h] of handlers) {
        // A handler named with a trailing slash covers everything under it; otherwise it must match the path exactly.
        if (path.split('?')[0] === p || (p.endsWith('/') && path.startsWith(p))) {
          const r = h(body, method);
          if (r) return respond(r.status ?? 200, r.json);
        }
      }
      if (!server.signedIn) return respond(401, { error: 'not signed in' });
      if (path === '/api/me') return respond(200, me);
      if (path === '/api/sync/pull') return respond(200, { lists: [], entities: [], removed: [] });
      if (path === '/api/sync/push') return respond(200, { results: ((body as { changes: { type: string; id: string }[] }).changes ?? []).map((c) => ({ type: c.type, id: c.id, ok: true })) });
      if (path === '/api/conflicts') return respond(200, { conflicts: [] });
      if (path === '/api/settings/share') return respond(200, { listId: '', ask: false });
      if (path === '/api/push/config') return respond(200, { enabled: false });
      if (path === '/api/settings') return respond(200, { pushEnabled: true, quietStart: '', quietEnd: '', tz: '', snoozeMinutes: 10, nagOff: false, nagMinutes: 60, digestEnabled: true, digestTime: '07:00' });
      if (path.startsWith('/api/people')) return respond(200, { people: [] });
      if (path === '/api/v1/keys') return respond(200, { tokens: [] });
      if (path === '/api/version') return respond(200, { version: '0.0.0-test' });
      return respond(200, {});
    }),
  );
  opts.setup?.(server); // answers the app should get from its very first request
  // What jsdom does not have but the app asks about.
  window.matchMedia = ((q: string) => ({ matches: false, media: q, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {}, onchange: null, dispatchEvent: () => false })) as unknown as typeof window.matchMedia;
  Element.prototype.scrollIntoView = () => {};
  vi.stubGlobal('requestAnimationFrame', (f: FrameRequestCallback) => setTimeout(() => f(0), 0));

  sv = await import('svelte');
  const { mount } = sv;
  const [{ app }, { default: App }, { install }] = await Promise.all([import('../../src/app.svelte'), import('../../src/App.svelte'), import('../../src/lib/install.svelte')]);
  syncing = () => app.engine?.status.state === 'syncing';
  const component = mount(App, { target: document.getElementById('app')! });
  install.init();
  opts.configure?.(app);
  await app.init();
  await settle();

  const root = document.getElementById('app')!;
  const ui = {
    app,
    root,
    server,
    /** What is on the page, as one line of text. */
    text: () => root.textContent?.replace(/\s+/g, ' ').trim() ?? '',
    $: <T extends Element = HTMLElement>(sel: string) => root.querySelector<T>(sel),
    $$: <T extends Element = HTMLElement>(sel: string) => [...root.querySelectorAll<T>(sel)],
    /** The first element matching `sel` whose text contains `text` (case-insensitive). */
    // An item of the ⋯ menu may be a page down: then the menu is turned to the page that has it, as a person would.
    find: (sel: string, text: string): HTMLElement | null => {
      const here = () => [...root.querySelectorAll<HTMLElement>(sel)].find((e) => (e.textContent ?? '').toLowerCase().includes(text.toLowerCase())) ?? null;
      const turn = (b: HTMLElement) => {
        b.click();
        sv.flushSync();
      };
      const look = (): HTMLElement | null => {
        const found = here();
        if (found) return found;
        for (const page of [...root.querySelectorAll<HTMLElement>('.menu [data-page]')].map((b) => b.dataset.page!)) {
          turn(root.querySelector<HTMLElement>(`.menu [data-page="${page}"]`)!);
          const below = look();
          if (below) return below;
          turn(root.querySelector<HTMLElement>('.menu [data-back]')!);
        }
        return null;
      };
      return /menu/.test(sel) ? look() : here();
    },
    /** Every item of the open ⋯ menu, on its first page and every page under it, seen one page at a time. */
    eachMenuItem(see: (item: HTMLElement) => void): void {
      const walk = (): void => {
        const items = [...root.querySelectorAll<HTMLElement>('.menu [role^="menuitem"]')];
        for (const item of items) if (!('back' in item.dataset)) see(item);
        for (const page of items.map((b) => b.dataset.page).filter(Boolean)) {
          root.querySelector<HTMLElement>(`.menu [data-page="${page}"]`)!.click();
          sv.flushSync();
          walk();
          root.querySelector<HTMLElement>('.menu [data-back]')!.click();
          sv.flushSync();
        }
      };
      walk();
    },
    menuItems(): string[] {
      const out: string[] = [];
      ui.eachMenuItem((b) => out.push(b.textContent!.trim()));
      return out;
    },
    async click(el: Element | null) {
      if (!el) throw new Error('click: no such element');
      (el as HTMLElement).click();
      await settle();
    },
    async clickText(sel: string, text: string) {
      const el = ui.find(sel, text);
      if (!el) throw new Error(`no ${sel} containing "${text}" on the page:\n${ui.text()}`);
      await ui.click(el);
    },
    async type(el: Element | null, value: string, event = 'input') {
      if (!el) throw new Error('type: no such element');
      (el as HTMLInputElement).value = value;
      el.dispatchEvent(new Event(event, { bubbles: true }));
      await settle();
    },
    async key(el: Element | null, key: string, init: KeyboardEventInit = {}) {
      if (!el) throw new Error('key: no such element');
      el.dispatchEvent(new KeyboardEvent('keydown', { key, bubbles: true, cancelable: true, ...init }));
      await settle();
    },
    /** Type into the add bar with this label and press Add. */
    async add(label: string, text: string) {
      const input = root.querySelector<HTMLInputElement>(`input[aria-label="${label}"]`);
      if (!input) throw new Error(`no input "${label}" on the page:\n${ui.text()}`);
      await ui.type(input, text);
      input.form!.requestSubmit();
      await settle();
    },
    /** Open a task's details: tapping one with nothing under it opens them; one with subtasks opens its page first. */
    async openDetails(row: Element | null | undefined) {
      await ui.click(row?.querySelector('.task-main') ?? null);
      const behind = root.querySelector('.zoom-details');
      if (behind && !root.querySelector('.sheet')) await ui.click(behind);
    },
    /** Titles of the open tasks on screen, in order. */
    titles: () => [...root.querySelectorAll('li.task .title')].map((t) => t.textContent!.trim()),
    async go(hash: string) {
      location.hash = hash;
      window.dispatchEvent(new HashChangeEvent('hashchange'));
      await settle();
    },
    settle,
    flush: () => sv.flushSync(),
    close: () => {
      app.engine?.stop();
      sv.unmount(component);
    },
  };
  return ui;
}

/** Whether the app under test is in the middle of a sync (set by boot). */
let syncing = (): boolean => false;

/**
 * Let promises, timers of zero and Svelte's own flush run, so the page reflects what just happened. A sync takes as
 * many turns as it takes (more on a busy machine), and much of the app syncs before it acts, so a fixed number of
 * turns was not enough now and then: wait for any sync to finish too.
 */
export async function settle(rounds = 4): Promise<void> {
  const turn = async () => {
    await new Promise((r) => setTimeout(r, 0));
    sv.flushSync();
  };
  for (let i = 0; i < rounds; i++) await turn();
  // Bounded, for the tests that leave a sync hanging on purpose.
  for (let i = 0; i < 200 && syncing(); i++) {
    await turn();
    if (!syncing()) for (let j = 0; j < rounds; j++) await turn(); // what was waiting for it, which may sync again
  }
}
