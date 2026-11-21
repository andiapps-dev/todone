<script lang="ts">
  import type { Snippet } from 'svelte';

  let { label, icon = '⋯', triggerClass = '', children }: { label: string; icon?: string; triggerClass?: string; children: Snippet<[() => void]> } = $props();

  let open = $state(false);
  let root: HTMLElement | undefined = $state();

  const close = () => (open = false);

  // A long menu must never run off the bottom of the screen: give it the room left below its button and let it
  // scroll inside that (touch and wheel), whatever the window or phone height.
  let maxHeight = $state<number | undefined>();
  function room(): void {
    if (!root) return;
    const below = (window.visualViewport?.height ?? window.innerHeight) - root.getBoundingClientRect().bottom;
    maxHeight = Math.max(160, Math.floor(below - 16));
  }
  $effect(() => {
    if (!open) return;
    room();
    window.addEventListener('resize', room);
    return () => window.removeEventListener('resize', room);
  });

  function outside(e: MouseEvent): void {
    if (open && root && !root.contains(e.target as Node)) open = false;
  }
  function key(e: KeyboardEvent): void {
    if (e.key === 'Escape') open = false;
  }
</script>

<svelte:window onclick={outside} onkeydown={key} />

<div class="menu-root" bind:this={root}>
  <button class="icon-btn {triggerClass}" aria-label={label} aria-haspopup="menu" aria-expanded={open} onclick={() => { open = !open; if (open) room(); }}>{icon}</button>
  {#if open}
    <div class="menu" role="menu" style:max-height={maxHeight === undefined ? undefined : `${maxHeight}px`}>
      {@render children(close)}
    </div>
  {/if}
</div>
