<script lang="ts">
  // The bar at the bottom while picking several tasks: what can be done to all of them at once. Every action has
  // an Undo, and finishing one ends the selection.
  import { app } from '../app.svelte';
  import { duePresets } from '../lib/when';
  import { describeCompletion } from '../lib/completion';
  import Icon from './Icon.svelte';
  import PickDate from './PickDate.svelte';
  import Menu from './Menu.svelte';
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
  const choices = $derived(duePresets(app.today()));
  const lists = $derived.by(() => {
    app.version;
    if (tasks.length === 0) return [];
    return e().moveTargets(tasks[0]!.listId, true).map((id) => ({ id, name: e().listName(id), icon: e().prefs(id).icon, here: tasks.every((t) => t!.listId === id) }));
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
      return changed.length === 0 ? null : { message: want ? `Marked ${plural(changed.length, 'task', 'tasks')} important` : `Removed ${plural(changed.length, 'task', 'tasks')} from Important`, undo: () => changed.forEach((id) => e().setImportant(id, !want)) };
    });
  }
  /** The ids in the order they have on the page they were picked from (as given when they do not share a level). */
  function inListOrder(list: string[]): string[] {
    const first = list.length ? e().task(list[0]) : undefined;
    if (!first) return list;
    const order = new Map(e().tasks(first.listId, first.parentId, 'manual').map((t, i) => [t.id, i] as const));
    return [...list].sort((a, b) => (order.get(a) ?? Number.MAX_SAFE_INTEGER) - (order.get(b) ?? Number.MAX_SAFE_INTEGER));
  }
  /** What is picked, without anything whose parent (at any level) is picked too: that one travels with its parent. */
  const roots = (): string[] => {
    const picked = new Set(ids());
    return inListOrder(ids()).filter((id) => {
      for (let p = e().task(id)?.parentId ?? null; p !== null; p = e().task(p)?.parentId ?? null) if (picked.has(p)) return false;
      return true;
    });
  };
  let dest = $state<string | null>(null); // the list picked to move to; its places are then offered
  const places = $derived.by(() => {
    app.version;
    if (!dest) return [];
    const each = roots().map((id) => new Set(e().moveToListTargets(id, dest!).map((t) => t.id)));
    const first = roots()[0];
    return first ? e().moveToListTargets(first, dest).filter((t) => each.every((s) => s.has(t.id))).map((t) => ({ id: t.id, title: t.title, depth: e().depth(t.id) })) : [];
  });
  const destName = $derived(dest ? e().listName(dest) : '');
  /** Moving within the list the tasks are already in (up a level, under another task, or to the top level). */
  const sameList = $derived(!!dest && tasks.length > 0 && tasks.every((t) => t!.listId === dest));
  /** Whether going to the top of the list would change anything: not if every picked task is already there. */
  const topUseful = $derived(!sameList || roots().some((id) => e().task(id)?.parentId !== null));
  function move(listId: string, name: string, parent: string | null = null, parentTitle = ''): void {
    dest = null;
    const here = tasks.every((t) => t!.listId === listId); // read now: once they have moved, nothing is picked in this list any more
    act(() => {
      // Each task lands on top, so move them last-first and they arrive in the order they had here.
      const inPlace = (id: string) => e().task(id)!.listId === listId && e().task(id)!.parentId === parent;
      const list = roots().reverse().filter((id) => !inPlace(id));
      if (list.length === 0) return null;
      const undos = list.map((id) => e().moveTask(id, listId, parent).undo);
      const where = parent ? `under “${parentTitle}”` : 'to the top level';
      return { message: here ? `Moved ${plural(undos.length, 'task', 'tasks')} ${where}` : `Moved ${plural(undos.length, 'task', 'tasks')} to ${name}${parent ? `, under “${parentTitle}”` : ''}`, undo: () => undos.reverse().forEach((u) => u()) };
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
    <button type="button" class="link-btn" disabled={n === 0 && !all?.length} onclick={selectAll}>Select all</button>
  </div>
  <div class="sb-actions">
    <button type="button" class="sb-btn" disabled={n === 0} aria-label="Mark the selected done" title="Mark done" onclick={done}><Icon name="check" /><span>Done</span></button>
    <Menu label="Schedule the selected tasks" triggerClass="sb-btn" up align="left">
      {#snippet trigger()}<Icon name="calendar" /><span>Date</span>{/snippet}
      {#snippet children(close)}
        {#each choices as c (c.id)}<button role="menuitem" disabled={n === 0} onclick={() => { close(); schedule(c.date); }}>{c.label}</button>{/each}
        <PickDate kind="menu-pick" disabled={n === 0} onpick={(d) => { close(); schedule(d); }} />
        <hr />
        <button role="menuitem" disabled={n === 0} onclick={() => { close(); schedule(null); }}>No date</button>
      {/snippet}
    </Menu>
    <button type="button" class="sb-btn" disabled={n === 0} aria-pressed={allStarred} aria-label={allStarred ? 'Remove the selected from Important' : 'Mark the selected as important'} onclick={star}><Icon name="star" /><span>{allStarred ? 'Not important' : 'Important'}</span></button>
    {#if lists.length > 0}
      <Menu label="Move the selected tasks to another list" triggerClass="sb-btn" up>
        {#snippet trigger()}<Icon name="move" /><span>Move</span>{/snippet}
        {#snippet children(close)}
          {#each lists as l (l.id)}<button role="menuitem" disabled={n === 0} onclick={() => { close(); dest = l.id; }}>{l.icon} {l.name}{l.here ? ' (this list)' : ''}</button>{/each}
        {/snippet}
      </Menu>
    {/if}
    <button type="button" class="sb-btn danger" disabled={n === 0} aria-label="Delete the selected tasks" onclick={remove}><Icon name="trash" /><span>Delete</span></button>
  </div>
</div>

{#if dest}
  <Sheet title={sameList ? `Move within ${destName}` : `Move to ${destName}`} onclose={() => (dest = null)}>
    <h2 class="actions-title">{sameList ? 'Move within' : 'Move to'} {destName}</h2>
    <p class="dim small place-head">Where should {roots().length === 1 ? 'this task' : 'these tasks'} go?</p>
    <div class="action-list place-list" role="group" aria-label="Place in {destName}">
      {#if topUseful}<button type="button" onclick={() => move(dest!, destName)}>{sameList ? `Top level of ${destName}` : `Top of ${destName}`}</button>{/if}
      {#each places as t (t.id)}
        <button type="button" class="place-row" style:padding-left={`${12 + Math.min(t.depth - 1, 6) * 20}px`} onclick={() => move(dest!, destName, t.id, t.title)}>
          {#if t.depth > 1}<span class="place-elbow" aria-hidden="true">↳</span>{/if}<span class="place-title">{t.title}</span>
        </button>
      {/each}
    </div>
    <p class="dim small">They move with everything under them and your own reminders. Places that would make them go past the nesting limit are not shown.</p>
  </Sheet>
{/if}
