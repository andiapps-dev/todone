// @vitest-environment jsdom
// The save warning, persistent storage, signing out with sentences waiting, the keyboard inside a sheet, and
// resetting a copy that will not open.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
});

describe('when the device cannot save', () => {
  it('says so and keeps saying it', async () => {
    ui = await boot();
    expect(ui.$('.save-failed')).toBeNull();
    const db = (ui.app.engine as unknown as { db: { write: () => Promise<void> } }).db;
    db.write = () => Promise.reject(new Error('QuotaExceededError'));
    await ui.add('New list name', 'Groceries');
    await vi.waitFor(() => expect(ui.$('.save-failed')!.textContent).toContain('can’t save on this device'));
    await ui.app.engine!.sync();
    await ui.go('#/today');
    expect(ui.$('.save-failed')).not.toBeNull();
  });
});

describe('persistent storage', () => {
  const run = async (installed: boolean) => {
    const persist = vi.fn(async () => true);
    ui = await boot({
      configure: () => {
        Object.defineProperty(navigator, 'storage', { value: { persist }, configurable: true });
        window.matchMedia = ((q: string) => ({ matches: installed && q.includes('standalone'), media: q, addEventListener() {}, removeEventListener() {} })) as unknown as typeof window.matchMedia;
      },
    });
    return persist;
  };
  it('is asked for by the installed app', async () => {
    expect(await run(true)).toHaveBeenCalled();
  });
  it('is not asked for in a browser tab, where a browser may put a question to the person', async () => {
    expect(await run(false)).not.toHaveBeenCalled();
  });
});

describe('signing out with sentences still waiting to be sent', () => {
  async function waiting(answer: boolean) {
    ui = await boot();
    const key = `todone.say.${ui.app.user!.id}`;
    localStorage.setItem(key, JSON.stringify([{ id: 'a', text: 'add milk', list: '' }]));
    const confirm = vi.fn(() => answer);
    vi.stubGlobal('confirm', confirm);
    await ui.app.signOut();
    return { key, confirm };
  }
  it('warns, and keeps them if the person stays', async () => {
    const { key, confirm } = await waiting(false);
    expect(confirm).toHaveBeenCalledWith(expect.stringContaining('1 change on this device'));
    expect(localStorage.getItem(key)).toContain('add milk');
  });
  it('removes them if the person goes ahead', async () => {
    const { key } = await waiting(true);
    expect(localStorage.getItem(key)).toBeNull();
  });
});

describe('the keyboard inside a sheet', () => {
  const tab = (shiftKey = false) => {
    const e = new KeyboardEvent('keydown', { key: 'Tab', shiftKey, bubbles: true, cancelable: true });
    window.dispatchEvent(e);
    return e;
  };

  it('goes round inside it instead of to the page behind', async () => {
    ui = await boot();
    await ui.add('New list name', 'Groceries');
    await ui.click(ui.$('button[aria-label="List options"]'));
    await ui.clickText('[role="menuitem"]', 'Share & people');
    const sheet = ui.$('[role="dialog"]')!;
    const stops = [...sheet.querySelectorAll<HTMLElement>('a[href], button, input, select, textarea')].filter((el) => !el.matches(':disabled'));
    expect(stops.length).toBeGreaterThan(1);
    const first = stops[0];
    const last = stops.at(-1)!;

    last.focus();
    expect(tab().defaultPrevented).toBe(true);
    expect(document.activeElement).toBe(first);
    expect(tab(true).defaultPrevented).toBe(true);
    expect(document.activeElement).toBe(last);

    (document.activeElement as HTMLElement).blur(); // focus left on the page behind
    tab();
    expect(document.activeElement).toBe(first);

    stops[1].focus(); // in the middle, the browser's own order applies
    expect(tab().defaultPrevented).toBe(false);
  });

  it('is left alone when no sheet is open', async () => {
    ui = await boot();
    expect(tab().defaultPrevented).toBe(false);
  });
});

describe('a copy on this device that will not open', () => {
  /** A database made by a "newer" app, which this one cannot open. */
  async function broken() {
    const id = `broken-${Math.random().toString(36).slice(2)}`;
    ui = await boot({
      user: { id, username: 'sam', displayName: 'Sam' },
      before: () => {
        const q = indexedDB.open(`todone-${id}`, 2);
        q.onsuccess = () => q.result.close();
      },
    });
    const restart = vi.fn();
    ui.app.restart = restart;
    return { id, restart };
  }
  const exists = async (name: string) => (await indexedDB.databases()).some((d) => d.name === name);
  const reset = () => ui.find('button', 'Reset this device');

  it('offers to start afresh, and does only when the person agrees', async () => {
    const { id, restart } = await broken();
    expect(ui.text()).toContain('Something went wrong');
    vi.stubGlobal('confirm', vi.fn(() => false));
    await ui.click(reset());
    expect(await exists(`todone-${id}`)).toBe(true);
    expect(restart).not.toHaveBeenCalled();
    vi.stubGlobal('confirm', vi.fn(() => true));
    await ui.click(reset());
    await vi.waitFor(() => expect(restart).toHaveBeenCalled());
    expect(await exists(`todone-${id}`)).toBe(false);
  });
});
