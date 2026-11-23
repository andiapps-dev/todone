<script lang="ts">
  import { app } from '../app.svelte';
  import { install } from '../lib/install.svelte';
  import { getTheme, setTheme, type Theme } from '../lib/theme';
  import Menu from './Menu.svelte';

  let theme = $state<Theme>(getTheme());
  const THEMES: [Theme, string][] = [['auto', 'Automatic'], ['light', 'Light'], ['dark', 'Dark']];
  function chooseTheme(t: Theme): void {
    theme = t;
    setTheme(t);
  }

  const appVersion = __APP_VERSION__;
  // Set on the page by the dev instance's server (never on the real one).
  const isDev = typeof document !== 'undefined' && document.documentElement.dataset.env === 'dev';
  let serverVersion = $state('');
  // Asked only when the menu is first built; a failure (offline) just leaves the server's number out.
  void app.api?.serverVersion().then((v) => (serverVersion = v)).catch(() => {});

  const initial = $derived((app.user?.displayName || app.user?.username || '?').trim().charAt(0).toUpperCase());
</script>

<Menu label="Account" icon={initial} triggerClass="avatar">
  {#snippet children(close)}
    <div class="menu-head">
      <b>{app.user?.displayName || app.user?.username}</b>
      <span class="dim small">{app.user?.username}</span>
    </div>
    <div class="menu-label">Appearance</div>
    {#each THEMES as [t, label] (t)}
      <button role="menuitemradio" aria-checked={theme === t} onclick={() => chooseTheme(t)}><span class="tick">{theme === t ? '✓' : ''}</span>{label}</button>
    {/each}
    <hr />
    <button role="menuitem" onclick={() => { close(); location.hash = '#/notifications'; }}>Notifications</button>
    <button role="menuitem" onclick={() => { close(); location.hash = '#/connect'; }}>Save links &amp; connect apps</button>
    {#if install.canOfferInstall}
      <button role="menuitem" onclick={() => { close(); void install.start(); }}>Install ToDone</button>
    {/if}
    <hr />
    <button role="menuitem" onclick={() => { close(); location.hash = '#/trash'; }}>Trash</button>
    <button role="menuitem" onclick={() => { close(); location.hash = '#/stats'; }}>Stats &amp; storage</button>
    <hr />
    <button role="menuitem" onclick={() => { close(); void app.engine?.sync(); }}>Sync now</button>
    <a role="menuitem" class="menu-link" href="/api/export" download="todone-export.json" onclick={close}>Export my data</a>
    {#if app.user?.isAdmin}
      <div class="menu-label">Administrator</div>
      <button role="menuitem" onclick={() => { close(); location.hash = '#/admin'; }}>People &amp; use</button>
    {/if}
    <hr />
    <button role="menuitem" class="danger" onclick={() => { close(); void app.signOut(); }}>Sign out</button>
    <div class="menu-version dim small">ToDone {appVersion}{isDev ? ' · dev' : ''}{serverVersion && serverVersion !== appVersion ? ` · server ${serverVersion}` : ''}</div>
  {/snippet}
</Menu>
