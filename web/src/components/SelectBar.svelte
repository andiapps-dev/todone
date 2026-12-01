<script lang="ts">
  // The bar at the bottom while picking several tasks: what can be done to all of them at once. Every action has
  // an Undo, and finishing one ends the selection.
  import { app } from '../app.svelte';
  import { alsoDone, describeCompletion } from '../lib/completion';
  import Icon from './Icon.svelte';
  import DateMenu from './DateMenu.svelte';
  import Menu from './Menu.svelte';
  import MovePicker from './MovePicker.svelte';
  import Sheet from './Sheet.svelte';

  /** While the list is filtered, the only tasks "Select all" may pick. */
  // `all`: on a page across lists, what "Select all" picks (in a list it is the level the first pick is on).
  let { showing, all }: { showing?: string[]; all?: string[] } = $props();

  const e = () => app.engine!;
  const tasks = $derived.by(() => {
    app.version;
    return app.selected.map((id) => e().task(id)).filter((t) => t !== undefined && !t.deleted);
  });
  const n = $derived(tasks.length);
  /** Whether there is anywhere the picked tasks could be moved to. */
  const canMove = $derived.by(() => {
    app.version;
    return tasks.length > 0 && e().moveTargets(tasks[0]!.listId, true).length > 0;
  });
  let moving = $state(false);
  const allStarred = $derived(tasks.length > 0 && tasks.every((t) => t!.important));
  const plural = (k: number, one: string, many: string): string => `${k} ${k === 1 ? one : many}`;

  /** Run an action over the selection, finish selecting, and offer one Undo for the lot. */
  function act(fn: () => { message: string; undo: () => void } | null): void {
    app.run(() => {
      const r = fn();
      app.endSelect();
      if (r) app.say(r.message, () => app.run(r.undo));
    });
  }
  const ids = (): string[] => tasks.map((t) => t!.id);

  function done(): void {
    act(() => {
      const undos: (() => void)[] = [];
      const parents = new Set<string>(); // tasks that were finished because their last subtask was
      let count = 0;
      for (const t of tasks) {
        if (t!.completed) continue;
        const r = e().complete(t!.id, true, app.today());
        r.also.forEach((p) => parents.add(p));
        undos.push(r.undo);
        count++;
      }
      const extra = parents.size > 0 ? `. ${describeCompletion({ next: null, also: [...parents], reopened: [] }, app.today())}` : '';
      return count === 0 ? null : { message: `Marked ${plural(count, 'task', 'tasks')} done${extra}`, undo: () => undos.reverse().forEach((u) => u()) };
    });
  }
  function schedule(date: string | null): void {
    act(() => {
      const { count, undo } = e().reschedule(ids(), date);
      return count === 0 ? null : { message: date ? `Scheduled ${plural(count, 'task', 'tasks')}` : `Cleared the date on ${plural(count, 'task', 'tasks')}`, undo };
    });
  }
  function star(): void {
    const want = !allStarred;
    act(() => {
      const changed = tasks.filter((t) => t!.important !== want).map((t) => t!.id);
      for (const id of changed) e().setImportant(id, want);
      return changed.length === 0 ? null : { message: want ? `Marked ${plural(changed.length, 'task', 'tasks')} important` : `Removed ${plural(changed.length, 'task', 'tasks')} from Important`, undo: () => changed.forEach((id) => e().setImportant(id, !want)) };
    });
  }
  /** Pick every task on the level of the first one picked (its list, or the task it is under), of those showing. */
  function selectAll(): void {
    if (all) {
      app.selected = [...all];
      return;
    }
    const first = tasks[0];
    if (!first) return;
    app.selected = e()
      .tasks(first.listId, first.parentId, 'manual')
      .map((t) => t.id)
      .filter((id) => !showing || showing.includes(id));
  }
  function remove(): void {
    act(() => {
      const list = ids();
      const undo = e().deleteMany(list);
      return { message: alsoDone(`Deleted ${plural(list.length, 'task', 'tasks')}`, undo.also), undo };
    });
  }
  function key(ev: KeyboardEvent): void {
    if (ev.key === 'Escape') app.endSelect();
  }
</script>

<svelte:window onkeydown={key} />

<div class="select-bar" role="toolbar" aria-label="Actions for the selected tasks">
  <div class="sb-top">
    <button type="button" class="icon-btn" aria-label="Cancel selecting" onclick={() => app.endSelect()}><Icon name="x" /></button>
    <span class="count" aria-live="polite">{n === 0 ? 'Pick tasks' : `${n} selected`}</span>
    <button type="button" class="link-btn" disabled={n === 0 && !all?.length} onclick={selectAll}>Select all</button>
  </div>
  <div class="sb-actions">
    <button type="button" class="sb-btn" disabled={n === 0} aria-label="Mark the selected done" title="Mark done" onclick={done}><Icon name="check" /><span>Done</span></button>
    <Menu label="Schedule the selected tasks" triggerClass="sb-btn" up align="left">
      {#snippet trigger()}<Icon name="calendar" /><span>Date</span>{/snippet}
      {#snippet children(close)}
        <DateMenu {close} disabled={n === 0} none onpick={schedule} />
      {/snippet}
    </Menu>
    <button type="button" class="sb-btn" disabled={n === 0} aria-pressed={allStarred} aria-label={allStarred ? 'Remove the selected from Important' : 'Mark the selected as important'} onclick={star}><Icon name="star" /><span>{allStarred ? 'Not important' : 'Important'}</span></button>
    <button type="button" class="sb-btn" disabled={!canMove} aria-label="Move the selected tasks" onclick={() => (moving = true)}><Icon name="move" /><span>Move</span></button>
    <button type="button" class="sb-btn danger" disabled={n === 0} aria-label="Delete the selected tasks" onclick={remove}><Icon name="trash" /><span>Delete</span></button>
  </div>
</div>

{#if moving}
  <Sheet title="Move tasks" onclose={() => (moving = false)}>
    <h2 class="actions-title">Move {n === 1 ? '1 task' : `${n} tasks`}</h2>
    <MovePicker ids={[...app.selected]} onmoved={() => { moving = false; app.endSelect(); }} />
  </Sheet>
{/if}
