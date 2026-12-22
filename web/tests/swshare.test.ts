// The service worker as a share target: the phone POSTs what was shared to /share, the worker keeps the files for the
// page and answers with a redirect to /share?... (a GET, which is the page the app already knows).
import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import { clearSharedFiles, takeSharedFiles } from '../src/lib/sharefiles';

/** A stand-in for the browser's CacheStorage that keeps what is put in it. */
function fakeCaches() {
  const stores = new Map<string, Map<string, Response>>();
  const storage = {
    async delete(name: string) {
      return stores.delete(name);
    },
    async open(name: string) {
      if (!stores.has(name)) stores.set(name, new Map());
      const m = stores.get(name)!;
      return {
        async put(k: string, r: Response) {
          m.set(new URL(k, 'https://todone.test').href, r);
        },
        async keys() {
          return [...m.keys()].map((u) => new Request(u));
        },
        async match(k: Request | string) {
          return m.get(typeof k === 'string' ? new URL(k, 'https://todone.test').href : k.url)?.clone();
        },
      };
    },
    async keys() {
      return [...stores.keys()];
    },
  };
  return { storage: storage as unknown as CacheStorage, stores };
}

function worker() {
  const handlers: Record<string, (e: unknown) => void> = {};
  const fake = fakeCaches();
  const self = { addEventListener: (t: string, h: (e: unknown) => void) => (handlers[t] = h), location: { origin: 'https://todone.test' }, clients: {}, registration: {}, skipWaiting: async () => {} };
  new Function('self', 'caches', 'fetch', readFileSync('sw.template.js', 'utf8').replace('__PRECACHE__', '[]'))(self, fake.storage, async () => ({ ok: true }));
  return {
    ...fake,
    /** Send a POST to /share; returns what the worker answered, or null if it left the request alone. */
    async post(form: FormData | string, path = '/share', headers: Record<string, string> = {}): Promise<Response | null> {
      let answer: Promise<Response> | null = null;
      const body = form;
      const request = new Request('https://todone.test' + path, { method: 'POST', body, headers });
      handlers['fetch']({ request, respondWith: (p: Promise<Response>) => (answer = p) });
      return answer ? await answer : null;
    },
  };
}

const pic = new File([new Uint8Array([1, 2, 3])], 'screen shot.png', { type: 'image/png' });
const doc = new File(['hello'], 'notes.txt', { type: 'text/plain' });

describe('the share target in the service worker', () => {
  it('keeps nothing from a post made by another site, and still answers with the share page', async () => {
    const sw = worker();
    const form = new FormData();
    form.append('files', pic);
    form.append('text', 'planted');
    const answer = (await sw.post(form, '/share', { 'sec-fetch-site': 'cross-site' }))!;
    expect(answer.status).toBe(303);
    expect(answer.headers.get('location')).toBe('https://todone.test/share');
    expect([...sw.stores.keys()]).toEqual([]);
    const own = (await sw.post(form, '/share', { 'sec-fetch-site': 'none' }))!;
    expect(own.headers.get('location')).toContain('files=1');
  });


  it('keeps the shared files and sends the page on to /share with what else came, and how many files', async () => {
    const sw = worker();
    const form = new FormData();
    form.set('title', 'A title');
    form.set('text', 'some words');
    form.append('files', pic);
    form.append('files', doc);
    const res = (await sw.post(form))!;
    expect(res.status).toBe(303);
    const to = new URL(res.headers.get('location')!);
    expect(to.pathname).toBe('/share');
    expect(Object.fromEntries(to.searchParams)).toEqual({ title: 'A title', text: 'some words', files: '2' });
    // and the page can get them back, in order, with their names and types
    const got = await takeSharedFiles(sw.storage);
    expect(got.map((f) => [f.name, f.type, f.size])).toEqual([['screen shot.png', 'image/png', 3], ['notes.txt', 'text/plain', 5]]);
    await clearSharedFiles(sw.storage);
    expect(await takeSharedFiles(sw.storage)).toEqual([]);
  });

  it('passes a link on with no files, and forgets files from an earlier share', async () => {
    const sw = worker();
    const first = new FormData();
    first.append('files', pic);
    await sw.post(first);
    const second = new FormData();
    second.set('url', 'https://example.com/a');
    second.append('files', new File([], 'empty.txt')); // an empty one is not a file
    const res = (await sw.post(second))!;
    const to = new URL(res.headers.get('location')!);
    expect(Object.fromEntries(to.searchParams)).toEqual({ url: 'https://example.com/a' });
    expect(await takeSharedFiles(sw.storage)).toEqual([]);
  });

  it('keeps at most ten files', async () => {
    const sw = worker();
    const form = new FormData();
    for (let i = 0; i < 12; i++) form.append('files', new File([`x${i}`], `f${i}.txt`));
    const to = new URL((await sw.post(form))!.headers.get('location')!);
    expect(to.searchParams.get('files')).toBe('10');
    expect((await takeSharedFiles(sw.storage)).map((f) => f.name)).toEqual(Array.from({ length: 10 }, (_, i) => `f${i}.txt`));
  });

  it('sends the page to /share anyway when the form cannot be read, and leaves other POSTs alone', async () => {
    const sw = worker();
    const res = (await sw.post('not a form'))!;
    expect(res.status).toBe(303);
    expect(new URL(res.headers.get('location')!).pathname).toBe('/share');
    expect(await sw.post(new FormData(), '/api/anything')).toBeNull();
  });

  it('reads back nothing where there is no cache, and tolerates a name that is not encoded', async () => {
    expect(await takeSharedFiles(undefined)).toEqual([]);
    expect(await takeSharedFiles({ open: async () => { throw new Error('no'); } } as unknown as CacheStorage)).toEqual([]);
    await clearSharedFiles(undefined);
    const fake = fakeCaches();
    const cache = await fake.storage.open('todone-share-files');
    await cache.put('/__shared/0', new Response('x', { headers: { 'x-file-name': '%E0%A4%A', 'content-type': 'text/plain' } }));
    await cache.put('/other', new Response('y'));
    expect((await takeSharedFiles(fake.storage)).map((f) => f.name)).toEqual(['file']);
    await clearSharedFiles({ delete: async () => { throw new Error('no'); } } as unknown as CacheStorage);
  });
});
