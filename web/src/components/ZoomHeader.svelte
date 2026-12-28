<script lang="ts">
  // The top of a list that has been zoomed into a task (see ListView): where you are, which task this is, and how
  // much of what is under it is done. Only this task's own subtasks are listed below it, one level at a time.
  import { app, listHash } from '../app.svelte';
  import type { Task } from '../lib/engine';
  import { isWebLink, linkLabel } from '../lib/share';

  let { listId, task }: { listId: string; task: Task } = $props();

  /** The tasks above this one, outermost first. */
  const trail = $derived.by(() => {
    app.version;
    return app.engine!.ancestors(task.id);
  });
  /** Everything under this task at every level, as the count on its row in the level above counts it. */
  const progress = $derived.by(() => {
    app.version;
    return app.engine!.progress(task.id);
  });
  const percent = $derived(progress.total === 0 ? 0 : Math.round((progress.done / progress.total) * 100));
</script>

<header class="zoom-head">
  <nav class="zoom-crumbs" aria-label="Where you are">
    <a href={listHash(listId)}>All tasks</a>
    {#each trail as a (a.id)}
      <span class="crumb-sep" aria-hidden="true">›</span>
      <a href={listHash(listId, { zoom: a.id })} title={a.title}>{a.title}</a>
    {/each}
  </nav>
  <div class="zoom-title-row">
    <h1 class="zoom-title" class:long={task.title.length > 60} class:done={task.completed}>{task.title}</h1>
    <button type="button" class="btn small zoom-details" aria-label={`Details for “${task.title}”`} onclick={() => app.openTask(listId, task.id)}>Details</button>
  </div>
  {#if task.url}
    <!-- The task's own link: on its row it is the ↗ beside the title, but a task you are inside has no row. -->
    <p class="zoom-link"><a href={task.url} target={isWebLink(task.url) ? '_blank' : undefined} rel="noopener noreferrer" title={task.url} aria-label={`Open the link for “${task.title}”`}>🔗 {linkLabel(task.url)} ↗</a></p>
  {/if}
  {#if progress.total > 0}
    <div class="bar" role="img" aria-label={`${percent} percent done`}><i style:width="{percent}%"></i></div>
    <p class="zoom-stats dim small">
      <span>{progress.done} of {progress.total} done{progress.total > 0 ? ', counting every level' : ''}</span>
      <span>{progress.total - progress.done} left</span>
    </p>
  {/if}
</header>
