// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { dragSort } from '../src/lib/dragsort';

// Four rows of height 40 stacked from y=0: row i spans [40i, 40i+40).
function setup(enabled = true) {
  document.body.innerHTML = '<ul id="list"></ul>';
  const list = document.getElementById('list') as HTMLElement;
  const rows: HTMLElement[] = ['a', 'b', 'c', 'd'].map((id, i) => {
    const li = document.createElement('li');
    li.dataset.id = id;
    li.innerHTML = `<span data-handle>${id}</span><span class="body">${id}</span>`;
    li.getBoundingClientRect = () => ({ top: i * 40, height: 40, bottom: i * 40 + 40, left: 0, right: 100, width: 100, x: 0, y: i * 40, toJSON() {} }) as DOMRect;
    list.appendChild(li);
    return li;
  });
  const drops: [string, number][] = [];
  const action = dragSort(list, { enabled, onDrop: (id, i) => drops.push([id, i]) });
  return { list, rows, drops, action };
}

const ptr = (type: string, o: { y?: number; target?: EventTarget; pointerType?: string; button?: number } = {}) => {
  const e = new MouseEvent(type, { bubbles: true, cancelable: true, clientY: o.y ?? 0, button: o.button ?? 0 });
  Object.defineProperty(e, 'pointerType', { value: o.pointerType ?? 'touch' });
  return e;
};
const press = (el: Element, y: number, o: { pointerType?: string; button?: number } = {}) => el.dispatchEvent(ptr('pointerdown', { y, ...o }));
const handleOf = (row: HTMLElement) => row.querySelector('[data-handle]') as HTMLElement;
const move = (y: number) => window.dispatchEvent(ptr('pointermove', { y }));
const release = () => window.dispatchEvent(ptr('pointerup'));

let live: { destroy(): void } | null = null;
beforeEach(() => void (live = null));
afterEach(() => live?.destroy());

describe('dragging a row to reorder', () => {
  it('moving the first row below the third drops it at index 2 among the others', () => {
    const s = setup();
    live = s.action;
    press(handleOf(s.rows[0]), 20);
    expect(s.rows[0].classList.contains('dragging')).toBe(true);
    move(110); // its centre is now at 20+90 = 110: below b (60) and c (100), above d (140)
    release();
    expect(s.drops).toEqual([['a', 2]]);
    expect(s.rows[0].classList.contains('dragging')).toBe(false);
    for (const r of s.rows) expect(r.style.transform).toBe(''); // everything slides back
  });
  it('moving the last row to the top drops it at index 0', () => {
    const s = setup();
    live = s.action;
    press(handleOf(s.rows[3]), 140);
    move(-10);
    release();
    expect(s.drops).toEqual([['d', 0]]);
  });
  it('slides the rows it passes aside while dragging', () => {
    const s = setup();
    live = s.action;
    press(handleOf(s.rows[0]), 20);
    move(110);
    expect(s.rows[0].style.transform).toBe('translateY(90px)'); // the dragged row follows the pointer
    expect(s.rows[1].style.transform).toBe('translateY(-40px)');
    expect(s.rows[2].style.transform).toBe('translateY(-40px)');
    expect(s.rows[3].style.transform).toBe('');
    move(-100);
    expect(s.rows[1].style.transform).toBe('');
  });
  it('slides rows down when dragging upwards past them', () => {
    const s = setup();
    live = s.action;
    press(handleOf(s.rows[3]), 140);
    move(50); // centre = 140-90 = 50: above b's midpoint (60) and c's (100), below a's (20)
    expect(s.rows[1].style.transform).toBe('translateY(40px)');
    expect(s.rows[2].style.transform).toBe('translateY(40px)');
    expect(s.rows[0].style.transform).toBe('');
  });
  it('a drag that ends where it began changes nothing', () => {
    const s = setup();
    live = s.action;
    press(handleOf(s.rows[1]), 60);
    move(62);
    release();
    expect(s.drops).toEqual([]);
  });
  it('cancelling (the system took the pointer) drops nothing and tidies up', () => {
    const s = setup();
    live = s.action;
    press(handleOf(s.rows[0]), 20);
    move(110);
    window.dispatchEvent(ptr('pointercancel'));
    release(); // a stray release after a cancel must do nothing
    expect(s.drops).toEqual([]);
    expect(s.rows[0].classList.contains('dragging')).toBe(false);
  });
  it('moves with no drag in progress are ignored', () => {
    const s = setup();
    live = s.action;
    expect(() => move(50)).not.toThrow();
    expect(s.rows[0].style.transform).toBe('');
  });
});

describe('what does not start a drag', () => {
  it('pressing anywhere but the handle (so scrolling and tapping stay normal)', () => {
    const s = setup();
    live = s.action;
    press(s.rows[0].querySelector('.body')!, 20);
    expect(s.rows[0].classList.contains('dragging')).toBe(false);
  });
  it('a right mouse button, but a touch or a left click does', () => {
    const s = setup();
    live = s.action;
    press(handleOf(s.rows[0]), 20, { pointerType: 'mouse', button: 2 });
    expect(s.rows[0].classList.contains('dragging')).toBe(false);
    press(handleOf(s.rows[0]), 20, { pointerType: 'mouse', button: 0 });
    expect(s.rows[0].classList.contains('dragging')).toBe(true);
  });
  it('a handle that is not inside a direct child row of the list', () => {
    const s = setup();
    live = s.action;
    const nested = document.createElement('div');
    nested.dataset.id = 'x';
    nested.innerHTML = '<span data-handle>x</span>';
    s.rows[0].appendChild(nested); // its row's parent is a row, not the list
    press(nested.querySelector('[data-handle]')!, 0);
    expect(nested.classList.contains('dragging')).toBe(false);
  });
  it('anything while reordering is switched off, until it is switched on', () => {
    const s = setup(false);
    live = s.action;
    press(handleOf(s.rows[0]), 20);
    expect(s.rows[0].classList.contains('dragging')).toBe(false);
    s.action.update({ enabled: true, onDrop: (id, i) => s.drops.push([id, i]) });
    press(handleOf(s.rows[0]), 20);
    expect(s.rows[0].classList.contains('dragging')).toBe(true);
  });
  it('destroying the action ends a drag in flight and stops listening', () => {
    const s = setup();
    press(handleOf(s.rows[0]), 20);
    s.action.destroy();
    expect(s.rows[0].classList.contains('dragging')).toBe(false);
    press(handleOf(s.rows[0]), 20);
    expect(s.rows[0].classList.contains('dragging')).toBe(false);
    vi.restoreAllMocks();
  });
});
