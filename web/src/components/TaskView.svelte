<script lang="ts">
  import { app } from '../app.svelte';
  import { describeDay, describeWhen } from '../lib/when';
  import { importantItems, todayItems } from '../lib/views';
  import SyncStatus from './SyncStatus.svelte';
  import TopBar from './TopBar.svelte';

  let { kind }: { kind: 'today' | 'important' } = $props();

  const today = $derived(app.today());
  const items = $derived.by(() => {
    app.version;
    app.nowMs;
    const all = app.engine!.searchIndex();
    return kind === 'today' ? todayItems(all, app.today()) : importantItems(all);
  });
  const title = $derived(kind === 'today' ? 'Today' : 'Important');
  const empty = $derived(
    kind === 'today'
      ? ['Nothing for today', 'Tasks due today, or with a reminder today, show up here.']
      : ['Nothing marked important', 'Tap the star on a task to keep it here.'],
  );

  function toggle(id: string, done: boolean): void {
    app.run(() => app.engine!.setCompleted(id, done));
  }
  function timeOf(ms: number | undefined): string {
    return ms === undefined ? '' : describeWhen(new Date(ms).toISOString(), app.nowMs);
  }
</script>

<TopBar {title} back="#/">
  {#snippet actions()}<SyncStatus />{/snippet}
</TopBar>

<p class="dim small result-count" aria-live="polite">{items.length} {items.length === 1 ? 'task' : 'tasks'}</p>

{#if items.length === 0}
  <div class="empty-state slim"><p class="empty-title">{empty[0]}</p><p class="dim">{empty[1]}</p></div>
{:else}
  <ul class="tasks results">
    {#each items as it (it.id)}
      {@const canEdit = app.engine!.canEdit(it.listId)}
      <li class="task">
        <input class="check" type="checkbox" checked={false} disabled={!canEdit} aria-label={`Mark “${it.title}” done`} onchange={(ev) => toggle(it.id, ev.currentTarget.checked)} />
        <a class="task-main" href={`#/l/${it.listId}/t/${it.id}`}>
          <span class="title">{it.title}</span>
          <span class="chips">
            <span class="chip-s">{it.listName}{it.parentTitle ? ` › ${it.parentTitle}` : ''}</span>
            {#if it.due}<span class="chip-s" class:bad={it.due < today}>{describeDay(it.due, today)}</span>{/if}
            {#if kind === 'today' && it.remindMs !== undefined && (it.remindDays ?? []).includes(today)}<span class="chip-s">🔔 {timeOf(it.remindMs)}</span>{/if}
            {#if kind === 'today' && it.important}<span class="chip-s">★</span>{/if}
          </span>
        </a>
        {#if kind === 'important'}
          <button class="star-btn on small" disabled={!canEdit} aria-label="Important. Tap to remove" onclick={() => app.run(() => app.engine!.setImportant(it.id, false))}>★</button>
        {/if}
      </li>
    {/each}
  </ul>
{/if}
