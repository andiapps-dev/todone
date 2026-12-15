// Text colours are readable (WCAG AA, 4.5:1) on every background they are used on, in light and dark.
import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';

const read = (p: string) => readFileSync(p, 'utf8');
const css = read('src/app.css');

/** The colour variables of the block that starts at `from`. */
function tokens(from: string): Record<string, string> {
  const block = css.slice(css.indexOf(from));
  return Object.fromEntries([...block.slice(0, block.indexOf('}')).matchAll(/--([\w-]+):\s*(#[0-9a-f]{6})/g)].map((m) => [m[1], m[2]]));
}
const lum = (hex: string) => {
  const [r, g, b] = [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16) / 255).map((c) => (c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4));
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
};
const ratio = (a: string, b: string) => {
  const [hi, lo] = [lum(a), lum(b)].sort((x, y) => y - x);
  return (hi + 0.05) / (lo + 0.05);
};

describe.each([
  ['light', ':root {'],
  ['dark', ":root[data-theme='dark'] {"],
])('%s colours', (_name, from) => {
  const c = tokens(from);
  it.each([
    ['accent', 'bg'],
    ['accent', 'surface'],
    ['accent-fg', 'accent'],
    ['dim', 'bg'],
    ['dim', 'surface'],
    ['dim', 'accent-soft'],
    ['bad', 'bg'], // overdue dates and headings
    ['bad', 'surface'],
  ])('%s on %s can be read', (fg, bg) => {
    expect(c[fg], fg).toBeDefined();
    expect(ratio(c[fg], c[bg])).toBeGreaterThanOrEqual(4.5);
  });
});

describe('the extension popup', () => {
  it('uses a green that white can be read on', () => {
    // (The sign-in page is checked by a Go test: these tests cannot see outside web/.)
    expect(ratio(/--accent: (#[0-9a-f]{6})/.exec(read('public/extension/popup.css'))![1], '#ffffff')).toBeGreaterThanOrEqual(4.5);
  });
});
