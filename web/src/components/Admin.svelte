<script lang="ts">
  // For people in the admin group: who uses the app, when they were last here, and whether notifications can reach
  // them. Read-only, and about use only; nothing from inside anyone's lists is shown.
  import { onMount } from 'svelte';
  import { app } from '../app.svelte';
  import { ago, byLastSeen, notificationState, summarise, type AdminUser } from '../lib/admin';
  import type { AccountLink } from '../lib/api';
  import { formatBytes } from '../lib/stats';
  import TopBar from './TopBar.svelte';

  let users = $state<AdminUser[] | null>(null);
  let error = $state('');

  async function load(): Promise<void> {
    error = '';
    try {
      users = await app.api!.adminUsers();
    } catch (e) {
      error = (e as Error).message;
    }
  }
  // Admin power is only believed for a day after a sign-in, so a lapsed admin goes through the sign-in service again, by itself:
  // with their single sign-on session still open it needs no password, and it brings them back here. Tried once a minute at
  // most, so a sign-in that does not fix it shows the button instead of looping.
  const confirmHref = `/auth/login?return=${encodeURIComponent('/#/admin')}`;
  const TRIED = 'todone.adminConfirm';
  onMount(() => {
    if (app.user?.isAdmin) void load();
    else if (app.user?.adminLapsed) {
      const last = Number(sessionStorage.getItem(TRIED) ?? 0);
      if (Date.now() - last > 60_000) {
        sessionStorage.setItem(TRIED, String(Date.now()));
        location.assign(confirmHref);
      }
    }
  });

  // Only on a server that keeps passwords itself: add someone, and hand them a one-time link to choose theirs.
  let newName = $state('');
  let newDisplay = $state('');
  let newAdmin = $state(false);
  let adding = $state(false);
  let formError = $state('');
  let issued = $state<AccountLink | null>(null);
  let copied = $state(false);

  async function addPerson(ev: SubmitEvent): Promise<void> {
    ev.preventDefault();
    formError = '';
    adding = true;
    try {
      issued = await app.api!.adminAddPerson({ username: newName, displayName: newDisplay, isAdmin: newAdmin });
      copied = false;
      newName = newDisplay = '';
      newAdmin = false;
      await load();
    } catch (e) {
      formError = (e as Error).message;
    } finally {
      adding = false;
    }
  }
  async function newLink(u: AdminUser): Promise<void> {
    formError = '';
    try {
      issued = await app.api!.adminLink(u.id);
      copied = false;
    } catch (e) {
      formError = (e as Error).message;
    }
  }
  async function setRole(u: AdminUser, isAdmin: boolean): Promise<void> {
    formError = '';
    try {
      await app.api!.adminSetRole(u.id, isAdmin);
      await load();
    } catch (e) {
      formError = (e as Error).message;
    }
  }
  async function setBlocked(u: AdminUser, block: boolean): Promise<void> {
    formError = '';
    try {
      await (block ? app.api!.adminRevoke(u.id) : app.api!.adminRestore(u.id));
      await load();
    } catch (e) {
      formError = (e as Error).message;
    }
  }
  // Changing the name shown for someone: the box replaces their name until it is saved or cancelled.
  let renaming = $state<string | null>(null);
  let nameDraft = $state('');
  function startRename(u: AdminUser): void {
    renaming = u.id;
    nameDraft = u.displayName || u.username;
  }
  async function saveName(ev: SubmitEvent, u: AdminUser): Promise<void> {
    ev.preventDefault();
    formError = '';
    try {
      await app.api!.adminSetName(u.id, nameDraft);
      renaming = null;
      await load();
    } catch (e) {
      formError = (e as Error).message;
    }
  }
  async function copyLink(): Promise<void> {
    try {
      await navigator.clipboard.writeText(issued!.link);
      copied = true;
    } catch {
      copied = false; // the link is on the page to select by hand
    }
  }

  const sorted = $derived(users ? byLastSeen(users) : []);
  const sum = $derived(users ? summarise(users, app.nowMs) : null);
  const joined = (iso: string) => new Date(iso).toLocaleDateString(undefined, { month: 'short', day: 'numeric', year: 'numeric' });
  const plural = (n: number, one: string, many = one + 's') => `${n} ${n === 1 ? one : many}`;
</script>

<TopBar title="Users" back="#/" />

{#if app.user?.adminLapsed && !app.user.isAdmin}
  <div class="empty-state">
    <p class="empty-title">Confirming you are an administrator…</p>
    <p class="dim">Admin power is re-checked with the sign-in service now and then. This takes a moment and brings you back here.</p>
    <a class="btn" href={confirmHref}>Continue</a>
  </div>
{:else if !app.user?.isAdmin}
  <div class="empty-state">
    <p class="empty-title">Only for administrators</p>
    <p class="dim">This page is for people in the ToDone admin group.</p>
  </div>
{:else if error}
  <div class="empty-state">
    <p class="empty-title">Could not load</p>
    <p class="dim">{error}</p>
    <button class="btn" onclick={load}>Try again</button>
  </div>
{:else if !users}
  <p class="dim" role="status">Loading…</p>
{:else}
  <section class="card stack-left" aria-label="Summary">
    <ul class="stat-grid">
      <li><b>{sum!.total}</b><span>people</span></li>
      <li><b>{sum!.activeWeek}</b><span>used it this week</span></li>
      <li><b>{sum!.notified}</b><span>get notifications</span></li>
      {#if sum!.blocked > 0}<li><b>{sum!.blocked}</b><span>blocked</span></li>{/if}
    </ul>
  </section>

  {#if app.user?.local}
    <section class="card stack-left" aria-label="Add a person">
      <h2>Add a person</h2>
      <form class="stack-left" onsubmit={addPerson}>
        <label class="notes-label" for="add-username">Username</label>
        <input id="add-username" bind:value={newName} autocomplete="off" autocapitalize="none" maxlength="32" required />
        <label class="notes-label" for="add-display">Name (optional)</label>
        <input id="add-display" bind:value={newDisplay} autocomplete="off" maxlength="60" />
        <label class="switch-row"><input type="checkbox" bind:checked={newAdmin} /><span>Can manage people</span></label>
        <button class="btn primary" type="submit" disabled={adding}>Add and get a link</button>
      </form>
      {#if formError}<p class="bad" role="alert">{formError}</p>{/if}
      {#if issued}
        <div class="stack-left" role="status" aria-label="Sign-in link">
          <p>Give <b>{issued.username}</b> this link. It works once, for {issued.expiresInDays} days, and lets them choose a password.</p>
          <input readonly value={issued.link} aria-label="Sign-in link" onfocus={(e) => e.currentTarget.select()} />
          <button class="btn" type="button" onclick={copyLink}>{copied ? 'Link copied' : 'Copy link'}</button>
        </div>
      {/if}
    </section>
  {/if}

  <ul class="admin-people">
    {#each sorted as u (u.id)}
      {@const n = notificationState(u)}
      <li class="card admin-person" class:blocked={u.disabled}>
        {#if renaming === u.id}
          <form class="admin-rename" onsubmit={(ev) => saveName(ev, u)}>
            <input aria-label="Name for {u.username}" bind:value={nameDraft} maxlength="60" autocomplete="off" />
            <button class="btn primary" type="submit">Save</button>
            <button class="btn" type="button" onclick={() => (renaming = null)}>Cancel</button>
          </form>
        {:else}
          <div class="admin-head">
            <b>{u.displayName || u.username}</b>
            <span class="dim small">{u.username}</span>
            {#if u.isAdmin}<span class="badge">admin</span>{/if}
            {#if u.disabled}<span class="badge bad">blocked</span>{/if}
          </div>
        {/if}
        <dl class="admin-facts">
          <dt>Last used</dt><dd>{ago(u.lastSeenAt, app.nowMs)}</dd>
          <dt>Notifications</dt><dd class:bad={!n.ok}>{n.text}</dd>
          <dt>On</dt><dd>{u.platforms.length ? u.platforms.join(', ') : 'Not signed in anywhere right now'}</dd>
          <dt>Lists</dt><dd>{plural(u.lists, 'list')} owned{u.tokens > 0 ? `, ${plural(u.tokens, 'connected app')}` : ''}</dd>
          {#if u.files}<dt>Files</dt><dd>{plural(u.files, 'file')}, {formatBytes(u.fileBytes ?? 0)}</dd>{/if}
          <dt>Joined</dt><dd>{joined(u.createdAt)}</dd>
        </dl>
        <div class="admin-actions">
          {#if u.local}
            <button class="btn" type="button" onclick={() => startRename(u)}>Change name</button>
            {#if !u.disabled}
              <button class="btn" type="button" onclick={() => newLink(u)}>{u.hasPassword ? 'Reset password' : 'New sign-in link'}</button>
            {/if}
            {#if u.id !== app.user?.id}
              <button class="btn" type="button" onclick={() => setRole(u, !u.isAdmin)}>{u.isAdmin ? 'Remove admin' : 'Make admin'}</button>
            {/if}
          {/if}
          {#if u.id !== app.user?.id}
            <button class="btn" class:danger={!u.disabled} type="button" onclick={() => setBlocked(u, !u.disabled)}>{u.disabled ? 'Unblock' : 'Block'}</button>
          {/if}
        </div>
      </li>
    {/each}
  </ul>
{/if}
