<script lang="ts">
  // A time picked with buttons, on a 12 or 24 hour clock as the device writes it. What is chosen is filled in solid.
  import { clockOf, from12, to12, uses24h } from '../lib/reminderpick';

  let { value, onpick }: { value: string; onpick: (clock: string) => void } = $props();

  const full = uses24h();
  const parts = $derived(to12(value));
  const hour24 = $derived(Number(value.slice(0, 2)));
  const minute = $derived(parts.minute);
  const hours = full ? Array.from({ length: 24 }, (_, i) => i) : [12, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11];

  const setHour = (h: number): void => onpick(full ? clockOf(h, minute) : from12(h, minute, parts.pm));
  const setMinute = (m: number): void => onpick(clockOf(hour24, m));
  function typeMinute(ev: Event): void {
    const box = ev.currentTarget as HTMLInputElement;
    const m = Number(box.value);
    if (box.value !== '' && Number.isInteger(m) && m >= 0 && m <= 59) setMinute(m);
  }
</script>

<div class="time-pick">
  <div class="time-grid" role="group" aria-label="Hour">
    {#each hours as h (h)}
      {@const on = full ? h === hour24 : h === parts.hour}
      <button type="button" class="pick" class:on data-hour={h} aria-pressed={on} onclick={() => setHour(h)}>{h}</button>
    {/each}
  </div>
  <div class="minute-row">
    <div class="time-grid minutes" role="group" aria-label="Minutes">
      {#each [0, 15, 30, 45] as m (m)}
        <button type="button" class="pick" class:on={m === minute} data-minute={m} aria-pressed={m === minute} onclick={() => setMinute(m)}>:{String(m).padStart(2, '0')}</button>
      {/each}
    </div>
    <input class="minute-box" type="number" min="0" max="59" inputmode="numeric" aria-label="Exact minute" value={String(minute).padStart(2, '0')} oninput={typeMinute} />
  </div>
  {#if !full}
    <div class="ampm" role="group" aria-label="AM or PM">
      {#each [false, true] as pm (pm)}
        <button type="button" class="pick" class:on={parts.pm === pm} aria-pressed={parts.pm === pm} onclick={() => onpick(from12(parts.hour, minute, pm))}>{pm ? 'PM' : 'AM'}</button>
      {/each}
    </div>
  {/if}
</div>
