<script lang="ts">
  // "Pick date…" wherever the ready-made days are offered, so any date is one step away everywhere.
  import { openPicker } from '../lib/openpicker';

  let { onpick, kind = 'chip-btn', label = 'Pick a due date', disabled = false }: { onpick: (date: string) => void; kind?: string; label?: string; disabled?: boolean } = $props();
</script>

<label class="{kind} pick-date">Pick date…<input type="date" aria-label={label} {disabled} onclick={openPicker} onchange={(ev) => { if (ev.currentTarget.value) onpick(ev.currentTarget.value); }} /></label>
