import { afterEach, describe, expect, it, vi } from 'vitest';
import { applyTheme, getTheme, setTheme } from '../src/lib/theme';

afterEach(() => vi.unstubAllGlobals());

function dom(dark = false) {
  const attrs: Record<string, string> = {};
  const meta = { content: '', setAttribute(k: string, v: string) { if (k === 'content') this.content = v; } };
  vi.stubGlobal('document', {
    documentElement: { setAttribute: (k: string, v: string) => (attrs[k] = v), removeAttribute: (k: string) => delete attrs[k] },
    querySelector: () => meta,
  });
  vi.stubGlobal('window', { matchMedia: () => ({ matches: dark }) });
  const store = new Map<string, string>();
  vi.stubGlobal('localStorage', { getItem: (k: string) => store.get(k) ?? null, setItem: (k: string, v: string) => void store.set(k, v), removeItem: (k: string) => void store.delete(k) });
  return { attrs, meta, store };
}

describe('applying and remembering the look', () => {
  it('Light and Dark are set explicitly and colour the browser bar to match', () => {
    const d = dom();
    applyTheme('dark');
    expect(d.attrs['data-theme']).toBe('dark');
    expect(d.meta.content).toBe('#0c1018');
    applyTheme('light');
    expect(d.attrs['data-theme']).toBe('light');
    expect(d.meta.content).toBe('#f5f6f8');
  });
  it('Automatic follows the phone: no attribute, bar colour from the system setting', () => {
    let d = dom(true);
    applyTheme('auto');
    expect(d.attrs['data-theme']).toBeUndefined();
    expect(d.meta.content).toBe('#0c1018');
    d = dom(false);
    applyTheme('auto');
    expect(d.meta.content).toBe('#f5f6f8');
  });
  it('remembers a choice, and Automatic clears it', () => {
    const d = dom();
    setTheme('dark');
    expect(d.store.get('todone.theme')).toBe('dark');
    expect(getTheme()).toBe('dark');
    setTheme('auto');
    expect(d.store.has('todone.theme')).toBe(false);
    expect(getTheme()).toBe('auto');
  });
  it('still applies the look when storage is blocked', () => {
    const d = dom();
    vi.stubGlobal('localStorage', { getItem: () => { throw new Error('blocked'); }, setItem: () => { throw new Error('blocked'); }, removeItem: () => { throw new Error('blocked'); } });
    expect(() => setTheme('light')).not.toThrow();
    expect(d.attrs['data-theme']).toBe('light');
    expect(getTheme()).toBe('auto');
  });
});
