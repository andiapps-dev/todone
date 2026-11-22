// @vitest-environment jsdom
import { existsSync, readFileSync } from 'node:fs';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  delete document.documentElement.dataset.env;
  vi.unstubAllGlobals();
});

const versionLine = async () => {
  await ui.click(ui.$('button[aria-label="Account"]'));
  return (ui.$('.menu-version')?.textContent ?? '').trim();
};

describe('the dev instance is told apart from the real one', () => {
  it('the account menu says dev on the dev instance, and nothing on the real one', async () => {
    ui = await boot();
    expect(await versionLine()).not.toContain('dev');
    ui.close();

    document.documentElement.dataset.env = 'dev';
    ui = await boot();
    expect(await versionLine()).toMatch(/^ToDone \S+ · dev/);
  });

  it('the stylesheet turns the Done half of the wordmark red only when the page is marked dev', () => {
    // jsdom does no layout, so check the rule itself.
    const css = readFileSync('src/app.css', 'utf8');
    const rule = /([^{}\n]*\.brand span[^{}]*)\{([^}]*)\}/g;
    const reds = [...css.matchAll(rule)].filter((m) => /#ef4444/i.test(m[2]));
    expect(reds.length).toBe(1);
    expect(reds[0][1]).toContain(`[data-env='dev']`);
    // ...and the normal rule stays the accent colour for everyone else.
    expect(css).toMatch(/\.brand span\s*\{\s*color:\s*var\(--accent\)/);
  });

  it('every icon the app names has a red version for the dev server to swap in (or dev would quietly stay green)', () => {
    const manifest = JSON.parse(readFileSync('public/manifest.webmanifest', 'utf8')) as {
      icons: { src: string }[];
      shortcuts?: { icons?: { src: string }[] }[];
    };
    const names = [...manifest.icons, ...(manifest.shortcuts ?? []).flatMap((s) => s.icons ?? [])].map((i) => i.src.replace(/^\//, ''));
    expect(names.length).toBeGreaterThan(2);
    for (const n of new Set(names)) expect(existsSync(`public/icons/dev/${n.replace(/^icons\//, '')}`), n).toBe(true);
    expect(existsSync('public/icons/dev/apple-touch-icon.png')).toBe(true); // the iPhone home-screen icon
    expect(existsSync('public/icons/dev/icon.svg')).toBe(true); // the browser tab
  });

  it('the red icons are red and the real ones are not', () => {
    expect(readFileSync('public/icons/dev/icon.svg', 'utf8')).toContain('#ef4444');
    expect(readFileSync('public/icons/dev/icon.svg', 'utf8')).not.toContain('#22c55e');
    expect(readFileSync('public/icons/icon.svg', 'utf8')).toContain('#22c55e');
  });

  it('the offline app does not cache the red icons under their own names', () => {
    expect(readFileSync('vite.config.ts', 'utf8')).toMatch(/!isDevIcon\(f\)/);
  });
});
