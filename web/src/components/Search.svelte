<script lang="ts">
  import { app, listHash } from '../app.svelte';
  import { DEFAULT_FILTERS, hasActiveFilters, search, type DueFilter, type Filters, type KindFilter, type StatusFilter } from '../lib/search';
  import { describeDay } from '../lib/when';
  import SyncStatus from './SyncStatus.svelte';
  import TopBar from './TopBar.svelte';

  let { listId }: { listId?: string } = $props();

  let f = $state<Filters>({ ...DEFAULT_FILTERS });
  let showFilters = $state(false);

  const STATUS: [StatusFilter, string][] = [['all', 'All'], ['open', 'Not done'], ['done', 'Done']];
  const DUE: [DueFilter, string][] = [['any', 'Any date'], ['overdue', 'Overdue'], ['today', 'Today'], ['week', 'Next 7 days'], ['dated', 'Has a date'], ['none', 'No date']];
  const KIND: [KindFilter, string][] = [['all', 'All lists'], ['shared', 'Shared'], ['private', 'Private']];

  const scopeName = $derived.by(() => {
    app.version;
    return listId ? app.engine!.listName(listId) : '';
  });
  const results = $derived.by(() => {
    app.version;
    return search(app.engine!.searchIndex(), { ...f, listId }, app.today());
  });
  const active = $derived(hasActiveFilters({ ...f, listId }));
  // Nothing typed and no filter chosen: show a prompt, not every task there is.
  const idle = $derived(f.query.trim() === '' && !hasActiveFilters(f));
  const today = $derived(app.today());

  function toggle(id: string, done: boolean): void {
    app.toggleDone(id, done);
  }
  function clearAll(): void {
    f = { ...DEFAULT_FILTERS, query: f.query };
  }
</script>

<TopBar title={listId ? `Search ${scopeName}` : 'Search'} back={listId ? `#/l/${listId}` : '#/'}>
  {#snippet actions()}<SyncStatus />{/snippet}
</TopBar>

<div class="search-box">
  <!-- svelte-ignore a11y_autofocus -->
  <input type="search" bind:value={f.query} placeholder={listId ? 'Search this list' : 'Search all lists'} aria-label="Search" autofocus enterkeyhint="search" autocomplete="off" />
  <button class="btn small" class:primary={active} aria-expanded={showFilters} onclick={() => (showFilters = !showFilters)}>Filters{active ? ' •' : ''}</button>
</div>

{#if showFilters}
  <div class="filters" role="group" aria-label="Filters">
    <div class="filter-row" role="radiogroup" aria-label="Status">
      {#each STATUS as [v, label] (v)}<button role="radio" aria-checked={f.status === v} class="chip-btn" class:on={f.status === v} onclick={() => (f.status = v)}>{label}</button>{/each}
    </div>
    <div class="filter-row" role="radiogroup" aria-label="Due date">
      {#each DUE as [v, label] (v)}<button role="radio" aria-checked={f.due === v} class="chip-btn" class:on={f.due === v} onclick={() => (f.due = v)}>{label}</button>{/each}
    </div>
    {#if !listId}
      <div class="filter-row" role="radiogroup" aria-label="Kind of list">
        {#each KIND as [v, label] (v)}<button role="radio" aria-checked={f.kind === v} class="chip-btn" class:on={f.kind === v} onclick={() => (f.kind = v)}>{label}</button>{/each}
        <button role="checkbox" aria-checked={!!f.archived} class="chip-btn" class:on={f.archived} onclick={() => (f.archived = !f.archived)}>Include archived</button>
      </div>
    {/if}
    {#if active}<button class="link-btn" onclick={clearAll}>Clear filters</button>{/if}
  </div>
{/if}

{#if idle}
  <div class="empty-state slim"><p class="empty-title">{listId ? `Search ${scopeName}` : 'Search all your lists'}</p><p class="dim">Type a word, or use Filters to find overdue or dated tasks.</p></div>
{:else}
<p class="dim small result-count" aria-live="polite">{results.length} {results.length === 1 ? 'task' : 'tasks'} match</p>

{#if results.length === 0}
  <div class="empty-state slim"><p class="empty-title">Nothing found</p><p class="dim">{f.query.trim() || active ? 'Try a different word or clear the filters.' : 'There are no tasks yet.'}</p></div>
{:else}
  <ul class="tasks results">
    {#each results as it (it.id)}
      <li class="task" class:done={it.completed}>
        <input class="check" type="checkbox" checked={it.completed} disabled={!app.engine!.canWork(it.listId)} aria-label={`Mark “${it.title}” ${it.completed ? 'not done' : 'done'}`} onchange={(ev) => toggle(it.id, ev.currentTarget.checked)} />
        <a class="task-main" href={listHash(it.listId, { zoom: it.id })} onclick={(ev) => app.openFromView(ev, it.listId, it.id)}>
          <span class="title">{it.title}</span>
          <span class="chips">
            <span class="chip-s path" title={`${it.listName}${it.path ? ` › ${it.path}` : ''}`}>{it.listName}{it.path ? ` › ${it.path}` : ''}</span>
            {#if it.due}<span class="chip-s" class:bad={!it.completed && it.due < today}>{describeDay(it.due, today)}</span>{/if}
            {#if it.shared}<span class="chip-s">shared</span>{/if}
          </span>
        </a>
      </li>
    {/each}
  </ul>
{/if}
{/if}
