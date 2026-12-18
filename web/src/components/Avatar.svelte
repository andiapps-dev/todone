<script lang="ts">
  // The person's picture in a circle, or their first initial when they have none (or it cannot be loaded).
  import { app } from '../app.svelte';

  let failed = $state<number | undefined>();
  const v = $derived(app.user?.avatarV);
  const initial = $derived((app.user?.displayName || app.user?.username || '?').trim().charAt(0).toUpperCase());
</script>

{#if v && failed !== v}
  <img class="avatar-img" src={`/api/me/avatar?v=${v}`} alt="" onerror={() => (failed = v)} />
{:else}
  {initial}
{/if}
