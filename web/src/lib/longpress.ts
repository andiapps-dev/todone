// Press and hold (or right-click) on something to open its quick actions. Pure pointer events, so it works for touch,
// pen and mouse. A press that moves (scrolling, dragging) or is let go early is an ordinary tap; the click that
// follows a completed hold is swallowed so the row does not also open.

export const HOLD_MS = 500;
const SLOP_PX = 10;

export interface LongPressOptions {
  enabled: boolean;
  onpress: () => void;
}

export function longpress(node: HTMLElement, initial: LongPressOptions) {
  let opts = initial;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let start: { x: number; y: number } | null = null;
  let fired = false;

  const cancel = (): void => {
    clearTimeout(timer);
    timer = undefined;
    start = null;
  };
  function down(e: PointerEvent): void {
    if (!opts.enabled || (e.pointerType === 'mouse' && e.button !== 0)) return;
    if ((e.target as HTMLElement).closest('input, a, [data-handle], .expander, .star-btn')) return; // their own taps
    fired = false;
    start = { x: e.clientX, y: e.clientY };
    timer = setTimeout(() => {
      timer = undefined;
      fired = true;
      opts.onpress();
    }, HOLD_MS);
  }
  function move(e: PointerEvent): void {
    if (start && Math.hypot(e.clientX - start.x, e.clientY - start.y) > SLOP_PX) cancel();
  }
  function click(e: MouseEvent): void {
    if (fired) {
      fired = false;
      e.preventDefault();
      e.stopPropagation();
    }
  }
  function context(e: MouseEvent): void {
    if (!opts.enabled) return;
    e.preventDefault(); // the browser's own menu would sit on top of ours (and fires on a touch hold)
    if (!fired) opts.onpress();
    fired = false;
    cancel();
  }

  node.addEventListener('pointerdown', down);
  node.addEventListener('pointermove', move);
  node.addEventListener('pointerup', cancel);
  node.addEventListener('pointercancel', cancel);
  node.addEventListener('pointerleave', cancel);
  node.addEventListener('click', click, true);
  node.addEventListener('contextmenu', context);
  return {
    update(next: LongPressOptions) {
      opts = next;
    },
    destroy() {
      cancel();
      node.removeEventListener('pointerdown', down);
      node.removeEventListener('pointermove', move);
      node.removeEventListener('pointerup', cancel);
      node.removeEventListener('pointercancel', cancel);
      node.removeEventListener('pointerleave', cancel);
      node.removeEventListener('click', click, true);
      node.removeEventListener('contextmenu', context);
    },
  };
}
