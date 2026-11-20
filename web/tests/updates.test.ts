import { describe, expect, it } from 'vitest';
import { CHECK_EVERY_MS, QUIET_WINDOW_MS, shouldCheck, updateAction } from '../src/lib/updates';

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
