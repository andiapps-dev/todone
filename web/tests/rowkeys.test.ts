// @vitest-environment jsdom
import { afterEach, describe, expect, it } from 'vitest';
import { setUsingKeyboard, trackInput, usingKeyboard } from '../src/lib/focusmode';
import { isTextEntry, ROW_SHORTCUTS, rowKeyAction } from '../src/lib/rowkeys';

const press = (key: string, o: Partial<{ shiftKey: boolean; ctrlKey: boolean; metaKey: boolean; altKey: boolean; target: EventTarget }> = {}) => rowKeyAction({ key, ...o });
const el = (html: string): HTMLElement => {
  const d = document.createElement('div');
  d.innerHTML = html;
  return d.firstElementChild as HTMLElement;
};

describe('what the keys mean on a task row', () => {
  it('moves between tasks with the arrows or j and k, and to the ends with Home and End', () => {
    expect(press('ArrowDown')).toEqual({ kind: 'move', to: 'next' });
    expect(press('j')).toEqual({ kind: 'move', to: 'next' });
    expect(press('ArrowUp')).toEqual({ kind: 'move', to: 'prev' });
    expect(press('k')).toEqual({ kind: 'move', to: 'prev' });
    expect(press('Home')).toEqual({ kind: 'move', to: 'first' });
    expect(press('End')).toEqual({ kind: 'move', to: 'last' });
  });

  it('goes into a task with →, and up a level with ← or Backspace', () => {
    expect(press('ArrowRight')).toEqual({ kind: 'into' });
    expect(press('ArrowLeft')).toEqual({ kind: 'up' });
    expect(press('Backspace')).toEqual({ kind: 'up' });
  });

  it('acts on the task with single letters, and Delete', () => {
    expect(press('x')).toEqual({ kind: 'tick' });
    expect(press('s')).toEqual({ kind: 'star' });
    expect(press('e')).toEqual({ kind: 'details' });
    expect(press('m')).toEqual({ kind: 'menu' });
    expect(press('Delete')).toEqual({ kind: 'delete' });
  });

  it('reorders with Shift and the up and down arrows, and with no other Shift key', () => {
    expect(press('ArrowUp', { shiftKey: true })).toEqual({ kind: 'reorder', by: -1 });
    expect(press('ArrowDown', { shiftKey: true })).toEqual({ kind: 'reorder', by: 1 });
    for (const k of ['j', 'J', 'x', 'X', '?', 'ArrowLeft', 'ArrowRight', 'Delete', 'Home']) expect(press(k, { shiftKey: true }), k).toBeNull();
  });

  it('leaves the browser\'s own shortcuts alone: nothing with Ctrl, Cmd or Alt', () => {
    for (const k of ['j', 'k', 'x', 's', 'e', 'm', 'ArrowDown', 'ArrowLeft', 'Delete', 'Backspace']) {
      for (const mod of ['ctrlKey', 'metaKey', 'altKey'] as const) expect(press(k, { [mod]: true }), `${mod}+${k}`).toBeNull();
    }
  });

  it('means nothing for the keys it does not use', () => {
    for (const k of ['a', 'q', 'g', '/', '?', 'Enter', 'Tab', 'Escape', ' ', '1', 'F5', 'PageDown']) expect(press(k), k).toBeNull();
  });
});

describe('where typing is typing', () => {
  it('leaves letters alone in a text box, a text area, a menu of choices and editable text', () => {
    for (const html of ['<input type="text">', '<input>', '<input type="search">', '<input type="time">', '<textarea></textarea>', '<select></select>', '<div contenteditable="true"></div>']) {
      const t = el(html);
      if (html.includes('contenteditable')) Object.defineProperty(t, 'isContentEditable', { value: true });
      expect(isTextEntry(t), html).toBe(true);
      expect(press('x', { target: t }), html).toBeNull();
      expect(press('ArrowDown', { target: t }), html).toBeNull();
    }
  });

  it('still works on a checkbox, a button or a link, which are not typed into', () => {
    for (const html of ['<input type="checkbox">', '<input type="radio">', '<button></button>', '<a href="#/"></a>', '<input type="button">']) {
      const t = el(html);
      expect(isTextEntry(t), html).toBe(false);
      expect(press('x', { target: t }), html).toEqual({ kind: 'tick' });
    }
  });

  it('copes with a target that is missing or is not an element', () => {
    expect(isTextEntry(null)).toBe(false);
    expect(isTextEntry(undefined)).toBe(false);
    expect(isTextEntry(window)).toBe(false);
    expect(press('x', { target: window })).toEqual({ kind: 'tick' });
  });
});

describe('the help sheet lists what the keys do', () => {
  it('has an entry for every action, each in plain words', () => {
    const text = ROW_SHORTCUTS.map((s) => `${s.keys} ${s.what}`).join('\n').toLowerCase();
    for (const word of ['move between', 'into', 'up a level', 'tick', 'star', 'details', 'menu', 'delete', 'move the task']) expect(text, word).toContain(word);
    expect(new Set(ROW_SHORTCUTS.map((s) => s.keys)).size).toBe(ROW_SHORTCUTS.length);
  });
});

describe('knowing when the keyboard is in use', () => {
  let stop: () => void = () => {};
  afterEach(() => {
    stop();
    setUsingKeyboard(false);
  });

  it('is on after a key and off after a tap or a click, and ignores a bare modifier', () => {
    stop = trackInput(window);
    expect(usingKeyboard()).toBe(false);
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Shift' }));
    expect(usingKeyboard()).toBe(false); // holding Shift alone is not using the keyboard
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowDown' }));
    expect(usingKeyboard()).toBe(true);
    window.dispatchEvent(new Event('pointerdown'));
    expect(usingKeyboard()).toBe(false);
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Tab' }));
    expect(usingKeyboard()).toBe(true);
    window.dispatchEvent(new Event('mousedown'));
    expect(usingKeyboard()).toBe(false);
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'j' }));
    window.dispatchEvent(new Event('touchstart'));
    expect(usingKeyboard()).toBe(false);
  });

  it('stops listening when told to', () => {
    stop = trackInput(window);
    stop();
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'a' }));
    expect(usingKeyboard()).toBe(false);
  });
});
