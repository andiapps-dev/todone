<script lang="ts">
  import { app } from '../app.svelte';
  import type { Task } from '../lib/engine';
  import { describeDay, describeWhen } from '../lib/when';
  import { hostOf } from '../lib/share';

  let { task, subs, canEdit, draggable }: { task: Task; subs: Task[]; canEdit: boolean; draggable: boolean } = $props();

  const today = $derived(app.today());
  const doneSubs = $derived(subs.filter((s) => s.completed).length);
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
  const hasMeta = $derived(subs.length > 0 || task.due !== null || remindAt !== null || task.url !== null);
  const site = $derived(task.url ? hostOf(task.url) : '');

  function toggle(done: boolean): void {
    app.run(() => app.engine!.setCompleted(task.id, done));
  }
</script>

<li class="task" class:done={task.completed} data-id={task.id}>
  {#if draggable}
    <span class="handle" data-handle aria-label="Drag to reorder" title="Drag to reorder">⠿</span>
  {/if}
  <input
    class="check"
    type="checkbox"
    checked={task.completed}
    disabled={!canEdit}
    aria-label={`Mark “${task.title}” ${task.completed ? 'not done' : 'done'}`}
    onchange={(ev) => toggle(ev.currentTarget.checked)}
  />
  <button class="task-main" onclick={() => app.openTask(task.listId, task.id)} aria-label={`Open “${task.title}”`}>
    <span class="title">{task.title}</span>
    {#if hasMeta}
      <span class="chips">
        {#if task.url}<span class="chip-s">🔗 {site}</span>{/if}
        {#if subs.length > 0}<span class="chip-s">☑ {doneSubs}/{subs.length}</span>{/if}
        {#if task.due}<span class="chip-s" class:bad={overdue}>{describeDay(task.due, today)}</span>{/if}
        {#if remindAt}<span class="chip-s" class:bad={reminderDue}>🔔 {describeWhen(remindAt, app.nowMs)}{remindExtra > 0 ? ` +${remindExtra}` : ''}</span>{/if}
      </span>
    {/if}
  </button>
  {#if task.url}
    <a class="open-link" href={task.url} target="_blank" rel="noopener noreferrer" aria-label={`Open the link for “${task.title}”`} title={task.url}>↗</a>
  {/if}
  {#if task.important || (canEdit && !task.completed)}
    <button
      class="star-btn small"
      class:on={task.important}
      disabled={!canEdit}
      aria-pressed={task.important}
      aria-label={task.important ? `Important: “${task.title}”. Tap to remove` : `Mark “${task.title}” as important`}
      title={task.important ? 'Important' : 'Mark as important'}
      onclick={() => app.run(() => app.engine!.setImportant(task.id, !task.important))}>{task.important ? '★' : '☆'}</button>
  {/if}
</li>
