<script lang="ts">
  import { app } from '../app.svelte';
  import type { Task } from '../lib/engine';
  import { describeDay, describeWhen } from '../lib/when';
  import { hostOf } from '../lib/share';
  import { longpress } from '../lib/longpress';
  import TaskRow from './TaskRow.svelte';

  /**
   * One task in a list, and (when expanded) everything nested under it. `depth` is 1 for a task in the list itself.
   * `gutter` reserves the space for the expand arrow on rows that have nothing under them, so a list that has some
   * nesting lines up; a list with none keeps its rows exactly as they were.
   */
  let {
    task,
    canEdit,
    draggable,
    depth = 1,
    gutter = false,
    open,
    ontoggle,
  }: {
    task: Task;
    canEdit: boolean;
    draggable: boolean;
    depth?: number;
    gutter?: boolean;
    open: (id: string) => boolean;
    ontoggle: (id: string) => void;
  } = $props();

  const today = $derived(app.today());
  const selecting = $derived(app.selecting && canEdit);
  const selected = $derived(app.selected.includes(task.id));
  const kids = $derived.by(() => {
    app.version;
    return app.engine!.tasks(task.listId, task.id);
  });
  /** How much of everything nested under this task (at every level) is done. */
  const progress = $derived.by(() => {
    app.version;
    return app.engine!.progress(task.id);
  });
  /** Whether any of the subtasks has something under it, so they should leave room for the arrow to line up. */
  const kidsGutter = $derived.by(() => {
    app.version;
    return kids.some((k) => app.engine!.tasks(k.listId, k.id).length > 0);
  });
  const expanded = $derived(kids.length > 0 && open(task.id));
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
    return task.assignee ? app.engine!.personName(task.assignee) : '';
  });
  const hasMeta = $derived(assignee !== '' || progress.total > 0 || task.due !== null || remindAt !== null || task.url !== null);
  const site = $derived(task.url ? hostOf(task.url) : '');

  function toggle(done: boolean): void {
    app.toggleDone(task.id, done);
  }
</script>

<li class="task tree" class:selectable={selecting} class:selected={selecting && selected} class:done={task.completed} class:nested={depth > 1} class:parent={kids.length > 0} data-id={task.id} data-depth={depth}>
  <div class="task-line" use:longpress={{ enabled: canEdit && !app.selecting && !draggable, onpress: () => app.openActions(task.id) }}>
    {#if draggable}
      <span class="handle" data-handle aria-label="Drag to reorder" title="Drag to reorder">⠿</span>
    {/if}
    {#if kids.length > 0}
      <button
        type="button"
        class="expander"
        class:open={expanded}
        aria-expanded={expanded}
        aria-label={`${expanded ? 'Hide' : 'Show'} the ${kids.length} ${kids.length === 1 ? 'subtask' : 'subtasks'} of “${task.title}”`}
        onclick={() => ontoggle(task.id)}><span aria-hidden="true">›</span></button
      >
    {:else if gutter}
      <span class="expander-gap" aria-hidden="true"></span>
    {/if}
    {#if selecting}
      <input class="check select" type="checkbox" checked={selected} aria-label={`Select “${task.title}”`} onchange={() => app.toggleSelect(task.id)} />
    {:else}
      <input
        class="check"
        type="checkbox"
        checked={task.completed}
        disabled={!canEdit}
        aria-label={`Mark “${task.title}” ${task.completed ? 'not done' : 'done'}`}
        onchange={(ev) => toggle(ev.currentTarget.checked)}
      />
    {/if}
    <button class="task-main" onclick={() => (selecting ? app.toggleSelect(task.id) : app.openTask(task.listId, task.id))} aria-label={selecting ? `Select “${task.title}”` : `Open “${task.title}”`}>
      <span class="title">{task.title}</span>
      {#if hasMeta}
        <span class="chips">
          {#if assignee}<span class="chip-s" class:mine={task.assignee === app.engine!.userId} title="Assigned to {assignee}">👤 {assignee}</span>{/if}
          {#if task.url}<span class="chip-s">🔗 {site}</span>{/if}
          {#if progress.total > 0}<span class="chip-s" title="Done, counting everything nested under it">☑ {progress.done}/{progress.total}</span>{/if}
          {#if task.due}<span class="chip-s" class:bad={overdue}>{task.repeat ? '↻ ' : ''}{describeDay(task.due, today)}</span>{/if}
          {#if remindAt}<span class="chip-s" class:bad={reminderDue}>🔔 {describeWhen(remindAt, app.nowMs)}{remindExtra > 0 ? ` +${remindExtra}` : ''}</span>{/if}
        </span>
      {/if}
    </button>
    {#if task.url}
      <a class="open-link" href={task.url} target="_blank" rel="noopener noreferrer" aria-label={`Open the link for “${task.title}”`} title={task.url}>↗</a>
    {/if}
    {#if canEdit && !selecting}
      <button type="button" class="row-more" aria-label={`Actions for “${task.title}”`} title="Actions" onclick={() => app.openActions(task.id)}>⋯</button>
    {/if}
    {#if task.important || (canEdit && !task.completed && depth === 1)}
      <button
        class="star-btn small"
        class:on={task.important}
        disabled={!canEdit}
        aria-pressed={task.important}
        aria-label={task.important ? `Important: “${task.title}”. Tap to remove` : `Mark “${task.title}” as important`}
        title={task.important ? 'Important' : 'Mark as important'}
        onclick={() => app.run(() => app.engine!.setImportant(task.id, !task.important))}>{task.important ? '★' : '☆'}</button>
    {/if}
  </div>
  {#if expanded}
    <ul class="subtree" role="group" aria-label={`Subtasks of “${task.title}”`}>
      {#each kids as kid (kid.id)}
        <TaskRow task={kid} {canEdit} draggable={false} depth={depth + 1} gutter={kidsGutter} {open} {ontoggle} />
      {/each}
    </ul>
  {/if}
</li>
