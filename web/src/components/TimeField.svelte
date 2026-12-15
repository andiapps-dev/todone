<script lang="ts">
  // A time in a settings page: shown on a button, changed with the same hour, minute and AM/PM buttons as a reminder.
  // Nothing is saved until "Save time", so picking the hour and then the minute saves once.
  import { clockLabel } from '../lib/morning';
  import TimePick from './TimePick.svelte';

  let { value, label, text, onsave }: { value: string; label: string; text: string; onsave: (clock: string) => void } = $props();

  let picked = $state<string | null>(null); // what is being chosen, while open
</script>

<div class="time-field">
  <div class="time-field-line">
    <span>{text}</span>
    <button type="button" class="pref-input" data-value={value} aria-label={`${label}: ${clockLabel(value)}`} aria-expanded={picked !== null} onclick={() => (picked = picked === null ? value : null)}>{clockLabel(value)}</button>
  </div>
  {#if picked !== null}
    <div class="time-field-pick" role="group" aria-label={label}>
      <TimePick value={picked} onpick={(c) => (picked = c)} />
      <button type="button" class="btn primary" onclick={() => { onsave(picked!); picked = null; }}>Save time</button>
    </div>
  {/if}
</div>
