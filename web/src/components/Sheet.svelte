<script lang="ts">
  import { onMount, type Snippet } from 'svelte';
  import { usingKeyboard } from '../lib/focusmode';

  // `dock`: on a wide screen the sheet sits beside the page, on the right, instead of covering it (the list stays
  // visible and usable). On a phone, or when not docked, it is the usual bottom sheet over a dimmed page.
  let { title = '', onclose, children, dock = false }: { title?: string; onclose: () => void; children: Snippet; dock?: boolean } = $props();

  const query = typeof matchMedia === 'function' ? matchMedia('(min-width: 960px)') : null;
  let wide = $state(query?.matches ?? false);
  $effect(() => {
    if (!query) return;
    const on = () => (wide = query.matches);
    query.addEventListener('change', on);
    return () => query.removeEventListener('change', on);
  });
  const docked = $derived(dock && wide);

  // Keep the page behind from scrolling while a modal sheet is open; a docked one leaves the page alone but tells
  // the layout to make room for it.
  $effect(() => {
    if (docked) {
      document.body.classList.add('docked');
      return () => document.body.classList.remove('docked');
    }
    const prev = document.body.style.overflow;
    document.body.style.overflow = 'hidden';
    return () => {
      document.body.style.overflow = prev;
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

  function key(e: KeyboardEvent): void {
    if (e.key === 'Escape') onclose();
  }
</script>

<svelte:window onkeydown={key} />

{#if !docked}<div class="sheet-backdrop" onclick={onclose} role="presentation"></div>{/if}
<div class="sheet" class:docked role="dialog" aria-modal={docked ? undefined : 'true'} aria-label={title || 'Details'}>
  <div class="sheet-grab" aria-hidden="true"></div>
  <button class="sheet-close" aria-label="Close" onclick={onclose}>✕</button>
  <div class="sheet-body">
    {@render children()}
  </div>
</div>
