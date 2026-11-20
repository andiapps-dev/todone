<script lang="ts">
  import SyncStatus from './SyncStatus.svelte';
  import TopBar from './TopBar.svelte';
  import { app } from '../app.svelte';
  import { describeWhen, inMinutes, tomorrowMorning } from '../lib/when';

  const items = $derived.by(() => {
    app.version;
    const now = app.nowMs;
    return app.engine!.reminders().map((r) => ({ ...r, due: r.atMs <= now }));
  });
  const due = $derived(items.filter((i) => i.due));
  const upcoming = $derived(items.filter((i) => !i.due));

  const e = () => app.engine!;

  function done(taskId: string): void {
    app.run(() => {
      e().setCompleted(taskId, true);
      app.say('Marked done', () => app.run(() => e().setCompleted(taskId, false)));
    });
  }
  function snooze(taskId: string, iso: string, text: string): void {
    app.run(() => {
      e().setReminder(taskId, iso);
      app.say(text);
    });
  }
  function clear(taskId: string): void {
    app.run(() => e().setReminder(taskId, null));
  }
</script>

<TopBar title="Reminders" back="#/">
  {#snippet actions()}<SyncStatus />{/snippet}
</TopBar>

{#snippet card(it: (typeof items)[number])}
  <li class="card reminder" class:due={it.due}>
    <a class="what" href={`#/l/${it.task.listId}`}>
      <b>{it.task.title}</b>
      <span class="dim small">{it.listName}</span>
    </a>
    <span class="when" class:overdue={it.due}>{describeWhen(it.at, app.nowMs)}</span>
    <div class="actions">
      {#if it.due}
        <button class="btn small primary" onclick={() => done(it.task.id)}>Done</button>
        <button class="btn small" onclick={() => snooze(it.task.id, inMinutes(app.nowMs, 10), 'Snoozed 10 minutes')}>10 min</button>
        <button class="btn small" onclick={() => snooze(it.task.id, inMinutes(app.nowMs, 60), 'Snoozed 1 hour')}>1 hour</button>
        <button class="btn small" onclick={() => snooze(it.task.id, tomorrowMorning(app.nowMs), 'Snoozed until tomorrow')}>Tomorrow</button>
      {:else}
        <button class="btn small" onclick={() => done(it.task.id)}>Done</button>
      {/if}
      <button class="btn small ghost" onclick={() => clear(it.task.id)}>Clear</button>
    </div>
  </li>
{/snippet}

<p class="dim small">Your reminders live on this device too, so this list works offline. <a href="#/notifications">Notification settings</a></p>

{#if items.length === 0}
  <p class="center dim empty">No reminders. Open a task and tap “Remind me”.</p>
{/if}

{#if due.length > 0}
  <h2 class="section">Due now</h2>
  <ul class="reminders">{#each due as it (it.id)}{@render card(it)}{/each}</ul>
{/if}
{#if upcoming.length > 0}
  <h2 class="section">Upcoming</h2>
  <ul class="reminders">{#each upcoming as it (it.id)}{@render card(it)}{/each}</ul>
{/if}
