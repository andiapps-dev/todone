// @vitest-environment jsdom
import { afterEach, describe, expect, it } from 'vitest';
import { boot } from './harness';

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => ui?.close());

describe("What's new", () => {
  it('is in the account menu and shows the release notes as releases', async () => {
    ui = await boot();
    ui.server.on('/api/changelog', () => ({ json: { markdown: '## [2.0.0] — 2026-12-18 — Fresh\n\n- **Shiny.** A `thing`.\n\n## [1.0.0] — 2026-01-01\n\n- Old.\n' } }));
    await ui.click(ui.$('button[aria-label="Account"]'));
    await ui.clickText('[role="menu"] [role="menuitem"]', "What's new");
    await ui.settle();
    const cards = ui.$$('.release');
    expect(cards).toHaveLength(2);
    expect(cards[0].textContent).toContain('Fresh');
    expect(cards[0].textContent).toContain('Version 2.0.0');
    expect(cards[0].textContent).toContain('latest');
    expect(cards[0].querySelector('b')!.textContent).toBe('Shiny.');
    expect(cards[0].querySelector('code')!.textContent).toBe('thing');
    expect(cards[1].textContent).toContain('Version 1.0.0');
    expect(cards[1].textContent).not.toContain('latest');
  });

  it('says so when it cannot load', async () => {
    ui = await boot();
    ui.server.on('/api/changelog', () => ({ status: 500, json: { error: 'x' } }));
    await ui.go('#/changelog');
    await ui.settle();
    expect(ui.$('.changelog')!.textContent).toContain('Could not load');
  });
});
