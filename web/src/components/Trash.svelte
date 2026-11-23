<script lang="ts">
  // What people deleted in the last 30 days, with a way to bring each back. A shared list's Trash is shared: anyone who
  // can edit the list sees what anyone deleted from it. After 30 days the server empties it for good.
  import { app } from '../app.svelte';
  import { ago } from '../lib/activity';
  import { TRASH_DAYS } from '../lib/schema';
  import { leftText } from '../lib/trash';
  import type { TrashItem } from '../lib/engine';
  import SyncStatus from './SyncStatus.svelte';
  import TopBar from './TopBar.svelte';

  const items = $derived.by(() => {
    app.version;
    return app.engine!.trash(app.nowMs);
  });

  function restore(item: TrashItem): void {
    app.run(() => {
      const { undo } = app.engine!.restoreFromTrash(item);
      app.say(`Restored “${item.title}”`, () => app.run(undo));
    });
  }
  const what = (i: TrashItem) => (i.kind === 'list' ? 'List' : i.listName ? `In ${i.listName}` : 'Task');
  const extra = (i: TrashItem) => (i.subtasks > 0 ? ` · with ${i.subtasks} ${i.kind === 'list' ? (i.subtasks === 1 ? 'task' : 'tasks') : i.subtasks === 1 ? 'subtask' : 'subtasks'}` : '');
</script>

<TopBar title="Trash" back="#/">
  {#snippet actions()}<SyncStatus />{/snippet}
</TopBar>

<p class="dim small trash-note">Deleted tasks and lists stay here for {TRASH_DAYS} days, then are removed for good.</p>

{#if items.length === 0}
  <div class="empty-state">
    <p class="empty-title">The trash is empty</p>
    <p class="dim">Anything you delete will wait here for {TRASH_DAYS} days.</p>
  </div>
{:else}
  <ul class="trash-list">
    {#each items as i (i.kind + i.id)}
      <li class="card trash-item">
        <div class="trash-text">
          <b class="trash-title">{i.title}</b>
          <span class="dim small">{what(i)}{extra(i)}</span>
          <span class="dim small">Deleted {ago(i.deletedMs, app.nowMs)}{i.by ? ` by ${i.by}` : ''} · {leftText(i.deletedMs, app.nowMs)}</span>
        </div>
        <button type="button" class="btn small" onclick={() => restore(i)} aria-label={`Restore “${i.title}”`}>Restore</button>
      </li>
    {/each}
  </ul>
{/if}
