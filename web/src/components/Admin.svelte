<script lang="ts">
  // For people in the admin group: who uses the app, when they were last here, and whether notifications can reach
  // them. Read-only, and about use only; nothing from inside anyone's lists is shown.
  import { onMount } from 'svelte';
  import { app } from '../app.svelte';
  import { ago, byLastSeen, notificationState, summarise, type AdminUser } from '../lib/admin';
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

  const sorted = $derived(users ? byLastSeen(users) : []);
  const sum = $derived(users ? summarise(users, app.nowMs) : null);
  const joined = (iso: string) => new Date(iso).toLocaleDateString(undefined, { month: 'short', day: 'numeric', year: 'numeric' });
  const plural = (n: number, one: string, many = one + 's') => `${n} ${n === 1 ? one : many}`;
</script>

<TopBar title="People & use" back="#/" />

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

  <ul class="admin-people">
    {#each sorted as u (u.id)}
      {@const n = notificationState(u)}
      <li class="card admin-person" class:blocked={u.disabled}>
        <div class="admin-head">
          <b>{u.displayName || u.username}</b>
          <span class="dim small">{u.username}</span>
          {#if u.isAdmin}<span class="badge">admin</span>{/if}
          {#if u.disabled}<span class="badge bad">blocked</span>{/if}
        </div>
        <dl class="admin-facts">
          <dt>Last used</dt><dd>{ago(u.lastSeenAt, app.nowMs)}</dd>
          <dt>Notifications</dt><dd class:bad={!n.ok}>{n.text}</dd>
          <dt>On</dt><dd>{u.platforms.length ? u.platforms.join(', ') : 'Not signed in anywhere right now'}</dd>
          <dt>Lists</dt><dd>{plural(u.lists, 'list')} owned{u.tokens > 0 ? `, ${plural(u.tokens, 'connected app')}` : ''}</dd>
          <dt>Joined</dt><dd>{joined(u.createdAt)}</dd>
        </dl>
      </li>
    {/each}
  </ul>
{/if}
