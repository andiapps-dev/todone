<script lang="ts">
  // A month to pick a day from, with the chosen day filled in solid and today ringed. Every date in ToDone is picked
  // here, so a chosen day looks the same everywhere and on every phone.
  import { monthGrid } from '../lib/reminderpick';
  import { WEEKDAYS } from '../lib/repeat';

  /** `value` is the chosen day, or '' for none yet. Days before `min` cannot be picked (a due date has no `min`). */
  let { value, today, min = '', label = 'Day', onpick }: { value: string; today: string; min?: string; label?: string; onpick: (day: string) => void } = $props();

  // The month on show: the chosen day's (or today's), until the arrows move it.
  let shown = $state<{ y: number; m: number } | null>(null);
  const month = $derived.by(() => shown ?? { y: Number((value || today).slice(0, 4)), m: Number((value || today).slice(5, 7)) - 1 });
  const weeks = $derived(monthGrid(month.y, month.m));
  const title = $derived(new Date(month.y, month.m, 1).toLocaleDateString(undefined, { month: 'long', year: 'numeric' }));
  const atStart = $derived(min !== '' && `${month.y}-${String(month.m + 1).padStart(2, '0')}` <= min.slice(0, 7));

  function move(by: number): void {
    const d = new Date(month.y, month.m + by, 1);
    shown = { y: d.getFullYear(), m: d.getMonth() };
  }
  const full = (day: string): string => new Date(`${day}T00:00:00`).toLocaleDateString(undefined, { weekday: 'long', day: 'numeric', month: 'long', year: 'numeric' });
</script>

<div class="cal" role="group" aria-label={label}>
  <div class="cal-head">
    <button type="button" class="icon-btn small" aria-label="Previous month" disabled={atStart} onclick={() => move(-1)}>‹</button>
    <span class="cal-title" aria-live="polite">{title}</span>
    <button type="button" class="icon-btn small" aria-label="Next month" onclick={() => move(1)}>›</button>
  </div>
  <div class="cal-grid">
    {#each WEEKDAYS as w (w)}<span class="cal-weekday" aria-hidden="true">{w.slice(0, 2)}</span>{/each}
    {#each weeks as week, i (i)}
      {#each week as day, j (j)}
        {#if day}
          <button type="button" class="cal-day" class:on={day === value} class:today={day === today} data-day={day} aria-label={full(day)} aria-pressed={day === value} disabled={day < min} onclick={() => onpick(day)}>{Number(day.slice(8))}</button>
        {:else}
          <span></span>
        {/if}
      {/each}
    {/each}
  </div>
</div>
