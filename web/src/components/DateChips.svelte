<script lang="ts">
  // A task's due date as a row of buttons: the ready-made days, any other date, and none. Used in a task's details and
  // in its menu, so the two look and behave the same. (A drop-down of the same choices is DateMenu.)
  import { app } from '../app.svelte';
  import { openPicker } from '../lib/openpicker';
  import { describeDay, duePresets } from '../lib/when';

  let { due, onpick, label, inputLabel, extra = '' }: { due: string | null; onpick: (date: string | null) => void; label: string; inputLabel: string; extra?: string } = $props();

  const today = $derived(app.today());
  const choices = $derived(duePresets(today));
  /** A date that is none of the ready-made ones is shown on the date button itself. */
  const custom = $derived(due !== null && !choices.some((c) => c.date === due));
</script>

<div class="presets {extra}" role="group" aria-label={label}>
  {#each choices as c (c.id)}
    <button type="button" class="chip-btn" class:on={due === c.date} aria-pressed={due === c.date} onclick={() => onpick(c.date)}>{c.label}</button>
  {/each}
  <!-- The date field lies unseen over the button; desktop Chrome only opens its calendar if asked to (openPicker). -->
  <label class="chip-btn pick-date" class:on={custom} class:custom-due={custom}>{custom ? describeDay(due!, today) : 'Pick date…'}<input type="date" value={due ?? ''} aria-label={inputLabel} onclick={openPicker} onchange={(ev) => onpick(ev.currentTarget.value || null)} /></label>
  {#if due}<button type="button" class="chip-btn" aria-label="Clear due date" onclick={() => onpick(null)}>No date</button>{/if}
</div>
