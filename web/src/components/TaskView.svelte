<script lang="ts">
  import { app } from '../app.svelte';
  import { describeDay, describeDayLong, describeWhen, duePresets } from '../lib/when';
  import { importantItems, overdueItems, todayItems, upcomingGroups } from '../lib/views';
  import type { SearchItem } from '../lib/search';
  import Menu from './Menu.svelte';
  import SyncStatus from './SyncStatus.svelte';
  import TopBar from './TopBar.svelte';

  let { kind }: { kind: 'today' | 'important' | 'upcoming' } = $props();

  const today = $derived(app.today());
  const all = $derived.by(() => {
    app.version;
    app.nowMs;
    return app.engine!.searchIndex();
  });
  const overdue = $derived(kind === 'today' ? overdueItems(all, today) : []);
  const items = $derived(kind === 'today' ? todayItems(all, today) : kind === 'important' ? importantItems(all) : []);
  const groups = $derived(kind === 'upcoming' ? upcomingGroups(all, today) : []);
  const total = $derived(overdue.length + items.length + groups.reduce((n, g) => n + g.items.length, 0));
  const title = $derived(kind === 'today' ? 'Today' : kind === 'upcoming' ? 'Upcoming' : 'Important');
  const empty = $derived(
    kind === 'today'
      ? ['Nothing for today', 'Tasks that are due or overdue, or have a reminder today, show up here.']
      : kind === 'upcoming'
        ? ['Nothing coming up', 'Tasks due in the next 7 days show up here, day by day.']
        : ['Nothing marked important', 'Tap the star on a task to keep it here.'],
  );

  function toggle(id: string, done: boolean): void {
    app.toggleDone(id, done);
  }
  function timeOf(ms: number | undefined): string {
    return ms === undefined ? '' : describeWhen(new Date(ms).toISOString(), app.nowMs);
  }
  /** Move everything overdue to a day at once, with Undo. */
  function rescheduleOverdue(date: string, label: string): void {
    app.run(() => {
      const { count, undo } = app.engine!.reschedule(overdue.map((i) => i.id), date);
      if (count > 0) app.say(`Moved ${count} overdue task${count === 1 ? '' : 's'} to ${label}`, () => app.run(undo));
    });
  }
</script>

{#snippet row(it: SearchItem)}
  {@const canEdit = app.engine!.canEdit(it.listId)}
  <li class="task">
    <input class="check" type="checkbox" checked={false} disabled={!canEdit} aria-label={`Mark “${it.title}” done`} onchange={(ev) => toggle(it.id, ev.currentTarget.checked)} />
    <a class="task-main" href={`#/l/${it.listId}/t/${it.id}`}>
      <span class="title">{it.title}</span>
      <span class="chips">
        <span class="chip-s path" title={`${it.listName}${it.path ? ` › ${it.path}` : ''}`}>{it.listName}{it.path ? ` › ${it.path}` : ''}</span>
        {#if it.due && kind !== 'upcoming'}<span class="chip-s" class:bad={it.due < today}>{describeDay(it.due, today)}</span>{/if}
        {#if kind === 'today' && it.remindMs !== undefined && (it.remindDays ?? []).includes(today)}<span class="chip-s">🔔 {timeOf(it.remindMs)}</span>{/if}
        {#if kind === 'today' && it.important}<span class="chip-s">★</span>{/if}
      </span>
    </a>
    {#if kind === 'important'}
      <button class="star-btn on small" disabled={!canEdit} aria-label="Important. Tap to remove" onclick={() => app.run(() => app.engine!.setImportant(it.id, false))}>★</button>
    {/if}
  </li>
{/snippet}

<TopBar {title} back="#/">
  {#snippet actions()}<SyncStatus />{/snippet}
</TopBar>

<p class="dim small result-count" aria-live="polite">{total} {total === 1 ? 'task' : 'tasks'}</p>

{#if total === 0}
  <div class="empty-state slim"><p class="empty-title">{empty[0]}</p><p class="dim">{empty[1]}</p></div>
{:else}
  {#if overdue.length > 0}
    <div class="section-bar">
      <h2 class="section bad-text">Overdue <span class="count">{overdue.length}</span></h2>
      <Menu label="Reschedule overdue tasks" icon="Reschedule" triggerClass="text-menu">
        {#snippet children(close)}
          <div class="menu-label">Move all {overdue.length} to</div>
          {#each duePresets(today) as p (p.id)}
            <button role="menuitem" onclick={() => { close(); rescheduleOverdue(p.date, p.label.toLowerCase()); }}>{p.label}</button>
          {/each}
        {/snippet}
      </Menu>
    </div>
    <ul class="tasks results overdue-list">{#each overdue as it (it.id)}{@render row(it)}{/each}</ul>
  {/if}

  {#if kind === 'today' && items.length > 0}
    {#if overdue.length > 0}<h2 class="section">Today <span class="count">{items.length}</span></h2>{/if}
    <ul class="tasks results">{#each items as it (it.id)}{@render row(it)}{/each}</ul>
  {:else if kind === 'important'}
    <ul class="tasks results">{#each items as it (it.id)}{@render row(it)}{/each}</ul>
  {/if}

  {#each groups as g (g.date)}
    <h2 class="section">{describeDayLong(g.date, today)} <span class="count">{g.items.length}</span></h2>
    <ul class="tasks results">{#each g.items as it (it.id)}{@render row(it)}{/each}</ul>
  {/each}
{/if}
