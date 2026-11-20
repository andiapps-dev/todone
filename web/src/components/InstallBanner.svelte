<script lang="ts">
  import { app } from '../app.svelte';
  import { install } from '../lib/install.svelte';
  import { whyInstall } from '../lib/install';

  const show = $derived(install.showBanner(app.nowMs));
</script>

{#if show}
  <aside class="install-banner" aria-label="Install ToDone">
    <div>
      <b>Put ToDone on your Home Screen</b>
      <p class="dim small">{whyInstall(install.platform)}</p>
    </div>
    <div class="install-actions">
      <button class="btn primary small" onclick={() => void install.start()}>{install.canPrompt ? 'Install' : 'Show me how'}</button>
      <button class="btn ghost small" onclick={() => install.dismiss()}>Not now</button>
    </div>
  </aside>
{/if}
