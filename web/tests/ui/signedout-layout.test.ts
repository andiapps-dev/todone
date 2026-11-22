// @vitest-environment jsdom
import { readFileSync } from 'node:fs';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
});

describe('the page makes room for the lists sidebar only when there is one', () => {
  it('the sign-in page has no sidebar and is not pushed aside for one', async () => {
    ui = await boot({ user: null });
    expect(ui.$('.gate')).not.toBeNull(); // the sign-in screen
    expect(ui.$('.sidebar')).toBeNull();
    expect(ui.$('.shell')!.classList.contains('with-sidebar')).toBe(false);
  });

  it('the screen for a person who is offline and signed out is not pushed aside either', async () => {
    ui = await boot({ user: null, online: false });
    expect(ui.$('.sidebar')).toBeNull();
    expect(ui.$('.shell')!.classList.contains('with-sidebar')).toBe(false);
  });

  it('a signed-in person has the sidebar, and the page makes room for it', async () => {
    ui = await boot();
    expect(ui.$('.sidebar')).not.toBeNull();
    expect(ui.$('.shell')!.classList.contains('with-sidebar')).toBe(true);
  });

  it('the stylesheet only offsets the page for the sidebar when the page says it has one', () => {
    // jsdom does no layout, so check the rule itself: every rule that offsets by the sidebar's width must be
    // scoped to .with-sidebar (a bare .shell rule would shift the centred sign-in page too).
    const css = readFileSync('src/app.css', 'utf8');
    const offsets = [...css.matchAll(/([^{}]+)\{[^{}]*margin-left:\s*calc\(var\(--side\)[^{}]*\}/g)];
    expect(offsets.length).toBeGreaterThan(0);
    for (const m of offsets) expect(m[1].trim(), m[0]).toContain('.with-sidebar');
  });
});
