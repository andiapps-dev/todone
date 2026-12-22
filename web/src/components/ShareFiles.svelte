<script lang="ts">
  // Files shared to ToDone from the phone's share sheet (a screenshot, a photo, a PDF): put them on a new task, or on a task
  // that is already there. The service worker kept the files (see lib/sharefiles.ts); nothing is saved until a choice is made.
  import { onMount } from 'svelte';
  import { app } from '../app.svelte';
  import type { SharePayload } from '../lib/share';
  import { sizeLabel } from '../lib/attachments';
  import { clearSharedFiles, takeSharedFiles } from '../lib/sharefiles';
  import TopBar from './TopBar.svelte';

  let { payload }: { payload: SharePayload } = $props();
  const e = () => app.engine!;

  let files = $state<File[]>([]);
  let loaded = $state(false);
  let busy = $state(false);
  let error = $state('');
  let mode = $state<'new' | 'existing'>('new');
  // svelte-ignore state_referenced_locally
  let title = $state(payload.title || payload.summary);
  let listId = $state('');
  let find = $state('');

  const room = $derived(e().attachmentLimits?.maxPerTask ?? 0);
  /** Lists a new task can be made in (to edit), or a file put on a task in (to work on). */
  const lists = $derived.by(() => {
    app.version;
    const ok = (id: string) => (mode === 'new' ? e().canEdit(id) : e().canWork(id)) && !e().prefs(id).archived;
    return e().listIds().filter(ok).map((id) => ({ id, name: e().listName(id) })).sort((a, b) => a.name.localeCompare(b.name));
  });
  const tasks = $derived.by(() => {
    app.version;
    if (mode !== 'existing' || !listId) return [];
    const q = find.trim().toLowerCase();
    return e().openTasks(listId).filter((t) => !q || t.title.toLowerCase().includes(q)).slice(0, 40);
  });

  onMount(async () => {
    files = await takeSharedFiles();
    loaded = true;
    if (!title.trim() && files.length > 0) title = files[0].name.replace(/\.[a-z0-9]{1,5}$/i, '');
    if (!e().attachmentLimits) error = 'This server does not keep attachments.';
  });
  $effect(() => {
    if (!lists.some((l) => l.id === listId)) listId = lists[0]?.id ?? '';
  });

  async function finish(taskId: string, listOf: string): Promise<void> {
    let failed = '';
    for (const f of files) {
      const why = await e().attach(taskId, f);
      if (why) {
        failed = why;
        break;
      }
    }
    await clearSharedFiles();
    if (failed) app.say(`Saved, but ${failed.charAt(0).toLowerCase()}${failed.slice(1)}`);
    else app.say(files.length === 1 ? 'Attached' : `Attached ${files.length} files`);
    app.finishShare(`#/l/${listOf}/t/${taskId}`);
  }

  async function onNew(ev: SubmitEvent): Promise<void> {
    ev.preventDefault();
    if (busy) return;
    const name = title.trim();
    if (!name) {
      error = 'Give the task a title.';
      return;
    }
    busy = true;
    error = '';
    try {
      const id = e().addTask(listId, name, { index: 0, url: payload.url || null, description: payload.title && payload.summary ? payload.summary : '' });
      if (id === null) {
        error = "Couldn't place that; try again.";
        return;
      }
      await finish(id, listId);
    } catch (err) {
      error = (err as Error).message;
    } finally {
      busy = false;
    }
  }

  async function onExisting(taskId: string): Promise<void> {
    if (busy) return;
    busy = true;
    error = '';
    try {
      const have = e().attachmentCount(taskId);
      if (room > 0 && have + files.length > room) {
        error = `That task has ${have} of its ${room} files already.`;
        return;
      }
      await finish(taskId, listId);
    } finally {
      busy = false;
    }
  }

  async function cancel(): Promise<void> {
    await clearSharedFiles();
    app.finishShare();
  }
</script>

<TopBar title="Attach to a task" plain>
  {#snippet actions()}<button class="btn small" onclick={cancel}>Cancel</button>{/snippet}
</TopBar>

<section class="share-card">
  {#if !loaded}
    <p class="dim">Getting the files…</p>
  {:else if files.length === 0}
    <p class="share-error" role="alert">The files did not come through. Try sharing them again.</p>
  {:else}
    <ul class="share-files" aria-label="Files shared">
      {#each files as f, i (i)}<li><span aria-hidden="true">📎</span> {f.name} <span class="dim small">{sizeLabel(f.size)}</span></li>{/each}
    </ul>
  {/if}
  {#if payload.url}<p class="share-url dim small" title={payload.url}>🔗 {payload.url}</p>{/if}
</section>

{#if error}<p class="share-error" role="alert">{error}</p>{/if}

{#if loaded && files.length > 0 && e().attachmentLimits}
  <div class="share-mode" role="group" aria-label="Where the files go">
    <button type="button" class="chip-btn" class:on={mode === 'new'} aria-pressed={mode === 'new'} onclick={() => (mode = 'new')}>A new task</button>
    <button type="button" class="chip-btn" class:on={mode === 'existing'} aria-pressed={mode === 'existing'} onclick={() => (mode = 'existing')}>A task that is there</button>
  </div>

  {#if lists.length === 0}
    <p class="dim share-note">{mode === 'new' ? 'There is no list you can add tasks to.' : 'There is no list you can attach files in.'}</p>
  {:else}
    <label class="notes-label" for="share-files-list">In the list</label>
    <select id="share-files-list" bind:value={listId}>
      {#each lists as l (l.id)}<option value={l.id}>{l.name}</option>{/each}
    </select>

    {#if mode === 'new'}
      <form class="share-card" onsubmit={onNew}>
        <label class="notes-label" for="share-files-title">Task title</label>
        <input id="share-files-title" class="share-title" bind:value={title} maxlength="500" autocomplete="off" enterkeyhint="done" />
        <button class="btn primary" type="submit" disabled={busy}>{busy ? 'Attaching…' : 'Create task and attach'}</button>
      </form>
    {:else}
      <label class="notes-label" for="share-files-find">Find a task</label>
      <input id="share-files-find" bind:value={find} placeholder="Part of its name" autocomplete="off" />
      <ul class="lists share-lists">
        {#each tasks as t (t.id)}
          <li><button class="card list-card share-pick" disabled={busy} onclick={() => onExisting(t.id)}><span class="list-name">{t.title}</span></button></li>
        {:else}
          <li class="dim share-note">{find ? 'No task matches.' : 'Nothing to do in this list.'}</li>
        {/each}
      </ul>
    {/if}
  {/if}
{/if}
