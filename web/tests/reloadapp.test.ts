// @vitest-environment jsdom
// Getting an installed page onto the server's build: fetch the new files, wait for them, then reload.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { MISMATCH_RELOADED, clearAppFiles, reloadForUpdate } from '../src/lib/reloadapp';

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
  sessionStorage.clear();
});

function registrations(workers: { state: string }[]) {
  const listeners: (() => void)[] = [];
  const regs = workers.map((w) => ({
    update: vi.fn(async () => {}),
    installing: Object.assign(w, { addEventListener: (_: string, f: () => void) => listeners.push(f) }),
    waiting: null,
    unregister: vi.fn(async () => true),
  }));
  Object.defineProperty(navigator, 'serviceWorker', { configurable: true, value: { getRegistrations: async () => regs } });
  return { regs, listeners };
}

describe('reloadForUpdate', () => {
  it('remembers the build it reloaded for, waits for the new worker to take over, then reloads', async () => {
    const w = { state: 'installing' };
    const { regs, listeners } = registrations([w]);
    const restart = vi.fn();
    const done = reloadForUpdate('build-7', restart);
    await vi.waitFor(() => expect(listeners.length).toBe(1));
    expect(restart).not.toHaveBeenCalled();
    w.state = 'activated';
    listeners[0]();
    await done;
    expect(regs[0].update).toHaveBeenCalled();
    expect(sessionStorage.getItem(MISMATCH_RELOADED)).toBe('build-7');
    expect(restart).toHaveBeenCalledOnce();
  });

  it('does not wait for a worker that is already active, and reloads even when looking for files fails', async () => {
    registrations([{ state: 'activated' }]);
    const restart = vi.fn();
    await reloadForUpdate('b', restart);
    expect(restart).toHaveBeenCalledOnce();

    Object.defineProperty(navigator, 'serviceWorker', { configurable: true, value: { getRegistrations: async () => Promise.reject(new Error('offline')) } });
    const again = vi.fn();
    await reloadForUpdate('b', again);
    expect(again).toHaveBeenCalledOnce();
  });

  it('gives up waiting for a worker that never finishes, and reloads anyway', async () => {
    vi.useFakeTimers();
    registrations([{ state: 'installing' }]);
    const restart = vi.fn();
    const done = reloadForUpdate('b', restart);
    await vi.advanceTimersByTimeAsync(9000);
    await done;
    expect(restart).toHaveBeenCalledOnce();
  });

  it('still reloads where there is no service worker or storage', async () => {
    Object.defineProperty(navigator, 'serviceWorker', { configurable: true, value: undefined });
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
      throw new Error('private mode');
    });
    const restart = vi.fn();
    await reloadForUpdate('b', restart);
    expect(restart).toHaveBeenCalledOnce();
    vi.restoreAllMocks();
  });
});

describe('clearAppFiles', () => {
  it("removes the app's workers and saved copies (and only its own), forgets the reload mark, then reloads", async () => {
    const { regs } = registrations([{ state: 'activated' }]);
    const deleted: string[] = [];
    vi.stubGlobal('caches', { keys: async () => ['todone-v1', 'other'], delete: async (k: string) => deleted.push(k) });
    sessionStorage.setItem(MISMATCH_RELOADED, 'b');
    const restart = vi.fn();
    await clearAppFiles(restart);
    expect(regs[0].unregister).toHaveBeenCalled();
    expect(deleted).toEqual(['todone-v1']);
    expect(sessionStorage.getItem(MISMATCH_RELOADED)).toBeNull();
    expect(restart).toHaveBeenCalledOnce();
  });

  it('reloads even when something cannot be removed', async () => {
    Object.defineProperty(navigator, 'serviceWorker', { configurable: true, value: { getRegistrations: async () => Promise.reject(new Error('no')) } });
    vi.spyOn(Storage.prototype, 'removeItem').mockImplementation(() => {
      throw new Error('private mode');
    });
    const restart = vi.fn();
    await clearAppFiles(restart);
    expect(restart).toHaveBeenCalledOnce();
    vi.restoreAllMocks();
  });
});
