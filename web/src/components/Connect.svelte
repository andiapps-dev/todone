<script lang="ts">
  import { onMount } from 'svelte';
  import { app } from '../app.svelte';
  import type { ApiToken, KeyEvent } from '../lib/api';
  import { ACCESS, accessText, eventText, fromText, KEY_LIMIT, listsText } from '../lib/keys';
  import TopBar from './TopBar.svelte';

  let tokens = $state<ApiToken[]>([]);
  let events = $state<KeyEvent[]>([]);
  type Kind = 'extension' | 'voice' | 'api';
  /** The folder the extension unzips into: the dev instance's has its own name, so it does not land on production's. */
  const folder = typeof document !== 'undefined' && document.documentElement.dataset.env === 'dev' ? 'todone-extension-dev' : 'todone-extension';
  let kind = $state<Kind>('extension');
  let label = $state('');
  let access = $state<'read' | 'write'>('read'); // only the scripts tab asks: the other two always need "capture"
  let fresh = $state<string | null>(null); // the secret, shown once
  let error = $state('');
  let copied = $state(false);
  let allLists = $state<{ id: string; name: string }[]>([]);
  let limit = $state(false); // limit the new key to the lists ticked below
  let picked = $state<string[]>([]);
  const names = $derived(Object.fromEntries(allLists.map((l) => [l.id, l.name])));
  const server = location.origin;

  async function load(): Promise<void> {
    try {
      tokens = await app.api.tokens();
    } catch (e) {
      error = (e as Error).message;
    }
    try {
      allLists = await app.api.keyLists();
    } catch {
      allLists = []; // without names the keys are still listed
    }
    try {
      events = await app.api.keyEvents();
    } catch {
      events = []; // the history is a bonus: the keys are what matter
    }
  }
  onMount(load);

  const NAMES: Record<Kind, string> = { extension: 'Browser extension', voice: 'Android voice app', api: '' };
  function choose(k: Kind): void {
    kind = k;
    fresh = null;
    error = '';
    copied = false;
  }

  async function create(ev: SubmitEvent): Promise<void> {
    ev.preventDefault();
    error = '';
    copied = false;
    try {
      const scopes = kind === 'api' ? ACCESS.find((a) => a.id === access)!.scopes : ACCESS[0].scopes;
      const r = await app.api.createToken(kind === 'api' ? label.trim() : NAMES[kind], scopes, kind === 'api' && limit ? picked : undefined);
      fresh = r.token;
      limit = false;
      picked = [];
      await load();
    } catch (e) {
      error = (e as Error).message;
    }
  }

  async function remove(t: ApiToken): Promise<void> {
    if (!confirm(`Revoke “${t.label}”? Anything using this key stops working immediately.`)) return;
    try {
      await app.api.deleteToken(t.id);
      await load();
    } catch (e) {
      error = (e as Error).message;
    }
  }

  async function rename(t: ApiToken): Promise<void> {
    const next = prompt('New name for this key', t.label)?.trim();
    if (!next || next === t.label) return;
    try {
      await app.api.renameToken(t.id, next);
      await load();
    } catch (e) {
      error = (e as Error).message;
    }
  }

  async function rotate(t: ApiToken): Promise<void> {
    if (!confirm(`Replace the secret of “${t.label}”? The old secret stops working immediately; you will be shown the new one once.`)) return;
    try {
      const r = await app.api.rotateToken(t.id);
      kind = t.scopes.includes('write') || t.scopes.includes('read') ? 'api' : kind;
      fresh = r.token;
      copied = false;
      await load();
      window.scrollTo?.({ top: 0 });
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

  /** What to paste into a terminal to try a key: the first call, and the settings the todone tool reads. */
  const example = (key: string) => `curl -H "Authorization: Bearer ${key}" ${server}/api/v1/lists`;

  const stamp = (iso: string) => new Date(iso).toLocaleString(undefined, { month: 'short', day: 'numeric', year: 'numeric', hour: 'numeric', minute: '2-digit' });
  const when = (iso: string | null) => (iso ? new Date(iso).toLocaleDateString(undefined, { month: 'short', day: 'numeric', year: 'numeric' }) : 'never');
  const full = $derived(tokens.length >= KEY_LIMIT);
</script>

<TopBar title="Integrations" back="#/" />

<section class="connect">
  <p class="dim">Connect ToDone to a browser, a phone or your own software. Each integration has its own access key, and you can revoke it at any time.</p>

  <div class="tabs" role="tablist" aria-label="Integration">
    <button class="tab" class:on={kind === 'extension'} role="tab" aria-selected={kind === 'extension'} onclick={() => choose('extension')}>Extension</button>
    <button class="tab" class:on={kind === 'voice'} role="tab" aria-selected={kind === 'voice'} onclick={() => choose('voice')}>Android app</button>
    <button class="tab" class:on={kind === 'api'} role="tab" aria-selected={kind === 'api'} onclick={() => choose('api')}>API</button>
  </div>

  <div class="card connect-panel" role="tabpanel">
    {#if kind === 'extension'}
      <h2 class="connect-h">Browser extension</h2>
      <p class="dim">Save the page you are viewing to a list. Works in Chrome, Edge and Brave.</p>
      <h3 class="connect-sub">Installation</h3>
      <ol class="connect-steps">
        <li><a class="btn small primary" href="/extension.zip" download>Download the extension</a>, then unzip it to a folder that will stay in place.</li>
        <li>Open <code>chrome://extensions</code> and turn on <b>Developer mode</b>.</li>
        <li>Choose <b>Load unpacked</b> and select the <code>{folder}</code> folder.</li>
        <li>Pin the ToDone button from the extensions menu.</li>
        <li>Create an access key below, then open the extension and enter the server address and the key.</li>
      </ol>
    {:else if kind === 'voice'}
      <h2 class="connect-h">Android app</h2>
      <p class="dim">Add tasks by voice from the ToDone Voice app.</p>
      <h3 class="connect-sub">Setup</h3>
      <ol class="connect-steps">
        <li>Create an access key below.</li>
        <li>In the ToDone Voice app, enter the server address <b>{server}</b> and the key.</li>
      </ol>
    {:else}
      <h2 class="connect-h">API</h2>
      <p class="dim">Read or change your lists and tasks from your own scripts and tools. Every request is made to the base URL below and authenticated with a bearer token.</p>
      <dl class="connect-facts">
        <dt>Base URL</dt>
        <dd><code>{server}/api/v1</code></dd>
        <dt>Authentication</dt>
        <dd><code>Authorization: Bearer &lt;access key&gt;</code></dd>
        <dt>Reference</dt>
        <dd><a href="/api/docs" target="_blank" rel="noopener">Interactive API reference</a> (try requests with a key)</dd>
        <dd><a href="/api/v1/openapi.json" target="_blank" rel="noopener">OpenAPI specification (JSON)</a></dd>
      </dl>
    {/if}
    {#if kind !== 'api'}<p class="dim small">Saved links go to the list chosen in <a href="#/settings/sharing">Settings</a>.</p>{/if}

    <hr class="connect-rule" />

    <h3 class="connect-sub">Create an access key</h3>
    <form class="connect-form" onsubmit={create}>
      {#if kind === 'api'}
        <fieldset class="connect-perms">
          <legend>Permissions</legend>
          <label class="share-choice"><input type="radio" name="access" value="read" bind:group={access} aria-label="Read only" /><span><b>Read only</b><br /><span class="dim small">View lists and tasks.</span></span></label>
          <label class="share-choice"><input type="radio" name="access" value="write" bind:group={access} aria-label="Read and write" /><span><b>Read and write</b><br /><span class="dim small">View, create, edit and complete lists and tasks.</span></span></label>
        </fieldset>
        <fieldset class="connect-perms">
          <legend>Lists</legend>
          <label class="share-choice"><input type="radio" name="reach" checked={!limit} onchange={() => (limit = false)} aria-label="All lists" /><span><b>All lists</b><br /><span class="dim small">Every list you can see, including ones shared with you later.</span></span></label>
          <label class="share-choice"><input type="radio" name="reach" checked={limit} onchange={() => (limit = true)} aria-label="Only the lists I choose" /><span><b>Only the lists I choose</b><br /><span class="dim small">The key cannot see or change anything else, and cannot create lists.</span></span></label>
          {#if limit}
            <ul class="pick-lists">
              {#each allLists as l (l.id)}
                <li><label><input type="checkbox" value={l.id} bind:group={picked} /> {l.name}</label></li>
              {/each}
            </ul>
          {/if}
        </fieldset>
        <label class="connect-field">
          <span>Name</span>
          <input bind:value={label} placeholder="For example, nightly backup" aria-label="Name for the key" maxlength="60" autocomplete="off" />
        </label>
      {/if}
      <button class="btn primary" type="submit" disabled={full || (kind === 'api' && (!label.trim() || (limit && picked.length === 0)))}>Create access key</button>
    </form>
    <p class="dim small">Keys do not expire. You can have up to {KEY_LIMIT} ({tokens.length} in use).{full ? ' Revoke one to create another.' : ''}</p>
    {#if error}<p class="share-error" role="alert">{error}</p>{/if}

    {#if fresh}
      <div class="token-box" role="status">
        <p><b>Your new access key</b></p>
        <code class="token" aria-label={kind === 'api' ? 'API key' : 'Access key'}>{fresh}</code>
        <p class="dim small">Copy it now. It is shown only once and cannot be retrieved later.</p>
        <div class="token-actions">
          <button class="btn small" onclick={() => copy(fresh!)}>{copied ? 'Copied ✓' : 'Copy key'}</button>
          <button class="btn small" onclick={() => copy(server)}>Copy server address</button>
          {#if kind === 'api'}<button class="btn small" onclick={() => copy(example(fresh!))}>Copy example request</button>{/if}
        </div>
        {#if kind === 'api'}
          <p class="dim small">Example: <code>{example('<access key>')}</code></p>
        {:else}
          <p class="dim small">Enter the server address <b>{server}</b> and this key in {kind === 'extension' ? 'the extension' : 'the voice app'}.</p>
        {/if}
      </div>
    {/if}

    {#if kind === 'extension'}
      <hr class="connect-rule" />
      <h3 class="connect-sub">Updating</h3>
      <p class="dim small">The extension tells you when a newer version is available. Download it again, replace the files in its folder, and choose Reload on its card in <code>chrome://extensions</code>.</p>
    {/if}
  </div>

  <div class="card connect-panel">
    <h2 class="connect-h">Access keys</h2>
    {#if tokens.length === 0}
      <p class="dim">No access keys yet.</p>
    {:else}
      <ul class="token-list">
        {#each tokens as t (t.id)}
          <li>
            <span class="token-name">{t.label}</span>
            <span class="dim small">{accessText(t.scopes)}{t.lists ? ` · ${listsText(t.lists, names)}` : ''} · {t.prefix}… · created {when(t.createdAt)} · last used {when(t.lastUsedAt)}{t.lastUsedFrom || t.lastUsedAgent ? ` (${fromText(t.lastUsedFrom, t.lastUsedAgent)})` : ''}</span>
            <span class="token-buttons">
              <button class="link-btn" onclick={() => rename(t)}>Rename</button>
              <button class="link-btn" onclick={() => rotate(t)}>Replace secret</button>
              <button class="link-btn danger" onclick={() => remove(t)}>Revoke</button>
            </span>
          </li>
        {/each}
      </ul>
      <p class="dim small">A revoked key stops working immediately.</p>
    {/if}
    {#if events.length > 0}
      <hr class="connect-rule" />
      <details class="key-history">
        <summary>Key activity</summary>
        <p class="dim small">When keys were created, first used and revoked, and where from, as reported by the network in front of ToDone. The latest {events.length} events.</p>
        <ul class="event-list">
          {#each events as ev (ev.id)}
            <li>
              <span class="token-name">{eventText(ev)}</span>
              <span class="dim small">{stamp(ev.at)}{ev.from || ev.agent ? ` · ${fromText(ev.from, ev.agent)}` : ''}</span>
            </li>
          {/each}
        </ul>
      </details>
    {/if}
  </div>
</section>
