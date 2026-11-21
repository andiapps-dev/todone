import { describe, expect, it } from 'vitest';
import { GO_WINDOW_MS, isTyping, Shortcuts } from '../src/lib/shortcuts';

const el = (tagName: string, extra: object = {}) => ({ tagName, closest: () => null, ...extra }) as unknown as EventTarget;
const press = (s: Shortcuts, key: string, now = 0, o: object = {}) => s.press({ key, target: el('BODY'), ...o }, now);

describe('single-key shortcuts', () => {
  it('q adds, / searches, ? shows help', () => {
    const s = new Shortcuts();
    expect(press(s, 'q')).toEqual({ kind: 'add' });
    expect(press(s, '/')).toEqual({ kind: 'search' });
    expect(press(s, '?')).toEqual({ kind: 'help' });
  });

  it('ignores every other key', () => {
    const s = new Shortcuts();
    for (const k of ['a', 'Enter', 'Escape', 'ArrowDown', '1', ' ']) expect(press(s, k), k).toBeNull();
  });

  it('never fires while typing, in a menu or in a dialog, or with a modifier held', () => {
    const s = new Shortcuts();
    for (const t of [el('INPUT'), el('TEXTAREA'), el('SELECT'), el('DIV', { isContentEditable: true }), el('BUTTON', { closest: (sel: string) => (sel.includes('menu') ? {} : null) })]) {
      expect(s.press({ key: 'q', target: t }, 0)).toBeNull();
    }
    for (const mod of [{ ctrlKey: true }, { metaKey: true }, { altKey: true }]) expect(press(s, 'q', 0, mod)).toBeNull(); // Ctrl+Q is the browser's
  });
});

describe('go-to shortcuts', () => {
  it('g then a letter jumps to a view', () => {
    const s = new Shortcuts();
    for (const [k, hash] of [['t', '#/today'], ['u', '#/upcoming'], ['i', '#/important'], ['h', '#/']] as const) {
      expect(press(s, 'g', 100)).toBeNull();
      expect(press(s, k, 200)).toEqual({ kind: 'go', hash });
    }
  });

  it('forgets the g after a moment, and after any other key', () => {
    const s = new Shortcuts();
    press(s, 'g', 0);
    expect(press(s, 't', GO_WINDOW_MS + 1)).toBeNull(); // too late: t alone does nothing
    press(s, 'g', 0);
    press(s, 'x', 100); // some other key
    expect(press(s, 't', 200)).toBeNull();
  });

  it('g followed by an unknown letter does nothing, and typing in a field cancels it', () => {
    const s = new Shortcuts();
    press(s, 'g', 0);
    expect(press(s, 'z', 10)).toBeNull();
    press(s, 'g', 20);
    s.press({ key: 'a', target: el('INPUT') }, 30);
    expect(press(s, 't', 40)).toBeNull();
  });

  it('g g is not a jump: a second g starts waiting again', () => {
    const s = new Shortcuts();
    press(s, 'g', 0);
    expect(press(s, 'g', 10)).toBeNull();
    expect(press(s, 't', 20)).toBeNull();
  });
});

describe('knowing what is a text box', () => {
  it('is false for nothing, for a plain page, and for a target with no tag', () => {
    expect(isTyping(null)).toBe(false);
    expect(isTyping(undefined)).toBe(false);
    expect(isTyping(el('BODY'))).toBe(false);
    expect(isTyping({} as EventTarget)).toBe(false);
  });
});
