// @vitest-environment jsdom
// Files that come in from the phone's share sheet: put on a new task or on one that is there.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

vi.setConfig({ testTimeout: 30_000 });

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
  history.replaceState(null, '', '/');
});

const LIMITS = { maxBytes: 5 * 1048576, maxPerTask: 3 };
let counter = 0;

/** A device that already has a list "Trip" with two tasks, as an earlier visit left it. */
async function device() {
  const user = { id: `dddddddd-dddd-4ddd-8ddd-${String(++counter).padStart(12, '0')}`, username: 'sam', displayName: 'Sam' };
  ui = await boot({ user });
  const e = ui.app.engine!;
  const list = e.createList('Trip');
  const flights = e.addTask(list, 'Book flights')!;
  e.addTask(list, 'Pack bags');
  await ui.settle(10);
  const saved = Object.fromEntries(Object.entries(localStorage));
  ui.close();
  return { user, list, flights, saved };
}

/** The share arrives, with these files waiting in the cache the service worker would have put them in. */
interface Shared {
  name: string;
  type: string;
  body: string;
}
async function arrive(seed: Awaited<ReturnType<typeof device>>, files: Shared[], query: Record<string, string> = {}, limits: typeof LIMITS | null = LIMITS) {
  const store = new Map<string, Response>();
  const cache = {
    put: async (k: string, r: Response) => void store.set(new URL(k, 'http://app.test').pathname, r),
    keys: async () => [...store.keys()].map((p) => new Request('http://app.test' + p)),
    match: async (k: Request) => store.get(new URL(k.url).pathname)?.clone(),
  };
  const gone: string[] = [];
  vi.stubGlobal('caches', { open: async () => cache, delete: async (n: string) => (gone.push(n), store.clear(), true) });
  for (const [i, f] of files.entries()) await cache.put('/__shared/' + i, new Response(f.body, { headers: { 'content-type': f.type, 'x-file-name': encodeURIComponent(f.name) } }));
  ui = await boot({
    user: seed.user,
    before: () => {
      Object.entries(seed.saved).forEach(([k, v]) => localStorage.setItem(k, v));
      history.replaceState(null, '', '/share?' + new URLSearchParams({ files: String(files.length), ...query }).toString());
    },
    setup: (s) => s.on('/api/me', () => ({ json: { ...seed.user, ...(limits ? { attachments: limits } : {}) } })),
  });
  await ui.settle(8);
  await new Promise((r) => setTimeout(r, 30));
  await ui.settle();
  return { gone };
}
const png = { name: 'Screenshot_1.png', type: 'image/png', body: 'abc' };
const pdf = { name: 'ticket.pdf', type: 'application/pdf', body: '%PDF' };

describe('sharing files to ToDone', () => {
  it('lists the files that came, and makes a new task for them, named from the file', async () => {
    const seed = await device();
    const { gone } = await arrive(seed, [png]);
    expect(ui.$('.share-files')!.textContent).toContain('Screenshot_1.png');
    expect(ui.$<HTMLInputElement>('#share-files-title')!.value).toBe('Screenshot_1');
    await ui.type(ui.$('#share-files-title'), 'Boarding pass');
    ui.$<HTMLFormElement>('form.share-card')!.requestSubmit();
    await new Promise((r) => setTimeout(r, 60));
    await ui.settle();
    const e = ui.app.engine!;
    const made = e.tasks(seed.list, null).find((t) => t.title === 'Boarding pass')!;
    expect(made).toBeTruthy();
    expect(e.pendingFiles(made.id).length + e.attachments(made.id).length).toBe(1);
    expect(gone).toContain('todone-share-files'); // the files are not kept in the share cache
    expect(location.pathname).toBe('/'); // back to the app, so a reload does not share again
  });

  it('puts the files on a task that is already there, found by part of its name', async () => {
    const seed = await device();
    await arrive(seed, [png, pdf], { title: 'Hotel' });
    await ui.clickText('button.chip-btn', 'task that is there');
    expect(ui.$$('.share-pick').map((b) => b.textContent!.trim())).toEqual(['Pack bags', 'Book flights']); // list order: the newest is at the top
    await ui.type(ui.$('#share-files-find'), 'flight');
    expect(ui.$$('.share-pick').map((b) => b.textContent!.trim())).toEqual(['Book flights']);
    await ui.type(ui.$('#share-files-find'), 'zzz');
    expect(ui.$('.share-note')!.textContent).toBe('No task matches.');
    await ui.type(ui.$('#share-files-find'), 'flight');
    await ui.click(ui.$('.share-pick'));
    await new Promise((r) => setTimeout(r, 60));
    await ui.settle();
    expect(ui.app.engine!.attachmentCount(seed.flights)).toBe(2);
  });

  it('refuses to put more files on a task than it may have', async () => {
    const seed = await device();
    await arrive(seed, [png, pdf], {}, { maxBytes: 5 * 1048576, maxPerTask: 1 });
    await ui.clickText('button.chip-btn', 'task that is there');
    await ui.click(ui.$('.share-pick'));
    expect(ui.$('.share-error')!.textContent).toContain('already');
    expect(ui.app.engine!.attachmentCount(seed.flights)).toBe(0);
  });

  it('says so when the files did not come through, and when the server keeps no attachments', async () => {
    const seed = await device();
    await arrive(seed, [], { files: '1' });
    expect(ui.$('.share-card .share-error')!.textContent).toContain('did not come through');
    ui.close();
    await arrive(seed, [png], {}, null);
    expect(ui.$('.share-error')!.textContent).toContain('does not keep attachments');
    expect(ui.$('.share-mode')).toBeNull();
  });

  it('says there is nowhere to put it when no list can be used, and Cancel lets the files go', async () => {
    const seed = await device();
    const { gone } = await arrive(seed, [png]);
    ui.app.engine!.setPrefs(seed.list, { archived: true });
    await ui.settle();
    expect(ui.$('.share-note')!.textContent).toContain('no list you can add tasks to');
    await ui.clickText('button.chip-btn', 'task that is there');
    expect(ui.$('.share-note')!.textContent).toContain('no list you can attach files in');
    await ui.clickText('button', 'Cancel');
    await new Promise((r) => setTimeout(r, 20));
    expect(gone).toContain('todone-share-files');
  });
});
