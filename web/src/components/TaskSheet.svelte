<script lang="ts">
  import { app } from '../app.svelte';
  import type { Task } from '../lib/engine';
  import { ago } from '../lib/activity';
  import { describeDay, describeWhen, isoToLocalInput, localInputToIso } from '../lib/when';
  import Sheet from './Sheet.svelte';

  let { task, subs, canEdit, hideDoneSubs = false, onclose }: { task: Task; subs: Task[]; canEdit: boolean; hideDoneSubs?: boolean; onclose: () => void } = $props();

  const e = () => app.engine!;
  const remindAt = $derived.by(() => {
    app.version;
    return e().reminderAt(task.id);
  });
  const doneSubs = $derived(subs.filter((s) => s.completed).length);
  const shownSubs = $derived(hideDoneSubs ? subs.filter((s) => !s.completed) : subs);

  const who = $derived.by(() => {
    app.version;
    return e().taskWho(task.id);
  });
  const isSub = $derived(task.parentId !== null);
  const parent = $derived.by(() => {
    app.version;
    return task.parentId ? e().task(task.parentId) : undefined;
  });
  // Each subtask's own due date and reminder, shown beside it.
  const subMeta = $derived.by(() => {
    app.version;
    return new Map(shownSubs.map((s) => [s.id, e().reminderAt(s.id)] as const));
  });

  let subTitle = $state('');
  let editingSub = $state<string | null>(null);
  let subDraft = $state('');

  function saveTitle(ev: Event): void {
    const t = (ev.currentTarget as HTMLInputElement).value.trim();
    if (t && t !== task.title) app.run(() => e().setTitle(task.id, t));
    else (ev.currentTarget as HTMLInputElement).value = task.title;
  }

  function saveNotes(ev: Event): void {
    const d = (ev.currentTarget as HTMLTextAreaElement).value;
    if (d !== task.description) app.run(() => e().setDescription(task.id, d));
  }

  function remove(): void {
    const listId = task.listId;
    app.run(() => {
      e().deleteTask(task.id);
      onclose();
      app.say('Task deleted', () => app.run(() => e().restoreTask(task.id)));
    });
    void listId;
  }

  function addSub(ev: SubmitEvent): void {
    ev.preventDefault();
    const t = subTitle.trim();
    if (!t) return;
    app.run(() => {
      if (e().addTask(task.listId, t, { parent: task.id }) !== null) subTitle = '';
    });
  }

  function bulk(done: boolean): void {
    app.run(() => {
      const n = subs.filter((s) => s.completed !== done).length;
      if (n === 0) return;
      const undo = e().setAllSubtasks(task.id, done);
      app.say(`${done ? 'Checked' : 'Unchecked'} ${n} subtask${n === 1 ? '' : 's'}`, () => app.run(undo));
    });
  }

  function startEditSub(s: Task): void {
    if (!canEdit) return;
    editingSub = s.id;
    subDraft = s.title;
  }

  function finishEditSub(s: Task): void {
    const t = subDraft.trim();
    editingSub = null;
    if (t && t !== s.title) app.run(() => e().setTitle(s.id, t));
  }
</script>

<Sheet title={task.title} {onclose}>
  {#if isSub}
    <button class="link-btn parent-link" onclick={() => app.openTask(task.listId, task.parentId!)}>‹ Part of “{parent?.title ?? 'a task'}”</button>
  {/if}
  <div class="sheet-title-row">
    <input
      class="check"
      type="checkbox"
      checked={task.completed}
      disabled={!canEdit}
      aria-label={task.completed ? 'Mark not done' : 'Mark done'}
      onchange={(ev) => app.run(() => e().setCompleted(task.id, ev.currentTarget.checked))}
    />
    <input class="sheet-title" value={task.title} disabled={!canEdit} aria-label="Task title" maxlength="500" onchange={saveTitle} onkeydown={(ev) => ev.key === 'Enter' && (ev.currentTarget as HTMLInputElement).blur()} />
  </div>

  <textarea class="notes" placeholder="Add notes" aria-label="Notes" rows="2" maxlength="10000" disabled={!canEdit} value={task.description} onchange={saveNotes}></textarea>

  <div class="field-rows">
    <label class="field-row">
      <span class="field-icon" aria-hidden="true">📅</span>
      <span class="field-label">Due date</span>
      <input type="date" value={task.due ?? ''} disabled={!canEdit} aria-label="Due date" onchange={(ev) => app.run(() => e().setDue(task.id, ev.currentTarget.value || null))} />
      {#if task.due && canEdit}<button type="button" class="icon-btn small" aria-label="Clear due date" onclick={(ev) => { ev.preventDefault(); app.run(() => e().setDue(task.id, null)); }}>✕</button>{/if}
    </label>
    <label class="field-row">
      <span class="field-icon" aria-hidden="true">🔔</span>
      <span class="field-label">Remind me</span>
      <input type="datetime-local" value={remindAt ? isoToLocalInput(remindAt) : ''} aria-label="Reminder time" onchange={(ev) => app.run(() => e().setReminder(task.id, localInputToIso(ev.currentTarget.value)))} />
      {#if remindAt}<button type="button" class="icon-btn small" aria-label="Clear reminder" onclick={(ev) => { ev.preventDefault(); app.run(() => e().setReminder(task.id, null)); }}>✕</button>{/if}
    </label>
  </div>

  {#if !isSub}
  <section class="subs-section" aria-label="Subtasks">
    <div class="section-head">
      <h2>Subtasks{subs.length > 0 ? ` · ${doneSubs}/${subs.length}` : ''}</h2>
      {#if canEdit && subs.length > 0}
        <span class="bulk">
          <button class="link-btn" onclick={() => bulk(true)}>Check all</button>
          <button class="link-btn" onclick={() => bulk(false)}>Uncheck all</button>
        </span>
      {/if}
    </div>
    <ul class="sub-list">
      {#each shownSubs as s (s.id)}
        <li class="sub" class:done={s.completed}>
          <input class="check" type="checkbox" checked={s.completed} disabled={!canEdit} aria-label={`Mark “${s.title}” ${s.completed ? 'not done' : 'done'}`} onchange={(ev) => app.run(() => e().setCompleted(s.id, ev.currentTarget.checked))} />
          {#if editingSub === s.id}
            <!-- svelte-ignore a11y_autofocus -->
            <input class="sub-edit" bind:value={subDraft} onblur={() => finishEditSub(s)} onkeydown={(ev) => ev.key === 'Enter' && (ev.currentTarget as HTMLInputElement).blur()} autofocus aria-label="Subtask title" maxlength="500" />
          {:else}
            <button class="sub-title" disabled={!canEdit} onclick={() => startEditSub(s)}>{s.title}</button>
          {/if}
          {#if s.due || subMeta.get(s.id)}
            <span class="chips">
              {#if s.due}<span class="chip-s" class:bad={!s.completed && s.due < app.today()}>{describeDay(s.due, app.today())}</span>{/if}
              {#if subMeta.get(s.id)}<span class="chip-s">🔔 {describeWhen(subMeta.get(s.id)!, app.nowMs)}</span>{/if}
            </span>
          {/if}
          <button class="icon-btn small" aria-label={`Details for “${s.title}”: due date, reminder`} title="Due date & reminder" onclick={() => app.openTask(task.listId, s.id)}>›</button>
          {#if canEdit}
            <button class="icon-btn small" aria-label={`Delete “${s.title}”`} onclick={() => app.run(() => { e().deleteTask(s.id); app.say('Subtask deleted', () => app.run(() => e().restoreTask(s.id))); })}>✕</button>
          {/if}
        </li>
      {/each}
    </ul>
    {#if hideDoneSubs && doneSubs > 0}
      <p class="dim small">{doneSubs} finished {doneSubs === 1 ? 'subtask' : 'subtasks'} hidden (change in the list's Colour, icon &amp; view)</p>
    {/if}
    {#if canEdit}
      <form class="inline-add" onsubmit={addSub}>
        <span aria-hidden="true">＋</span>
        <input bind:value={subTitle} placeholder="Add a subtask" aria-label="New subtask" maxlength="500" enterkeyhint="done" autocomplete="off" />
      </form>
    {/if}
  </section>
  {/if}

  {#if who}
    <p class="who dim small">
      {#if who.completedBy}Completed by <b>{who.completedBy}</b> · {ago(who.completedAtMs!, app.nowMs)}<br />{/if}
      Last changed by <b>{who.changedBy}</b> · {ago(who.changedAtMs, app.nowMs)}
    </p>
  {/if}

  {#if canEdit}
    <button class="delete-btn" onclick={remove}>{isSub ? 'Delete subtask' : 'Delete task'}</button>
  {/if}
</Sheet>
