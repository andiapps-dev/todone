<script lang="ts">
  import { app } from '../app.svelte';

  // A quiet dot when all is well; words only when there is something to know.
  const s = $derived.by(() => {
    app.version;
    return app.engine!.status;
  });

  const calm = $derived(s.state === 'idle' && s.pending === 0);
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
  <span class="sync-dot" role="status" aria-label="Up to date" title="Up to date"></span>
{:else}
  <span class="pill {s.state}" role="status" aria-live="polite" title={s.error ?? ''}><i class="dot"></i>{label}</span>
  {#if s.state === 'signedOut'}<a class="btn small primary" href="/auth/login?return=/">Sign in</a>{/if}
{/if}
