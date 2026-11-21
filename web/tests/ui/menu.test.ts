// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

let ui: Awaited<ReturnType<typeof boot>>;
const realHeight = window.innerHeight;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
  Object.defineProperty(window, 'innerHeight', { value: realHeight, configurable: true });
});

const menu = () => ui.$<HTMLElement>('[role="menu"]')!;

describe('a long menu', () => {
  it('is limited to the room below its button, so it can scroll instead of running off the screen', async () => {
    ui = await boot();
    await ui.add('New list name', 'Groceries');
    Object.defineProperty(window, 'innerHeight', { value: 420, configurable: true });
    await ui.click(ui.$('button[aria-label="List options"]'));
    // jsdom has no layout, so the button sits at the top: the room is the window less a small margin.
    expect(menu().style.maxHeight).toBe(`${(window.visualViewport?.height ?? 420) - 16}px`);
  });

  it('never shrinks to nothing on a very short window', async () => {
    ui = await boot();
    await ui.add('New list name', 'Groceries');
    Object.defineProperty(window, 'innerHeight', { value: 100, configurable: true });
    await ui.click(ui.$('button[aria-label="List options"]'));
    expect(menu().style.maxHeight).toBe('160px');
  });

  it('follows the window when it is resized while open', async () => {
    ui = await boot();
    await ui.add('New list name', 'Groceries');
    await ui.click(ui.$('button[aria-label="List options"]'));
    Object.defineProperty(window, 'innerHeight', { value: 300, configurable: true });
    window.dispatchEvent(new Event('resize'));
    await ui.settle();
    expect(menu().style.maxHeight).toBe(`${(window.visualViewport?.height ?? 300) - 16}px`);
  });
});
