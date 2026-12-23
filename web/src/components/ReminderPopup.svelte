<script lang="ts">
  // Adding or changing a reminder, in a popup over the task so the page behind keeps its size. A short list of one-tap
  // times comes first; the calendar, time and repeat options are only shown when asked for.
  import { onMount, untrack } from 'svelte';
  import { app } from '../app.svelte';
  import type { ReminderEntry } from '../lib/engine';
  import { clockLabel, lastMorning, loadMorning } from '../lib/morning';
  import { popupTimes } from '../lib/reminderpick';
  import { describeWhen } from '../lib/when';
  import ReminderPicker from './ReminderPicker.svelte';
  import Sheet from './Sheet.svelte';
  import TimePick from './TimePick.svelte';

  let { taskId, edit, at, onclose }: { taskId: string; edit?: ReminderEntry; at?: DOMRect; onclose: () => void } = $props();

  const task = $derived.by(() => {
    app.version;
    const t = app.engine!.task(taskId);
    return t && !t.deleted ? t : null;
  });
  // svelte-ignore state_referenced_locally
  let view = $state<'list' | 'custom' | 'dueday'>(edit ? (edit.onDue ? 'dueday' : 'custom') : 'list');
  /** The morning summary time: what "On the due day" means for this person. */
  let morning = $state(lastMorning());
  // svelte-ignore state_referenced_locally
  let dueClock = $state(edit?.onDue ?? '');
  onMount(() => {
    void loadMorning(app.api).then((t) => (morning = t));
  });

  // Who is told. On a task given to someone else the person making the reminder chooses: that person (the default) or
  // themselves. A viewer cannot remind anyone else, and nobody is asked on a task that is theirs or nobody's.
  const assignee = $derived.by(() => {
    app.version;
    const a = task?.assignee ?? null;
    if (!a || a === app.engine!.userId || !task || app.engine!.role(task.listId) === 'viewer') return null;
    return a;
  });
  const assigneeName = $derived(assignee ? app.engine!.personLabel(assignee) : '');
  // svelte-ignore state_referenced_locally
  let toAssignee = $state(edit ? edit.forUser !== null : true);
  $effect(() => {
    const target = assignee && toAssignee ? assignee : null;
    untrack(() => (app.remindFor = target));
  });
  onMount(() => () => (app.remindFor = null));

  const choices = $derived(popupTimes(app.nowMs, app.today(), task?.due ?? null));

  function set(iso: string): void {
    app.remind(taskId, iso);
    onclose();
  }
  const title = $derived(edit ? 'Change reminder' : 'Remind me');
</script>

<Sheet {title} {onclose} {at} popup>
  {#if task}
    <div class="rem-popup">
      <div class="popup-head">
        {#if view !== 'list' && !edit}<button type="button" class="link-btn" aria-label="Back" onclick={() => (view = 'list')}>‹ Back</button>{/if}
        <h2 class="actions-title">{title}</h2>
      </div>
      {#if assignee}
        <div class="rem-for" role="group" aria-label="Who is reminded">
          <span class="dim small">Remind</span>
          <div class="seg">
            <button type="button" class:on={!toAssignee} aria-pressed={!toAssignee} onclick={() => (toAssignee = false)}>Me</button>
            <button type="button" class:on={toAssignee} aria-pressed={toAssignee} onclick={() => (toAssignee = true)}>{assigneeName}</button>
          </div>
        </div>
      {/if}
      {#if view === 'list'}
        <div class="when-list presets" role="group" aria-label="Remind me">
          {#each choices as c (c.id)}
            <button type="button" class="when-item" onclick={() => set(c.iso)}><span>{c.label}</span><span class="dim small">{describeWhen(c.iso, app.nowMs)}</span></button>
          {/each}
          <button type="button" class="when-item" disabled={!task.due} title={task.due ? `On the due day at ${clockLabel(morning)}, your morning summary time` : 'Give the task a due date first'} onclick={() => (view = 'dueday')}>
            <span>{task.due ? 'On the due day…' : 'On the due day (needs a due date)'}</span>
          </button>
          <button type="button" class="when-item more" onclick={() => (view = 'custom')}><span>Pick date & time…</span><span aria-hidden="true">›</span></button>
        </div>
      {:else if view === 'dueday'}
        <p class="dim small">Time on the due day</p>
        <TimePick value={dueClock || morning} onpick={(c) => (dueClock = c)} />
        <button type="button" class="btn primary rem-set" disabled={!task.due} onclick={() => { app.remindOnDue(taskId, dueClock || morning, edit); onclose(); }}>{edit ? 'Save reminder' : 'Set reminder'}</button>
      {:else}
        <ReminderPicker {task} {edit} ondone={onclose} />
      {/if}
    </div>
  {:else}
    <p class="dim">That task is no longer there.</p>
  {/if}
</Sheet>
