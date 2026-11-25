// @vitest-environment jsdom
// Reported from an iPhone: the add bar (box, microphone, button) was gone from every list until the app was closed,
// with no keyboard showing. The bar must not be moved by what the phone claims about a keyboard unless something is
// being typed into.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
});

describe('the add bar on a list', () => {
  const kb = () => document.documentElement.style.getPropertyValue('--kb');

  /** A phone that goes on saying the visible area is nearly nothing. */
  function lyingPhone(height: number) {
    const vv = Object.assign(new EventTarget(), { height, offsetTop: 0 });
    Object.defineProperty(window, 'visualViewport', { value: vv, configurable: true });
    Object.defineProperty(window, 'innerHeight', { value: 844, configurable: true });
    return vv;
  }

  for (const [what, height] of [['a keyboard that is not there', 500], ['no visible area at all', 0], ['almost no visible area', 20]] as const) {
    it(`stays at the bottom when the phone reports ${what}`, async () => {
      const vv = lyingPhone(height);
      ui = await boot();
      await ui.add('New list name', 'Groceries');
      (document.activeElement as HTMLElement | null)?.blur();
      vv.dispatchEvent(new Event('resize'));
      await ui.settle();
      expect(ui.$('form.composer input[aria-label="New task"]')).not.toBeNull();
      expect(ui.$('form.composer button[aria-label="Add by voice"]')).not.toBeNull();
      expect(ui.$('form.composer button[aria-label="Add"]')).not.toBeNull();
      expect(kb()).toBe('0px');
    });
  }

  it('is still lifted above a real keyboard while typing', async () => {
    const vv = lyingPhone(844);
    ui = await boot();
    await ui.add('New list name', 'Groceries');
    ui.$<HTMLInputElement>('input[aria-label="New task"]')!.focus();
    vv.height = 500;
    vv.dispatchEvent(new Event('resize'));
    expect(kb()).toBe('344px');
  });
});
