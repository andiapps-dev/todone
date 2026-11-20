<script lang="ts">
  import { app } from '../app.svelte';
  import { dragSort } from '../lib/dragsort';
  import type { SortMode } from '../lib/engine';
  import Bell from './Bell.svelte';
  import BulkAdd from './BulkAdd.svelte';
  import Composer from './Composer.svelte';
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

  const SORTS: { mode: SortMode; label: string }[] = [
    { mode: 'manual', label: 'My order' },
    { mode: 'alpha', label: 'A → Z' },
    { mode: 'due', label: 'Due date' },
  ];

  const view = $derived.by(() => {
    app.version;
    const e = app.engine!;
    if (!e.listIds().includes(id)) return null;
    const rows = e.tasks(id, null).map((t) => ({ task: t, subs: e.tasks(id, t.id) }));
    return {
      name: e.listName(id),
      role: e.role(id),
      canEdit: e.canEdit(id),
      sort: e.sortMode(id),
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

  let doneOpen = $state(false);
  let showPeople = $state(false);
  let showLook = $state(false);
  let bulk = $state<{ text: string } | null>(null);
  let showActivity = $state(false);
  let renaming = $state(false);
  let renameText = $state('');

  function add(text: string): boolean {
    let ok = true;
    app.run(() => {
      try {
        if (app.engine!.addTask(id, text) === null) {
          app.say("Couldn't place that task; try again.");
          ok = false;
        }
      } catch (e) {
        ok = false;
        throw e;
      }
    });
    return ok;
  }

  function dropped(tid: string, index: number): void {
    app.run(() => {
      if (!app.engine!.reorder(tid, index)) app.say("Couldn't move that task; try again.");
    });
  }

  function clearFinished(): void {
    app.run(() => {
      const { count, undo } = app.engine!.clearFinished(id);
      if (count > 0) app.say(`Cleared ${count} finished ${count === 1 ? 'task' : 'tasks'}`, () => app.run(undo));
    });
  }

  function uncheckAll(): void {
    app.run(() => {
      const { count, undo } = app.engine!.uncheckAll(id);
      if (count > 0) app.say(`Unticked ${count} ${count === 1 ? 'item' : 'items'}`, () => app.run(undo));
    });
  }

  function togglePref(field: 'pinned' | 'archived'): void {
    if (!view) return;
    const now = !view.prefs[field];
    const name = view.name;
    app.run(() => {
      app.engine!.setPrefs(id, { [field]: now });
      if (field === 'archived') {
        if (now) {
          location.hash = '#/';
          app.say(`Archived “${name}”`, () => app.run(() => app.engine!.setPrefs(id, { archived: false })));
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
    app.run(() => {
      app.engine!.deleteList(id);
      location.hash = '#/';
      app.say(`Deleted “${name}”`, () => app.run(() => app.engine!.restoreList(id)));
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
          <div class="menu-label">Sort by</div>
          {#each SORTS as s (s.mode)}
            <button role="menuitemradio" aria-checked={view.sort === s.mode} onclick={() => { close(); app.engine!.setSortMode(id, s.mode); }}>
              <span class="tick">{view.sort === s.mode ? '✓' : ''}</span>{s.label}
            </button>
          {/each}
          {#if view.canEdit}
            <hr />
            <button role="menuitem" onclick={() => { close(); bulk = { text: '' }; }}>Add several…</button>
            {#if view.done.length > 0}
              <button role="menuitem" onclick={() => { close(); uncheckAll(); }}>Untick everything</button>
              <button role="menuitem" onclick={() => { close(); clearFinished(); }}>Clear finished ({view.done.length})</button>
            {/if}
          {/if}
          <hr />
          <button role="menuitem" onclick={() => { close(); togglePref('pinned'); }}>{view.prefs.pinned ? 'Unpin from top' : 'Pin to top'}</button>
          <button role="menuitem" onclick={() => { close(); showActivity = true; }}>Recent activity</button>
          <button role="menuitem" onclick={() => { close(); showLook = true; }}>Colour, icon &amp; view…</button>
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

  {#if view.open.length > 0}
    <ul class="tasks" use:dragSort={{ enabled: view.canEdit && view.sort === 'manual', onDrop: dropped }}>
      {#each view.open as row (row.task.id)}
        <TaskRow task={row.task} subs={row.subs} canEdit={view.canEdit} draggable={view.canEdit && view.sort === 'manual'} />
      {/each}
    </ul>
  {:else if view.done.length > 0}
    <div class="empty-state slim"><p class="empty-title">All done 🎉</p></div>
  {/if}

  {#if view.done.length > 0 && view.prefs.doneMode === 'hide'}
    <p class="hidden-note dim small">{view.done.length} finished {view.done.length === 1 ? 'task' : 'tasks'} hidden · <button class="link-btn" onclick={() => (showLook = true)}>Change</button></p>
  {:else if view.done.length > 0 && view.prefs.doneMode === 'bottom'}
    <ul class="tasks completed inline">
      {#each view.done as row (row.task.id)}
        <TaskRow task={row.task} subs={row.subs} canEdit={view.canEdit} draggable={false} />
      {/each}
    </ul>
  {:else if view.done.length > 0}
    <button class="group-head" aria-expanded={doneOpen} onclick={() => (doneOpen = !doneOpen)}>
      <span class="chev" class:open={doneOpen} aria-hidden="true">›</span>
      Completed
      <span class="count">{view.done.length}</span>
    </button>
    {#if doneOpen}
      <ul class="tasks completed">
        {#each view.done as row (row.task.id)}
          <TaskRow task={row.task} subs={row.subs} canEdit={view.canEdit} draggable={false} />
        {/each}
      </ul>
    {/if}
  {/if}

  {#if view.canEdit}
    <Composer label="New task" placeholder="Add a task" onsubmit={add} onpastelist={(t) => (bulk = { text: t })} />
  {/if}

  {#if showPeople}
    <Sheet title="People" onclose={() => (showPeople = false)}><People listId={id} /></Sheet>
  {/if}

  {#if bulk}
    <Sheet title="Add several tasks" onclose={() => (bulk = null)}><BulkAdd listId={id} initial={bulk.text} onclose={() => (bulk = null)} /></Sheet>
  {/if}

  {#if showActivity}
    <Sheet title="Recent activity" onclose={() => (showActivity = false)}><Activity listId={id} onpick={() => (showActivity = false)} /></Sheet>
  {/if}

  {#if showLook}
    <Sheet title="Look and feel" onclose={() => (showLook = false)}><ListLook listId={id} /></Sheet>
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
{/if}
