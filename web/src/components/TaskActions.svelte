<script lang="ts">
  // The quick actions for one task, opened by pressing and holding its row (or right-clicking it): schedule it, star
  // it, tick it, copy it, put it under another task, move it to another list, or delete it, without opening it first.
  import { app } from '../app.svelte';
  import { duePresets } from '../lib/when';
  import { describeCompletion } from '../lib/completion';
  import Icon from './Icon.svelte';
  import PickDate from './PickDate.svelte';
  import { isWide } from '../lib/wide';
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
  const dueChoices = $derived(duePresets(app.today()));
  let view = $state<'menu' | 'list' | 'place'>(app.actionsView);
  let destList = $state<string | null>(null);

  const lists = $derived.by(() => {
    app.version;
    return task ? e().moveTargets(task.listId, true).map((id) => ({ id, name: e().listName(id), icon: e().prefs(id).icon, here: id === task.listId })) : [];
  });
  const places = $derived.by(() => {
    app.version;
    return task && destList ? e().moveToListTargets(task.id, destList, true).map((t) => ({ id: t.id, title: t.title, depth: e().depth(t.id), here: t.id === task.parentId })) : [];
  });
  const destName = $derived(destList ? e().listName(destList) : '');
  /** Where it sits among its siblings, in the list's own order, and whether "Move to top" would change anything. */
  const place = $derived.by(() => {
    app.version;
    if (!task || e().sortMode(task.listId) !== 'manual') return null; // only a list in its own order has a top
    const sibs = e().tasks(task.listId, task.parentId, 'manual');
    const i = sibs.findIndex((s) => s.id === task.id);
    return i > 0 ? i : null;
  });
  /** Moving within the list it is in: only its place changes. */
  const sameList = $derived(!!task && destList === task.listId);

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
  function pin(): void {
    const id = taskId;
    const on = !pinned;
    act(() => {
      e().setTaskPinned(id, on);
      return { message: on ? 'Pinned: find it on the home screen' : 'Shortcut removed', undo: () => e().setTaskPinned(id, !on) };
    });
  }
  function copy(): void {
    act(() => {
      const { undo } = e().duplicate(taskId);
      return { message: 'Copied', undo };
    });
  }
  function remove(): void {
    const id = taskId;
    const below = e().descendants(id).length;
    act(() => {
      e().deleteTask(id);
      return { message: below > 0 ? `Deleted it and ${below} subtask${below === 1 ? '' : 's'}` : 'Task deleted', undo: () => e().restoreTask(id) };
    });
  }
  function pickList(listId: string): void {
    destList = listId;
    view = 'place';
  }
  function moveToList(listId: string, name: string, parent: string | null = null, parentTitle = ''): void {
    const within = task!.listId === listId; // read before the move: the old task is gone afterwards
    act(() => {
      const { undo } = e().moveTask(taskId, listId, parent);
      if (within) return { message: parent ? `Moved under “${parentTitle}”` : 'Moved to the top level', undo };
      return { message: parent ? `Moved to ${name}, under “${parentTitle}”` : `Moved to ${name}`, undo };
    });
  }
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

<Sheet title="Task actions" {onclose} {at}>
  {#if task}
    <div class="actions">
      <h2 class="actions-title">{task.title}</h2>
      {#if view === 'menu'}
        {#if canEdit}
          <div class="presets" role="group" aria-label="Schedule">
            {#each dueChoices as c (c.id)}
              <button type="button" class="chip-btn" class:on={task.due === c.date} onclick={() => setDue(c.date)}>{c.label}</button>
            {/each}
            <PickDate onpick={setDue} />
            {#if task.due}<button type="button" class="chip-btn" onclick={() => setDue(null)}>No date</button>{/if}
          </div>
          <div class="action-list">
            <button type="button" onclick={done}><Icon name={task.completed ? 'undo' : 'check'} /><span>{task.completed ? 'Mark not done' : 'Mark done'}</span></button>
            <button type="button" onclick={star}><Icon name="star" /><span>{task.important ? 'Remove from Important' : 'Mark as important'}</span></button>
            <hr class="action-sep" />
            {#if inList && place !== null}<button type="button" onclick={toTop}><Icon name="top" /><span>Move to top</span></button>{/if}
            {#if lists.length > 0}<button type="button" onclick={() => (view = 'list')}><Icon name="move" /><span>Move…</span></button>{/if}
            <button type="button" onclick={copy}><Icon name="copy" /><span>Duplicate</span></button>
            <button type="button" onclick={pin}><Icon name="pin" /><span>{pinned ? 'Remove shortcut' : 'Pin as shortcut'}</span></button>
            <hr class="action-sep" />
            {#if canSelect}<button type="button" onclick={select}><Icon name="checksquare" /><span>Select several</span></button>{/if}
            {#if !app.actionsFromDetails}<button type="button" onclick={open}><Icon name="info" /><span>Open details</span></button>{/if}
            <hr class="action-sep" />
            <button type="button" class="danger" onclick={remove}><Icon name="trash" /><span>Delete</span></button>
          </div>
        {:else}
          <div class="action-list">
            <button type="button" onclick={pin}><Icon name="pin" /><span>{pinned ? 'Remove shortcut' : 'Pin as shortcut'}</span></button>
            <button type="button" onclick={open}><Icon name="info" /><span>Open details</span></button>
          </div>
        {/if}
      {:else if view === 'list'}
        <button type="button" class="link-btn" onclick={() => (view = 'menu')}>‹ Back</button>
        <div class="action-list" role="group" aria-label="Move to">
          {#each lists as l (l.id)}<button type="button" onclick={() => pickList(l.id)}>{l.icon} {l.name}{l.here ? ' (this list)' : ''}</button>{/each}
        </div>
      {:else}
        <button type="button" class="link-btn" onclick={() => (view = 'list')}>‹ Back</button>
        <p class="dim small place-head">Where in {destName}?</p>
        <div class="action-list place-list" role="group" aria-label="Place in {destName}">
          {#if !sameList || task.parentId !== null}<button type="button" onclick={() => moveToList(destList!, destName)}>{sameList ? `Top level of ${destName}` : `Top of ${destName}`}</button>{/if}
          {#each places as t (t.id)}
            <button type="button" class="place-row" class:here={t.here} disabled={t.here && sameList} style:padding-left={`${12 + Math.min(t.depth - 1, 6) * 20}px`} onclick={() => moveToList(destList!, destName, t.id, t.title)}>
              {#if t.depth > 1}<span class="place-elbow" aria-hidden="true">↳</span>{/if}<span class="place-title">{t.title}</span>{#if t.here && sameList}<span class="place-here">where it is now</span>{/if}
            </button>
          {/each}
        </div>
        <p class="dim small">It moves with everything under it and your own reminders. Places that would make it go past the nesting limit are not shown.</p>
      {/if}
    </div>
  {:else}
    <p class="dim">That task is no longer there.</p>
  {/if}
</Sheet>
