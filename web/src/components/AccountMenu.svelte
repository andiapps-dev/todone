<script lang="ts">
  import { app } from '../app.svelte';
  import Menu from './Menu.svelte';

  const initial = $derived((app.user?.displayName || app.user?.username || '?').trim().charAt(0).toUpperCase());
</script>

<Menu label="Account" icon={initial} triggerClass="avatar">
  {#snippet children(close)}
    <div class="menu-head">
      <b>{app.user?.displayName || app.user?.username}</b>
      <span class="dim small">{app.user?.username}</span>
    </div>
    <button role="menuitem" onclick={() => { close(); location.hash = '#/notifications'; }}>Notifications</button>
    <button role="menuitem" onclick={() => { close(); void app.engine?.sync(); }}>Sync now</button>
    <button role="menuitem" class="danger" onclick={() => { close(); void app.signOut(); }}>Sign out</button>
  {/snippet}
</Menu>
