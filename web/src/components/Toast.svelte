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
            app.toast?.undo?.();
            app.dismissToast();
          }}>{app.toast.label}</button
        >
      {/if}
    </div>
  {/key}
{/if}
