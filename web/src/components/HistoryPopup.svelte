<script lang="ts">
  // What happened to one task: who changed what, and when. The server keeps it and nothing of it is stored here, so
  // it needs a connection, and says so plainly when there is none.
  import { onMount } from 'svelte';
  import { app } from '../app.svelte';
  import { HttpError } from '../lib/api';
  import { clockOf, describeEntry, historyDays, type HistoryEntry } from '../lib/history';
  import Sheet from './Sheet.svelte';

  let { taskId, at, onclose }: { taskId: string; at?: DOMRect; onclose: () => void } = $props();

  let entries: HistoryEntry[] = $state([]);
  let people: Record<string, string> = $state({});
  let next = $state('');
  let loaded = $state(false);
  let busy = $state(false);
  let problem: '' | 'offline' | 'failed' = $state('');

  const offline = (): boolean => typeof navigator !== 'undefined' && navigator.onLine === false;

  /** The newest page, or with `more` the one after what is showing (which stays if that fails). */
  async function load(more = false): Promise<void> {
    if (busy) return;
    if (offline()) {
      problem = 'offline';
      return;
    }
    busy = true;
    problem = '';
    try {
      // What was changed here and not yet sent goes first, so it is in what comes back.
      if (!more) await app.engine!.sync();
      const page = await app.api.history(taskId, more ? next : '');
      entries = more ? [...entries, ...page.entries] : page.entries;
      people = { ...people, ...page.people };
      next = page.next ?? '';
      loaded = true;
    } catch (e) {
      // "Not found" for a task that is on this screen means the server has not had it yet: there is nothing to show.
      if (e instanceof HttpError && e.status === 404) loaded = true;
      else problem = offline() ? 'offline' : 'failed';
    } finally {
      busy = false;
    }
  }

  onMount(() => {
    void load();
    const back = () => {
      if (problem) void load(loaded);
    };
    window.addEventListener('online', back);
    return () => window.removeEventListener('online', back);
  });

  const task = $derived.by(() => {
    app.version;
    return app.engine!.task(taskId);
  });
  const names = $derived.by(() => {
    app.version;
    const e = app.engine!;
    return {
      me: app.user!.id,
      today: app.today(),
      nowMs: app.nowMs,
      people,
      category: (id: string) => e.category(id)?.name,
      list: (id: string) => (e.listIds().includes(id) ? e.listName(id) : undefined),
    };
  });
  const days = $derived(historyDays(entries, app.today()));
</script>

<Sheet title="History" {onclose} {at} popup>
  <div class="history">
    <div class="popup-head"><h2 class="actions-title">History</h2></div>
    {#each days as day (day.label)}
      <section aria-label={day.label}>
        <h3 class="history-day">{day.label}</h3>
        <ul>
          {#each day.entries as entry (entry.id)}
            {@const line = describeEntry(entry, names)}
            <li class="history-entry">
              <p><b>{line.who}</b> {line.did} <span class="dim small">· {clockOf(entry.at)}{line.mine ? ' · only you see this' : ''}</span></p>
              {#if line.detail}
                <details>
                  <summary class="dim small">Show the text</summary>
                  {#each line.detail as d (d.label)}
                    <p class="small history-text"><span class="dim">{d.label}:</span> {d.text}</p>
                  {/each}
                </details>
              {/if}
            </li>
          {/each}
        </ul>
      </section>
    {/each}

    <div class="history-state" role="status">
      {#if problem === 'offline'}
        <p class="dim">You're offline. {entries.length ? 'Older changes' : 'History'} will show when you're connected.</p>
      {:else if problem === 'failed'}
        <p class="dim">Couldn't load history.</p>
        <button type="button" class="btn" onclick={() => load(loaded)}>Try again</button>
      {:else if busy}
        <p class="dim">Loading…</p>
      {:else if loaded && entries.length === 0}
        <p class="dim">Changes made from now on will show here.</p>
      {:else if next}
        <button type="button" class="btn history-more" onclick={() => load(true)}>Show older changes</button>
      {/if}
    </div>
  </div>
</Sheet>
