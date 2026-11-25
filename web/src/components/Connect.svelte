<script lang="ts">
  import { onMount } from 'svelte';
  import { app } from '../app.svelte';
  import type { ApiToken } from '../lib/api';
  import SyncStatus from './SyncStatus.svelte';
  import TopBar from './TopBar.svelte';

  let tokens = $state<ApiToken[]>([]);
  let label = $state('Chrome');
  let fresh = $state<string | null>(null); // the secret, shown once
  let error = $state('');
  let copied = $state(false);
  const server = location.origin;

  async function load(): Promise<void> {
    try {
      tokens = await app.api.tokens();
    } catch (e) {
      error = (e as Error).message;
    }
  }
  onMount(load);

  async function create(ev: SubmitEvent): Promise<void> {
    ev.preventDefault();
    error = '';
    copied = false;
    try {
      const r = await app.api.createToken(label);
      fresh = r.token;
      await load();
    } catch (e) {
      error = (e as Error).message;
    }
  }

  async function remove(t: ApiToken): Promise<void> {
    if (!confirm(`Delete “${t.label}”? Anything using it stops working.`)) return;
    try {
      await app.api.deleteToken(t.id);
      await load();
    } catch (e) {
      error = (e as Error).message;
    }
  }

  async function copy(text: string): Promise<void> {
    try {
      await navigator.clipboard.writeText(text);
      copied = true;
    } catch {
      /* the text is selectable; the person can copy it by hand */
    }
  }

  const when = (iso: string | null) => (iso ? new Date(iso).toLocaleDateString(undefined, { month: 'short', day: 'numeric', year: 'numeric' }) : 'never');
</script>

<TopBar title="Save links & connect apps" back="#/">
  {#snippet actions()}<SyncStatus />{/snippet}
</TopBar>

<section class="connect">
  <p class="dim">Click the ToDone button in Chrome on any page, pick a list (like “Watch later”), and the page's link and description are saved at the top of it. It installs from this server, not a web store. A connection code also lets the ToDone Voice app on an Android phone add tasks.</p>

  <p class="dim small">Which list saved things go to is in <a href="#/settings/sharing">Settings</a>.</p>

  <h2 class="connect-h">First, install the extension</h2>
  <ol class="connect-steps">
    <li><a class="btn small primary" href="/extension.zip" download>Download the extension</a> and unzip it somewhere it can stay.</li>
    <li>In Chrome (or Edge, Brave) open <code>chrome://extensions</code> and turn on <b>Developer mode</b>.</li>
    <li>Choose <b>Load unpacked</b> and pick the unzipped <code>todone-extension</code> folder.</li>
    <li>Pin the ToDone button from the puzzle-piece menu.</li>
  </ol>

  <h2 class="connect-h">Then make a connection code</h2>
  <form class="inline-add" onsubmit={create}>
    <input bind:value={label} placeholder="Name, e.g. Chrome on my laptop" aria-label="Name for the connection code" maxlength="60" autocomplete="off" />
    <button class="btn small primary" type="submit" disabled={!label.trim()}>Create</button>
  </form>
  {#if error}<p class="share-error" role="alert">{error}</p>{/if}

  {#if fresh}
    <div class="token-box" role="status">
      <p><b>Copy this now.</b> It is shown only once.</p>
      <code class="token" aria-label="Connection code">{fresh}</code>
      <div class="token-actions">
        <button class="btn small" onclick={() => copy(fresh!)}>{copied ? 'Copied ✓' : 'Copy code'}</button>
        <button class="btn small" onclick={() => copy(server)}>Copy address</button>
      </div>
      <p class="dim small">In the browser extension (click its ToDone button) or the Android voice app, enter the address <b>{server}</b> and this code.</p>
    </div>
  {/if}

  {#if tokens.length > 0}
    <h2 class="connect-h">Your codes</h2>
    <ul class="token-list">
      {#each tokens as t (t.id)}
        <li>
          <span class="token-name">{t.label}</span>
          <span class="dim small">made {when(t.createdAt)} · used {when(t.lastUsedAt)}</span>
          <button class="link-btn danger" onclick={() => remove(t)}>Delete</button>
        </li>
      {/each}
    </ul>
    <p class="dim small">A code can only list your lists and add links to them. Delete one and it stops working at once.</p>
  {/if}

  <h2 class="connect-h">Updating</h2>
  <p class="dim small">The extension tells you when a newer version is here. Download it again, replace the folder's files, then press the reload arrow on its card in <code>chrome://extensions</code>.</p>
</section>
