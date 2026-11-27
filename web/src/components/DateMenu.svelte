<script lang="ts">
  // The same date choices as DateChips, as the items of a drop-down menu: for several tasks at once.
  import { app } from '../app.svelte';
  import { describeDay, duePresets } from '../lib/when';
  import PickDate from './PickDate.svelte';

  /** `onpick` gets the date and how to say it ("tomorrow", "Fri 4 Dec"); `none` also offers clearing it. */
  let { onpick, close, inputLabel = 'Pick a due date', disabled = false, none = false }: { onpick: (date: string | null, said: string) => void; close: () => void; inputLabel?: string; disabled?: boolean; none?: boolean } = $props();

  const today = $derived(app.today());
  const choose = (date: string | null, said: string): void => {
    close();
    onpick(date, said);
  };
</script>

{#each duePresets(today) as c (c.id)}<button role="menuitem" {disabled} onclick={() => choose(c.date, c.label.toLowerCase())}>{c.label}</button>{/each}
<PickDate kind="menu-pick" label={inputLabel} {disabled} onpick={(d) => choose(d, describeDay(d, today))} />
{#if none}
  <hr />
  <button role="menuitem" {disabled} onclick={() => choose(null, '')}>No date</button>
{/if}
