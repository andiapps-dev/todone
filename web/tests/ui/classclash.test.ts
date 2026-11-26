// Reported: with a long and a short shortcut, one card filled the screen and the other was pushed off it. The cards had
// been given a class name that already styled the keyboard shortcut help, so its two columns took them over. (Layout
// itself is checked in a real browser: e2e/extras.go.)
import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';

const css = readFileSync('src/app.css', 'utf8');
const rulesFor = (cls: string) => css.split('\n').filter((l) => new RegExp(`^\\s*\\.${cls}(?![\\w-])[^{]*\\{`).test(l));

describe('the shortcut cards on the home page', () => {
  it('have class names of their own, each styled in one place', () => {
    for (const cls of ['quick-pins', 'quick-pin', 'quick-pin-name']) {
      const rules = rulesFor(cls);
      expect(rules.length, cls).toBeGreaterThan(0);
      expect(rules.filter((r) => new RegExp(`^\\s*\\.${cls}\\s*\\{`).test(r)).length, cls).toBeLessThanOrEqual(1);
    }
    const home = readFileSync('src/components/Lists.svelte', 'utf8');
    expect(home).not.toMatch(/class="[^"]*\bshortcuts?\b/);
  });
});
