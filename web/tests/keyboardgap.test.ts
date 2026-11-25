// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { followKeyboard, keyboardGap, takesTyping } from '../src/lib/keyboardgap';

describe('how far the bottom bars are lifted for the keyboard', () => {
  it('is the keyboard\'s height while typing', () => {
    expect(keyboardGap(844, 500, 0, true)).toBe(344);
    expect(keyboardGap(844, 500, 100, true)).toBe(244); // the visible area slid down
  });

  it('is nothing when nothing is being typed into, whatever the browser says', () => {
    expect(keyboardGap(844, 500, 0, false)).toBe(0); // an iPhone still reporting a keyboard that has closed
  });

  it('never throws the bar off the screen on nonsense', () => {
    expect(keyboardGap(844, 0, 0, true)).toBe(0); // no height at all, as just after waking
    expect(keyboardGap(844, 40, 0, true)).toBe(0); // taller than any keyboard
    expect(keyboardGap(844, 844, 200, true)).toBe(0); // negative
    expect(keyboardGap(844, NaN, 0, true)).toBe(0);
  });

  it('knows what brings up a keyboard', () => {
    const el = (html: string) => {
      document.body.innerHTML = html;
      return document.body.firstElementChild;
    };
    expect(takesTyping(el('<input>'))).toBe(true);
    expect(takesTyping(el('<input type="search">'))).toBe(true);
    expect(takesTyping(el('<textarea></textarea>'))).toBe(true);
    expect(takesTyping(el('<input type="checkbox">'))).toBe(false);
    expect(takesTyping(el('<button></button>'))).toBe(false);
    expect(takesTyping(document.body)).toBe(false);
    expect(takesTyping(null)).toBe(false);
  });
});

describe('following the keyboard on a page', () => {
  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
    document.body.innerHTML = '';
  });
  const kb = () => document.documentElement.style.getPropertyValue('--kb');

  it('lifts while typing and comes back down when the focus leaves, even if the browser never says so', () => {
    vi.useFakeTimers();
    const vv = Object.assign(new EventTarget(), { height: 500, offsetTop: 0 });
    Object.defineProperty(window, 'visualViewport', { value: vv, configurable: true });
    Object.defineProperty(window, 'innerHeight', { value: 844, configurable: true });
    document.body.innerHTML = '<input>';
    const stop = followKeyboard();
    expect(kb()).toBe('0px');
    const input = document.querySelector('input')!;
    input.focus();
    expect(kb()).toBe('344px');
    input.blur(); // the keyboard closes; the viewport goes on claiming it is there
    expect(kb()).toBe('344px'); // not yet: a tap on a button in the bar lands first
    vi.advanceTimersByTime(300);
    expect(kb()).toBe('0px');
    vv.dispatchEvent(new Event('resize'));
    expect(kb()).toBe('0px');
    stop();
    expect(kb()).toBe('');
  });
});
