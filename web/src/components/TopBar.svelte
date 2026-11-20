<script lang="ts">
  import type { Snippet } from 'svelte';

  let { title = '', back, brand = false, actions }: { title?: string; back?: string; brand?: boolean; actions?: Snippet } = $props();
</script>

<header class="topbar">
  {#if back}<a class="icon-btn back-btn" href={back} aria-label="Back">‹</a>{/if}
  {#if brand}
    <a class="brand" href="#/" aria-label="All lists">To<span>Done</span></a>
  {:else}
    <h1 class="bar-title">{title}</h1>
  {/if}
  <div class="bar-actions">{#if actions}{@render actions()}{/if}</div>
</header>
