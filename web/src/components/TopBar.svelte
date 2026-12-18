<script lang="ts">
  import type { Snippet } from 'svelte';
  import Bell from './Bell.svelte';
  import Icon from './Icon.svelte';
  import SearchButton from './SearchButton.svelte';
  import SyncStatus from './SyncStatus.svelte';
  import { app } from '../app.svelte';

  // `stacked`: on a phone the title gets its own line under the buttons, for a name the person chose and may be long.
  // Every screen has the same buttons in the same order: home, search, reminders, the sync dot, then its own. A screen
  // does not offer itself. `brand` (the lists) arranges its own; `plain` (saving something shared) keeps out of the way.
  let { title = '', back, brand = false, plain = false, searchList, icon = '', stacked = false, sub = false, actions }: { title?: string; back?: string; brand?: boolean; plain?: boolean; searchList?: string; icon?: string; stacked?: boolean; sub?: boolean; actions?: Snippet } = $props();
</script>

<header class="topbar" class:stacked class:sub>
  {#if back}<a class="icon-btn back-btn" href={back} aria-label="Back">‹</a>{/if}
  {#if brand}
    <a class="brand" href="#/" aria-label="ToDone: all lists">To<span>Done</span></a>
  {:else}
    <h1 class="bar-title" class:long={title.length > 16}>{#if icon}<span class="bar-icon" aria-hidden="true">{icon}</span>{/if}{title}</h1>
  {/if}
  <div class="bar-actions">
    <!-- On every screen but the lists themselves: ‹ goes back one step, this goes all the way. -->
    {#if !brand}<a class="icon-btn home-btn" href="#/" aria-label="All lists" title="All lists"><Icon name="home" size={22} /></a>{/if}
    {#if !brand}
      {#if !plain && app.route.name !== 'search'}<SearchButton listId={searchList} />{/if}
      {#if !plain && app.route.name !== 'reminders'}<Bell />{/if}
      <SyncStatus />
    {/if}
    {#if actions}{@render actions()}{/if}
  </div>
</header>
