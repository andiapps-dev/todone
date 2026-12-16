<script lang="ts" module>
  let locks = 0;
  let before = '';
  /** The modal sheets that are open, the one on top last: only that one holds the keyboard. */
  const open: HTMLElement[] = [];
</script>

<script lang="ts">
  import { onMount, type Snippet } from 'svelte';
  import { usingKeyboard } from '../lib/focusmode';
  import { WIDE_QUERY } from '../lib/wide';

  // `dock`: on a wide screen the sheet sits beside the page, on the right, instead of covering it (the list stays
  // visible and usable). On a phone, or when not docked, it is the usual bottom sheet over a dimmed page.
  // `at`: the thing this was opened from. On a wide screen the sheet then sits beside it, as a menu.
  // `roomy`: what is in it needs more width than a menu does (choosing where to move something).
  // `popup`: a small card in the middle of the screen (beside `at` on a wide one), over whatever else is open.
  let { title = '', onclose, children, dock = false, at, roomy = false, popup = false }: { title?: string; onclose: () => void; children: Snippet; dock?: boolean; at?: DOMRect; roomy?: boolean; popup?: boolean } = $props();

  const query = typeof matchMedia === 'function' ? matchMedia(WIDE_QUERY) : null;
  let wide = $state(query?.matches ?? false);
  $effect(() => {
    if (!query) return;
    const on = () => (wide = query.matches);
    query.addEventListener('change', on);
    return () => query.removeEventListener('change', on);
  });
  const docked = $derived(dock && wide);
  const popover = $derived(!!at && wide);
  let box: HTMLElement | undefined = $state();
  let place = $state({ top: 8, left: 8 });
  $effect(() => {
    if (!popover || !box || !at) return;
    const settle = (): void => {
      const w = box!.offsetWidth;
      const h = box!.offsetHeight;
      const top = popup ? at.bottom + 6 : at.top;
      const left = popup ? at.left : at.right - w - 40;
      place = { top: Math.max(8, Math.min(top, window.innerHeight - h - 8)), left: Math.max(8, Math.min(left, window.innerWidth - w - 8)) };
    };
    settle();
    if (typeof ResizeObserver !== 'function') return;
    const watch = new ResizeObserver(settle); // choosing "Move…" makes it taller
    watch.observe(box);
    return () => watch.disconnect();
  });

  // Keep the page behind from scrolling while a modal sheet is open; a docked one leaves the page alone but tells
  // the layout to make room for it.
  $effect(() => {
    if (docked) {
      document.body.classList.add('docked');
      return () => document.body.classList.remove('docked');
    }
    // Sheets can stack (details, then its actions) and close together; each one saving and restoring the previous
    // value left the page locked when the last one restored "hidden". So the first lock remembers the value and the
    // last one out puts it back.
    if (locks++ === 0) before = document.body.style.overflow;
    document.body.style.overflow = 'hidden';
    return () => {
      if (--locks === 0) document.body.style.overflow = before;
    };
  });

  // A person on the keyboard gets the focus back where they were when the sheet closes (the row, or the button that
  // opened it), instead of it falling to the top of the page.
  onMount(() => {
    const opener = document.activeElement as HTMLElement | null;
    return () => {
      if (usingKeyboard() && opener && opener !== document.body && opener.isConnected) opener.focus({ preventScroll: true });
    };
  });

  $effect(() => {
    if (docked || !box) return;
    const mine = box;
    open.push(mine);
    return () => void open.splice(open.indexOf(mine), 1);
  });

  // Tab goes round inside a modal sheet instead of wandering off to the page behind it.
  function trap(e: KeyboardEvent): void {
    if (docked || !box || open.at(-1) !== box) return;
    const stops = [...box.querySelectorAll<HTMLElement>('a[href], button, input, select, textarea, [tabindex]')].filter(
      (el) => !el.matches(':disabled') && el.tabIndex >= 0 && !el.closest('[hidden]'),
    );
    if (stops.length === 0) return;
    const first = stops[0];
    const last = stops[stops.length - 1];
    const at = document.activeElement as HTMLElement | null;
    const outside = !at || !box.contains(at);
    if (e.shiftKey ? outside || at === first : outside || at === last) {
      e.preventDefault();
      (e.shiftKey ? last : first).focus();
    }
  }

  // With a popup up, Escape closes only the popup. It takes the key on the way down, so nothing underneath sees it:
  // asking "is something on top of me?" afterwards fails in a real browser, where the popup can be gone by then.
  function popupEscape(e: KeyboardEvent): void {
    if (!popup || e.key !== 'Escape' || open.at(-1) !== box) return;
    e.preventDefault();
    e.stopPropagation();
    onclose();
  }

  function key(e: KeyboardEvent): void {
    if (e.key === 'Escape') {
      if (!popup) onclose();
    } else if (e.key === 'Tab') trap(e);
  }
</script>

<svelte:window onkeydown={key} onkeydowncapture={popupEscape} />

{#if !docked}<div class="sheet-backdrop" class:clear={popover} class:over={popup} onclick={onclose} role="presentation"></div>{/if}
<div bind:this={box} class="sheet" class:docked class:popover class:roomy class:popup style:top={popover ? `${place.top}px` : undefined} style:left={popover ? `${place.left}px` : undefined} role="dialog" aria-modal={docked ? undefined : 'true'} aria-label={title || 'Details'}>
  <div class="sheet-grab" aria-hidden="true"></div>
  <button class="sheet-close" aria-label="Close" onclick={onclose}>✕</button>
  <div class="sheet-body">
    {@render children()}
  </div>
</div>
