// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  document.documentElement.removeAttribute('data-env');
  vi.unstubAllGlobals();
});

const steps = () => ui.$('.connect-steps')!.textContent!.replace(/\s+/g, ' ');

describe('which folder the extension page says to load', () => {
  it('is todone-extension on the real instance', async () => {
    ui = await boot({ hash: '#/connect' });
    expect(steps()).toContain('select the todone-extension folder');
  });

  it("is the dev instance's own folder on dev, so it is not loaded over production's", async () => {
    ui = await boot({ hash: '#/connect', before: () => document.documentElement.setAttribute('data-env', 'dev') });
    expect(steps()).toContain('select the todone-extension-dev folder');
  });
});
