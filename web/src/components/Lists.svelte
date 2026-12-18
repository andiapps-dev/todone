<script lang="ts">
  import { tick } from 'svelte';
  import { app } from '../app.svelte';
  import AccountMenu from './AccountMenu.svelte';
  import Bell from './Bell.svelte';
  import Composer from './Composer.svelte';
  import { isTextEntry } from '../lib/rowkeys';
  import Icon from './Icon.svelte';
  import InstallBanner from './InstallBanner.svelte';
  import SearchButton from './SearchButton.svelte';
  import SyncStatus from './SyncStatus.svelte';
  import TopBar from './TopBar.svelte';
  import { loadFolded, saveFolded } from '../lib/folds';
  import { inboxId } from '../lib/inbox';
  import { isFinished, reviewItems, smartCounts } from '../lib/views';

  const all = $derived.by(() => {
    app.version;
    const e = app.engine!;
    const today = app.today();
    return e.listIds().map((id) => {
      const stats = e.stats(id, today);
      const info = e.listInfo(id);
      const prefs = e.prefs(id);
      return {
        id,
        prefs,
        name: e.listName(id),
        role: e.role(id),
        owner: info?.owner,
        shared: (info?.members.length ?? 0) > 0 || e.role(id) !== 'owner',
        stats,
        complete: isFinished(stats),
      };
    });
  });
  // The two smart lists, counted from local data so they are right offline.
  const counts = $derived.by(() => {
    app.version;
    app.nowMs;
    const every = app.engine!.searchIndex();
    const review = reviewItems(every);
    return { ...smartCounts(every, app.justMe, app.today()), review: review.length, reviewList: review[0]?.listId ?? '' };
  });

  // The tasks this person keeps as shortcuts.
  const shortcuts = $derived.by(() => {
    app.version;
    return app.engine!.pinnedTasks();
  });

  // Archived wins over everything; then finished lists; pinned ones float to the top.
  // The Inbox sits with Today, Upcoming and Important, so it is not repeated among the lists.
  const inbox = $derived.by(() => {
    app.version;
    const id = inboxId(app.engine!);
    return id ? (all.find((l) => l.id === id) ?? null) : null;
  });
  const rest = $derived(all.filter((l) => l.id !== inbox?.id));
  const archived = $derived(rest.filter((l) => l.prefs.archived));
  const live = $derived(rest.filter((l) => !l.prefs.archived));
  const pinned = $derived(live.filter((l) => l.prefs.pinned && !l.complete));
  const active = $derived(live.filter((l) => !l.prefs.pinned && !l.complete));
  const completed = $derived(live.filter((l) => l.complete));

  // Shortcuts and Lists start open and stay as they were left on this device.
  let shortcutsFolded = $state(loadFolded('home.shortcuts'));
  let listsFolded = $state(loadFolded('home.lists'));
  function foldShortcuts(): void {
    shortcutsFolded = !shortcutsFolded;
    saveFolded('home.shortcuts', shortcutsFolded);
  }
  function foldLists(): void {
    listsFolded = !listsFolded;
    saveFolded('home.lists', listsFolded);
  }

  // Both of these groups are collapsed by default, every time the app opens.
  let completedOpen = $state(false);
  let archivedOpen = $state(false);

  // "New list" in the sidebar lands here (or, if already here, just asks): put the cursor in the add box.
  $effect(() => {
    if (!app.wantNewListFocus) return;
    app.wantNewListFocus = false;
    tick().then(() => document.querySelector<HTMLInputElement>('form.composer input')?.focus());
  });

  function create(name: string): boolean {
    let ok = true;
    app.run(() => {
      try {
        const id = app.engine!.createList(name);
        location.hash = `#/l/${id}`; // straight into the new list, ready to add things
      } catch (e) {
        ok = false;
        throw e;
      }
    });
    return ok;
  }

  // The keyboard moves between the cards (Today, Upcoming, Important, Inbox, then each list) with the arrow keys or j and k;
  // Enter opens the one that has the focus.
  function onCardKey(ev: KeyboardEvent): void {
    if (ev.ctrlKey || ev.metaKey || ev.altKey || ev.shiftKey || isTextEntry(ev.target)) return;
    if (!(ev.target instanceof Element)) return; // a key can come from the window itself, which has nothing to move from
    const here = ev.target.closest('a.view-card, a.review-card, a.list-card');
    if (!here) return;
    const cards = [...document.querySelectorAll<HTMLElement>('a.view-card, a.review-card, a.list-card')];
    const i = cards.indexOf(here as HTMLElement);
    const to = { ArrowDown: i + 1, ArrowRight: i + 1, j: i + 1, ArrowUp: i - 1, ArrowLeft: i - 1, k: i - 1, Home: 0, End: cards.length - 1 }[ev.key];
    if (to === undefined) return;
    ev.preventDefault();
    if (to >= cards.length) document.querySelector<HTMLInputElement>('form.composer input')?.focus(); // down past the last card is the add bar
    else cards[Math.max(0, to)]?.focus();
  }
</script>

{#snippet card(l: (typeof all)[number])}
  <li>
    <a class="card list-card" class:done={l.complete} class:colored={l.prefs.color !== ''} data-color={l.prefs.color} href={`#/l/${l.id}`}>
      <span class="list-name">{#if l.prefs.icon}<span class="list-icon" aria-hidden="true">{l.prefs.icon}</span>{/if}{l.name}{#if l.prefs.pinned}<span class="pin" title="Pinned" aria-label="Pinned">📌</span>{/if}</span>
      {#if l.shared}
        <span class="shared" title={l.role === 'owner' ? 'You share this list' : `Shared by ${l.owner?.displayName || l.owner?.username}`} aria-label="Shared list">
          <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M17 21v-2a4 4 0 0 0-4-4H5a4 4 0 0 0-4 4v2"/><circle cx="9" cy="7" r="4"/><path d="M23 21v-2a4 4 0 0 0-3-3.9M16 3.1a4 4 0 0 1 0 7.8"/></svg>
        </span>
      {/if}
      <span class="meta">
        {#if l.stats.tasks === 0}
          No tasks yet
        {:else if l.complete}
          All {l.stats.tasks} done
        {:else}
          {l.stats.tasksLeft} left{#if l.stats.overdue > 0}<span class="overdue">&nbsp;·&nbsp;{l.stats.overdue} overdue</span>{/if}
        {/if}
        {#if l.role === 'viewer'}<span class="dim">&nbsp;·&nbsp;viewer</span>{:else if l.role === 'helper'}<span class="dim">&nbsp;·&nbsp;helper</span>{/if}
      </span>
      {#if l.stats.tasks > 0}<span class="bar" aria-hidden="true"><i style:width="{l.stats.percent}%"></i></span>{/if}
    </a>
  </li>
{/snippet}

{#snippet heading(label: string, open: boolean, count: number, toggle: () => void)}
  <button type="button" class="group-label fold-head" aria-expanded={open} onclick={toggle}>
    <span class="chev" class:open aria-hidden="true">›</span><span class="label-text">{label}</span>{#if !open}<span class="count">{count}</span>{/if}
  </button>
{/snippet}

<TopBar brand>
  {#snippet actions()}<SearchButton /><Bell /><SyncStatus /><AccountMenu />{/snippet}
</TopBar>

<InstallBanner />

{#if all.length === 0}
  <div class="empty-state">
    <p class="empty-title">No lists yet</p>
    <p class="dim">Make one below, like “Groceries”.</p>
  </div>
{:else}
  {#if counts.review > 0}
    <a class="card review-card" href={`#/l/${counts.reviewList}`}>
      <span aria-hidden="true">⚠️</span>
      <span><b>{counts.review} to review</b><span class="dim small"> — I wasn't sure about {counts.review === 1 ? 'one thing' : 'some things'} you said</span></span>
    </a>
  {/if}
  <div class="views" class:four={inbox !== null}>
    <a class="card view-card" href="#/today"><span class="view-icon ico-sun" aria-hidden="true"><Icon name="sun" size={30} /></span><span class="view-name">Today</span><span class="view-count" class:zero={counts.today === 0} class:bad={counts.overdue > 0}>{counts.today}</span></a>
    <a class="card view-card" href="#/upcoming"><span class="view-icon ico-cal" aria-hidden="true"><Icon name="calendar" size={30} /></span><span class="view-name">Upcoming</span><span class="view-count" class:zero={counts.upcoming === 0}>{counts.upcoming}</span></a>
    <a class="card view-card" href="#/important"><span class="view-icon ico-star" aria-hidden="true"><Icon name="star" size={30} /></span><span class="view-name">Important</span><span class="view-count" class:zero={counts.important === 0}>{counts.important}</span></a>
    {#if inbox}
      <a class="card view-card" href={`#/l/${inbox.id}`}><span class="view-icon" aria-hidden="true">📥</span><span class="view-name">Inbox</span><span class="view-count" class:zero={inbox.stats.tasksLeft === 0} class:bad={inbox.stats.overdue > 0}>{inbox.stats.tasksLeft}</span></a>
    {/if}
  </div>
  {#if shortcuts.length > 0}
    {@render heading('Shortcuts', !shortcutsFolded, shortcuts.length, foldShortcuts)}
    <ul class="quick-pins">
      {#each shortcutsFolded ? [] : shortcuts as p (p.id)}
        <li><a class="card quick-pin" href={`#/l/${p.listId}/z/${p.id}`}><span class="quick-pin-name">{p.title}</span><span class="dim small">{p.icon} {p.listName}{p.total > 0 ? ` · ${p.total - p.done} left` : ''}</span></a></li>
      {/each}
    </ul>
  {/if}
  {#if pinned.length > 0}
    <div class="group-label">Pinned</div>
    <ul class="lists">{#each pinned as l (l.id)}{@render card(l)}{/each}</ul>
  {/if}
  {#if active.length > 0}{@render heading('Lists', !listsFolded, active.length, foldLists)}{/if}
  <ul class="lists">{#each listsFolded ? [] : active as l (l.id)}{@render card(l)}{/each}</ul>

  {#if completed.length > 0}
    <button class="group-head" aria-expanded={completedOpen} onclick={() => (completedOpen = !completedOpen)}>
      <span class="chev" class:open={completedOpen} aria-hidden="true">›</span>
      Completed
      <span class="count">{completed.length}</span>
    </button>
    {#if completedOpen}
      <ul class="lists completed">{#each completed as l (l.id)}{@render card(l)}{/each}</ul>
    {/if}
  {/if}
  {#if archived.length > 0}
    <button class="group-head" aria-expanded={archivedOpen} onclick={() => (archivedOpen = !archivedOpen)}>
      <span class="chev" class:open={archivedOpen} aria-hidden="true">›</span>
      Archived
      <span class="count">{archived.length}</span>
    </button>
    {#if archivedOpen}
      <ul class="lists completed">{#each archived as l (l.id)}{@render card(l)}{/each}</ul>
    {/if}
  {/if}
{/if}

<Composer label="New list name" placeholder="New list" voice="Inbox" onsubmit={create} />

<svelte:window onkeydown={onCardKey} />
