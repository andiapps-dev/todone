<script lang="ts">
  import type { Snippet } from 'svelte';

  let { title = '', onclose, children }: { title?: string; onclose: () => void; children: Snippet } = $props();

  // Keep the page behind from scrolling while the sheet is open.
  $effect(() => {
    const prev = document.body.style.overflow;
    document.body.style.overflow = 'hidden';
    return () => {
      document.body.style.overflow = prev;
    };
  });

  function key(e: KeyboardEvent): void {
    if (e.key === 'Escape') onclose();
  }
</script>

<svelte:window onkeydown={key} />

<div class="sheet-backdrop" onclick={onclose} role="presentation"></div>
<div class="sheet" role="dialog" aria-modal="true" aria-label={title || 'Details'}>
  <div class="sheet-grab" aria-hidden="true"></div>
  <button class="sheet-close" aria-label="Close" onclick={onclose}>✕</button>
  <div class="sheet-body">
    {@render children()}
  </div>
</div>
