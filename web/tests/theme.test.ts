import { describe, expect, it } from 'vitest';
import { getTheme, normalizeTheme } from '../src/lib/theme';

describe('theme choice', () => {
  it('only Light and Dark are explicit; anything else is Auto', () => {
    expect(normalizeTheme('light')).toBe('light');
    expect(normalizeTheme('dark')).toBe('dark');
    for (const v of ['auto', '', null, undefined, 'blue', 'DARK', 1, {}]) expect(normalizeTheme(v)).toBe('auto');
  });
  it('falls back to Auto when storage is unavailable', () => {
    expect(getTheme()).toBe('auto'); // no localStorage in this environment: must not throw
  });
});
