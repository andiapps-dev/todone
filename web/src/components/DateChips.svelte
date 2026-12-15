<script lang="ts">
  // A task's due date as a row of buttons: the ready-made days, any other date, and none. Used in a task's details and
  // in its menu, so the two look and behave the same. (A drop-down of the same choices is DateMenu.)
  import { app } from '../app.svelte';
  import DayCalendar from './DayCalendar.svelte';
  import { describeDay, duePresets } from '../lib/when';

  let { due, onpick, label, inputLabel, extra = '' }: { due: string | null; onpick: (date: string | null) => void; label: string; inputLabel: string; extra?: string } = $props();

  const today = $derived(app.today());
  const choices = $derived(duePresets(today));
  /** A date that is none of the ready-made ones is shown on the date button itself. */
  const custom = $derived(due !== null && !choices.some((c) => c.date === due));
  let calendar = $state(false);
  function pick(date: string | null): void {
    calendar = false;
    onpick(date);
  }
</script>

<div class="date-chips">
  <div class="presets {extra}" role="group" aria-label={label}>
    {#each choices as c (c.id)}
      <button type="button" class="chip-btn" class:on={due === c.date} aria-pressed={due === c.date} onclick={() => pick(c.date)}>{c.label}</button>
    {/each}
    <button type="button" class="chip-btn pick-date" class:on={custom || calendar} class:custom-due={custom} aria-expanded={calendar} onclick={() => (calendar = !calendar)}>{custom ? describeDay(due!, today) : 'Pick date…'}</button>
    {#if due}<button type="button" class="chip-btn" aria-label="No date: clear the due date" onclick={() => pick(null)}>No date</button>{/if}
  </div>
  {#if calendar}<DayCalendar label={inputLabel} value={due ?? ''} {today} onpick={pick} />{/if}
</div>
