<script lang="ts">
  // What changed lately, across all lists or in one, newest first and grouped by day. It is worked out from what this
  // device already holds (see lib/activity.ts), so it works offline and shows only the latest change to each part.
  import { app, listHash } from '../app.svelte';
  import { ACTIVITY_FILTERS, ACTIVITY_TIMES, byDay, describeEvent, describeRow, fold, matchesText, timeRange, type ActivityEvent } from '../lib/activity';
  import TopBar from './TopBar.svelte';

  let { listId }: { listId?: string } = $props();

  /** Events looked at, and rows shown: folding means a big import takes one row, not the whole page. */
  const EVENTS = 1000;
  const ROWS = 200;

  // Who: 'others' (what is news to me), 'all', 'me', or a person's id. None of the choices is remembered.
  let who = $state('others');
  let list = $state('');
  let kind = $state('');
  let when = $state('');
  let typed = $state('');
  let showFilters = $state(false);

  const missing = $derived.by(() => {
    app.version;
    return !!listId && !app.engine!.listIds().includes(listId);
  });
  const lists = $derived.by(() => {
    app.version;
    const e = app.engine!;
    return e
      .listIds()
      .filter((id) => !e.prefs(id).archived)
      .map((id) => ({ id, name: e.listName(id) }))
      .sort((a, b) => a.name.localeCompare(b.name));
  });
  const scope = $derived(listId ? [listId] : list ? [list] : lists.map((l) => l.id));
  /** The other people on any list this page can cover. With none, there is nobody to choose between. */
  const people = $derived.by(() => {
    app.version;
    const e = app.engine!;
    const found = new Map<string, string>();
    for (const id of listId ? [listId] : lists.map((l) => l.id)) {
      const info = e.listInfo(id);
      for (const m of info ? [info.owner, ...info.members] : []) {
        if (m.userId && m.userId !== e.userId) found.set(m.userId, e.personLabel(m.userId));
      }
    }
    return [...found].map(([id, name]) => ({ id, name })).sort((a, b) => a.name.localeCompare(b.name));
  });
  const chosen = $derived(people.length === 0 ? 'all' : who);

  const events = $derived.by((): ActivityEvent[] => {
    app.version;
    const e = app.engine!;
    if (missing) return [];
    const mine = (by: string | undefined) => by === undefined || by === e.userId; // undefined: not sent yet
    const kinds = ACTIVITY_FILTERS.find((f) => f.id === kind)?.kinds;
    const [from, until] = timeRange(when, app.nowMs);
    const text = typed.trim();
    const keep = (ev: ActivityEvent): boolean =>
      (!kinds || kinds.includes(ev.kind)) &&
      ev.atMs >= from &&
      ev.atMs < until &&
      (!text || matchesText(ev.what, text)) &&
      (chosen === 'all' ? true : chosen === 'others' ? !mine(ev.by) : chosen === 'me' ? mine(ev.by) : ev.by === chosen);
    if (listId) return e.activity(listId, EVENTS, keep);
    return list ? e.activity(list, EVENTS, keep) : e.activityAll(EVENTS, keep);
  });
  const rows = $derived(fold(events).slice(0, ROWS));
  /** Choices moved from where they start, so the button can say some are in force while they are folded away. */
  const set = $derived((people.length > 0 && who !== 'others' ? 1 : 0) + (list ? 1 : 0) + (when ? 1 : 0) + (kind ? 1 : 0));
  const days = $derived(byDay(rows, app.nowMs));
  // Looking at what others did is where the page starts, so finding none is not the person's filter at work.
  const quiet = $derived(chosen === 'others' && !list && !kind && !when && !typed.trim());
  const narrowed = $derived(chosen !== 'all' || !!list || !!kind || !!when || !!typed.trim());

  const listName = (id: string): string => app.engine!.listName(id);
  /** The task if it is still there to open, otherwise its list. */
  const open = (ev: ActivityEvent): string => (ev.kind !== 'deleted' && app.engine!.task(ev.taskId) ? `${listHash(ev.listId)}/t/${ev.taskId}` : listHash(ev.listId));
  const clock = (ms: number): string => new Date(ms).toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' });
  const where = (ev: ActivityEvent): string => `${scope.length > 1 || (!listId && !list) ? `${listName(ev.listId)} · ` : ''}${clock(ev.atMs)}`;
  const title = $derived.by(() => {
    app.version;
    return listId && !missing ? `Recent activity · ${listName(listId)}` : 'Recent activity';
  });
  function showEverything(): void {
    who = 'all';
    list = '';
    kind = '';
    when = '';
    typed = '';
  }
</script>

<TopBar {title} back={listId && !missing ? listHash(listId) : '#/'} />

{#if missing}
  <div class="empty-state slim"><p class="empty-title">This list isn't available</p></div>
{:else}
  <div class="search-box">
    <input class="pref-input act-text-filter" type="search" bind:value={typed} placeholder="Filter by task name" aria-label="Filter by task name" autocomplete="off" />
    <button type="button" class="btn small" class:primary={set > 0} aria-expanded={showFilters} onclick={() => (showFilters = !showFilters)}>Filters{set > 0 ? ' •' : ''}</button>
  </div>
  {#if showFilters}
    <div class="act-filters" role="group" aria-label="Filters">
      {#if people.length > 0}
        <select class="pref-input" aria-label="Whose changes" bind:value={who}>
          <option value="others">Everyone else</option>
          <option value="all">Everyone</option>
          <option value="me">Me</option>
          {#each people as p (p.id)}<option value={p.id}>{p.name}</option>{/each}
        </select>
      {/if}
      {#if !listId && lists.length > 1}
        <select class="pref-input" aria-label="Which list" bind:value={list}>
          <option value="">All lists</option>
          {#each lists as l (l.id)}<option value={l.id}>{l.name}</option>{/each}
        </select>
      {/if}
      <select class="pref-input" aria-label="When" bind:value={when}>
        <option value="">Any time</option>
        {#each ACTIVITY_TIMES as t (t.id)}<option value={t.id}>{t.label}</option>{/each}
      </select>
      <select class="pref-input" aria-label="Kind of change" bind:value={kind}>
        <option value="">All changes</option>
        {#each ACTIVITY_FILTERS as f (f.id)}<option value={f.id}>{f.label}</option>{/each}
      </select>
    </div>
  {:else if chosen === 'others'}
    <p class="dim small act-note">What everyone else did. <button type="button" class="link-btn" onclick={() => (who = 'all')}>Include mine</button></p>
  {/if}

  {#if rows.length === 0}
    <div class="empty-state slim">
      <p class="empty-title">{quiet ? 'Nothing from anyone else yet' : narrowed ? 'Nothing matches' : 'Nothing yet'}</p>
      {#if narrowed && !quiet}<button class="link-btn" onclick={showEverything}>Show everything</button>{/if}
    </div>
  {:else}
    {#each days as d (d.label)}
      <h2 class="section">{d.label}</h2>
      <ul class="activity">
        {#each d.rows as row (row.key)}
          <li>
            {#if row.events.length === 1}
              <a href={open(row.events[0])} class="act-text">{describeEvent(row.events[0])}</a>
              <span class="dim small">{where(row.events[0])}</span>
            {:else}
              <details>
                <summary><span class="act-text">{describeRow(row)}</span><span class="dim small">{where(row.events[0])}</span></summary>
                <ul class="act-folded">
                  {#each row.events as ev (ev.key)}<li><a href={open(ev)} class="act-text">{ev.what}</a></li>{/each}
                </ul>
              </details>
            {/if}
          </li>
        {/each}
      </ul>
    {/each}
    <p class="dim small">Shows the latest change to each part of a task, so a task ticked and then unticked appears once.</p>
  {/if}
{/if}
