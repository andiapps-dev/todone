<script lang="ts">
  import { app } from './app.svelte';
  import Conflicts from './components/Conflicts.svelte';
  import Connect from './components/Connect.svelte';
  import InstallHelp from './components/InstallHelp.svelte';
  import ListView from './components/ListView.svelte';
  import Lists from './components/Lists.svelte';
  import Notifications from './components/Notifications.svelte';
  import Reminders from './components/Reminders.svelte';
  import SayPanel from './components/SayPanel.svelte';
  import Search from './components/Search.svelte';
  import ShareTarget from './components/ShareTarget.svelte';
  import TaskView from './components/TaskView.svelte';
  import Toast from './components/Toast.svelte';
</script>

<div class="shell">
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
    {:else if app.route.name === 'today' || app.route.name === 'important'}
      {#key app.route.name}<TaskView kind={app.route.name} />{/key}
    {:else if app.route.name === 'share' && app.share}
      <ShareTarget payload={app.share} />
    {:else if app.route.name === 'connect'}
      <Connect />
    {:else if app.route.name === 'notifications'}
      <Notifications />
    {:else if app.route.name === 'review'}
      <Conflicts />
    {:else if app.route.name === 'list'}
      {#key app.route.id}<ListView id={app.route.id} taskId={app.route.task} />{/key}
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
  <Toast />
</div>
