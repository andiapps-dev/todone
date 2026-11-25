<script lang="ts">
  import { onMount } from 'svelte';
  import { app } from '../app.svelte';
  import { loadSharePref, saveSharePref, type SharePref } from '../lib/sharepref';

  // Where something shared to ToDone goes: from the phone's share sheet, and from the browser extension. Kept on the
  // server so both agree; a copy is kept on this device so a share still works with no connection.
  let state_ = $state<'loading' | 'ready' | 'offline'>('loading');
  let mode = $state<'ask' | 'list'>('ask');
  let listId = $state('');
  let note = $state('');
  let busy = $state(false);

  /** Lists something can be saved to: ones I may edit, not archived. */
  const lists = $derived.by(() => {
    app.version;
    const e = app.engine!;
    return e
      .listIds()
      .filter((id) => e.canEdit(id) && !e.prefs(id).archived)
      .map((id) => ({ id, name: e.listName(id) }))
      .sort((a, b) => a.name.localeCompare(b.name));
  });

  function apply(p: SharePref): void {
    listId = lists.some((l) => l.id === p.listId) ? p.listId : '';
    mode = listId && !p.ask ? 'list' : 'ask';
  }

  onMount(async () => {
    try {
      const p = await app.api.shareSettings();
      saveSharePref(app.user!.id, p);
      apply(p);
      state_ = 'ready';
    } catch {
      const cached = loadSharePref(app.user?.id ?? '');
      if (cached) apply(cached);
      state_ = 'offline';
    }
  });

  async function save(nextMode: 'ask' | 'list', nextList: string): Promise<void> {
    busy = true;
    note = '';
    // Show the choice at once, and put the old one back if the server refuses, so the screen never says
    // something that was not saved.
    const was = { mode, listId };
    mode = nextMode;
    listId = nextList;
    try {
      const saved = await app.api.saveShareSettings({ listId: nextList, ask: nextMode === 'ask' });
      saveSharePref(app.user!.id, saved);
      note = 'Saved';
    } catch (e) {
      mode = was.mode;
      listId = was.listId;
      note = (e as Error).message;
    } finally {
      busy = false;
    }
  }

  function chooseMode(next: 'ask' | 'list'): void {
    if (next === 'list') void save('list', listId || lists[0]?.id || '');
    else void save('ask', listId);
  }
</script>

<section class="share-pref" aria-label="Where shared things go">
  <h3 class="connect-h">Where shared things go</h3>
  <p class="dim small">When you share a link to ToDone from your phone, or use the browser extension.</p>
  {#if state_ === 'offline'}<p class="dim small" role="status">These settings need a connection; showing what this device last knew.</p>{/if}

  <label class="share-choice">
    <input type="radio" name="share-mode" checked={mode === 'ask'} disabled={busy || state_ !== 'ready'} onchange={() => chooseMode('ask')} aria-label="Ask me which list each time" />
    <span>Ask me which list each time</span>
  </label>
  <label class="share-choice">
    <input type="radio" name="share-mode" checked={mode === 'list'} disabled={busy || state_ !== 'ready' || lists.length === 0} onchange={() => chooseMode('list')} aria-label="Save straight to a list" />
    <span>Save straight to a list, then go back to the app I was in</span>
  </label>
  {#if mode === 'list'}
    <select
      class="share-list"
      aria-label="List for shared things"
      value={listId}
      disabled={busy || state_ !== 'ready'}
      onchange={(ev) => void save('list', ev.currentTarget.value)}
    >
      {#each lists as l (l.id)}<option value={l.id}>{l.name}</option>{/each}
    </select>
  {/if}
  {#if lists.length === 0}<p class="dim small">Make a list first, then you can choose one here.</p>{/if}
  {#if note}<p class="dim small" role="status">{note}</p>{/if}
</section>
