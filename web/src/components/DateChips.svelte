<script lang="ts">
  // A task's due date as a row of buttons: the ready-made days, any other date, and none. Used in a task's details and
  // in its menu, so the two look and behave the same. (A drop-down of the same choices is DateMenu.)
  import { app } from '../app.svelte';
  import { describeDay, duePresets } from '../lib/when';

  let { due, onpick, label, inputLabel, extra = '' }: { due: string | null; onpick: (date: string | null) => void; label: string; inputLabel: string; extra?: string } = $props();

  const today = $derived(app.today());
  const choices = $derived(duePresets(today));
  /** Tomorrow can also be "this weekend": both name the same day, so only the first is shown as chosen. */
  const chosen = $derived(due === null ? undefined : choices.find((c) => c.date === due)?.id);
  /** A date that is none of the ready-made ones is shown on the date button itself. */
  const custom = $derived(due !== null && !choices.some((c) => c.date === due));
  /** Any other date is picked in a popup over the page (App shows it), so nothing here grows. */
  function other(ev: MouseEvent): void {
    const at = (ev.currentTarget as HTMLElement).getBoundingClientRect();
    app.datePick = { title: inputLabel, value: due ?? '', at, onpick };
  }
</script>

<div class="date-chips">
  <div class="presets {extra}" role="group" aria-label={label}>
    {#each choices as c (c.id)}
      <button type="button" class="chip-btn" class:on={chosen === c.id} aria-pressed={chosen === c.id} onclick={() => onpick(c.date)}>{c.label}</button>
    {/each}
    <button type="button" class="chip-btn pick-date" class:on={custom} class:custom-due={custom} aria-haspopup="dialog" onclick={other}>{custom ? describeDay(due!, today) : 'Pick date…'}</button>
    {#if due}<button type="button" class="chip-btn" aria-label="No date: clear the due date" onclick={() => onpick(null)}>No date</button>{/if}
  </div>
</div>
