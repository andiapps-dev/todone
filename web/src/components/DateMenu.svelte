<script lang="ts">
  // The same date choices as DateChips, as the items of a drop-down menu: for several tasks at once.
  import { app } from '../app.svelte';
  import { describeDay, duePresets } from '../lib/when';

  /** `onpick` gets the date and how to say it ("tomorrow", "Fri 4 Dec"); `none` also offers clearing it. */
  let { onpick, close, inputLabel = 'Pick a due date', disabled = false, none = false }: { onpick: (date: string | null, said: string) => void; close: () => void; inputLabel?: string; disabled?: boolean; none?: boolean } = $props();

  const today = $derived(app.today());
  const choose = (date: string | null, said: string): void => {
    close();
    onpick(date, said);
  };
  // The calendar is a panel of its own: the menu is gone by the time a day is tapped, so what it needs is kept here.
  function pickDate(): void {
    const [now, then] = [today, onpick];
    close();
    app.datePick = { title: inputLabel, onpick: (d) => then(d, describeDay(d, now)) };
  }
</script>

{#each duePresets(today) as c (c.id)}<button role="menuitem" {disabled} onclick={() => choose(c.date, c.label.toLowerCase())}>{c.label}</button>{/each}
<button role="menuitem" class="menu-pick" {disabled} onclick={pickDate}>Pick date…</button>
{#if none}
  <hr />
  <button role="menuitem" {disabled} onclick={() => choose(null, '')}>No date</button>
{/if}
