<script lang="ts">
  import type { Snippet } from 'svelte';

  let {
    label,
    icon = '⋯',
    triggerClass = '',
    up = false,
    align = 'right',
    trigger,
    children,
  }: {
    label: string;
    icon?: string;
    triggerClass?: string;
    /** Open upwards: for a button at the bottom of the screen. */
    up?: boolean;
    /** Which edge of its button the menu lines up with (a button on the left of a bar wants 'left'). */
    align?: 'left' | 'right';
    /** What the button shows, when it is more than the `icon` text (an icon and a word). */
    trigger?: Snippet;
    children: Snippet<[() => void]>;
  } = $props();

  let open = $state(false);
  let root: HTMLElement | undefined = $state();

  const close = () => (open = false);

  // A long menu must never run off the screen, nor behind the add bar or the selection bar fixed at the bottom: give it
  // the room it has (below its button, or above it when it opens upwards) and let it scroll inside that (touch and
  // wheel), whatever the window or phone height.
  let maxHeight = $state<number | undefined>();
  function room(): void {
    if (!root) return;
    const r = root.getBoundingClientRect();
    if (up) {
      maxHeight = Math.max(160, Math.floor(r.top - 16));
      return;
    }
    const viewport = window.visualViewport?.height ?? window.innerHeight;
    const bar = document.querySelector<HTMLElement>('.composer, .select-bar')?.getBoundingClientRect();
    const limit = bar && bar.top > r.bottom ? bar.top : viewport; // a bar below the button is where the room ends
    maxHeight = Math.max(160, Math.floor(limit - r.bottom - 16));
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
  <button class="icon-btn {triggerClass}" aria-label={label} aria-haspopup="menu" aria-expanded={open} onclick={() => { open = !open; if (open) room(); }}>{#if trigger}{@render trigger()}{:else}{icon}{/if}</button>
  {#if open}
    <div class="menu" class:up class:left={align === 'left'} role="menu" style:max-height={maxHeight === undefined ? undefined : `${maxHeight}px`}>
      {@render children(close)}
    </div>
  {/if}
</div>
