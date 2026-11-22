<script lang="ts">
  // The bar at the bottom while picking several tasks: what can be done to all of them at once. Every action has
  // an Undo, and finishing one ends the selection.
  import { app } from '../app.svelte';
  import { duePresets } from '../lib/when';
  import { describeCompletion } from '../lib/completion';
  import Icon from './Icon.svelte';
  import Menu from './Menu.svelte';

  const e = () => app.engine!;
  const tasks = $derived.by(() => {
    app.version;
    return app.selected.map((id) => e().task(id)).filter((t) => t !== undefined && !t.deleted);
  });
  const n = $derived(tasks.length);
  const choices = $derived(duePresets(app.today()));
  const lists = $derived.by(() => {
    app.version;
    // Moving to another list is for tasks in the list itself (a subtask is moved from inside its parent's task).
    if (tasks.length === 0 || tasks.some((t) => t!.parentId !== null)) return [];
    return e().moveTargets(tasks[0]!.listId).map((id) => ({ id, name: e().listName(id), icon: e().prefs(id).icon }));
  });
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
      return changed.length === 0 ? null : { message: `${want ? 'Starred' : 'Unstarred'} ${plural(changed.length, 'task', 'tasks')}`, undo: () => changed.forEach((id) => e().setImportant(id, !want)) };
    });
  }
  /** The ids in the order they have on the page they were picked from (as given when they do not share a level). */
  function inListOrder(list: string[]): string[] {
    const first = list.length ? e().task(list[0]) : undefined;
    if (!first) return list;
    const order = new Map(e().tasks(first.listId, first.parentId, 'manual').map((t, i) => [t.id, i] as const));
    return [...list].sort((a, b) => (order.get(a) ?? Number.MAX_SAFE_INTEGER) - (order.get(b) ?? Number.MAX_SAFE_INTEGER));
  }
  function move(listId: string, name: string): void {
    act(() => {
      // Each task lands at the top of the other list, so move them last-first: they arrive in the order they had here.
      const undos = inListOrder(ids()).reverse().map((id) => e().moveTask(id, listId).undo);
      return { message: `Moved ${plural(undos.length, 'task', 'tasks')} to ${name}`, undo: () => undos.reverse().forEach((u) => u()) };
    });
  }
  function remove(): void {
    act(() => {
      const list = ids();
      const undo = e().deleteMany(list);
      return { message: `Deleted ${plural(list.length, 'task', 'tasks')}`, undo };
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
  </div>
  <div class="sb-actions">
    <button type="button" class="sb-btn" disabled={n === 0} aria-label="Mark the selected done" title="Mark done" onclick={done}><Icon name="check" /><span>Done</span></button>
    <Menu label="Schedule the selected tasks" triggerClass="sb-btn" up align="left">
      {#snippet trigger()}<Icon name="calendar" /><span>Date</span>{/snippet}
      {#snippet children(close)}
        {#each choices as c (c.id)}<button role="menuitem" disabled={n === 0} onclick={() => { close(); schedule(c.date); }}>{c.label}</button>{/each}
        <button role="menuitem" disabled={n === 0} onclick={() => { close(); schedule(null); }}>No date</button>
      {/snippet}
    </Menu>
    <button type="button" class="sb-btn" disabled={n === 0} aria-pressed={allStarred} aria-label={allStarred ? 'Remove the selected from Important' : 'Mark the selected as important'} onclick={star}><Icon name="star" /><span>{allStarred ? 'Unstar' : 'Star'}</span></button>
    {#if lists.length > 0}
      <Menu label="Move the selected tasks to another list" triggerClass="sb-btn" up>
        {#snippet trigger()}<Icon name="move" /><span>Move</span>{/snippet}
        {#snippet children(close)}
          {#each lists as l (l.id)}<button role="menuitem" disabled={n === 0} onclick={() => { close(); move(l.id, l.name); }}>{l.icon} {l.name}</button>{/each}
        {/snippet}
      </Menu>
    {/if}
    <button type="button" class="sb-btn danger" disabled={n === 0} aria-label="Delete the selected tasks" onclick={remove}><Icon name="trash" /><span>Delete</span></button>
  </div>
</div>
