// @vitest-environment jsdom
// The account menu: every entry has an icon, and none shares a drawing with another.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
});

describe('icons in the account menu', () => {
  it('are on every entry, each its own drawing', async () => {
    ui = await boot();
    await ui.click(ui.$('button[aria-label="Account"]'));
    const items = ui.$$('[role="menu"] [role="menuitem"]');
    expect(items.length).toBe(7); // no Install (already installed here) and no admin entry
    const d = items.map((b) => b.querySelector('svg.icon path')?.getAttribute('d'));
    expect(items.filter((_, i) => !d[i]).map((b) => b.textContent)).toEqual([]);
    expect(new Set(d).size).toBe(items.length);
    expect(ui.$('[role="menu"] .danger .icon')).not.toBeNull(); // Sign out
  });
});
