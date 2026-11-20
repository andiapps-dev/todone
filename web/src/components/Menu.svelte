<script lang="ts">
  import type { Snippet } from 'svelte';

  let { label, icon = '⋯', triggerClass = '', children }: { label: string; icon?: string; triggerClass?: string; children: Snippet<[() => void]> } = $props();

  let open = $state(false);
  let root: HTMLElement | undefined = $state();

  const close = () => (open = false);

  function outside(e: MouseEvent): void {
    if (open && root && !root.contains(e.target as Node)) open = false;
  }
  function key(e: KeyboardEvent): void {
    if (e.key === 'Escape') open = false;
  }
</script>

<svelte:window onclick={outside} onkeydown={key} />

<div class="menu-root" bind:this={root}>
  <button class="icon-btn {triggerClass}" aria-label={label} aria-haspopup="menu" aria-expanded={open} onclick={() => (open = !open)}>{icon}</button>
  {#if open}
    <div class="menu" role="menu">
      {@render children(close)}
    </div>
  {/if}
</div>
