// @vitest-environment jsdom
import { beforeEach, describe, expect, it } from 'vitest';
import { clockLabel, DEFAULT_MORNING, lastMorning, loadMorning } from '../src/lib/morning';

beforeEach(() => localStorage.clear());

describe('the morning time', () => {
  it('is 07:00 until a device has seen another', () => {
    expect(DEFAULT_MORNING).toBe('07:00');
    expect(lastMorning()).toBe('07:00');
  });
  it('is taken from the settings and remembered', async () => {
    expect(await loadMorning({ getSettings: async () => ({ digestTime: '08:15' }) })).toBe('08:15');
    expect(lastMorning()).toBe('08:15');
  });
  it('falls back to the remembered time when the settings cannot be reached', async () => {
    localStorage.setItem('todone.morning', '06:30');
    expect(await loadMorning({ getSettings: async () => Promise.reject(new TypeError('offline')) })).toBe('06:30');
  });
  it('falls back to 07:00 with nothing remembered and no connection', async () => {
    expect(await loadMorning({ getSettings: async () => Promise.reject(new Error('down')) })).toBe('07:00');
  });
  it('treats an empty or unreadable setting as the default, never as a bad time', async () => {
    for (const digestTime of ['', undefined, '7am', '25:99']) {
      expect(await loadMorning({ getSettings: async () => ({ digestTime }) })).toBe('07:00');
    }
  });
  it('ignores a remembered time that is not a time', () => {
    localStorage.setItem('todone.morning', 'soon');
    expect(lastMorning()).toBe('07:00');
  });
  it('is shown the way a person reads a clock', () => {
    expect(clockLabel('07:00')).toMatch(/7:00/);
    expect(clockLabel('18:30')).toMatch(/6:30|18:30/);
  });
});
