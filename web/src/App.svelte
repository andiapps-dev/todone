<script lang="ts">
  import TaskActions from './components/TaskActions.svelte';
  import TaskSheet from './components/TaskSheet.svelte';
  import ShareFiles from './components/ShareFiles.svelte';
  import { app } from './app.svelte';
  import Conflicts from './components/Conflicts.svelte';
  import Connect from './components/Connect.svelte';
  import InstallHelp from './components/InstallHelp.svelte';
  import ListView from './components/ListView.svelte';
  import Lists from './components/Lists.svelte';
  import Settings from './components/Settings.svelte';
  import Help from './components/Help.svelte';
  import Changelog from './components/Changelog.svelte';
  import Activity from './components/Activity.svelte';
  import ShortcutList from './components/ShortcutList.svelte';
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
  import DayCalendar from './components/DayCalendar.svelte';
  import ReminderPopup from './components/ReminderPopup.svelte';
  import HistoryPopup from './components/HistoryPopup.svelte';
  import AttachmentViewer from './components/AttachmentViewer.svelte';
  import Sidebar from './components/Sidebar.svelte';
  import { onMount } from 'svelte';
  import { trackInput } from './lib/focusmode';
  import { isTyping, Shortcuts } from './lib/shortcuts';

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
        // Already searching: back to the box, without widening a search of one list to all of them.
        if (app.route.name === 'search') {
          const box = document.querySelector<HTMLInputElement>('.search-box input');
          box?.focus();
          box?.select();
        } else location.hash = app.route.name === 'list' ? `#/search/${app.route.id}` : '#/search';
        break;
      case 'help':
        help = !help;
        break;
      case 'go':
        location.hash = action.hash;
        break;
    }
  }

  // Quick actions on pages across lists. A list shows its own (see ListView). Leaving the page closes them.
  const routeName = $derived(app.route.name);
  const viewActions = $derived(['today', 'upcoming', 'important', 'search', 'reminders'].includes(routeName));
  $effect(() => {
    routeName;
    return () => {
      app.actionsFor = null;
      app.datePick = null;
      app.picker = null;
      app.historyFor = null;
      app.viewing = null;
      app.peek = null;
      app.endSelect();
    };
  });
  const peeked = $derived.by(() => {
    app.version;
    if (!viewActions || !app.peek) return null;
    const e = app.engine!;
    const t = e.task(app.peek);
    return t && !t.deleted ? { task: t, subs: e.tasks(t.listId, t.id) } : null;
  });

  const saveFailed = $derived.by(() => {
    app.version;
    return app.phase === 'ready' && app.engine!.saveFailed;
  });
  const unsaved = $derived.by(() => {
    app.version;
    return app.phase === 'ready' ? app.engine!.unsaved().length : 0;
  });
</script>

<svelte:window onkeydown={onKey} />

{#if withSidebar}<Sidebar />{/if}
<div class="shell" class:with-sidebar={withSidebar} data-route={app.route.name}>
  {#if app.updateReady}
    <div class="notice update-notice" role="status">
      A new version of ToDone is ready.
      {app.updateHeld ? 'Reloading as soon as you finish typing.' : 'Reloading now…'}
      <button class="link-btn" onclick={() => location.reload()}>Reload now</button>
    </div>
  {/if}

  {#if saveFailed}
    <div class="notice save-failed" role="alert">
      ToDone can’t save on this device (it may be full). Keep this window open until the sync dot shows everything is sent, then free some space and reload.
    </div>
  {/if}

  {#if unsaved > 0 && app.route.name !== 'review'}
    <a class="notice unsaved-notice" href="#/review">
      {unsaved === 1 ? "1 of your changes couldn't be saved." : `${unsaved} of your changes couldn't be saved.`} <b>See them</b>
    </a>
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
      {#if app.share.files}<ShareFiles payload={app.share} />{:else}<ShareTarget payload={app.share} />{/if}
    {:else if app.route.name === 'connect'}
      <Connect />
    {:else if app.route.name === 'settings'}
      <Settings section={app.route.section} />
    {:else if app.route.name === 'activity'}
      {#key app.route.list}<Activity listId={app.route.list} />{/key}
    {:else if app.route.name === 'help'}
      <Help />
    {:else if app.route.name === 'changelog'}
      <Changelog />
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
        <a class="btn primary" href={`/auth/login?return=${encodeURIComponent(location.pathname === '/share' ? location.pathname + location.search : '/' + location.hash)}`}>Sign in</a>
      {:else if app.phase === 'needsNetwork'}
        <h1>You're offline</h1>
        <p class="dim">Connect to the internet once to sign in. After that ToDone works without a connection.</p>
        <button class="btn" onclick={() => location.reload()}>Try again</button>
      {:else}
        <h1>Something went wrong</h1>
        <p class="dim">{app.error}</p>
        <button class="btn" onclick={() => location.reload()}>Reload</button>
        {#if app.user}<button class="btn small" onclick={() => app.resetDevice()}>Reset this device’s copy</button>{/if}
      {/if}
    </div>
  {/if}

  {#if app.phase === 'ready' && app.voiceLaunch}
    <SayPanel defaultList={app.voiceList} autoStart onclose={() => (app.voiceLaunch = false)} />
  {/if}

  {#if app.phase === 'ready' && peeked}
    {#key peeked.task.id}<TaskSheet task={peeked.task} subs={peeked.subs} canEdit={app.engine!.canEdit(peeked.task.listId)} canWork={app.engine!.canWork(peeked.task.listId)} onclose={() => (app.peek = null)} />{/key}
  {/if}
  {#if app.phase === 'ready' && viewActions && app.actionsFor}
    <TaskActions taskId={app.actionsFor} onclose={() => (app.actionsFor = null)} />
  {/if}
  {#if app.phase === 'ready' && app.datePick}
    <Sheet title={app.datePick.title} at={app.datePick.at} popup onclose={() => (app.datePick = null)}>
      <h2 class="actions-title">{app.datePick.title}</h2>
      <DayCalendar label={app.datePick.title} value={app.datePick.value ?? ''} today={app.today()} onpick={(d) => { const asked = app.datePick!; app.datePick = null; asked.onpick(d); }} />
    </Sheet>
  {/if}
  {#if app.phase === 'ready' && app.historyFor}
    {#key app.historyFor}<HistoryPopup taskId={app.historyFor.taskId} at={app.historyFor.at} onclose={() => (app.historyFor = null)} />{/key}
  {/if}
  {#if app.phase === 'ready' && app.viewing}
    {#key app.viewing.attachmentId}<AttachmentViewer id={app.viewing.attachmentId} onclose={() => (app.viewing = null)} />{/key}
  {/if}
  {#if app.phase === 'ready' && app.picker}
    {#key app.picker}<ReminderPopup taskId={app.picker.taskId} edit={app.picker.edit} at={app.picker.at} onclose={() => (app.picker = null)} />{/key}
  {/if}
  <InstallHelp />
  {#if help}
    <Sheet title="Keyboard shortcuts" onclose={() => (help = false)}>
      <div class="look">
        <h2>Keyboard shortcuts</h2>
        <ShortcutList />
      </div>
    </Sheet>
  {/if}
  <Toast />
  <!-- Spoken by screen readers, never shown: what a key did that does not show anywhere else. -->
  <div class="sr-only" role="status" aria-live="polite">{app.live}</div>
</div>
<!-- Outside the shell, which is switched off while this is up: this is the one thing on the page that can be used. -->
{#if app.buildMismatch}<VersionMismatch />{/if}
