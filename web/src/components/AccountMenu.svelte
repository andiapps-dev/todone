<script lang="ts">
  import { app } from '../app.svelte';
  import { install } from '../lib/install.svelte';
  import Menu from './Menu.svelte';
  import Icon from './Icon.svelte';
  import Avatar from './Avatar.svelte';

  const appVersion = __APP_VERSION__;
  // Set on the page by the dev instance's server (never on the real one).
  const isDev = typeof document !== 'undefined' && document.documentElement.dataset.env === 'dev';
  let serverVersion = $state('');
  // Asked only when the menu is first built; a failure (offline) just leaves the server's number out.
  void app.api?.serverVersion().then((v) => (serverVersion = v)).catch(() => {});

  const initial = $derived((app.user?.displayName || app.user?.username || '?').trim().charAt(0).toUpperCase());
</script>

{#snippet face()}
  <Avatar />
{/snippet}

<Menu label="Account" icon={initial} triggerClass="avatar" trigger={face}>
  {#snippet children(close)}
    <div class="menu-head">
      <b>{app.user?.displayName || app.user?.username}</b>
      <span class="dim small">{app.user?.username}</span>
    </div>
    <button role="menuitem" onclick={() => { close(); location.hash = '#/settings'; }}><Icon name="settings" />Settings</button>
    {#if install.canOfferInstall}
      <button role="menuitem" onclick={() => { close(); void install.start(); }}><Icon name="install" />Install ToDone</button>
    {/if}
    <hr />
    <button role="menuitem" onclick={() => { close(); location.hash = '#/activity'; }}><Icon name="activity" />Recent activity</button>
    <button role="menuitem" onclick={() => { close(); location.hash = '#/trash'; }}><Icon name="trash" />Trash</button>
    <button role="menuitem" onclick={() => { close(); location.hash = '#/stats'; }}><Icon name="stats" />Stats &amp; storage</button>
    <button role="menuitem" onclick={() => { close(); location.hash = '#/help'; }}><Icon name="info" />Help</button>
    <hr />
    <a role="menuitem" class="menu-link" href="/api/export" download="todone-export.json" onclick={close}><Icon name="export" />Export my data</a>
    {#if app.user?.isAdmin || app.user?.adminLapsed}
      <div class="menu-label">Administrator</div>
      <button role="menuitem" onclick={() => { close(); location.hash = '#/admin'; }}><Icon name="people" />People &amp; use</button>
    {/if}
    <hr />
    <button role="menuitem" class="danger" onclick={() => { close(); void app.signOut(); }}><Icon name="signout" />Sign out</button>
    <div class="menu-version dim small">ToDone {appVersion}{isDev ? ' · dev' : ''}{serverVersion && serverVersion !== appVersion ? ` · server ${serverVersion}` : ''}</div>
  {/snippet}
</Menu>
