<script lang="ts">
  import { onMount, tick } from 'svelte';
  import { app } from '../app.svelte';
  import { setShowOthersDone, showOthersDone } from '../lib/othersdone';
  import { cue, readySound, setVoiceSound, voiceSound } from '../lib/cue';
  import { currentState, deviceLabel, disable, enable, isIOS, type PushState } from '../lib/push';

  let { onready, onstate }: { onready?: () => void; onstate?: (receiving: boolean) => void } = $props();
  let synced = $state('');
  async function syncNow(): Promise<void> {
    synced = 'Syncing…';
    await app.engine?.sync();
    // A follow-up sync may already be under way, so only a real problem is reported as one.
    const state = app.engine?.status.state;
    synced = state === 'offline' ? 'Offline: it will sync when you are back' : state === 'error' || state === 'signedOut' ? 'Could not sync' : 'Synced';
  }
  let othersDone = $state(showOthersDone());
  let sounds = $state(voiceSound());
  function chooseSound(on: boolean): void {
    sounds = on;
    setVoiceSound(on);
    if (on) {
      readySound();
      cue('added'); // so they hear what was switched on
    }
  }

  let ps = $state<PushState | null>(null);
  let busy = $state(false);
  let message = $state('');
  let label = $state(deviceLabel());

  async function refresh(): Promise<void> {
    ps = await currentState(app.api);
    onstate?.(ps.subscribed);
  }
  onMount(async () => {
    await refresh();
    await tick();
    onready?.();
  });

  async function turnOn(): Promise<void> {
    busy = true;
    message = '';
    try {
      await enable(app.api, label.trim() || deviceLabel());
      message = 'Reminders are on for this device.';
    } catch (e) {
      message = (e as Error).message;
    } finally {
      busy = false;
      await refresh();
    }
  }

  async function turnOff(): Promise<void> {
    busy = true;
    message = '';
    try {
      await disable(app.api);
      message = 'Reminders are off for this device.';
    } finally {
      busy = false;
      await refresh();
    }
  }

  async function test(): Promise<void> {
    busy = true;
    message = '';
    try {
      const r = await app.api.pushTest();
      message = r.sent > 0 ? `Sent to ${r.sent} device${r.sent === 1 ? '' : 's'}. It should arrive in a moment.` : 'The test could not be delivered. Try turning reminders off and on again.';
    } catch (e) {
      message = (e as Error).message;
    } finally {
      busy = false;
    }
  }
</script>

<section class="card stack-left" aria-label="This device">
  <h2>This device</h2>
  {#if !ps}
    <p class="dim">Checking this device…</p>
  {:else if ps.support.kind === 'needs-install'}
    <h3>Add ToDone to your Home Screen first</h3>
    <p>iPhones only allow notifications for apps on the Home Screen.</p>
    <ol>
      <li>Open this page in <b>Safari</b>.</li>
      <li>Tap <b>Share</b>, then <b>Add to Home Screen</b>.</li>
      <li>Open <b>ToDone</b> from its new icon (not from Safari) and come back here.</li>
    </ol>
  {:else if ps.support.kind === 'unsupported'}
    <h3>Not available on this device</h3>
    <p class="dim">{ps.support.reason}</p>
    <p>You can still use the <a href="#/reminders">Reminders list</a> inside the app.</p>
  {:else if !ps.serverEnabled}
    <h3>Not set up yet</h3>
    <p class="dim">Notifications aren't turned on for this server yet. The <a href="#/reminders">Reminders list</a> in the app still works.</p>
  {:else if ps.permission === 'denied'}
    <h3>Notifications are blocked</h3>
    <p>ToDone was told not to show notifications. To change that:</p>
    <ul class="steps">
      <li><b>iPhone:</b> Settings → Notifications → ToDone → Allow Notifications.</li>
      <li><b>Android:</b> Settings → Apps → ToDone → Notifications → On.</li>
      <li><b>Computer:</b> click the lock or tune icon next to the address and allow notifications.</li>
    </ul>
    <button class="btn" onclick={refresh}>I changed it</button>
  {:else if ps.subscribed}
    <h3>Reminders are on for this device</h3>
    <p class="dim">You'll get a notification when a reminder is due, with Done and Snooze buttons where your phone allows.</p>
    <div class="row-actions">
      <button class="btn primary" disabled={busy} onclick={test}>Send a test</button>
      <button class="btn" disabled={busy} onclick={turnOff}>Turn off here</button>
    </div>
    {#if !isIOS()}
      <p><b>Not popping up on screen?</b></p>
      <p class="dim small">
        Phones often file notifications quietly. On <b>Samsung</b>: Settings → Notifications → Advanced settings → turn on
        “Manage notification categories for each app”, then Settings → Apps → ToDone → Notifications → General → <b>Allow pop-up</b>.
        On other Android phones set ToDone's notifications to <b>Urgent</b> or <b>Pop on screen</b>.
      </p>
    {/if}
  {:else}
    <h3>Get reminders as notifications</h3>
    <p class="dim">When a reminder comes due, ToDone can notify you even when the app is closed. Your phone will ask for permission.</p>
    <label class="field">
      <span class="dim small">Name this device</span>
      <input bind:value={label} maxlength="80" aria-label="Device name" />
    </label>
    <button class="btn primary" disabled={busy} onclick={turnOn}>Turn on reminders</button>
  {/if}
  {#if message}<p class="notice-text" role="status">{message}</p>{/if}

  <label class="switch-row">
    <input type="checkbox" checked={sounds} onchange={(ev) => chooseSound(ev.currentTarget.checked)} />
    <span class="sw-text"><span>Sounds when adding by voice</span><span class="dim small">A different one for added, needs review, saved for later and not added. This device only.</span></span>
  </label>

  <label class="switch-row">
    <input type="checkbox" checked={othersDone} onchange={(ev) => { othersDone = ev.currentTarget.checked; setShowOthersDone(othersDone); }} />
    <span class="sw-text"><span>Activity on shared lists</span><span class="dim small">A short message while the app is open when someone finishes a task or gives you one. This device only.</span></span>
  </label>

  <div class="row-actions">
    <button type="button" class="btn small" onclick={syncNow}>Sync now</button>
    {#if synced}<span class="dim small" role="status">{synced}</span>{/if}
  </div>
</section>
