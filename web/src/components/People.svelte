<script lang="ts">
  import { app } from '../app.svelte';
  import { AuthError, HttpError, NetworkError, type Person } from '../lib/api';

  let { listId }: { listId: string } = $props();

  const info = $derived.by(() => {
    app.version;
    return app.engine!.listInfo(listId);
  });
  const offline = $derived.by(() => {
    app.version;
    return app.engine!.status.state === 'offline';
  });
  const isOwner = $derived(info?.role === 'owner');

  let username = $state('');
  let role = $state<'editor' | 'viewer'>('editor');
  let busy = $state(false);
  let focused = $state(false);
  let found = $state<Person[]>([]);
  let timer: ReturnType<typeof setTimeout> | undefined;
  let seq = 0;

  /** Suggest people as the text changes (and, with no text, the people already shared with). */
  function suggest(): void {
    clearTimeout(timer);
    const q = username;
    timer = setTimeout(async () => {
      const mine = ++seq;
      try {
        const people = await app.api.people(q.trim());
        if (mine !== seq) return; // a newer search replaced this one
        const already = new Set([info?.owner.userId, ...(info?.members.map((m) => m.userId) ?? [])]);
        found = people.filter((p) => !already.has(p.userId));
      } catch {
        if (mine === seq) found = []; // offline or signed out: typing the username still works
      }
    }, 180);
  }

  function pick(p: Person): void {
    username = p.username;
    found = [];
  }
  let problem = $state('');

  /** Turn a server or network failure into something a person can act on. */
  function explain(e: unknown, who = ''): string {
    if (e instanceof NetworkError) return "You're offline. Connect to the internet to change who a list is shared with.";
    if (e instanceof AuthError) return 'Your session ended. Sign in again.';
    if (e instanceof HttpError) {
      if (e.status === 404) {
        // The server uses 404 for "no such user" and for "no such list"; say which.
        if (/no such user/i.test(e.message)) return `No one called "${who}" has signed in to ToDone yet. Ask them to open the app once, then try again.`;
        return "This list isn't on the server yet. Wait a moment for it to sync, then try again.";
      }
      if (e.status === 403) return 'Only the owner of a list can change who it is shared with.';
      return e.message;
    }
    return (e as Error).message;
  }

  async function act(fn: () => Promise<void>, who = ''): Promise<boolean> {
    busy = true;
    problem = '';
    try {
      // A list made a moment ago may not have reached the server yet, and the
      // server cannot share what it has not seen. Sync first, and say so if we can't.
      await app.engine!.sync();
      const state = app.engine!.status.state;
      if (state === 'offline') throw new NetworkError('offline');
      if (state === 'signedOut') throw new AuthError();
      await fn();
      await app.engine!.sync(); // pulls the refreshed list of people
      return true;
    } catch (e) {
      problem = explain(e, who);
      return false;
    } finally {
      busy = false;
    }
  }

  async function add(ev: SubmitEvent): Promise<void> {
    ev.preventDefault();
    const who = username.trim().replace(/^@/, '').toLowerCase();
    if (!who) return;
    if (await act(() => app.api.share(listId, who, role), who)) {
      username = '';
      app.say(`Shared with ${who}`);
    }
  }

  async function changeRole(m: { username: string }, next: 'editor' | 'viewer'): Promise<void> {
    await act(() => app.api.share(listId, m.username, next), m.username);
  }

  async function remove(m: { userId: string; username: string; displayName: string }): Promise<void> {
    if (!confirm(`Stop sharing with ${m.displayName || m.username}? They will lose access to this list.`)) return;
    if (await act(() => app.api.unshare(listId, m.userId))) app.say(`Removed ${m.displayName || m.username}`);
  }

  async function leave(): Promise<void> {
    if (!confirm('Leave this list? It will disappear from your lists.')) return;
    if (await act(() => app.api.unshare(listId, app.user!.id))) {
      location.hash = '#/';
      app.say('You left the list');
    }
  }
</script>

<section class="people" aria-label="People on this list">
  <h2>People</h2>
  {#if info}
    <ul>
      <li>
        <span class="who">{info.owner.displayName || info.owner.username}{info.owner.userId === app.user?.id ? ' (you)' : ''}</span>
        <span class="badge">owner</span>
      </li>
      {#each info.members as m (m.userId)}
        <li>
          <span class="who">{m.displayName || m.username}{m.userId === app.user?.id ? ' (you)' : ''}</span>
          {#if isOwner}
            <select
              value={m.role}
              disabled={busy || offline}
              aria-label={`Access for ${m.displayName || m.username}`}
              onchange={(e) => changeRole(m, e.currentTarget.value as 'editor' | 'viewer')}
            >
              <option value="editor">Can edit</option>
              <option value="viewer">View only</option>
            </select>
            <button class="icon" disabled={busy || offline} aria-label={`Remove ${m.displayName || m.username}`} onclick={() => remove(m)}>✕</button>
          {:else}
            <span class="badge">{m.role === 'viewer' ? 'view only' : 'can edit'}</span>
          {/if}
        </li>
      {/each}
    </ul>

    {#if isOwner}
      <form class="add" onsubmit={add}>
        <div class="suggest-wrap">
          <input
            bind:value={username}
            oninput={suggest}
            onfocus={() => { focused = true; suggest(); }}
            onblur={() => setTimeout(() => (focused = false), 150)}
            placeholder="Name or username"
            aria-label="Username to share with"
            autocapitalize="none"
            autocomplete="off"
            spellcheck="false"
          />
          {#if focused && found.length > 0}
            <ul class="suggest" role="listbox" aria-label="Suggested people">
              {#each found as p (p.userId)}
                <li role="option" aria-selected="false">
                  <button type="button" onmousedown={(ev) => { ev.preventDefault(); pick(p); }} onclick={() => pick(p)}>
                    <b>{p.displayName || p.username}</b>
                    <span class="dim small">@{p.username}</span>
                  </button>
                </li>
              {/each}
            </ul>
          {/if}
        </div>
        <select bind:value={role} aria-label="Access level">
          <option value="editor">Can edit</option>
          <option value="viewer">View only</option>
        </select>
        <button class="btn primary" type="submit" disabled={busy || offline || !username.trim()}>Share</button>
      </form>
    {:else}
      <button class="btn danger" disabled={busy || offline} onclick={leave}>Leave this list</button>
    {/if}
    {#if offline}<p class="dim small">You're offline. Sharing changes need a connection.</p>{/if}
    {#if problem}<p class="problem" role="alert">{problem}</p>{/if}
  {/if}
</section>
