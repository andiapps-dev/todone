<script lang="ts">
  // A reminder for any day and time, repeating or not. Nothing is saved until the button at the bottom is pressed, and
  // the button says what will be set.
  import { onMount } from 'svelte';
  import { app } from '../app.svelte';
  import { localZone, type ReminderEntry, type Repeat, type Task } from '../lib/engine';
  import { dayKey, defaultWhen, hasPassed, quickTimes } from '../lib/reminderpick';
  import { alignFirst, LAST_DAY, WEEKDAYS } from '../lib/repeat';
  import { describeWhen, dueAt, REPEAT_LABELS, reminderPresets } from '../lib/when';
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
  // The calendar and the repeat options stay folded until asked for; an existing reminder opens with them showing.
  // svelte-ignore state_referenced_locally
  let showWhen = $state(!!edit);
  // svelte-ignore state_referenced_locally
  let showRepeat = $state(!!edit?.repeat);

  // It opens below what was pressed, often off the bottom of the screen, so bring it up to where it can be seen.
  let root = $state<HTMLElement>();
  onMount(() => {
    const t = setTimeout(() => root?.scrollIntoView?.({ block: 'start', behavior: 'auto' }), 0);
    return () => clearTimeout(t);
  });

  /** The other one-tap times (the commonest are beside the button that opened this). */
  const more = $derived.by(() => {
    const shown = new Set(quickTimes(app.nowMs, app.today()).map((q) => q.id));
    return reminderPresets(app.nowMs, task.due).filter((p) => !shown.has(p.id));
  });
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

<div class="rem-picker" bind:this={root}>
  {#if !edit && more.length > 0}
    <div class="presets" role="group" aria-label="Other times">
      {#each more as p (p.id)}<button type="button" class="chip-btn" onclick={() => set(p.iso)}>{p.label}</button>{/each}
    </div>
  {/if}
  <button type="button" class="fold-row" data-fold="when" aria-label="Change date and time" aria-expanded={showWhen} onclick={() => (showWhen = !showWhen)}>
    <span>{first ? describeWhen(first, app.nowMs) : 'Pick date & time'}</span><span aria-hidden="true">{showWhen ? '▾' : '▸'}</span>
  </button>
  {#if showWhen}
    <DayCalendar value={day} today={app.today()} min={app.today()} onpick={(d) => (day = d)} />
    <TimePick value={clock} onpick={(c) => (clock = c)} />
  {/if}

  <button type="button" class="fold-row" data-fold="repeat" aria-expanded={showRepeat} onclick={() => (showRepeat = !showRepeat)}>
    <span>Repeat{repeat ? `: ${REPEAT_LABELS[repeat]}` : ''}</span><span aria-hidden="true">{showRepeat ? '▾' : '▸'}</span>
  </button>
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
