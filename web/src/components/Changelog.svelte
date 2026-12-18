<script lang="ts">
  import { onMount } from 'svelte';
  import { app } from '../app.svelte';
  import { parseChangelog, pieces, type Release } from '../lib/changelog';
  import TopBar from './TopBar.svelte';

  let releases = $state<Release[] | null>(null);
  let error = $state('');

  onMount(async () => {
    try {
      releases = parseChangelog(await app.api.changelog());
    } catch {
      error = 'Could not load what is new. It needs a connection; try again when you are online.';
    }
  });

  const day = (iso: string) => (iso ? new Date(`${iso}T12:00:00`).toLocaleDateString(undefined, { month: 'long', day: 'numeric', year: 'numeric' }) : '');
</script>

<TopBar title="What's new" back="#/" />

<div class="changelog">
  {#if error}
    <p class="dim">{error}</p>
  {:else if !releases}
    <p class="dim">Loading…</p>
  {:else}
    {#each releases as r, i (r.version)}
      <article class="card release" aria-label={`Version ${r.version}`}>
        <header>
          <h2>{r.title || `Version ${r.version}`}</h2>
          <p class="dim small">Version {r.version}{r.date ? ` · ${day(r.date)}` : ''}{i === 0 ? ' · latest' : ''}</p>
        </header>
        <ul>
          {#each r.notes as n (n)}
            <li>{#each pieces(n) as p, k (k)}{#if p.bold}<b>{p.text}</b>{:else if p.code}<code>{p.text}</code>{:else}{p.text}{/if}{/each}</li>
          {/each}
        </ul>
      </article>
    {/each}
  {/if}
</div>
