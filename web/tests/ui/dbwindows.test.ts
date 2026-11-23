// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

vi.setConfig({ testTimeout: 20_000 });

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

describe('opening the local database', () => {
  it('says what is wrong instead of sitting on "Loading…" when it never opens (another window holding it)', async () => {
    ui = await boot({
      before: () => void vi.spyOn(indexedDB, 'open').mockImplementation(() => Object.assign(Object.create(IDBOpenDBRequest.prototype), { addEventListener() {}, removeEventListener() {} }) as IDBOpenDBRequest), // a request that never answers
      configure: (a) => (a.openTimeoutMs = 60),
    });
    expect(ui.app.phase).toBe('error');
    expect(ui.$('.gate h1')!.textContent).toBe('Something went wrong');
    const text = ui.$('.gate')!.textContent!;
    expect(text).toContain('did not open');
    expect(text).toContain('close the other ToDone windows');
    expect(text).not.toContain('Loading');
    expect(ui.$$('.gate button').some((b) => b.textContent === 'Reload')).toBe(true); // and a way to try again
  });

  it('still reports a database that fails outright, in its own words', async () => {
    ui = await boot({
      before: () =>
        void vi.spyOn(indexedDB, 'open').mockImplementation(() => {
          throw new Error('quota exceeded');
        }),
    });
    expect(ui.app.phase).toBe('error');
    expect(ui.$('.gate')!.textContent).toContain('quota exceeded');
  });
});

describe("another window deleting this device's copy", () => {
  it('restarts the app, which shows the sign-in page, or reopens a fresh copy if still signed in', async () => {
    ui = await boot();
    const restart = vi.spyOn(ui.app, 'restart').mockImplementation(() => {});
    expect(ui.app.engine!.onDatabaseRemoved).not.toBeNull();
    ui.app.engine!.onDatabaseRemoved!();
    expect(restart).toHaveBeenCalledTimes(1);
  });
});
