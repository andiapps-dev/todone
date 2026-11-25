<script lang="ts">
  import { app } from './app.svelte';
  import Conflicts from './components/Conflicts.svelte';
  import Connect from './components/Connect.svelte';
  import InstallHelp from './components/InstallHelp.svelte';
  import ListView from './components/ListView.svelte';
  import Lists from './components/Lists.svelte';
  import Settings from './components/Settings.svelte';
  import Admin from './components/Admin.svelte';
  import Trash from './components/Trash.svelte';
  import Stats from './components/Stats.svelte';
  import Reminders from './components/Reminders.svelte';
  import SayPanel from './components/SayPanel.svelte';
  import Search from './components/Search.svelte';
  import ShareTarget from './components/ShareTarget.svelte';
  import TaskView from './components/TaskView.svelte';
  import Toast from './components/Toast.svelte';
  import VersionMismatch from './components/VersionMismatch.svelte';
  import Sheet from './components/Sheet.svelte';
  import Sidebar from './components/Sidebar.svelte';
  import { onMount } from 'svelte';
  import { trackInput } from './lib/focusmode';
  import { ROW_SHORTCUTS } from './lib/rowkeys';
  import { isTyping, Shortcuts, SHORTCUTS } from './lib/shortcuts';

  // Desktop keyboard shortcuts (see lib/shortcuts.ts). They never fire while typing, or with a menu or dialog open.
  const keys = new Shortcuts();
  // The lists sidebar exists only for a signed-in person; the page makes room for it only then (the sign-in and
  // loading screens are centred on the whole window).
  const withSidebar = $derived(app.phase === 'ready' && !!app.user);
  let help = $state(false);
  // Whether the keyboard is in use decides if moving focus for the person helps (see lib/focusmode.ts).
  onMount(() => trackInput());

  /** Escape backs out one step: a sheet, a menu or selecting close themselves; with none of those open it goes up a level. */
  function escapeUp(ev: KeyboardEvent): boolean {
    if (ev.key !== 'Escape' || ev.defaultPrevented) return false;
    if (document.querySelector('.sheet, [role="dialog"], [role="menu"]') || app.selecting || app.actionsFor) return false;
    return app.goUp();
  }

  function onKey(ev: KeyboardEvent): void {
    if (app.phase !== 'ready') return;
    if (!isTyping(ev.target) && !ev.ctrlKey && !ev.metaKey && !ev.altKey && escapeUp(ev)) {
      ev.preventDefault();
      return;
    }
    const action = keys.press(ev, Date.now());
    if (!action) return;
    ev.preventDefault();
    switch (action.kind) {
      case 'add':
        document.querySelector<HTMLInputElement>('form.composer input')?.focus();
        break;
      case 'search':
        location.hash = app.route.name === 'list' ? `#/search/${app.route.id}` : '#/search';
        break;
      case 'help':
        help = !help;
        break;
      case 'go':
        location.hash = action.hash;
        break;
    }
  }
</script>

<svelte:window onkeydown={onKey} />

{#if withSidebar}<Sidebar />{/if}
<div class="shell" class:with-sidebar={withSidebar} data-route={app.route.name}>
  {#if app.updateReady}
    <button class="notice update-notice" onclick={() => location.reload()}>A new version of ToDone is ready. <b>Reload</b></button>
  {/if}

  {#if app.phase === 'ready' && app.conflicts.length > 0 && app.route.name !== 'review'}
    <a class="notice" href="#/review">
      {app.conflicts.length === 1 ? "1 of your edits was replaced by someone else's." : `${app.conflicts.length} of your edits were replaced by someone else's.`} <b>See them</b>
    </a>
  {/if}

  {#if app.phase === 'ready'}
    {#if app.route.name === 'reminders'}
      <Reminders tab={app.route.tab} />
    {:else if app.route.name === 'search'}
      {#key app.route.list}<Search listId={app.route.list} />{/key}
    {:else if app.route.name === 'today' || app.route.name === 'upcoming' || app.route.name === 'important'}
      {#key app.route.name}<TaskView kind={app.route.name} />{/key}
    {:else if app.route.name === 'share' && app.share}
      <ShareTarget payload={app.share} />
    {:else if app.route.name === 'connect'}
      <Connect />
    {:else if app.route.name === 'settings'}
      <Settings section={app.route.section} />
    {:else if app.route.name === 'stats'}
      <Stats />
    {:else if app.route.name === 'trash'}
      <Trash />
    {:else if app.route.name === 'admin'}
      <Admin />
    {:else if app.route.name === 'review'}
      <Conflicts />
    {:else if app.route.name === 'list'}
      {#key app.route.id}<ListView id={app.route.id} taskId={app.route.task} zoomId={app.route.zoom} />{/key}
    {:else}
      <Lists />
    {/if}
  {:else}
    <div class="gate">
      <span class="brand big">To<span>Done</span></span>
      {#if app.phase === 'loading'}
        <p class="dim">Loading…</p>
      {:else if app.phase === 'signedOut'}
        <h1>Sign in</h1>
        <p class="dim">Your family's lists, on every device, online or off.</p>
        <a class="btn primary" href={`/auth/login?return=${encodeURIComponent(location.pathname === '/share' ? location.pathname + location.search : '/')}`}>Sign in</a>
      {:else if app.phase === 'needsNetwork'}
        <h1>You're offline</h1>
        <p class="dim">Connect to the internet once to sign in. After that ToDone works without a connection.</p>
        <button class="btn" onclick={() => location.reload()}>Try again</button>
      {:else}
        <h1>Something went wrong</h1>
        <p class="dim">{app.error}</p>
        <button class="btn" onclick={() => location.reload()}>Reload</button>
      {/if}
    </div>
  {/if}

  {#if app.phase === 'ready' && app.voiceLaunch}
    <SayPanel defaultList={app.voiceList} autoStart onclose={() => (app.voiceLaunch = false)} />
  {/if}

  <InstallHelp />
  {#if help}
    <Sheet title="Keyboard shortcuts" onclose={() => (help = false)}>
      <div class="look">
        <h2>Keyboard shortcuts</h2>
        <dl class="shortcuts">
          {#each SHORTCUTS as s (s.keys)}<dt><kbd>{s.keys}</kbd></dt><dd>{s.what}</dd>{/each}
        </dl>
        <h3>On the task you are on</h3>
        <dl class="shortcuts">
          {#each ROW_SHORTCUTS as s (s.keys)}<dt><kbd>{s.keys}</kbd></dt><dd>{s.what}</dd>{/each}
        </dl>
      </div>
    </Sheet>
  {/if}
  <Toast />
  <!-- Spoken by screen readers, never shown: what a key did that does not show anywhere else. -->
  <div class="sr-only" role="status" aria-live="polite">{app.live}</div>
</div>
<!-- Outside the shell, which is switched off while this is up: this is the one thing on the page that can be used. -->
{#if app.buildMismatch}<VersionMismatch />{/if}
