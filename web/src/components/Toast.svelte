<script lang="ts">
  import { app } from '../app.svelte';
</script>

{#if app.toast}
  {#key app.toast.id}
    <div class="toast" role="status" aria-live="polite">
      <span>{app.toast.text}</span>
      {#if app.toast.undo}
        <button
          class="link"
          onclick={() => {
            // Dismiss first: if Undo fails it reports why in a new toast, which must not be wiped straight away.
            const undo = app.toast?.undo;
            app.dismissToast();
            undo?.();
          }}>{app.toast.label}</button
        >
      {/if}
    </div>
  {/key}
{/if}
