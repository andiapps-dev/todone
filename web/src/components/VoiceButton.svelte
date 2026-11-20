<script lang="ts">
  import SayPanel from './SayPanel.svelte';

  /** Where things go when the sentence names no list: the list you are in, or Inbox. */
  let { defaultList = 'Inbox' }: { defaultList?: string } = $props();
  let open = $state(false);
</script>

<button type="button" class="icon-btn" aria-label="Add by voice" onclick={() => (open = true)}>
  <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><rect x="9" y="2" width="6" height="12" rx="3"/><path d="M5 11a7 7 0 0 0 14 0M12 18v4M8 22h8"/></svg>
</button>
{#if open}<SayPanel {defaultList} listenNow onclose={() => (open = false)} />{/if}
