<script lang="ts">
  import type { Badge } from '../lib/whose';
  import WhoChip from './WhoChip.svelte';
  import { app } from '../app.svelte';
  import type { Task } from '../lib/engine';
  import { MAX_TASK_DEPTH } from '../lib/schema';
  import { describeDay, describeWhen } from '../lib/when';
  import { isWebLink, linkLabel } from '../lib/share';
  import { longpress } from '../lib/longpress';
  import ProgressRing from './ProgressRing.svelte';

  /**
   * One task in a list, or in the level of a task that has been zoomed into (see ListView). A task with things under
   * it shows how much of that is done, and tapping it goes into it; tapping one without opens its details. The › at
   * the end goes to the task's page either way, which is where subtasks are added.
   */
  let {
    task,
    canEdit,
    canWork = canEdit,
    draggable,
    badges = null,
  }: {
    task: Task;
    /** Everything: owner and editors. */
    canEdit: boolean;
    /** Tick it, at least: a helper can, and cannot do the rest. */
    canWork?: boolean;
    draggable: boolean;
    /** Initials to show instead of names, when many people have tasks on this list. */
    badges?: Map<string, Badge> | null;
  } = $props();

  const today = $derived(app.today());
  const selecting = $derived(app.selecting && canEdit);
  const selected = $derived(app.selected.includes(task.id));
  /** How many tasks are directly under this one (a task can be zoomed into when there is at least one). */
  const kidCount = $derived.by(() => {
    app.version;
    return app.engine!.tasks(task.listId, task.id).length;
  });
  /** How much of everything nested under this task (at every level) is done. */
  const progress = $derived.by(() => {
    app.version;
    return app.engine!.progress(task.id);
  });
  /** A task with nothing under it has a › too, for whoever may give it its first subtask. */
  const canAddUnder = $derived.by(() => {
    app.version;
    return canEdit && app.engine!.depth(task.id) < MAX_TASK_DEPTH;
  });
  const overdue = $derived(!task.completed && task.due !== null && task.due < today);
  const remindAt = $derived.by(() => {
    app.version;
    return app.engine!.reminderAt(task.id);
  });
  const remindExtra = $derived.by(() => {
    app.version;
    return Math.max(0, app.engine!.reminderCount(task.id) - 1);
  });
  const reminderDue = $derived(remindAt !== null && !task.completed && Date.parse(remindAt) <= app.nowMs);
  const assignee = $derived.by(() => {
    app.version;
    return task.assignee ? app.engine!.personLabel(task.assignee) : '';
  });
  /**
   * A task that still has open subtasks shows a ring of how much is done instead of a checkbox: it is finished by
   * finishing what is under it, so there is nothing to tick by accident, and tapping the ring goes into the task.
   * Once it is done it is an ordinary checked box again, so a tap reopens it.
   */
  const ring = $derived(kidCount > 0 && !task.completed);
  const hasMeta = $derived(assignee !== '' || task.due !== null || remindAt !== null || task.url !== null);
  const site = $derived(task.url ? linkLabel(task.url) : '');

  function toggle(done: boolean): void {
    app.toggleDone(task.id, done);
  }

  /**
   * Tapping the row: pick it when selecting. A task with subtasks opens its page; one with none has nothing there to
   * show, so its details open at once, ready to edit (its › is the way to give it a first subtask).
   */
  function activate(): void {
    if (selecting) app.toggleSelect(task.id);
    else if (kidCount > 0) app.zoomInto(task.listId, task.id);
    else {
      if (canEdit) app.tapToEdit(task.id);
      app.openTask(task.listId, task.id);
    }
  }
</script>

<li class="task tree" class:selectable={selecting} class:selected={selecting && selected} class:done={task.completed} class:parent={kidCount > 0} data-id={task.id}>
  <div class="task-line" use:longpress={{ enabled: canEdit && !app.selecting, onpress: () => app.openActions(task.id) }}>
    {#if draggable && !selecting}
      <span class="handle" data-handle aria-label="Drag to reorder" title="Drag to reorder">⠿</span>
    {/if}
    {#if selecting}
      <input class="check select" type="checkbox" checked={selected} aria-label={`Select “${task.title}”`} onchange={() => app.toggleSelect(task.id)} />
    {:else if ring}
      <!-- The row itself announces the progress and does the same thing, so this is only a bigger place to tap. -->
      <button type="button" class="ring-btn" tabindex="-1" aria-hidden="true" onclick={activate}><ProgressRing done={progress.done} total={progress.total} /></button>
    {:else}
      <input
        class="check"
        type="checkbox"
        checked={task.completed}
        disabled={!canWork}
        aria-label={`Mark “${task.title}” ${task.completed ? 'not done' : 'done'}`}
        onchange={(ev) => toggle(ev.currentTarget.checked)}
      />
    {/if}
    <button class="task-main" onclick={activate} aria-label={selecting ? `Select “${task.title}”` : kidCount > 0 ? `Go into “${task.title}”, ${kidCount} ${kidCount === 1 ? 'subtask' : 'subtasks'}, ${progress.done} of ${progress.total} done` : `Open “${task.title}”`}>
      <span class="title">{task.title}</span>
      {#if hasMeta}
        <span class="chips">
          {#if assignee}<WhoChip id={task.assignee} name={assignee} {badges} mine={task.assignee === app.engine!.userId} />{/if}
          {#if task.url}<span class="chip-s">🔗 {site}</span>{/if}
          {#if task.due}<span class="chip-s" class:bad={overdue}>{task.repeat ? '↻ ' : ''}{describeDay(task.due, today)}</span>{/if}
          {#if remindAt}<span class="chip-s" class:bad={reminderDue}>🔔 {describeWhen(remindAt, app.nowMs)}{remindExtra > 0 ? ` +${remindExtra}` : ''}</span>{/if}
        </span>
      {/if}
    </button>
    {#if task.url}
      <a class="open-link" href={task.url} target={isWebLink(task.url) ? '_blank' : undefined} rel="noopener noreferrer" aria-label={`Open the link for “${task.title}”`} title={task.url}>↗</a>
    {/if}
    {#if canEdit && !selecting}
      <button type="button" class="row-more" aria-label={`Actions for “${task.title}”`} title="Actions" onclick={() => app.openActions(task.id)}>⋯</button>
    {/if}
    {#if !selecting && (task.important || (canEdit && !task.completed))}
      <button
        class="star-btn small"
        class:on={task.important}
        disabled={!canEdit}
        aria-pressed={task.important}
        aria-label={task.important ? `Important: “${task.title}”. Tap to remove` : `Mark “${task.title}” as important`}
        title={task.important ? 'Important' : 'Mark as important'}
        onclick={() => app.run(() => app.engine!.setImportant(task.id, !task.important))}>{task.important ? '★' : '☆'}</button>
    {:else}
      <!-- Nothing to show (a done task, a view-only list, or picking several), but the space stays, so the stars and the › after them line up from row to row. -->
      <span class="star-gap" aria-hidden="true"></span>
    {/if}
    {#if kidCount > 0 && !selecting}
      <button type="button" class="zoom-go" tabindex="-1" aria-hidden="true" onclick={activate}>›</button>
    {:else if canAddUnder && !selecting}
      <button type="button" class="zoom-go" aria-label={`Subtasks of “${task.title}”`} title="Add subtasks" onclick={() => app.addFirstSubtask(task.listId, task.id)}>›</button>
    {:else}
      <span class="zoom-gap" aria-hidden="true"></span>
    {/if}
  </div>
</li>
