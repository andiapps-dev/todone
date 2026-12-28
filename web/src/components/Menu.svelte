<script lang="ts" module>
  /** A menu with more than one page: which one is showing ('' is the first), and how to get to and from another. */
  export interface MenuNav {
    page: string;
    go: (page: string) => void;
    back: () => void;
  }
</script>

<script lang="ts">
  import { tick, type Snippet } from 'svelte';
  import { usingKeyboard } from '../lib/focusmode';

  let {
    label,
    icon = '⋯',
    triggerClass = '',
    up = false,
    align = 'right',
    sheet = false,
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
    /** On a narrow screen, open as a sheet from the bottom instead of dropping down from the button. */
    sheet?: boolean;
    /** What the button shows, when it is more than the `icon` text (an icon and a word). */
    trigger?: Snippet;
    children: Snippet<[() => void, MenuNav]>;
  } = $props();

  let open = $state(false);
  let root: HTMLElement | undefined = $state();

  const close = () => (open = false);

  // The pages gone into, the last one showing. Another page starts at its top; a person on the keyboard starts on it.
  let path = $state<string[]>([]);
  let box: HTMLElement | undefined = $state();
  function turned(focus: string): void {
    void tick().then(() => {
      if (!box) return;
      box.scrollTop = 0;
      if (usingKeyboard()) box.querySelector<HTMLElement>(focus)?.focus();
    });
  }
  const nav = $derived<MenuNav>({
    page: path.at(-1) ?? '',
    go: (page) => {
      path = [...path, page];
      turned('[role^="menuitem"]');
    },
    back: () => {
      const from = path.at(-1);
      path = path.slice(0, -1);
      turned(`[data-page="${from}"]`);
    },
  });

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
    // Not contains(target): turning the page removes the item that was clicked before this hears of the click.
    if (open && root && !e.composedPath().includes(root)) open = false;
  }
  function key(e: KeyboardEvent): void {
    if (e.key !== 'Escape' || !open) return;
    if (path.length > 0) nav.back();
    else open = false;
  }
</script>

<svelte:window onclick={outside} onkeydown={key} />

<div class="menu-root" bind:this={root}>
  <button class="icon-btn {triggerClass}" aria-label={label} aria-haspopup="menu" aria-expanded={open} onclick={() => { open = !open; path = []; if (open) room(); }}>{#if trigger}{@render trigger()}{:else}{icon}{/if}</button>
  {#if open}
    {#if sheet}<div class="menu-backdrop" role="presentation" onclick={close}></div>{/if}
    <div bind:this={box} class="menu" class:as-sheet={sheet} class:up class:left={align === 'left'} role="menu" style:max-height={maxHeight === undefined ? undefined : `${maxHeight}px`}>
      {@render children(close, nav)}
    </div>
  {/if}
</div>
