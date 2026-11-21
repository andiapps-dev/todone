<script lang="ts">
  // What was understood from a typed sentence (see lib/spoken.ts): the task as it will be added, its date, time and
  // repeat, and anything that was a guess. The ✕ keeps the words exactly as typed.
  import { app } from '../app.svelte';
  import { describeDay } from '../lib/when';
  import { describeTaskRepeat } from '../lib/recurtask';
  import type { Spoken } from '../lib/spoken';

  let { said, onkeep }: { said: Spoken; onkeep: () => void } = $props();
  const clock = (d: Date): string => d.toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' });
</script>

<div class="quick-preview" role="status">
  <span class="quick-title">{said.text}</span>
  {#if said.due}<span class="chip-s">{describeDay(said.due, app.today())}</span>{/if}
  {#if said.remind}<span class="chip-s">⏰ {clock(said.remind)}</span>{/if}
  {#if said.repeat}<span class="chip-s">↻ {describeTaskRepeat(said.repeat, said.every, said.days)}</span>{/if}
  <button type="button" class="icon-btn small" aria-label="Keep as typed" title="Keep as typed" onclick={onkeep}>✕</button>
  {#each said.doubts as d (d)}<span class="quick-doubt dim small">{d}</span>{/each}
</div>
