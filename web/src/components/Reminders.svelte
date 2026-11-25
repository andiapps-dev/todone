<script lang="ts">
  import SyncStatus from './SyncStatus.svelte';
  import TopBar from './TopBar.svelte';
  import { app, listHash } from '../app.svelte';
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
  function toggle(id: string, v: boolean): void {
    app.toggleDone(id, v);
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
  {#snippet actions()}<SyncStatus />{/snippet}
</TopBar>

<nav class="tabs" aria-label="Reminder views">
  {#each TABS as t (t.id)}
    <a href={t.href} class="tab" class:on={tab === t.id} aria-current={tab === t.id ? 'page' : undefined}>{t.label}{#if t.n > 0}<span class="count">{t.n}</span>{/if}</a>
  {/each}
</nav>

{#snippet what(it: Item)}
  <a class="what" href={listHash(it.task.listId, { zoom: it.task.id })} onclick={(ev) => app.openFromView(ev, it.task.listId, it.task.id)}>
    <b>{it.task.title}</b>
    <span class="dim small">{it.listName}{it.path ? ` › ${it.path}` : ''}{it.repeat ? ` · ${describeRepeat(it.repeat, it.days)}` : ''}</span>
  </a>
{/snippet}

{#if tab === 'due'}
  {#if due.length === 0}
    <div class="empty-state slim">
      <p class="empty-title">Nothing due</p>
      <p class="dim">{upcoming.length > 0 ? 'Your next reminder is under Upcoming.' : 'Open a task and add a reminder.'}</p>
    </div>
  {:else}
    <ul class="reminders">
      {#each due as it (it.id + it.at)}
        <li class="card reminder due">
          {@render what(it)}
          <span class="when overdue">{describeWhen(it.at, app.nowMs)}</span>
          <div class="actions">
            <button class="btn small primary" onclick={() => done(it.task.id)}>Done</button>
            <button class="btn small" onclick={() => gotIt(it)}>Got it</button>
            <button class="btn small" onclick={() => snooze(it, inMinutes(app.nowMs, 10), 'Snoozed 10 minutes')}>10 min</button>
            <button class="btn small" onclick={() => snooze(it, inMinutes(app.nowMs, 60), 'Snoozed 1 hour')}>1 hour</button>
            <button class="btn small" onclick={() => snooze(it, tomorrowMorning(app.nowMs), 'Snoozed until tomorrow')}>Tomorrow</button>
            <button class="btn small ghost" onclick={() => remove(it)}>Remove</button>
          </div>
        </li>
      {/each}
    </ul>
  {/if}
{:else if tab === 'upcoming'}
  {#if upcoming.length === 0}
    <div class="empty-state slim"><p class="empty-title">No upcoming reminders</p><p class="dim">Open a task and add one.</p></div>
  {:else}
    {#each byDay as g (g.label)}
      <h2 class="section">{g.label}</h2>
      <ul class="reminders">
        {#each g.rows as it (it.id + it.at)}
          <li class="card reminder">
            {@render what(it)}
            <span class="when">{describeWhen(it.at, app.nowMs).replace(/^.*?(\d{1,2}:\d{2}.*)$/, '$1')}</span>
            <div class="actions">
              <button class="btn small" onclick={() => done(it.task.id)}>Done</button>
              <button class="btn small ghost" onclick={() => remove(it)}>Remove</button>
            </div>
          </li>
        {/each}
      </ul>
    {/each}
  {/if}
{:else}
  {#if overdue.length === 0}
    <div class="empty-state slim"><p class="empty-title">Nothing overdue 🎉</p><p class="dim">Tasks whose due date has passed show up here.</p></div>
  {:else}
    <ul class="tasks results">
      {#each overdue as it (it.id)}
        <li class="task">
          <input class="check" type="checkbox" checked={false} disabled={!app.engine!.canWork(it.listId)} aria-label={`Mark “${it.title}” done`} onchange={(ev) => toggle(it.id, ev.currentTarget.checked)} />
          <a class="task-main" href={listHash(it.listId, { zoom: it.id })} onclick={(ev) => app.openFromView(ev, it.listId, it.id)}>
            <span class="title">{it.title}</span>
            <span class="chips">
              <span class="chip-s path" title={`${it.listName}${it.path ? ` › ${it.path}` : ''}`}>{it.listName}{it.path ? ` › ${it.path}` : ''}</span>
              <span class="chip-s bad">{it.due ? describeDay(it.due, today) : ''}</span>
            </span>
          </a>
        </li>
      {/each}
    </ul>
  {/if}
{/if}

<p class="dim small footnote">Your reminders live on this device too, so this works offline. <a href="#/settings">Notification settings</a></p>
