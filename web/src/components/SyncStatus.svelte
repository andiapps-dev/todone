<script lang="ts">
  import { app } from '../app.svelte';

  // A quiet dot when all is well; words only when there is something to know.
  const s = $derived.by(() => {
    app.version;
    return app.engine!.status;
  });

  // Most syncs take a blink: a live update from someone else, or your own edit
  // going out a second after you made it. Swapping the dot for a word-filled pill
  // for that long flashes the top bar. So a routine sync stays a dot, and the
  // words only appear if it is still going after a moment. Real problems (offline,
  // error, signed out) are shown at once.
  const routine = $derived(s.state === 'syncing' || (s.state === 'idle' && s.pending > 0));
  let lingering = $state(false);
  $effect(() => {
    if (!routine) {
      lingering = false;
      return;
    }
    const t = setTimeout(() => (lingering = true), 1500);
    return () => clearTimeout(t);
  });
  const calm = $derived((s.state === 'idle' && s.pending === 0) || (routine && !lingering));
  const label = $derived.by(() => {
    const waiting = s.pending > 0 ? ` · ${s.pending} waiting` : '';
    switch (s.state) {
      case 'syncing':
        return s.pending > 0 ? `Syncing${waiting}` : 'Syncing…';
      case 'offline':
        return 'Offline' + waiting;
      case 'signedOut':
        return 'Signed out' + waiting;
      case 'error':
        return 'Sync problem' + waiting;
      default:
        return `${s.pending} to sync`;
    }
  });
</script>

{#if calm}
  <!-- No words while all is well, on any screen. A tap says what the dot means. -->
  <button type="button" class="sync-btn" aria-label="Sync status" onclick={() => app.say(s.pending > 0 ? 'Saving your changes' : 'Everything is saved and up to date')}>
    <span class="sync-dot" role="status" aria-label={s.pending > 0 ? 'Saving' : 'Up to date'} title={s.pending > 0 ? 'Saving' : 'Up to date'} data-pending={s.pending}></span>
  </button>
{:else}
  <span class="pill {s.state}" role="status" aria-live="polite" title={s.error ?? ''}><i class="dot"></i>{label}</span>
  {#if s.state === 'signedOut'}<a class="btn small primary" href={`/auth/login?return=${encodeURIComponent('/' + (app.route && location.hash))}`}>Sign in</a>{/if}
{/if}
