<script lang="ts">
  import { app } from '../app.svelte';
  import { describeDay, describeDayLong, describeWhen, duePresets } from '../lib/when';
  import { doneTodayItems, importantItems, overdueItems, todayItems, upcomingGroups } from '../lib/views';
  import type { SearchItem } from '../lib/search';
  import Menu from './Menu.svelte';
  import SyncStatus from './SyncStatus.svelte';
  import TopBar from './TopBar.svelte';

  let { kind }: { kind: 'today' | 'important' | 'upcoming' | 'done' } = $props();

  /** On Done today: only what I finished myself, for lists shared with others. */
  let justMe = $state(false);

  const today = $derived(app.today());
  const all = $derived.by(() => {
    app.version;
    app.nowMs;
    return app.engine!.searchIndex();
  });
  const overdue = $derived(kind === 'today' ? overdueItems(all, today) : []);
  const everyoneDone = $derived(kind === 'done' ? doneTodayItems(all, today) : []);
  const othersDid = $derived(everyoneDone.some((i) => !i.doneByMe)); // only then is "just me" worth offering
  const items = $derived(kind === 'today' ? todayItems(all, today) : kind === 'important' ? importantItems(all) : kind === 'done' ? (justMe && othersDid ? everyoneDone.filter((i) => i.doneByMe) : everyoneDone) : []);
  const groups = $derived(kind === 'upcoming' ? upcomingGroups(all, today) : []);
  const total = $derived(overdue.length + items.length + groups.reduce((n, g) => n + g.items.length, 0));
  const title = $derived(kind === 'today' ? 'Today' : kind === 'upcoming' ? 'Upcoming' : kind === 'done' ? 'Done today' : 'Important');
  const empty = $derived(
    kind === 'today'
      ? ['Nothing for today', 'Tasks that are due or overdue, or have a reminder today, show up here.']
      : kind === 'upcoming'
        ? ['Nothing coming up', 'Tasks due in the next 7 days show up here, day by day.']
        : kind === 'done'
          ? ['Nothing done yet today', 'Tasks you tick off today show up here, newest first.']
          : ['Nothing marked important', 'Tap the star on a task to keep it here.'],
  );

  function toggle(id: string, done: boolean): void {
    app.toggleDone(id, done);
  }
  function clock(ms: number): string {
    return new Date(ms).toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' });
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

{#snippet doneRow(it: SearchItem)}
  {@const canEdit = app.engine!.canEdit(it.listId)}
  <li class="task done">
    {#if it.repeated}
      <span class="check repeat-done" role="img" aria-label="Done, and repeating" title="Done; it repeats, so it is open again for next time">↻</span>
    {:else}
      <input class="check" type="checkbox" checked disabled={!canEdit} aria-label={`“${it.title}” is done. Untick to reopen`} onchange={(ev) => toggle(it.id, ev.currentTarget.checked)} />
    {/if}
    <a class="task-main" href={`#/l/${it.listId}/t/${it.id}`}>
      <span class="title">{it.title}</span>
      <span class="chips">
        <span class="chip-s path" title={`${it.listName}${it.path ? ` › ${it.path}` : ''}`}>{it.listName}{it.path ? ` › ${it.path}` : ''}</span>
        <span class="chip-s">{clock(it.doneMs!)}{it.shared || !it.doneByMe ? ` · ${it.doneBy}` : ''}</span>
      </span>
    </a>
  </li>
{/snippet}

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
  {#if kind === 'done' && othersDid}
    <div class="tabs" role="group" aria-label="Whose">
      <button type="button" class="tab" class:on={!justMe} aria-pressed={!justMe} onclick={() => (justMe = false)}>Everyone</button>
      <button type="button" class="tab" class:on={justMe} aria-pressed={justMe} onclick={() => (justMe = true)}>Just me</button>
    </div>
  {/if}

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
  {:else if kind === 'done'}
    <ul class="tasks results done-list">{#each items as it (it.id)}{@render doneRow(it)}{/each}</ul>
  {/if}

  {#each groups as g (g.date)}
    <h2 class="section">{describeDayLong(g.date, today)} <span class="count">{g.items.length}</span></h2>
    <ul class="tasks results">{#each g.items as it (it.id)}{@render row(it)}{/each}</ul>
  {/each}
{/if}
