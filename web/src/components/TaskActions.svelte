<script lang="ts">
  // The quick actions for one task, opened by pressing and holding its row (or right-clicking it): schedule it, star
  // it, tick it, copy it, put it under another task, move it to another list, or delete it, without opening it first.
  import { app } from '../app.svelte';
  import { duePresets } from '../lib/when';
  import { describeCompletion } from '../lib/completion';
  import Icon from './Icon.svelte';
  import Sheet from './Sheet.svelte';

  let { taskId, onclose }: { taskId: string; onclose: () => void } = $props();

  const e = () => app.engine!;
  const task = $derived.by(() => {
    app.version;
    const t = e().task(taskId);
    return t && !t.deleted ? t : null;
  });
  const canEdit = $derived(task ? e().canEdit(task.listId) : false);
  const dueChoices = $derived(duePresets(app.today()));
  let view = $state<'menu' | 'under' | 'list' | 'place'>(app.actionsView);
  let destList = $state<string | null>(null);

  const under = $derived.by(() => {
    app.version;
    return task ? e().moveUnderTargets(task.id).map((t) => ({ id: t.id, title: t.title, depth: e().depth(t.id) })) : [];
  });
  const lists = $derived.by(() => {
    app.version;
    return task ? e().moveTargets(task.listId).map((id) => ({ id, name: e().listName(id), icon: e().prefs(id).icon })) : [];
  });
  const places = $derived.by(() => {
    app.version;
    return task && destList ? e().moveToListTargets(task.id, destList).map((t) => ({ id: t.id, title: t.title, depth: e().depth(t.id) })) : [];
  });
  const destName = $derived(destList ? e().listName(destList) : '');
  const canGoUnder = $derived(!!task && (under.length > 0 || task.parentId !== null));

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
  function moveUnder(parent: string | null, where: string): void {
    act(() => {
      const { undo } = e().moveUnder(taskId, parent);
      return { message: `Moved ${where}`, undo };
    });
  }
  function pickList(listId: string): void {
    destList = listId;
    view = 'place';
  }
  function moveToList(listId: string, name: string, parent: string | null = null, parentTitle = ''): void {
    act(() => {
      const { undo } = e().moveTask(taskId, listId, parent);
      return { message: parent ? `Moved to ${name}, under “${parentTitle}”` : `Moved to ${name}`, undo };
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
    app.openTask(t.listId, t.id);
  }
</script>

<Sheet title="Task actions" {onclose}>
  {#if task}
    <div class="actions">
      <h2 class="actions-title">{task.title}</h2>
      {#if view === 'menu'}
        {#if canEdit}
          <div class="presets" role="group" aria-label="Schedule">
            {#each dueChoices as c (c.id)}
              <button type="button" class="chip-btn" class:on={task.due === c.date} onclick={() => setDue(c.date)}>{c.label}</button>
            {/each}
            {#if task.due}<button type="button" class="chip-btn" onclick={() => setDue(null)}>No date</button>{/if}
          </div>
          <div class="action-list">
            <button type="button" onclick={done}><Icon name={task.completed ? 'undo' : 'check'} /><span>{task.completed ? 'Mark not done' : 'Mark done'}</span></button>
            <button type="button" onclick={star}><Icon name="star" /><span>{task.important ? 'Remove from Important' : 'Mark as important'}</span></button>
            <button type="button" onclick={select}><Icon name="checksquare" /><span>Select several</span></button>
            <button type="button" onclick={copy}><Icon name="copy" /><span>Duplicate</span></button>
            {#if canGoUnder}<button type="button" onclick={() => (view = 'under')}><Icon name="indent" /><span>Move under…</span></button>{/if}
            {#if lists.length > 0}<button type="button" onclick={() => (view = 'list')}><Icon name="move" /><span>Move to another list…</span></button>{/if}
            <button type="button" onclick={open}><Icon name="info" /><span>Open details</span></button>
            <button type="button" class="danger" onclick={remove}><Icon name="trash" /><span>Delete</span></button>
          </div>
        {:else}
          <div class="action-list"><button type="button" onclick={open}><Icon name="info" /><span>Open details</span></button></div>
        {/if}
      {:else if view === 'under'}
        <button type="button" class="link-btn" onclick={() => (view = 'menu')}>‹ Back</button>
        <div class="action-list" role="group" aria-label="Move under">
          {#if task.parentId !== null}<button type="button" onclick={() => moveUnder(null, 'to the top level')}>Top level of the list</button>{/if}
          {#each under as t (t.id)}
            <button type="button" style:padding-left={`${12 + Math.min(t.depth - 1, 6) * 18}px`} onclick={() => moveUnder(t.id, `under “${t.title}”`)}>{t.title}</button>
          {/each}
        </div>
        <p class="dim small">It moves with everything under it. Places that would make it more than four levels deep are not shown.</p>
      {:else if view === 'list'}
        <button type="button" class="link-btn" onclick={() => (view = 'menu')}>‹ Back</button>
        <div class="action-list" role="group" aria-label="Move to">
          {#each lists as l (l.id)}<button type="button" onclick={() => pickList(l.id)}>{l.icon} {l.name}</button>{/each}
        </div>
      {:else}
        <button type="button" class="link-btn" onclick={() => (view = 'list')}>‹ Back</button>
        <div class="action-list" role="group" aria-label="Place in {destName}">
          <button type="button" onclick={() => moveToList(destList!, destName)}>Top of {destName}</button>
          {#each places as t (t.id)}
            <button type="button" style:padding-left={`${12 + Math.min(t.depth - 1, 6) * 18}px`} onclick={() => moveToList(destList!, destName, t.id, t.title)}>{t.title}</button>
          {/each}
        </div>
        <p class="dim small">It moves with everything under it and your own reminders. Places that would make it more than four levels deep are not shown.</p>
      {/if}
    </div>
  {:else}
    <p class="dim">That task is no longer there.</p>
  {/if}
</Sheet>
