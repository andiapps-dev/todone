<script lang="ts">
  import { onMount } from 'svelte';
  import { app } from '../app.svelte';
  import type { NotificationSettings } from '../lib/api';
  import { setShowOthersDone, showOthersDone } from '../lib/othersdone';

  let othersDone = $state(showOthersDone());

  let s = $state<NotificationSettings | null>(null);
  let quiet = $state(false);
  let error = $state('');
  let saved = $state('');

  const SNOOZES = [5, 10, 15, 30, 60, 120];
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

<section class="card stack-left" aria-label="Notification preferences">
  <h2>Your preferences</h2>
  {#if error}<p class="notice-text" role="alert">{error}</p>{/if}
  {#if s}
    <label class="switch-row">
      <input type="checkbox" checked={s.pushEnabled} onchange={(ev) => { s!.pushEnabled = ev.currentTarget.checked; void save(); }} />
      <span class="sw-text"><span>Send me notifications</span><span class="dim small">Reminders still show in the app.</span></span>
    </label>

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
      <input type="checkbox" checked={s.digestEnabled} onchange={(ev) => { s!.digestEnabled = ev.currentTarget.checked; void save(); }} />
      <span class="sw-text"><span>Morning summary</span><span class="dim small">What is due today, once a day.</span></span>
    </label>
    {#if s.digestEnabled}
      <div class="quiet-times">
        <label>Send it at <input class="pref-input" type="time" value={s.digestTime || '07:00'} aria-label="Morning summary time" onchange={(ev) => { s!.digestTime = ev.currentTarget.value || '07:00'; void save(); }} /></label>
      </div>
    {/if}

    <label class="stack-left snooze">
      <span class="sw-text"><span>Snooze length</span><span class="dim small">What the Snooze button on a notification does.</span></span>
      <select class="pref-input" aria-label="Snooze length" value={s.snoozeMinutes} onchange={(ev) => { s!.snoozeMinutes = Number(ev.currentTarget.value); void save(); }}>
        {#each SNOOZES as m (m)}<option value={m}>{m < 60 ? `${m} minutes` : m === 60 ? '1 hour' : `${m / 60} hours`}</option>{/each}
      </select>
    </label>
    <label class="switch-row">
      <input type="checkbox" checked={othersDone} onchange={(ev) => { othersDone = ev.currentTarget.checked; setShowOthersDone(othersDone); }} />
      <span class="sw-text"><span>Activity on shared lists</span><span class="dim small">A short message while the app is open when someone finishes a task or gives you one. This device only.</span></span>
    </label>
    <p class="dim small">Time zone: <b>{s.tz || 'not reported yet'}</b>. Quiet hours, the morning summary, and reminders set to “follow my time zone” use it, and it updates when you open ToDone somewhere new.</p>
    {#if saved}<p class="dim small" role="status">{saved}</p>{/if}
  {:else if !error}
    <p class="dim">Loading…</p>
  {/if}
</section>
