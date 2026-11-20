<script lang="ts">
  import { app } from '../app.svelte';

  const due = $derived.by(() => {
    app.version;
    return app.engine ? app.engine.dueCount(app.nowMs) : 0;
  });
</script>

<a class="icon-btn bell" href="#/reminders" aria-label={due > 0 ? `${due} reminders due` : 'Reminders'}>
  <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M18 8a6 6 0 0 0-12 0c0 7-3 9-3 9h18s-3-2-3-9"/><path d="M13.7 21a2 2 0 0 1-3.4 0"/></svg>
  {#if due > 0}<b>{due}</b>{/if}
</a>
