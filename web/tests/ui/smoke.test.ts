// @vitest-environment jsdom
import { afterEach, describe, expect, it } from 'vitest';
import { boot } from './harness';

let ui: Awaited<ReturnType<typeof boot>> | null = null;
afterEach(() => ui?.close());

describe('the app boots', () => {
  it('shows the sign-in page to someone who is not signed in', async () => {
    ui = await boot({ user: null });
    expect(ui.text()).toContain('Sign in');
  });
  it('shows an empty home to a signed-in person', async () => {
    ui = await boot();
    console.log(ui.text());
    expect(ui.app.phase).toBe('ready');
  });
});
