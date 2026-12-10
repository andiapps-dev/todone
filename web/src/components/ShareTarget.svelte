<script lang="ts">
  import { onDestroy, onMount } from 'svelte';
  import { app } from '../app.svelte';
  import type { SharePayload } from '../lib/share';
  import { canonicalLink } from '../lib/share';
  import { loadSharePref, planShare, saveSharePref, type AskReason, type SharePref } from '../lib/sharepref';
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

  // deciding: working out whether to save straight away; saved: it is in the list; picking: asking which list.
  let phase = $state<'deciding' | 'saved' | 'picking'>('deciding');
  let pref = $state<SharePref | null>(null);
  let reason = $state<AskReason | ''>('');
  let always = $state(false);
  let done = $state<{ listId: string; name: string; taskId: string; title: string; duplicate: boolean; category: string } | null>(null);
  // After saving straight to the default list the window closes by itself, returning to the app the person was in.
  // If the browser will not close it (it was not opened by a share), say so and offer the way on.
  let stuck = $state(false);
  const timers: ReturnType<typeof setTimeout>[] = [];
  onDestroy(() => timers.forEach(clearTimeout));

  /** A list something can be added to: it is there, the person may edit it, and it is not archived. */
  function usable(id: string): boolean {
    const e = app.engine!;
    return e.listIds().includes(id) && e.canEdit(id) && !e.prefs(id).archived;
  }

  // Lists I may add to: the default first (when there is one), then last used, then by name.
  const targets = $derived.by(() => {
    app.version;
    const e = app.engine!;
    const ids = e.listIds().filter(usable);
    let first = pref?.listId && ids.includes(pref.listId) ? pref.listId : '';
    if (!first) {
      try {
        first = localStorage.getItem(LAST) ?? '';
      } catch {
        /* ignore */
      }
    }
    return ids.map((id) => ({ id, name: e.listName(id) })).sort((a, b) => Number(b.id === first) - Number(a.id === first) || a.name.localeCompare(b.name));
  });

  function remember(id: string): void {
    try {
      localStorage.setItem(LAST, id);
    } catch {
      /* ignore */
    }
  }

  /** What a share starts in when the list has one: its Look at later category (the same default as the browser extension). */
  function defaultCategory(listId: string): { id: string; name: string } | null {
    const c = app.engine!.categories(listId).find((x) => x.name.trim().toLowerCase() === 'look at later');
    return c ? { id: c.id, name: c.name } : null;
  }

  /** Put it in the list. Returns what happened, or null (with `error` set) if it could not be saved. */
  function put(listId: string): { taskId: string; duplicate: boolean; category: string } | null {
    error = '';
    const e = app.engine!;
    const url = payload.url ? canonicalLink(payload.url) : '';
    const dup = url ? e.taskWithUrl(listId, url) : undefined;
    if (dup) return { taskId: dup.id, duplicate: true, category: '' };
    const t = title.trim() || (url ? new URL(url).hostname : '');
    if (!t) {
      error = 'Give it a title.';
      return null;
    }
    try {
      const id = e.addTask(listId, t, { index: 0, url: url || null, description: summary.trim() });
      if (id === null) {
        error = "Couldn't place that; try again.";
        return null;
      }
      const cat = defaultCategory(listId);
      if (cat) e.setCategory([id], cat.id);
      return { taskId: id, duplicate: false, category: cat?.name ?? '' };
    } catch (err) {
      error = (err as Error).message;
      return null;
    }
  }

  /** "Always save to the list I pick": remember it for the phone and the browser extension alike. */
  async function rememberAsDefault(listId: string): Promise<void> {
    const next = { listId, ask: false };
    try {
      await app.api.saveShareSettings(next);
    } catch {
      app.say("Saved, but couldn't remember that list as your default yet.");
      return;
    }
    saveSharePref(app.user!.id, next);
  }

  // The person chose a list from the picker.
  function save(listId: string, name: string): void {
    const r = put(listId);
    if (!r) return;
    remember(listId);
    if (always) void rememberAsDefault(listId);
    if (r.duplicate) {
      app.say(`Already in ${name}.`);
      app.finishShare(`#/l/${listId}/t/${r.taskId}`);
      return;
    }
    app.say(`Saved to ${name}${r.category ? ` · ${r.category}` : ''}.`);
    app.finishShare(`#/l/${listId}`);
  }

  // Straight to the default list, then back to whatever the person was doing.
  function quickSave(listId: string): void {
    const name = app.engine!.listName(listId);
    const r = put(listId);
    if (!r) {
      reason = ''; // it could not be saved: fall back to asking, with the problem shown
      phase = 'picking';
      return;
    }
    remember(listId);
    done = { listId, name, taskId: r.taskId, title: title.trim() || payload.url, duplicate: r.duplicate, category: r.category };
    phase = 'saved';
    // Long enough to read "Saved", short enough to feel instant. If this window cannot be closed, say what to do.
    timers.push(
      setTimeout(() => {
        try {
          window.close();
        } catch {
          /* not allowed here */
        }
        timers.push(setTimeout(() => (stuck = true), 500));
      }, 900),
    );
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

  onMount(async () => {
    const uid = app.user?.id ?? '';
    // What this device last knew, so a share works with no connection...
    const cached = loadSharePref(uid);
    // ...but the choice may have been changed on another device, so give the server a moment to say. A slow or missing
    // connection never holds up a save: after the wait the cached copy is used (and the answer still updates it).
    const asking = app.api
      .shareSettings()
      .then((p) => {
        saveSharePref(uid, p);
        return p;
      })
      .catch(() => null);
    const wait = cached === null ? 1500 : 500;
    const fresh = await Promise.race([asking, new Promise<null>((resolve) => setTimeout(() => resolve(null), wait))]);
    pref = fresh ?? cached;
    const plan = planShare(pref, payload, usable);
    if (plan.kind === 'save') return quickSave(plan.listId);
    reason = plan.reason;
    phase = 'picking';
  });

  const NOTES: Partial<Record<AskReason, string>> = {
    unavailable: "Your usual list isn't available any more. Pick where this one goes.",
  };
</script>

{#if phase === 'deciding'}
  <div class="gate"><p class="dim">Saving…</p></div>
{:else if phase === 'saved' && done}
  <section class="share-done" role="status" aria-live="polite">
    <div class="share-done-mark" aria-hidden="true">✓</div>
    <h1>{done.duplicate ? 'Already in' : 'Saved to'} “{done.name}”{#if done.category && !done.duplicate} · {done.category}{/if}</h1>
    <p class="dim share-done-title">{done.title}</p>
    {#if stuck}<p class="dim small">You can switch back to the app you were in.</p>{/if}
    <div class="row-actions">
      <button class="btn" onclick={() => app.finishShare(`#/l/${done!.listId}/t/${done!.taskId}`)}>Open it</button>
      <button class="btn" onclick={() => app.finishShare()}>Done</button>
    </div>
    <button class="link-btn small" onclick={() => app.finishShare('#/settings/sharing')}>Change where shared things go</button>
  </section>
{:else}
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

  {#if reason && NOTES[reason]}<p class="dim small share-note">{NOTES[reason]}</p>{/if}
  {#if error}<p class="share-error" role="alert">{error}</p>{/if}

  <div class="group-label">Save to</div>
  <ul class="lists share-lists">
    {#each targets as t (t.id)}
      <li>
        <button class="card list-card share-pick" class:default={t.id === pref?.listId} onclick={() => save(t.id, t.name)}>
          <span class="list-name">{t.name}</span>
          {#if t.id === pref?.listId}<span class="dim small">default</span>{/if}
        </button>
      </li>
    {/each}
  </ul>

  <form class="inline-add share-new" onsubmit={saveNew}>
    <span aria-hidden="true">＋</span>
    <input bind:value={newName} placeholder={targets.length ? 'Or a new list, e.g. Watch later' : 'Name a list, e.g. Watch later'} aria-label="New list name" maxlength="200" enterkeyhint="done" autocomplete="off" />
    <button class="btn small primary" type="submit" disabled={!newName.trim()}>Save</button>
  </form>

  {#if !pref?.ask}
    <label class="switch-row share-always">
      <input type="checkbox" bind:checked={always} />
      <span>Always save to the list I pick, without asking <span class="dim small">(change this in Settings)</span></span>
    </label>
  {/if}
{/if}
