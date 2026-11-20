// Drag-to-reorder for a list. Pointer events, so it works with mouse, touch and
// pen. Only a drag started on a [data-handle] moves a row (so scrolling and
// tapping elsewhere stay normal). The dragged row follows the pointer, the rows
// it passes slide aside, and on release `onDrop(id, index)` is called with the
// index among the siblings *excluding* the dragged one.

export interface DragSortOptions {
  enabled: boolean;
  onDrop: (id: string, index: number) => void;
}

interface Drag {
  el: HTMLElement;
  id: string;
  startY: number;
  items: HTMLElement[];
  rects: DOMRect[];
  from: number;
  target: number;
}

export function dragSort(node: HTMLElement, initial: DragSortOptions) {
  let opts = initial;
  let drag: Drag | null = null;

  function down(e: PointerEvent): void {
    if (!opts.enabled || (e.pointerType === 'mouse' && e.button !== 0)) return;
    const handle = (e.target as HTMLElement).closest('[data-handle]');
    const el = handle?.closest<HTMLElement>('[data-id]');
    if (!handle || !el || el.parentElement !== node) return;
    e.preventDefault();
    const items = [...node.children].filter((c): c is HTMLElement => c instanceof HTMLElement && !!c.dataset.id);
    const from = items.indexOf(el);
    drag = { el, id: el.dataset.id!, startY: e.clientY, items, rects: items.map((i) => i.getBoundingClientRect()), from, target: from };
    el.classList.add('dragging');
    window.addEventListener('pointermove', move);
    window.addEventListener('pointerup', up);
    window.addEventListener('pointercancel', cancel);
  }

  function move(e: PointerEvent): void {
    if (!drag) return;
    const dy = e.clientY - drag.startY;
    drag.el.style.transform = `translateY(${dy}px)`;
    const r = drag.rects[drag.from];
    const center = r.top + r.height / 2 + dy;
    // Where the dragged row would land: how many other rows' midpoints are above it.
    const target = drag.items.filter((_, i) => i !== drag!.from && drag!.rects[i].top + drag!.rects[i].height / 2 < center).length;
    drag.target = target;
    const h = r.height;
    drag.items.forEach((it, i) => {
      if (i === drag!.from) return;
      let shift = 0;
      if (target > drag!.from && i > drag!.from && i <= target) shift = -h;
      if (target < drag!.from && i >= target && i < drag!.from) shift = h;
      it.style.transform = shift ? `translateY(${shift}px)` : '';
    });
  }

  function end(): Drag | null {
    const d = drag;
    drag = null;
    window.removeEventListener('pointermove', move);
    window.removeEventListener('pointerup', up);
    window.removeEventListener('pointercancel', cancel);
    if (d) {
      d.el.classList.remove('dragging');
      for (const it of d.items) it.style.transform = '';
    }
    return d;
  }

  function up(): void {
    const d = end();
    if (d && d.target !== d.from) opts.onDrop(d.id, d.target);
  }

  function cancel(): void {
    end();
  }

  node.addEventListener('pointerdown', down);
  return {
    update(next: DragSortOptions) {
      opts = next;
    },
    destroy() {
      node.removeEventListener('pointerdown', down);
      end();
    },
  };
}
