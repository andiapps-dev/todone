<script lang="ts">
  let { listId }: { listId?: string } = $props();
</script>

<a class="icon-btn" href={listId ? `#/search/${listId}` : '#/search'} aria-label={listId ? 'Search this list' : 'Search all lists'}>
  <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><circle cx="11" cy="11" r="7"/><path d="M21 21l-4.3-4.3"/></svg>
</a>
