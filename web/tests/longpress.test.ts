// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { HOLD_MS, longpress } from '../src/lib/longpress';

let el: HTMLElement;
let pressed: number;
let action: ReturnType<typeof longpress>;

function pointer(type: string, init: { x?: number; y?: number; target?: Element; kind?: string; button?: number } = {}): void {
  const e = new MouseEvent(type, { bubbles: true, cancelable: true, clientX: init.x ?? 0, clientY: init.y ?? 0, button: init.button ?? 0 });
  Object.defineProperty(e, 'pointerType', { value: init.kind ?? 'touch' });
  (init.target ?? el).dispatchEvent(e);
}

beforeEach(() => {
  vi.useFakeTimers();
  el = document.createElement('div');
  el.innerHTML = '<span class="label">row</span><input type="checkbox" /><a href="#x">link</a>';
  document.body.appendChild(el);
  pressed = 0;
  action = longpress(el, { enabled: true, onpress: () => pressed++ });
});
afterEach(() => {
  action.destroy();
  el.remove();
  vi.useRealTimers();
});

describe('press and hold', () => {
  it('fires once the finger has stayed down long enough', () => {
    pointer('pointerdown');
    vi.advanceTimersByTime(HOLD_MS - 1);
    expect(pressed).toBe(0);
    vi.advanceTimersByTime(2);
    expect(pressed).toBe(1);
  });

  it('is only a tap when let go early', () => {
    pointer('pointerdown');
    vi.advanceTimersByTime(HOLD_MS - 100);
    pointer('pointerup');
    vi.advanceTimersByTime(1000);
    expect(pressed).toBe(0);
  });

  it('is cancelled by moving, which is a scroll or a drag', () => {
    pointer('pointerdown', { x: 10, y: 10 });
    pointer('pointermove', { x: 12, y: 13 }); // a wobble is fine
    vi.advanceTimersByTime(HOLD_MS + 1);
    expect(pressed).toBe(1);
    pressed = 0;
    pointer('pointerdown', { x: 10, y: 10 });
    pointer('pointermove', { x: 10, y: 60 });
    vi.advanceTimersByTime(HOLD_MS + 1);
    expect(pressed).toBe(0);
  });

  it('swallows the click that follows a hold, so the row does not also open', () => {
    const clicks = vi.fn();
    el.addEventListener('click', clicks);
    pointer('pointerdown');
    vi.advanceTimersByTime(HOLD_MS + 1);
    pointer('pointerup');
    el.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true }));
    expect(clicks).not.toHaveBeenCalled();
    el.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true })); // the next tap is normal
    expect(clicks).toHaveBeenCalledTimes(1);
  });

  it('leaves the checkbox and links to their own taps', () => {
    pointer('pointerdown', { target: el.querySelector('input')! });
    pointer('pointerdown', { target: el.querySelector('a')! });
    vi.advanceTimersByTime(HOLD_MS + 1);
    expect(pressed).toBe(0);
  });

  it('ignores the right mouse button for holding, and opens on a right-click instead', () => {
    pointer('pointerdown', { kind: 'mouse', button: 2 });
    vi.advanceTimersByTime(HOLD_MS + 1);
    expect(pressed).toBe(0);
    const ev = new MouseEvent('contextmenu', { bubbles: true, cancelable: true });
    el.dispatchEvent(ev);
    expect(pressed).toBe(1);
    expect(ev.defaultPrevented).toBe(true); // the browser's own menu stays away
  });

  it('opens only once when a touch hold is followed by the browser\'s context menu event', () => {
    pointer('pointerdown');
    vi.advanceTimersByTime(HOLD_MS + 1);
    el.dispatchEvent(new MouseEvent('contextmenu', { bubbles: true, cancelable: true }));
    expect(pressed).toBe(1);
  });

  it('does nothing while disabled, and can be switched back on', () => {
    action.update({ enabled: false, onpress: () => pressed++ });
    pointer('pointerdown');
    vi.advanceTimersByTime(HOLD_MS + 1);
    el.dispatchEvent(new MouseEvent('contextmenu', { bubbles: true, cancelable: true }));
    expect(pressed).toBe(0);
    action.update({ enabled: true, onpress: () => pressed++ });
    pointer('pointerdown');
    vi.advanceTimersByTime(HOLD_MS + 1);
    expect(pressed).toBe(1);
  });
});
