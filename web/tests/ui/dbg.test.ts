// @vitest-environment jsdom
// Self-test of the screen-test harness (this file began as a scratch debug file; the name is historic).
// If these fail, the screen tests above are not trustworthy.
import { afterEach, describe, expect, it } from 'vitest';
import { boot } from './harness';

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => ui?.close());

describe('the screen-test harness', () => {
  it('starts each boot from a clean device', async () => {
    ui = await boot();
    await ui.add('New list name', 'First');
    ui.close();
    ui = await boot(); // a different person, a different device database
    expect(ui.text()).toContain('No lists yet');
  });

  it('keeps a person\'s data between boots when the same person comes back', async () => {
    ui = await boot();
    await ui.add('New list name', 'Groceries');
    await ui.settle(10);
    const user = ui.app.user!;
    const saved = Object.fromEntries(Object.entries(localStorage));
    ui.close();
    ui = await boot({ user, before: () => Object.entries(saved).forEach(([k, v]) => localStorage.setItem(k, v)) });
    expect(ui.app.engine!.listIds()).toHaveLength(1);
  });

  it('records every request the app makes, so tests can assert on them', async () => {
    ui = await boot();
    expect(ui.server.calls.map((c) => c.path)).toContain('/api/me');
  });

  it('refuses to click or type into something that is not there, with the page text to help', async () => {
    ui = await boot();
    await expect(ui.click(null)).rejects.toThrow('no such element');
    await expect(ui.clickText('button', 'nothing like this')).rejects.toThrow('on the page');
    await expect(ui.add('No such box', 'x')).rejects.toThrow('on the page');
  });
});
