// @vitest-environment jsdom
// Asked for: on the dev instance, something that says so on every screen and wherever one has scrolled to; the red logo
// is only on the home page. (That it shows, stays and covers nothing is checked in a real browser: e2e/devband.go.)
import { readFileSync } from 'node:fs';
import { afterEach, describe, expect, it } from 'vitest';
import { applyTheme } from '../../src/lib/theme';

const css = readFileSync('src/app.css', 'utf8');
afterEach(() => {
  document.documentElement.removeAttribute('data-env');
  document.documentElement.removeAttribute('data-theme');
  document.head.innerHTML = '';
});
const chrome = (theme: 'light' | 'dark') => {
  document.head.innerHTML = '<meta name="theme-color" content="#000000">';
  applyTheme(theme);
  return document.querySelector('meta[name="theme-color"]')!.getAttribute('content');
};

describe('the dev band', () => {
  it('exists only for the dev instance', () => {
    expect(css).toMatch(/\[data-env='dev'\] body::after \{ content: 'DEV'; position: fixed; top: 0;/);
    expect(css).toMatch(/:root \{ --env-strip: 0px; \}/); // nothing moves on the real one
    for (const line of css.split('\n').filter((l) => /body::after|padding-top: 16px; \}$/.test(l) && l.includes('body'))) expect(line).toContain("[data-env='dev']");
  });

  it('is above everything and never catches a tap', () => {
    const rule = css.split('\n').find((l) => l.startsWith("[data-env='dev'] body::after"))!;
    expect(rule).toContain('pointer-events: none');
    const others = [...css.matchAll(/z-index: (\d+)/g)].map((m) => Number(m[1])).filter((z) => z !== 2000);
    expect(Math.max(...others)).toBeLessThan(2000);
  });

  it('has what is pinned to the top start below it', () => {
    for (const sel of ['.topbar {', '.sidebar {', '.side-resize {', '.sheet.docked {']) {
      const rule = css.split('\n').find((l) => l.trim().startsWith(sel) && l.includes('top:'))!;
      expect(rule, sel).toContain('top: var(--env-strip)');
    }
  });

  it('turns the status bar red on dev, in light and dark, and not on the real one', () => {
    expect([chrome('light'), chrome('dark')]).toEqual(['#f5f6f8', '#0c1018']);
    document.documentElement.dataset.env = 'dev';
    expect([chrome('light'), chrome('dark')]).toEqual(['#dc2626', '#dc2626']);
  });
});
