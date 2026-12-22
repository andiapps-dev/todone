<script lang="ts">
  import Icon from './Icon.svelte';
  import type { Badge } from '../lib/whose';
  import WhoChip from './WhoChip.svelte';
  import { app, listHash } from '../app.svelte';
  import { tick, type Snippet } from 'svelte';
  import type { Task } from '../lib/engine';
  import { MAX_TASK_DEPTH } from '../lib/schema';
  import { nextDueUntil } from '../lib/recurtask';
  import { describeDay, describeWhen } from '../lib/when';
  import { isWebLink, linkLabel } from '../lib/share';
  import { longpress } from '../lib/longpress';
  import ProgressRing from './ProgressRing.svelte';

  /**
   * One task in a list, or in the level of a task that has been zoomed into (see ListView). A task with things under
   * it shows how much of that is done, and tapping it goes into it; tapping one without opens its details. The › at
   * the end goes to the task's page either way, which is where subtasks are added.
   *
   * Pages that show tasks from many lists (Today, Search, ...) use this same row and pass `from`, which says where the
   * task lives. There its name is a real link, and it is never dragged.
   */
  let {
    task,
    canEdit,
    canWork = canEdit,
    draggable,
    badges = null,
    from,
    headingDay,
    extra,
    below,
    rowClass = '',
    ontick,
    noReminder = false,
    grouped = false,
  }: {
    task: Task;
    /** Everything: owner and editors. */
    canEdit: boolean;
    /** Tick it, at least: a helper can, and cannot do the rest. */
    canWork?: boolean;
    draggable: boolean;
    /** Initials to show instead of names, when many people have tasks on this list. */
    badges?: Map<string, Badge> | null;
    /** On a page across lists: the list (and parent tasks) the task is in. */
    from?: string;
    /** The day the page or its heading already says, so a one-off task due then does not repeat it. */
    headingDay?: string;
    /** More labels, after the task's own. */
    extra?: Snippet;
    /** Buttons under the row (a reminder's). */
    below?: Snippet;
    rowClass?: string;
    /** Instead of the usual ticking, for a page that offers more (Undo, where the row goes away). */
    ontick?: (done: boolean) => void;
    /** The page says which reminder this row is for, so the row leaves its own out. */
    noReminder?: boolean;
    /** The list is shown in sections by category, so the row's category is its section, not a label. */
    grouped?: boolean;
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
    // Across lists, only someone else is worth naming; in a list, mine is marked too.
    if (!task.assignee || (from !== undefined && task.assignee === app.engine!.userId)) return '';
    return app.engine!.personLabel(task.assignee);
  });
  /**
   * A task that still has open subtasks shows a ring of how much is done instead of a checkbox: it is finished by
   * finishing what is under it, so there is nothing to tick by accident, and tapping the ring goes into the task.
   * Once it is done it is an ordinary checked box again, so a tap reopens it. If nothing under it is left to do and it
   * is still open (a repeating task, or two devices that disagreed), it has a checkbox too, or it could not be ticked.
   */
  const ring = $derived(kidCount > 0 && !task.completed && progress.done < progress.total);
  const cat = $derived.by(() => {
    app.version;
    return app.engine!.categoryOf(task);
  });
  /** In a list shown in sections, a task with no category offers to be given one, right where it is. */
  const offerCategory = $derived.by(() => {
    app.version;
    return grouped && !cat && canEdit && !task.completed && !selecting && from === undefined && app.engine!.categories(task.listId).length > 0;
  });
  const showCat = $derived(!!cat && !grouped);
  const showDue = $derived(task.due !== null && (task.due !== headingDay || !!task.repeat));
  /** A repeat that ends, on its last turn: ticking it finishes it, which is worth saying on the row (and only then). */
  const lastTurn = $derived(!!task.repeat && !!task.repeatUntil && !task.completed && nextDueUntil(task.due ?? '', task.repeat, task.repeatEvery, task.repeatDays, task.repeatUntil, today) === null);
  /** How many files it has (waiting ones too): a 📎 on the row. */
  const files = $derived.by(() => {
    app.version;
    return app.engine!.attachmentCount(task.id);
  });
  const hasMeta = $derived(showCat || from !== undefined || !!extra || assignee !== '' || showDue || remindAt !== null || task.url !== null || files > 0);
  const site = $derived(task.url ? linkLabel(task.url) : '');
  // What the row shows besides its title (a date, a reminder, a link, who it is for) is part of its spoken name too, so
  // someone who says what they see on it ("Yesterday") is understood. The list and category are already in the name.
  let chips = $state<HTMLElement>();
  let chipText = $state('');
  $effect(() => {
    app.version;
    app.nowMs;
    task.due;
    task.url;
    files;
    remindAt;
    assignee;
    chipText = chips ? [...chips.children].filter((c) => !c.matches('.path, .cat-chip')).map((c) => (c.textContent ?? '').replace(/\s+/g, ' ').trim()).filter(Boolean).join(' ') : '';
  });
  const label = $derived(
    (selecting ? `Select “${task.title}”` : kidCount > 0 ? `Go into “${task.title}”, ${kidCount} ${kidCount === 1 ? 'subtask' : 'subtasks'}, ${progress.done} of ${progress.total} done` : `Open “${task.title}”`) +
      // The category is shown right after the title, so a name that has it too is one a voice command can say as it reads.
      (showCat ? ` ${cat!.name}` : '') +
      (from === undefined ? '' : `, ${from}`) +
      (chipText ? ` ${chipText}` : ''),
  );

  /**
   * Tick or untick. A repeating task stays open (it moves to its next date), so `task.completed` does not change and
   * Svelte has nothing to redraw: the box would stay ticked in the browser. Put it back to what the task says.
   */
  async function toggle(done: boolean, box: HTMLInputElement): Promise<void> {
    if (ontick) ontick(done);
    else app.toggleDone(task.id, done);
    await tick();
    box.checked = task.completed;
  }

  function follow(ev: MouseEvent): void {
    if (selecting) {
      ev.preventDefault();
      app.toggleSelect(task.id);
    } else app.openFromView(ev, task.listId, task.id);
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

<li class="task tree {rowClass}" class:selectable={selecting} class:selected={selecting && selected} class:done={task.completed} class:parent={kidCount > 0} data-id={task.id}>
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
        onchange={(ev) => toggle(ev.currentTarget.checked, ev.currentTarget)}
      />
    {/if}
    {#snippet body()}
      <span class="title">{task.title}</span>
      {#if hasMeta}
        <span class="chips" bind:this={chips}>
          {#if from !== undefined}<span class="chip-s path" title={from}>{from}</span>{/if}
          {#if showCat}<span class="chip-s cat-chip"><span class="cat-dot" data-cat={cat!.color} aria-hidden="true"></span>{cat!.name}</span>{/if}
          {#if assignee}<WhoChip id={task.assignee} name={assignee} {badges} mine={task.assignee === app.engine!.userId} />{/if}
          {#if task.url}<span class="chip-s">🔗 {site}</span>{/if}
          {#if files > 0}<span class="chip-s" title={`${files} ${files === 1 ? 'file' : 'files'}`}>📎 {files}</span>{/if}
          {#if showDue}<span class="chip-s" class:bad={overdue}>{task.repeat ? '↻ ' : ''}{describeDay(task.due!, today)}{lastTurn ? ' · last one' : ''}</span>{/if}
          {#if remindAt && !noReminder}<span class="chip-s" class:bad={reminderDue}>🔔 {describeWhen(remindAt, app.nowMs)}{remindExtra > 0 ? ` +${remindExtra}` : ''}</span>{/if}
          {@render extra?.()}
        </span>
      {/if}
    {/snippet}
    {#if from === undefined}
      <button class="task-main" onclick={activate} aria-label={label}>{@render body()}</button>
    {:else}
      <a class="task-main" href={listHash(task.listId, { zoom: task.id })} onclick={follow} aria-label={label}>{@render body()}</a>
    {/if}
    {#if offerCategory}
      <button type="button" class="cat-assign" aria-label={`Set a category for “${task.title}”`} onclick={() => app.openActions(task.id, 'category')}><Icon name="tag" size={13} />Category</button>
    {/if}
    {#if from === undefined && task.onTop && !task.completed}
      <span class="kept" role="img" aria-label="Kept on top" title="Kept on top"><Icon name="keeptop" size={16} /></span>
    {/if}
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
  {@render below?.()}
</li>
