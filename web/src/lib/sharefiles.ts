// Files that came in from the phone's share sheet. A shared file cannot travel in an address, so the service worker
// (sw.template.js) catches the POST to /share, keeps each file in this cache and sends the page on to /share?files=N.
// This reads them back (and lets go of them once they are attached or the share is cancelled).

export const SHARE_CACHE = 'todone-share-files';
const PREFIX = '/__shared/';

/** The files waiting, in the order they were shared. Empty where there is no cache (an old browser, a private window). */
export async function takeSharedFiles(cacheStorage: CacheStorage | undefined = typeof caches === 'undefined' ? undefined : caches): Promise<File[]> {
  if (!cacheStorage) return [];
  try {
    const cache = await cacheStorage.open(SHARE_CACHE);
    const keys = (await cache.keys()).filter((r) => new URL(r.url).pathname.startsWith(PREFIX));
    keys.sort((a, b) => Number(new URL(a.url).pathname.slice(PREFIX.length)) - Number(new URL(b.url).pathname.slice(PREFIX.length)));
    const out: File[] = [];
    for (const k of keys) {
      const res = await cache.match(k);
      if (!res) continue;
      const bytes = await res.arrayBuffer();
      let name = 'file';
      try {
        name = decodeURIComponent(res.headers.get('x-file-name') ?? '') || name;
      } catch {
        /* keep the default */
      }
      out.push(new File([bytes], name, { type: res.headers.get('content-type') ?? '' }));
    }
    return out;
  } catch {
    return [];
  }
}

/** Let go of everything the share sheet handed over. */
export async function clearSharedFiles(cacheStorage: CacheStorage | undefined = typeof caches === 'undefined' ? undefined : caches): Promise<void> {
  try {
    await cacheStorage?.delete(SHARE_CACHE);
  } catch {
    /* nothing to let go of */
  }
}
