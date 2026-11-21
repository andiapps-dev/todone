<script lang="ts">
  import { SvelteSet } from 'svelte/reactivity';
  import { app } from '../app.svelte';
  import { dragSort } from '../lib/dragsort';
  import { loadOpen, saveOpen } from '../lib/openstate';
  import type { SortMode, Task } from '../lib/engine';
  import Bell from './Bell.svelte';
  import BulkAdd from './BulkAdd.svelte';
  import ImportOutline from './ImportOutline.svelte';
  import Composer from './Composer.svelte';
  import SelectBar from './SelectBar.svelte';
  import TaskActions from './TaskActions.svelte';
  import type { Spoken } from '../lib/spoken';
  import Activity from './Activity.svelte';
  import ListLook from './ListLook.svelte';
  import Menu from './Menu.svelte';
  import People from './People.svelte';
  import SearchButton from './SearchButton.svelte';
  import VoiceButton from './VoiceButton.svelte';
  import Sheet from './Sheet.svelte';
  import SyncStatus from './SyncStatus.svelte';
  import TaskRow from './TaskRow.svelte';
  import TaskSheet from './TaskSheet.svelte';
  import TopBar from './TopBar.svelte';

  let { id, taskId }: { id: string; taskId?: string } = $props();

  // Leaving the list ends picking several tasks and closes any open quick actions.
  $effect(() => () => {
    app.endSelect();
    app.actionsFor = null;
  });

  const SORTS: { mode: SortMode; label: string }[] = [
    { mode: 'manual', label: 'My order' },
    { mode: 'alpha', label: 'A → Z' },
    { mode: 'due', label: 'Due date' },
  ];

  let onlyMine = $state(false); // show just the tasks given to me (shared lists)

  const view = $derived.by(() => {
    app.version;
    const e = app.engine!;
    if (!e.listIds().includes(id)) return null;
    const everyone = e.assignable(id).length > 0;
    const mine = (t: Task): boolean => t.assignee === e.userId || e.descendants(t.id).some((d) => d.assignee === e.userId);
    const rows = e.tasks(id, null).filter((t) => !(onlyMine && everyone) || mine(t)).map((t) => ({ task: t }));
    return {
      name: e.listName(id),
      role: e.role(id),
      canEdit: e.canEdit(id),
      sort: e.sortMode(id),
      shared: everyone,
      prefs: e.prefs(id),
      stats: e.stats(id, app.today()),
      info: e.listInfo(id),
      open: rows.filter((r) => !r.task.completed),
      done: rows.filter((r) => r.task.completed),
    };
  });

  const sheet = $derived.by(() => {
    app.version;
    if (!taskId) return null;
    const e = app.engine!;
    const t = e.task(taskId);
    if (!t || t.deleted || t.listId !== id) return null;
    return { task: t, subs: e.tasks(id, taskId) };
  });

  // Which tasks are expanded to show what is under them: remembered on this device, for this list, and never synced.
  // svelte-ignore state_referenced_locally
  const expanded = new SvelteSet<string>(loadOpen(id));
  const isOpen = (tid: string): boolean => expanded.has(tid);
  const remember = (): void => saveOpen(id, expanded, (tid) => !!app.engine?.task(tid));
  function toggleOpen(tid: string): void {
    if (!expanded.delete(tid)) expanded.add(tid);
    remember();
  }
  /** Every task that has something under it. */
  function parentsInList(): string[] {
    const e = app.engine!;
    return e.searchIndex().filter((i) => i.listId === id && e.tasks(id, i.id).length > 0).map((i) => i.id);
  }
  const someClosed = (): boolean => parentsInList().some((tid) => !expanded.has(tid));
  const someOpen = (): boolean => parentsInList().some((tid) => expanded.has(tid));
  function expandAll(): void {
    for (const tid of parentsInList()) expanded.add(tid);
    remember();
  }
  function collapseAll(): void {
    expanded.clear();
    remember();
  }
  // Opening a task that is nested (from a link, a search result or a reminder) opens the branches above it, so
  // closing its details shows it in place rather than hidden inside a collapsed task.
  $effect(() => {
    if (!taskId || !app.engine) return;
    let changed = false;
    for (const a of app.engine.ancestors(taskId)) {
      if (!expanded.has(a.id)) {
        expanded.add(a.id);
        changed = true;
      }
    }
    if (changed) remember();
  });

  // Drag handles take a third of a phone row, and most visits are not about reordering: they appear only in this mode.
  let reordering = $state(false);

  let doneOpen = $state(false);
  let showPeople = $state(false);
  let showLook = $state(false);
  let bulk = $state<{ text: string } | null>(null);
  let showImport = $state(false);
  let showActivity = $state(false);
  let renaming = $state(false);
  let renameText = $state('');

  const add = (text: string, said: Spoken | null = null): boolean => app.addTyped(id, text, said);

  function dropped(tid: string, index: number): void {
    app.run(() => {
      if (!app.engine!.reorder(tid, index)) app.say("Couldn't move that task; try again.");
    });
  }

  function clearFinished(): void {
    app.run(() => {
      const { count, undo } = app.engine!.clearFinished(id);
      if (count > 0) app.say(`Cleared ${count} done ${count === 1 ? 'task' : 'tasks'}`, () => app.run(undo));
    });
  }

  function uncheckAll(): void {
    app.run(() => {
      const { count, undo } = app.engine!.uncheckAll(id);
      if (count > 0) app.say(`Unchecked ${count} ${count === 1 ? 'item' : 'items'}`, () => app.run(undo));
    });
  }

  function togglePref(field: 'pinned' | 'archived'): void {
    if (!view) return;
    const now = !view.prefs[field];
    const name = view.name;
    // Take the id now: leaving the list below unmounts this screen, and Undo (pressed later) must not read
    // the `id` prop again - by then it follows the route, which no longer names this list.
    const listId = id;
    app.run(() => {
      app.engine!.setPrefs(listId, { [field]: now });
      if (field === 'archived') {
        if (now) {
          location.hash = '#/';
          app.say(`Archived “${name}”`, () => app.run(() => app.engine!.setPrefs(listId, { archived: false })));
        } else app.say(`Restored “${name}”`);
      }
    });
  }

  function startRename(): void {
    renameText = view?.name ?? '';
    renaming = true;
  }

  function finishRename(ev: SubmitEvent): void {
    ev.preventDefault();
    const n = renameText.trim();
    renaming = false;
    if (n && n !== view?.name) app.run(() => app.engine!.renameList(id, n));
  }

  function removeList(): void {
    if (!view || !confirm(`Delete “${view.name}” and everything in it?`)) return;
    const name = view.name;
    const listId = id; // see togglePref: Undo must not read the prop after this screen is gone
    app.run(() => {
      app.engine!.deleteList(listId);
      location.hash = '#/';
      app.say(`Deleted “${name}”`, () => app.run(() => app.engine!.restoreList(listId)));
    });
  }

  const summary = $derived.by(() => {
    if (!view) return '';
    const s = view.stats;
    if (s.tasks === 0) return 'No tasks yet';
    if (s.tasksLeft === 0) return `All ${s.tasks} done`;
    return `${s.tasksLeft} left`;
  });
</script>

{#if !view}
  <TopBar title="" back="#/" />
  <div class="empty-state">
    <p class="empty-title">This list isn't available</p>
    <p class="dim">It may have been deleted, or no longer shared with you.</p>
    <a class="btn" href="#/">Back to lists</a>
  </div>
{:else}
  <TopBar title={view.name} back="#/">
    {#snippet actions()}
      <SearchButton listId={id} /><VoiceButton defaultList={view?.name ?? 'Inbox'} /><Bell /><SyncStatus />
      <Menu label="List options">
        {#snippet children(close)}
          <button role="menuitem" onclick={() => { close(); showPeople = true; }}>{view.role === 'owner' ? 'Share & people' : 'People'}</button>
          {#if view.shared}
            <button role="menuitemcheckbox" aria-checked={onlyMine} onclick={() => { close(); onlyMine = !onlyMine; }}>
              <span class="tick">{onlyMine ? '✓' : ''}</span>Only my tasks
            </button>
          {/if}
          <div class="menu-label">Sort by</div>
          {#each SORTS as s (s.mode)}
            <button role="menuitemradio" aria-checked={view.sort === s.mode} onclick={() => { close(); app.engine!.setSortMode(id, s.mode); }}>
              <span class="tick">{view.sort === s.mode ? '✓' : ''}</span>{s.label}
            </button>
          {/each}
          {#if view.canEdit && view.sort === 'manual' && view.open.length > 1}
            <button role="menuitem" onclick={() => { close(); reordering = !reordering; }}>{reordering ? 'Done reordering' : 'Reorder tasks'}</button>
          {/if}
          {#if view.stats.subtasks > 0}
            <hr />
            {#if someClosed()}<button role="menuitem" onclick={() => { close(); expandAll(); }}>Show all subtasks</button>{/if}
            {#if someOpen()}<button role="menuitem" onclick={() => { close(); collapseAll(); }}>Hide all subtasks</button>{/if}
          {/if}
          {#if view.canEdit}
            <hr />
            <button role="menuitem" onclick={() => { close(); bulk = { text: '' }; }}>Add several…</button>
            <button role="menuitem" onclick={() => { close(); showImport = true; }}>Import a checklist…</button>
            {#if view.done.length > 0}
              <button role="menuitem" onclick={() => { close(); uncheckAll(); }}>Uncheck all</button>
              <button role="menuitem" onclick={() => { close(); clearFinished(); }}>Clear done ({view.done.length})</button>
            {/if}
          {/if}
          <hr />
          <button role="menuitem" onclick={() => { close(); togglePref('pinned'); }}>{view.prefs.pinned ? 'Unpin from top' : 'Pin to top'}</button>
          <button role="menuitem" onclick={() => { close(); showActivity = true; }}>Recent activity</button>
          <button role="menuitem" onclick={() => { close(); showLook = true; }}>List appearance…</button>
          <button role="menuitem" onclick={() => { close(); togglePref('archived'); }}>{view.prefs.archived ? 'Restore from archive' : 'Archive list'}</button>
          {#if view.role === 'owner'}
            <hr />
            <button role="menuitem" onclick={() => { close(); startRename(); }}>Rename list</button>
            <button role="menuitem" class="danger" onclick={() => { close(); removeList(); }}>Delete list</button>
          {/if}
        {/snippet}
      </Menu>
    {/snippet}
  </TopBar>

  <div class="summary">
    <span class="summary-text">
      {summary}{#if view.stats.overdue > 0}<span class="overdue">&nbsp;·&nbsp;{view.stats.overdue} overdue</span>{/if}
    </span>
    {#if view.role !== 'owner'}
      <span class="badge">{view.role === 'viewer' ? 'view only' : `shared by ${view.info?.owner.displayName || view.info?.owner.username}`}</span>
    {/if}
    {#if view.stats.tasks > 0}<span class="bar" aria-hidden="true"><i style:width="{view.stats.percent}%"></i></span>{/if}
  </div>

  {#if view.open.length === 0 && view.done.length === 0}
    <div class="empty-state">
      <p class="empty-title">Nothing here yet</p>
      <p class="dim">{view.canEdit ? 'Add your first task below.' : 'Tasks added to this list will show up here.'}</p>
    </div>
  {/if}

  {#if reordering}
    <div class="reorder-bar" role="status">
      <span>Drag <span aria-hidden="true">⠿</span> to put tasks in order</span>
      <button class="btn small primary" onclick={() => (reordering = false)}>Done</button>
    </div>
  {/if}

  {#if view.open.length > 0}
    <ul class="tasks" use:dragSort={{ enabled: reordering && view.canEdit && view.sort === 'manual', onDrop: dropped }}>
      {#each view.open as row (row.task.id)}
        <TaskRow task={row.task} canEdit={view.canEdit} draggable={reordering && view.canEdit && view.sort === 'manual'} gutter={view.stats.subtasks > 0} open={isOpen} ontoggle={toggleOpen} />
      {/each}
    </ul>
  {:else if view.done.length > 0}
    <div class="empty-state slim"><p class="empty-title">All done 🎉</p></div>
  {/if}

  {#if view.done.length > 0 && view.prefs.doneMode === 'hide'}
    <p class="hidden-note dim small">{view.done.length} done {view.done.length === 1 ? 'task' : 'tasks'} hidden · <button class="link-btn" onclick={() => (showLook = true)}>Change</button></p>
  {:else if view.done.length > 0 && view.prefs.doneMode === 'bottom'}
    <ul class="tasks completed inline">
      {#each view.done as row (row.task.id)}
        <TaskRow task={row.task} canEdit={view.canEdit} draggable={false} gutter={view.stats.subtasks > 0} open={isOpen} ontoggle={toggleOpen} />
      {/each}
    </ul>
  {:else if view.done.length > 0}
    <button class="group-head" aria-expanded={doneOpen} onclick={() => (doneOpen = !doneOpen)}>
      <span class="chev" class:open={doneOpen} aria-hidden="true">›</span>
      Done
      <span class="count">{view.done.length}</span>
    </button>
    {#if doneOpen}
      <ul class="tasks completed">
        {#each view.done as row (row.task.id)}
          <TaskRow task={row.task} canEdit={view.canEdit} draggable={false} gutter={view.stats.subtasks > 0} open={isOpen} ontoggle={toggleOpen} />
        {/each}
      </ul>
    {/if}
  {/if}

  {#if view.canEdit && app.selecting}
    <SelectBar />
  {:else if view.canEdit}
    <Composer label="New task" placeholder="Add a task" smart onsubmit={add} onpastelist={(t) => (bulk = { text: t })} />
  {/if}

  {#if showPeople}
    <Sheet title="People" onclose={() => (showPeople = false)}><People listId={id} /></Sheet>
  {/if}

  {#if bulk}
    <Sheet title="Add several tasks" onclose={() => (bulk = null)}><BulkAdd listId={id} initial={bulk.text} onclose={() => (bulk = null)} /></Sheet>
  {/if}

  {#if showImport}
    <Sheet title="Import a checklist" onclose={() => (showImport = false)}><ImportOutline listId={id} listName={view.name} onclose={() => (showImport = false)} /></Sheet>
  {/if}

  {#if showActivity}
    <Sheet title="Recent activity" onclose={() => (showActivity = false)}><Activity listId={id} onpick={() => (showActivity = false)} /></Sheet>
  {/if}

  {#if showLook}
    <Sheet title="List appearance" onclose={() => (showLook = false)}><ListLook listId={id} /></Sheet>
  {/if}

  {#if renaming}
    <Sheet title="Rename list" onclose={() => (renaming = false)}>
      <form class="rename" onsubmit={finishRename}>
        <h2>Rename list</h2>
        <!-- svelte-ignore a11y_autofocus -->
        <input bind:value={renameText} maxlength="200" aria-label="List name" autofocus />
        <button class="btn primary" type="submit" disabled={!renameText.trim()}>Save</button>
      </form>
    </Sheet>
  {/if}

  {#if sheet}
    {#key sheet.task.id}<TaskSheet task={sheet.task} subs={sheet.subs} canEdit={view.canEdit} hideDoneSubs={view.prefs.hideDoneSubtasks} onclose={() => app.closeTask(id)} />{/key}
  {/if}

  {#if app.actionsFor}
    <TaskActions taskId={app.actionsFor} onclose={() => (app.actionsFor = null)} />
  {/if}
{/if}
