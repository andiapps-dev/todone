<script lang="ts">
  import SearchButton from './SearchButton.svelte';
  import { onViewKey } from '../lib/viewkeys';
  import TaskRow from './TaskRow.svelte';
  import SyncStatus from './SyncStatus.svelte';
  import TopBar from './TopBar.svelte';
  import { app } from '../app.svelte';
  import { search, DEFAULT_FILTERS } from '../lib/search';
  import { describeRepeat } from '../lib/repeat';
  import { describeCompletion } from '../lib/completion';
  import { describeDay, describeWhen, inMinutes, tomorrowMorning } from '../lib/when';

  let { tab = 'due' }: { tab?: 'due' | 'upcoming' | 'overdue' } = $props();

  const items = $derived.by(() => {
    app.version;
    const now = app.nowMs;
    return app.engine!.reminders().map((r) => ({ ...r, due: r.atMs <= now }));
  });
  const due = $derived(items.filter((i) => i.due));
  const upcoming = $derived(items.filter((i) => !i.due));
  // Tasks whose due date has passed and are not finished, in any list.
  const overdue = $derived.by(() => {
    app.version;
    return search(app.engine!.searchIndex(), { ...DEFAULT_FILTERS, due: 'overdue', status: 'open' }, app.today());
  });
  const today = $derived(app.today());

  const e = () => app.engine!;
  type Item = (typeof items)[number];

  /** Ticking here takes the row away, so it keeps an Undo. */
  function done(taskId: string): void {
    app.run(() => {
      const r = e().complete(taskId, true, today);
      app.say(describeCompletion(r, today) ?? 'Marked done', () => app.run(r.undo));
    });
  }
  function gotIt(it: Item): void {
    app.run(() => e().acknowledge(it.id, it.at));
  }
  function snooze(it: Item, iso: string, text: string): void {
    app.run(() => {
      e().snooze(it.id, it.at, iso);
      app.say(text);
    });
  }
  function remove(it: Item): void {
    app.run(() => e().removeReminder(it.id));
  }

  // Upcoming, grouped by day.
  const byDay = $derived.by(() => {
    const groups: { label: string; rows: Item[] }[] = [];
    for (const it of upcoming) {
      const label = describeWhen(it.at, app.nowMs).replace(/ \d{1,2}:\d{2}.*$/, '');
      const g = groups[groups.length - 1];
      if (g && g.label === label) g.rows.push(it);
      else groups.push({ label, rows: [it] });
    }
    return groups;
  });

  const TABS = $derived([
    { id: 'due', label: 'Due now', n: due.length, href: '#/reminders' },
    { id: 'upcoming', label: 'Upcoming', n: upcoming.length, href: '#/reminders/upcoming' },
    { id: 'overdue', label: 'Overdue', n: overdue.length, href: '#/reminders/overdue' },
  ] as const);
</script>

<TopBar title="Reminders" back="#/">
  {#snippet actions()}<SearchButton /><SyncStatus />{/snippet}
</TopBar>

<nav class="tabs" aria-label="Reminder views">
  {#each TABS as t (t.id)}
    <a href={t.href} class="tab" class:on={tab === t.id} aria-current={tab === t.id ? 'page' : undefined}>{t.label}{#if t.n > 0}<span class="count">{t.n}</span>{/if}</a>
  {/each}
</nav>

<!-- A reminder is its task's row (ring or checkbox and all) with when it is for, and what can be done about it. -->
{#snippet reminder(it: Item, isDue: boolean)}
  {@const task = (app.version, e().task(it.task.id))}
  {#snippet when()}<span class="chip-s when" class:bad={isDue}>🔔 {isDue ? describeWhen(it.at, app.nowMs) : describeWhen(it.at, app.nowMs).replace(/^.*?(\d{1,2}:\d{2}.*)$/, '$1')}{it.repeat ? ` · ${describeRepeat(it.repeat, it.days)}` : ''}</span>{/snippet}
  {#snippet buttons()}
    <div class="actions rem-actions">
      {#if isDue}
        <button class="btn small" onclick={() => gotIt(it)}>Got it</button>
        <button class="btn small" onclick={() => snooze(it, inMinutes(app.nowMs, 10), 'Snoozed 10 minutes')}>10 min</button>
        <button class="btn small" onclick={() => snooze(it, inMinutes(app.nowMs, 60), 'Snoozed 1 hour')}>1 hour</button>
        <button class="btn small" onclick={() => snooze(it, tomorrowMorning(app.nowMs), 'Snoozed until tomorrow')}>Tomorrow</button>
      {/if}
      <button class="btn small ghost" onclick={() => remove(it)}>Remove</button>
    </div>
  {/snippet}
  {#if task}
    <TaskRow {task} noReminder ontick={() => done(task.id)} canEdit={e().canEdit(task.listId)} canWork={e().canWork(task.listId)} draggable={false} from={`${it.listName}${it.path ? ` › ${it.path}` : ''}`} extra={when} below={buttons} rowClass={isDue ? 'reminder due' : 'reminder'} />
  {/if}
{/snippet}

<!-- svelte-ignore a11y_no_static_element_interactions -->
<div onkeydown={onViewKey}>
{#if tab === 'due'}
  {#if due.length === 0}
    <div class="empty-state slim">
      <p class="empty-title">Nothing due</p>
      <p class="dim">{upcoming.length > 0 ? 'Your next reminder is under Upcoming.' : 'Open a task and add a reminder.'}</p>
    </div>
  {:else}
    <ul class="tasks results">
      {#each due as it (it.id + it.at)}{@render reminder(it, true)}{/each}
    </ul>
  {/if}
{:else if tab === 'upcoming'}
  {#if upcoming.length === 0}
    <div class="empty-state slim"><p class="empty-title">No upcoming reminders</p><p class="dim">Open a task and add one.</p></div>
  {:else}
    {#each byDay as g (g.label)}
      <h2 class="section">{g.label}</h2>
      <ul class="tasks results">
        {#each g.rows as it (it.id + it.at)}{@render reminder(it, false)}{/each}
      </ul>
    {/each}
  {/if}
{:else}
  {#if overdue.length === 0}
    <div class="empty-state slim"><p class="empty-title">Nothing overdue 🎉</p><p class="dim">Tasks whose due date has passed show up here.</p></div>
  {:else}
    <ul class="tasks results">
      {#each overdue as it (it.id)}
        {@const task = (app.version, e().task(it.id))}
        {#if task}
          <TaskRow {task} canEdit={e().canEdit(it.listId)} canWork={e().canWork(it.listId)} draggable={false} from={`${it.listName}${it.path ? ` › ${it.path}` : ''}`} />
        {/if}
      {/each}
    </ul>
  {/if}
{/if}

</div>

<p class="dim small footnote">Your reminders live on this device too, so this works offline. <a href="#/settings">Notification settings</a></p>
