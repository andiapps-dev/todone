<script lang="ts">
  import { app } from '../app.svelte';
  import type { SharePayload } from '../lib/share';
  import { canonicalLink } from '../lib/share';
  import SyncStatus from './SyncStatus.svelte';
  import TopBar from './TopBar.svelte';

  let { payload }: { payload: SharePayload } = $props();

  const LAST = 'todone.shareList';
  // The form starts from what was shared; the person then edits their own copy.
  // svelte-ignore state_referenced_locally
  let title = $state(payload.title);
  // svelte-ignore state_referenced_locally
  let summary = $state(payload.summary);
  let newName = $state('');
  let error = $state('');

  // Lists I may add to, with last used first.
  const targets = $derived.by(() => {
    app.version;
    const e = app.engine!;
    const ids = e.listIds().filter((id) => e.canEdit(id) && !e.prefs(id).archived);
    let last = '';
    try {
      last = localStorage.getItem(LAST) ?? '';
    } catch {
      /* ignore */
    }
    return ids.map((id) => ({ id, name: e.listName(id) })).sort((a, b) => Number(b.id === last) - Number(a.id === last) || a.name.localeCompare(b.name));
  });

  function remember(id: string): void {
    try {
      localStorage.setItem(LAST, id);
    } catch {
      /* ignore */
    }
  }

  function save(listId: string, name: string): void {
    error = '';
    const e = app.engine!;
    const url = payload.url ? canonicalLink(payload.url) : '';
    const dup = url ? e.taskWithUrl(listId, url) : undefined;
    if (dup) {
      app.say(`Already in ${name}.`);
      remember(listId);
      app.finishShare(`#/l/${listId}/t/${dup.id}`);
      return;
    }
    const t = title.trim() || (url ? new URL(url).hostname : '');
    if (!t) {
      error = 'Give it a title.';
      return;
    }
    try {
      const id = e.addTask(listId, t, { index: 0, url: url || null, description: summary.trim() });
      if (id === null) {
        error = "Couldn't place that; try again.";
        return;
      }
    } catch (err) {
      error = (err as Error).message;
      return;
    }
    remember(listId);
    app.say(`Saved to ${name}.`);
    app.finishShare(`#/l/${listId}`);
  }

  function saveNew(ev: SubmitEvent): void {
    ev.preventDefault();
    const name = newName.trim();
    if (!name) return;
    const existing = targets.find((t) => t.name.toLowerCase() === name.toLowerCase());
    if (existing) {
      save(existing.id, existing.name);
      return;
    }
    try {
      const id = app.engine!.createList(name);
      save(id, name);
    } catch (err) {
      error = (err as Error).message;
    }
  }
</script>

<TopBar title="Save to a list">
  {#snippet actions()}<SyncStatus /><button class="btn small" onclick={() => app.finishShare()}>Cancel</button>{/snippet}
</TopBar>

<section class="share-card">
  <label class="notes-label" for="share-title">Title</label>
  <input id="share-title" class="share-title" bind:value={title} maxlength="500" autocomplete="off" />
  {#if payload.url}<p class="share-url dim small" title={payload.url}>🔗 {payload.url}</p>{/if}
  <label class="notes-label" for="share-summary">Summary (optional)</label>
  <textarea id="share-summary" class="notes" rows="3" maxlength="10000" bind:value={summary} placeholder="Why you want to come back to it"></textarea>
</section>

{#if error}<p class="share-error" role="alert">{error}</p>{/if}

<div class="group-label">Save to</div>
<ul class="lists share-lists">
  {#each targets as t (t.id)}
    <li><button class="card list-card share-pick" onclick={() => save(t.id, t.name)}><span class="list-name">{t.name}</span></button></li>
  {/each}
</ul>

<form class="inline-add share-new" onsubmit={saveNew}>
  <span aria-hidden="true">＋</span>
  <input bind:value={newName} placeholder={targets.length ? 'Or a new list, e.g. Watch later' : 'Name a list, e.g. Watch later'} aria-label="New list name" maxlength="200" enterkeyhint="done" autocomplete="off" />
  <button class="btn small primary" type="submit" disabled={!newName.trim()}>Save</button>
</form>
