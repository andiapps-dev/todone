<script lang="ts">
  // A reminder for any day and time, repeating or not. Nothing is saved until the button at the bottom is pressed, and
  // the line above the button says what will be set. It lives in ReminderPopup.
  import { app } from '../app.svelte';
  import { localZone, type ReminderEntry, type Repeat, type Task } from '../lib/engine';
  import { COMMON_TIMES, dayKey, defaultWhen, hasPassed } from '../lib/reminderpick';
  import { alignFirst, LAST_DAY, WEEKDAYS } from '../lib/repeat';
  import { clockLabel } from '../lib/morning';
  import { describeWhen, dueAt, REPEAT_LABELS } from '../lib/when';
  import DayCalendar from './DayCalendar.svelte';
  import TimePick from './TimePick.svelte';

  /** `edit` changes an existing reminder instead of adding one. */
  let { task, edit, ondone }: { task: Task; edit?: ReminderEntry; ondone: () => void } = $props();

  // svelte-ignore state_referenced_locally
  const had = edit?.at ? new Date(edit.at) : null;
  // svelte-ignore state_referenced_locally
  const start = had ? { day: dayKey(had), clock: `${String(had.getHours()).padStart(2, '0')}:${String(had.getMinutes()).padStart(2, '0')}` } : defaultWhen(app.nowMs);
  let day = $state(start.day);
  let clock = $state(start.clock);
  // svelte-ignore state_referenced_locally
  let repeat = $state<Repeat>(edit?.repeat ?? '');
  // svelte-ignore state_referenced_locally
  let days = $state<number[]>([...(edit?.days ?? [])]);
  // svelte-ignore state_referenced_locally
  let tzMode = $state<'follow' | 'fixed'>(edit?.tzMode === 'fixed' ? 'fixed' : 'follow');
  const zoneName = localZone();
  // The repeat options stay folded until asked for; an existing repeating reminder opens with them showing.
  // svelte-ignore state_referenced_locally
  let showRepeat = $state(!!edit?.repeat && !edit?.fromUser);
  /** The common times are one tap; the hour and minute buttons are for any other. */
  // svelte-ignore state_referenced_locally
  let otherTime = $state(!COMMON_TIMES.includes(start.clock));

  const at = $derived(dueAt(day, clock));
  const chosen = $derived(repeat === 'weekly' || repeat === 'monthly' ? days : []);
  const first = $derived(at && repeat ? alignFirst(at, repeat, chosen) : at);
  const passed = $derived(first !== null && hasPassed(first, app.nowMs));

  function set(iso: string | null): void {
    if (!iso) return;
    app.remind(task.id, repeat ? alignFirst(iso, repeat, chosen) : iso, repeat, [...chosen], tzMode, edit);
    ondone();
  }
  function toggleDay(d: number): void {
    days = days.includes(d) ? days.filter((x) => x !== d) : [...days, d];
  }
</script>

<div class="rem-picker">
  <DayCalendar value={day} today={app.today()} min={app.today()} onpick={(d) => (day = d)} />
  <div class="time-chips presets" role="group" aria-label="Time">
    {#each COMMON_TIMES as t (t)}
      <button type="button" class="chip-btn" class:on={!otherTime && clock === t} aria-pressed={!otherTime && clock === t} onclick={() => { clock = t; otherTime = false; }}>{clockLabel(t)}</button>
    {/each}
    <button type="button" class="chip-btn other-time" class:on={otherTime} aria-expanded={otherTime} onclick={() => (otherTime = !otherTime)}>Other…</button>
  </div>
  {#if otherTime}<TimePick value={clock} onpick={(c) => (clock = c)} />{/if}

  {#if !edit?.fromUser}<!-- a reminder somebody else made for me keeps the way it repeats: only when it is can be moved -->
  <button type="button" class="fold-row" data-fold="repeat" aria-expanded={showRepeat} onclick={() => (showRepeat = !showRepeat)}>
    <span>Repeat{repeat ? `: ${REPEAT_LABELS[repeat]}` : ''}</span><span aria-hidden="true">{showRepeat ? '▾' : '▸'}</span>
  </button>{/if}
  {#if showRepeat}<div class="repeat-more">
    <label class="every">Repeat
      <select aria-label="Repeat this reminder" bind:value={repeat} onchange={() => (days = [])}>
        {#each Object.entries(REPEAT_LABELS) as [v, label] (v)}<option value={v}>{label}</option>{/each}
      </select>
    </label>
    {#if repeat !== ''}
      <label class="every">Time zone
        <select aria-label="Time zone for this reminder" bind:value={tzMode}>
          <option value="follow">Follow my time zone</option>
          <option value="fixed">Stay on {zoneName || 'this time zone'}</option>
        </select>
      </label>
    {/if}
    {#if repeat === 'weekly'}
      <div class="day-picker" role="group" aria-label="Days of the week">
        {#each WEEKDAYS as name, d (d)}
          <button type="button" class="chip-btn day" class:on={days.includes(d)} aria-pressed={days.includes(d)} onclick={() => toggleDay(d)}>{name}</button>
        {/each}
      </div>
      {#if days.length === 0}<p class="dim small">No days picked: it repeats on the weekday of the day you choose.</p>{/if}
    {:else if repeat === 'monthly'}
      <div class="day-picker month" role="group" aria-label="Days of the month">
        {#each Array.from({ length: 31 }, (_, i) => i + 1) as d (d)}
          <button type="button" class="chip-btn day" class:on={days.includes(d)} aria-pressed={days.includes(d)} onclick={() => toggleDay(d)}>{d}</button>
        {/each}
        <button type="button" class="chip-btn day wide" class:on={days.includes(LAST_DAY)} aria-pressed={days.includes(LAST_DAY)} onclick={() => toggleDay(LAST_DAY)}>Last day</button>
      </div>
      {#if days.length === 0}<p class="dim small">No days picked: it repeats on the day of the month you choose. A day a short month lacks (like the 31st) falls on its last day.</p>{/if}
    {/if}
  </div>{/if}

  <div class="rem-foot">
    <p class="rem-summary" class:bad={passed} role="status">{passed ? 'That time has already passed' : first ? describeWhen(first, app.nowMs) : ''}</p>
    <button type="button" class="btn primary rem-set" disabled={!first || passed} onclick={() => set(at)}>{edit ? 'Save reminder' : 'Set reminder'}</button>
  </div>
</div>
