<script lang="ts">
  import { onMount, tick } from 'svelte';
  import { app } from '../app.svelte';
  import type { NotificationSettings } from '../lib/api';

  /** Called once the settings are on the page (it grows then, so a jump to a section below has to be made again). */
  let { onready, deviceOff = false }: { onready?: () => void; deviceOff?: boolean } = $props();

  let s = $state<NotificationSettings | null>(null);
  let quiet = $state(false);
  let error = $state('');
  let saved = $state('');

  const SNOOZES = [5, 10, 15, 30, 60, 120];
  /** How far apart repeats of an unanswered reminder are, and how many follow (the server's limit). */
  const NAGS = [30, 60, 120, 240];
  const MAX_NAGS = 3;
  const gap = (m: number): string => (m < 60 ? `${m} minutes` : m === 60 ? 'hour' : `${m / 60} hours`);
  // A value set some other way (another client) still shows as itself rather than as the first choice.
  const nagChoices = (m: number): number[] => (NAGS.includes(m) ? NAGS : [...NAGS, m].sort((a, b) => a - b));
  const zone = (): string => {
    try {
      return Intl.DateTimeFormat().resolvedOptions().timeZone || '';
    } catch {
      return '';
    }
  };

  onMount(async () => {
    try {
      s = await app.api.getSettings();
      quiet = s.quietStart !== '' && s.quietEnd !== '';
    } catch {
      error = 'These settings need a connection. Try again when you are online.';
    }
    await tick();
    onready?.();
  });

  async function save(): Promise<void> {
    if (!s) return;
    error = saved = '';
    const next: NotificationSettings = {
      ...s,
      quietStart: quiet ? s.quietStart || '22:00' : '',
      quietEnd: quiet ? s.quietEnd || '07:00' : '',
      tz: zone() || s.tz,
    };
    try {
      s = await app.api.saveSettings(next);
      saved = 'Saved';
    } catch (e) {
      error = (e as Error).message;
    }
  }
</script>

<section class="card stack-left" aria-label="Your day">
  <h2>Your day</h2>
  {#if error}<p class="notice-text" role="alert">{error}</p>{/if}
  {#if s}
    <label class="switch-row">
      <input type="checkbox" checked={s.pushEnabled} onchange={(ev) => { s!.pushEnabled = ev.currentTarget.checked; void save(); }} />
      <span class="sw-text"><span>Send me notifications</span><span class="dim small">Reminders still show in the app.</span></span>
    </label>
    {#if s.pushEnabled && deviceOff}
      <p class="device-off small">This device isn't receiving them. <a href="#/notifications">See This device</a></p>
    {/if}

    <label class="switch-row">
      <input type="checkbox" checked={s.digestEnabled} onchange={(ev) => { s!.digestEnabled = ev.currentTarget.checked; void save(); }} />
      <span class="sw-text"><span>Morning summary</span><span class="dim small">What is due today, once a day, when something is.</span></span>
    </label>
    {#if s.digestEnabled}
      <div class="quiet-times">
        <label>Send it at <input class="pref-input" type="time" value={s.digestTime || '07:00'} aria-label="Morning summary time" onchange={(ev) => { s!.digestTime = ev.currentTarget.value || '07:00'; void save(); }} /></label>
      </div>
    {/if}

    <label class="switch-row">
      <input type="checkbox" checked={quiet} onchange={(ev) => { quiet = ev.currentTarget.checked; void save(); }} />
      <span class="sw-text"><span>Quiet hours</span><span class="dim small">Notifications are held until they end.</span></span>
    </label>
    {#if quiet}
      <div class="quiet-times">
        <label>From <input class="pref-input" type="time" value={s.quietStart || '22:00'} aria-label="Quiet hours start" onchange={(ev) => { s!.quietStart = ev.currentTarget.value; void save(); }} /></label>
        <label>Until <input class="pref-input" type="time" value={s.quietEnd || '07:00'} aria-label="Quiet hours end" onchange={(ev) => { s!.quietEnd = ev.currentTarget.value; void save(); }} /></label>
      </div>
    {/if}

    <label class="switch-row">
      <input type="checkbox" checked={!s.nagOff} onchange={(ev) => { s!.nagOff = !ev.currentTarget.checked; void save(); }} />
      <span class="sw-text"><span>Keep reminding me until it's done</span><span class="dim small">If you don't tick the task off, the reminder is sent again, up to {MAX_NAGS} more times. Snoozing or ticking it off stops them.</span></span>
    </label>
    {#if !s.nagOff}
      <label class="stack-left snooze">
        <span class="sw-text"><span>Remind me again every</span></span>
        <select class="pref-input" aria-label="Remind me again every" value={s.nagMinutes} onchange={(ev) => { s!.nagMinutes = Number(ev.currentTarget.value); void save(); }}>
          {#each nagChoices(s.nagMinutes) as m (m)}<option value={m}>{m === 60 ? '1 hour' : gap(m)}</option>{/each}
        </select>
      </label>
    {/if}

    <label class="stack-left snooze">
      <span class="sw-text"><span>Snooze length</span><span class="dim small">What the Snooze button on a notification does.</span></span>
      <select class="pref-input" aria-label="Snooze length" value={s.snoozeMinutes} onchange={(ev) => { s!.snoozeMinutes = Number(ev.currentTarget.value); void save(); }}>
        {#each SNOOZES as m (m)}<option value={m}>{m < 60 ? `${m} minutes` : m === 60 ? '1 hour' : `${m / 60} hours`}</option>{/each}
      </select>
    </label>
    <p class="dim small">Time zone: <b>{s.tz || 'not reported yet'}</b>. Quiet hours, the morning summary, and reminders set to “follow my time zone” use it, and it updates when you open ToDone somewhere new.</p>
    {#if saved}<p class="dim small" role="status">{saved}</p>{/if}
  {:else if !error}
    <p class="dim">Loading…</p>
  {/if}
</section>
