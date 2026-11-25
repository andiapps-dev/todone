// Getting the page onto the build the server is running: ask the browser to fetch the new app files, wait for them to
// take over, then reload. Reloading alone is not enough for an installed app: the old files are served from the
// browser's own copy until the new ones have been fetched.

/** Remembers, for this tab, the server build a reload was made for: if the page is still not that build after the
 * reload, the browser is holding on to old files and the person is offered a way to clear them. */
export const MISMATCH_RELOADED = 'todone.mismatch.reloaded';

const wait = (ms: number) => new Promise<void>((r) => setTimeout(r, ms));

/** Ask every service worker to look for a new version, and wait (briefly) for it to be ready. */
async function fetchNewFiles(): Promise<void> {
  if (typeof navigator === 'undefined' || !navigator.serviceWorker?.getRegistrations) return;
  const regs = await navigator.serviceWorker.getRegistrations();
  await Promise.all(
    regs.map(async (reg) => {
      await reg.update();
      const w = reg.installing ?? reg.waiting;
      if (!w || w.state === 'activated') return;
      await Promise.race([
        new Promise<void>((done) => {
          w.addEventListener('statechange', () => {
            if (w.state === 'activated' || w.state === 'redundant') done();
          });
        }),
        wait(6000),
      ]);
    }),
  );
}

/** Reload onto the server's current build. `restart` is what actually reloads (a test can watch it). */
export async function reloadForUpdate(serverBuild: string, restart: () => void): Promise<void> {
  try {
    sessionStorage.setItem(MISMATCH_RELOADED, serverBuild);
  } catch {
    /* private mode: the page just will not know it already tried */
  }
  try {
    await Promise.race([fetchNewFiles(), wait(8000)]);
  } catch {
    /* offline, or no service worker: reload anyway */
  }
  restart();
}

/**
 * The browser is holding on to old app files: remove them (the app's saved copies and its service workers) and reload,
 * so it fetches everything again. Nothing the person made is touched: lists, and edits not yet sent, live in the
 * device's database, which this does not go near.
 */
export async function clearAppFiles(restart: () => void): Promise<void> {
  try {
    if (navigator.serviceWorker?.getRegistrations) {
      for (const reg of await navigator.serviceWorker.getRegistrations()) await reg.unregister();
    }
    if (typeof caches !== 'undefined') {
      for (const key of await caches.keys()) if (key.startsWith('todone-')) await caches.delete(key);
    }
  } catch {
    /* whatever could not be removed is replaced by the reload */
  }
  try {
    sessionStorage.removeItem(MISMATCH_RELOADED);
  } catch {
    /* ignore */
  }
  restart();
}
