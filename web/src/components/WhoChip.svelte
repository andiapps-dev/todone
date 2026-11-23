<script lang="ts">
  import type { Badge } from '../lib/whose';

  // Who a task is given to: "👤 Kim", or with many people on the page their coloured initial too, the same one the
  // People menu shows, so the two match.
  let { id, name, badges, mine = false }: { id: string | null | undefined; name: string; badges: Map<string, Badge> | null; mine?: boolean } = $props();
  const badge = $derived(id && badges ? badges.get(id) : undefined);
</script>

<span class="chip-s who-chip" class:mine title="Assigned to {name}">
  {#if badge}<span class="av small" style:background={badge.color} aria-hidden="true">{badge.short}</span>{:else}👤{/if}
  {name}
</span>
