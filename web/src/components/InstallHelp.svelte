<script lang="ts">
  import { install } from '../lib/install.svelte';
  import { manualSteps, whyInstall } from '../lib/install';
  import Sheet from './Sheet.svelte';

  const steps = $derived(manualSteps(install.platform, install.browser));
</script>

{#if install.helpOpen}
  <Sheet title="Install ToDone" onclose={() => (install.helpOpen = false)}>
    <div class="look">
      <h2>Install ToDone</h2>
      <p class="dim">{whyInstall(install.platform)}</p>
      <ol class="install-steps">
        {#each steps as step (step)}<li>{step}</li>{/each}
      </ol>
      <button class="btn" onclick={() => (install.helpOpen = false)}>Done</button>
    </div>
  </Sheet>
{/if}
