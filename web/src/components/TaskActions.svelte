<script lang="ts">
  // The quick actions for one task, opened by pressing and holding its row (or right-clicking it): schedule it, star
  // it, tick it, copy it, put it under another task, move it to another list, or delete it, without opening it first.
  import { app } from '../app.svelte';
  import { describeCompletion } from '../lib/completion';
  import Icon from './Icon.svelte';
  import DateChips from './DateChips.svelte';
  import ReminderPicker from './ReminderPicker.svelte';
  import { quickTimes } from '../lib/reminderpick';
  import { isWide } from '../lib/wide';
  import MovePicker from './MovePicker.svelte';
  import CategoryPicker from './CategoryPicker.svelte';
  import Sheet from './Sheet.svelte';

  let { taskId, onclose }: { taskId: string; onclose: () => void } = $props();

  const e = () => app.engine!;
  // Opened from a page across lists (Today, Search, ...): there is no list on screen to reorder.
  const inList = $derived(app.route.name === 'list');
  const canSelect = $derived(['list', 'today', 'upcoming', 'important', 'search'].includes(app.route.name));
  // With a mouse on a wide screen the menu opens beside the task's row, not as a sheet across the page.
  // svelte-ignore state_referenced_locally
  const at = isWide() && !app.actionsFromDetails ? document.querySelector(`li.task[data-id="${taskId}"] .task-line`)?.getBoundingClientRect() : undefined;
  const task = $derived.by(() => {
    app.version;
    const t = e().task(taskId);
    return t && !t.deleted ? t : null;
  });
  const canEdit = $derived(task ? e().canEdit(task.listId) : false);
  let view = $state<'menu' | 'move' | 'category' | 'remind'>(app.actionsView);
  let picking = $state(false);
  const reminders = $derived.by(() => {
    app.version;
    return task ? e().reminderEntries(task.id).length : 0;
  });
  function remindAt(iso: string): void {
    app.remind(taskId, iso);
    onclose();
  }
  /** The list has categories to choose from, so the task's own can be changed here. */
  const hasCats = $derived.by(() => {
    app.version;
    return !!task && e().categories(task.listId).length > 0;
  });
  const catName = $derived.by(() => {
    app.version;
    return task ? e().categoryOf(task)?.name : undefined;
  });

  /** Whether there is anywhere it could be moved to. */
  const canMove = $derived.by(() => {
    app.version;
    return !!task && e().moveTargets(task.listId, true).length > 0;
  });
  /** Where it sits among its siblings, in the list's own order, and whether "Move to top" would change anything. */
  const place = $derived.by(() => {
    app.version;
    if (!task || e().sortMode(task.listId) !== 'manual') return null; // only a list in its own order has a top
    const sibs = e().tasks(task.listId, task.parentId, 'manual');
    // Offered when something in its own group is above it; the number is its row, for Undo.
    return e().placeInGroup(task.id) > 0 ? sibs.findIndex((s) => s.id === task.id) : null;
  });
  /** Do something to the task, then close; `say` is the message (with Undo when there is one). */
  function act(fn: () => { undo?: () => void; message?: string } | void): void {
    app.run(() => {
      const r = fn();
      onclose();
      if (r?.message) app.say(r.message, r.undo ? () => app.run(r.undo!) : undefined);
    });
  }
  function setDue(date: string | null): void {
    const before = task!.due;
    const id = taskId;
    act(() => {
      e().setDue(id, date);
      return { message: date ? 'Scheduled' : 'Date cleared', undo: () => e().setDue(id, before) };
    });
  }
  function star(): void {
    const id = taskId;
    const on = !task!.important;
    act(() => {
      e().setImportant(id, on);
      return { message: on ? 'Marked important' : 'No longer important', undo: () => e().setImportant(id, !on) };
    });
  }
  function done(): void {
    const id = taskId;
    const want = !task!.completed;
    act(() => {
      const r = e().complete(id, want, app.today());
      return { message: describeCompletion(r, app.today()) ?? (want ? 'Marked done' : 'Marked not done'), undo: r.undo };
    });
  }
  const pinned = $derived.by(() => {
    app.version;
    return e().isTaskPinned(taskId);
  });
  // The menu goes away and the app does the rest (see "What can be done to one task" in app.svelte.ts).
  function andClose(what: (id: string) => void): void {
    const id = taskId; // closing clears the prop
    onclose();
    what(id);
  }
  const pin = (): void => andClose((id) => app.togglePinned(id));
  const keep = (): void => andClose((id) => app.toggleOnTop(id));
  const copy = (): void => andClose((id) => app.duplicateTask(id));
  const remove = (): void => andClose((id) => app.deleteTask(id));
  function toTop(): void {
    const id = taskId;
    const was = place;
    if (was === null) return;
    act(() => {
      e().reorder(id, 0);
      return { message: 'Moved to the top', undo: () => e().reorder(id, was) };
    });
  }
  function select(): void {
    const id = taskId; // closing clears the prop, so take it first
    onclose();
    app.startSelect(id);
  }
  function open(): void {
    const t = task!;
    onclose();
    if (inList) app.openTask(t.listId, t.id);
    else app.openDetailsFromView(t.listId, t.id);
  }
</script>

<Sheet title="Task actions" {onclose} {at} roomy={view !== 'menu'}>
  {#if task}
    <div class="actions">
      <h2 class="actions-title">{task.title}</h2>
      {#if view === 'menu'}
        {#if canEdit}
          <DateChips due={task.due} onpick={setDue} label="Schedule" inputLabel="Pick a due date" />
          <div class="action-list">
            <button type="button" onclick={done}><Icon name={task.completed ? 'undo' : 'check'} /><span>{task.completed ? 'Mark not done' : 'Mark done'}</span></button>
            <button type="button" onclick={star}><Icon name="star" /><span>{task.important ? 'Remove from Important' : 'Mark as important'}</span></button>
            <button type="button" onclick={() => (view = 'remind')}><Icon name="bell" /><span>Remind me…{reminders > 0 ? ` (${reminders} set)` : ''}</span></button>
            <hr class="action-sep" />
            {#if !task.completed}<button type="button" onclick={keep}><Icon name="keeptop" /><span>{task.onTop ? 'Stop keeping on top' : 'Keep on top'}</span></button>{/if}
            {#if inList && place !== null}<button type="button" onclick={toTop}><Icon name="top" /><span>Move to top</span></button>{/if}
            {#if hasCats}<button type="button" onclick={() => (view = 'category')}><Icon name="tag" /><span>Category…{catName ? ` (${catName})` : ''}</span></button>{/if}
            {#if canMove}<button type="button" onclick={() => (view = 'move')}><Icon name="move" /><span>Move…</span></button>{/if}
            <button type="button" onclick={copy}><Icon name="copy" /><span>Duplicate</span></button>
            <button type="button" onclick={pin}><Icon name="pin" /><span>{pinned ? 'Remove shortcut' : 'Pin as shortcut'}</span></button>
            <hr class="action-sep" />
            {#if canSelect}<button type="button" onclick={select}><Icon name="checksquare" /><span>Select tasks</span></button>{/if}
            {#if !app.actionsFromDetails}<button type="button" onclick={open}><Icon name="info" /><span>Open details</span></button>{/if}
            <hr class="action-sep" />
            <button type="button" class="danger" onclick={remove}><Icon name="trash" /><span>Delete</span></button>
          </div>
        {:else}
          <div class="action-list">
            <button type="button" onclick={() => (view = 'remind')}><Icon name="bell" /><span>Remind me…{reminders > 0 ? ` (${reminders} set)` : ''}</span></button>
            <button type="button" onclick={pin}><Icon name="pin" /><span>{pinned ? 'Remove shortcut' : 'Pin as shortcut'}</span></button>
            <button type="button" onclick={open}><Icon name="info" /><span>Open details</span></button>
          </div>
        {/if}
      {:else if view === 'remind'}
        <button type="button" class="link-btn" onclick={() => (view = 'menu')}>‹ Back</button>
        <h3 class="cat-title">Remind me</h3>
        <div class="presets" role="group" aria-label="Remind me">
          {#each quickTimes(app.nowMs, app.today()) as p (p.id)}<button type="button" class="chip-btn" onclick={() => remindAt(p.iso)}>{p.label}</button>{/each}
          <button type="button" class="chip-btn" class:on={picking} aria-expanded={picking} onclick={() => (picking = !picking)}>Pick date & time…</button>
        </div>
        {#if picking}<ReminderPicker {task} ondone={onclose} />{/if}
      {:else if view === 'category'}
        <button type="button" class="link-btn" onclick={() => (view = 'menu')}>‹ Back</button>
        <h3 class="cat-title">Category</h3>
        <CategoryPicker ids={[taskId]} {onclose} />
      {:else}
        <button type="button" class="link-btn" onclick={() => (view = 'menu')}>‹ Back</button>
        <MovePicker ids={[taskId]} onmoved={onclose} />
      {/if}
    </div>
  {:else}
    <p class="dim">That task is no longer there.</p>
  {/if}
</Sheet>
