// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { CHECK_EVERY_MS, QUIET_WINDOW_MS, RELOAD_NOTICE_MS, hasUnsentText, reloadSoon, shouldCheck, updateAction } from '../src/lib/updates';

describe('looking for a new version', () => {
  it('always looks the first time, then not more often than the gap', () => {
    expect(shouldCheck(1000, null)).toBe(true);
    expect(shouldCheck(1000 + CHECK_EVERY_MS - 1, 1000)).toBe(false);
    expect(shouldCheck(1000 + CHECK_EVERY_MS, 1000)).toBe(true);
  });
});

describe('what to do when one arrives', () => {
  const base = { hidden: false, sinceLoadMs: 60_000, pending: 0, typing: false };

  it('reloads at once when nobody is looking', () => {
    expect(updateAction({ ...base, hidden: true, pending: 3, typing: true })).toBe('reload');
  });

  it('reloads quietly when it arrives just after launch and nothing is in progress', () => {
    expect(updateAction({ ...base, sinceLoadMs: QUIET_WINDOW_MS })).toBe('reload');
    expect(updateAction({ ...base, sinceLoadMs: 2000 })).toBe('reload');
  });

  it('does not interrupt: edits waiting to send, typing, or well into a session get a banner', () => {
    expect(updateAction({ ...base, sinceLoadMs: 2000, pending: 1 })).toBe('banner');
    expect(updateAction({ ...base, sinceLoadMs: 2000, typing: true })).toBe('banner');
    expect(updateAction({ ...base, sinceLoadMs: QUIET_WINDOW_MS + 1 })).toBe('banner');
  });
});

describe('reloading after the notice, without being asked', () => {
  afterEach(() => vi.useRealTimers());

  it('reloads by itself once the notice has been up for a moment, and not before', () => {
    vi.useFakeTimers();
    const reload = vi.fn();
    reloadSoon(reload, () => false, () => {});
    vi.advanceTimersByTime(RELOAD_NOTICE_MS - 1);
    expect(reload).not.toHaveBeenCalled();
    vi.advanceTimersByTime(1);
    expect(reload).toHaveBeenCalledTimes(1);
  });

  it('holds while words are typed and not sent, says so, and reloads once they are gone', () => {
    vi.useFakeTimers();
    const reload = vi.fn();
    const holds: boolean[] = [];
    let typing = true;
    reloadSoon(reload, () => typing, (h) => holds.push(h));
    vi.advanceTimersByTime(RELOAD_NOTICE_MS + 5000);
    expect(reload).not.toHaveBeenCalled();
    expect(holds.at(-1)).toBe(true);
    typing = false;
    vi.advanceTimersByTime(1000);
    expect(reload).toHaveBeenCalledTimes(1);
    expect(holds.at(-1)).toBe(false);
  });

  it('can be cancelled', () => {
    vi.useFakeTimers();
    const reload = vi.fn();
    reloadSoon(reload, () => false, () => {})();
    vi.advanceTimersByTime(RELOAD_NOTICE_MS * 2);
    expect(reload).not.toHaveBeenCalled();
  });

  it('only a box with something typed in it counts as unsent words', () => {
    const box = document.createElement('input');
    expect(hasUnsentText(box)).toBe(false);
    box.value = '  ';
    expect(hasUnsentText(box)).toBe(false);
    box.value = 'Buy milk';
    expect(hasUnsentText(box)).toBe(true);
    const area = document.createElement('textarea');
    area.value = 'a note';
    expect(hasUnsentText(area)).toBe(true);
    expect(hasUnsentText(document.createElement('button'))).toBe(false);
    expect(hasUnsentText(null)).toBe(false);
  });
});
