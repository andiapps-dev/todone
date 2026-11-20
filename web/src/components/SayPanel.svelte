<script lang="ts">
  import { onDestroy, onMount } from 'svelte';
  import { app } from '../app.svelte';
  import { describeSpeechError, explainNotAllowed, heard, micPermission, say, SayQueue, speechRecognizer, type SayOutcome, type SpeechRecognitionLike } from '../lib/say';
  import Sheet from './Sheet.svelte';

  /** listenNow: opened by tapping the microphone button, so start listening at once (the tap is the permission to). */
  /** autoStart: opened from the "Add by voice" launcher, so start listening without a tap if the browser lets us. */
  let { defaultList, onclose, autoStart = false, listenNow = false }: { defaultList: string; onclose: () => void; autoStart?: boolean; listenNow?: boolean } = $props();

  const Recognizer = speechRecognizer();
  let listening = $state(false);
  let sending = $state(false);
  let text = $state('');
  let error = $state('');
  let outcome = $state<SayOutcome | null>(null);
  let rec: SpeechRecognitionLike | null = null;

  const queue = () => new SayQueue(localStorage, `todone.say.${app.user?.id ?? ''}`);
  const waiting = $derived.by(() => {
    outcome; // re-read after each send
    try {
      return queue().size;
    } catch {
      return 0;
    }
  });

  async function send(sentence: string): Promise<void> {
    sending = true;
    error = '';
    try {
      outcome = await say(app.api, queue(), sentence, defaultList);
      if (outcome.kind === 'done') {
        text = '';
        void app.engine?.sync(); // show it straight away rather than waiting for the live update
      }
    } finally {
      sending = false;
    }
  }

  function listen(automatic = false): void {
    if (!Recognizer || listening) return;
    error = '';
    outcome = null;
    text = '';
    let last = { text: '', final: false };
    const r = new Recognizer();
    r.lang = navigator.language || 'en-US';
    r.interimResults = true; // show the words as they come
    r.continuous = false;
    r.maxAlternatives = 1;
    r.onresult = (e) => {
      last = heard(e);
      text = last.text;
    };
    r.onerror = (e) => {
      if (e.error === 'not-allowed') {
        // Say why, from the microphone's real permission state, not a guess.
        void micPermission().then((state) => (error = explainNotAllowed(state, automatic)));
        error = '…'; // stops the end handler sending nothing; replaced as soon as the state is known
      } else {
        error = describeSpeechError(e.error);
      }
    };
    r.onend = () => {
      listening = false;
      rec = null;
      if (error) return;
      if (last.text) void send(last.text);
      else error = describeSpeechError('no-speech');
    };
    rec = r;
    listening = true;
    try {
      r.start();
    } catch {
      listening = false;
      rec = null;
      error = 'Could not start listening. Try again, or type instead.';
    }
  }

  function toggle(): void {
    if (listening) rec?.stop(); // finishes what it has heard, then ends and sends
    else listen(false);
  }

  onMount(() => {
    if (autoStart) listen(true);
    else if (listenNow) listen(false);
  });

  function submit(ev: SubmitEvent): void {
    ev.preventDefault();
    if (text.trim() && !sending) void send(text);
  }

  onDestroy(() => rec?.abort());
</script>

<Sheet title="Add by voice" {onclose}>
  <div class="say">
    {#if Recognizer}
      <button type="button" class="mic-big" class:on={listening} aria-pressed={listening} aria-label={listening ? 'Stop listening' : 'Start listening'} onclick={toggle} disabled={sending}>
        <svg viewBox="0 0 24 24" width="40" height="40" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><rect x="9" y="2" width="6" height="12" rx="3"/><path d="M5 11a7 7 0 0 0 14 0M12 18v4M8 22h8"/></svg>
      </button>
      <p class="say-status" role="status" aria-live="polite">{listening ? 'Listening…' : sending ? 'Adding…' : 'Tap and speak'}</p>
    {:else}
      <p class="dim say-status">This browser cannot listen. Type your request below, or use your keyboard's microphone to dictate it.</p>
    {/if}

    <form class="say-form" onsubmit={submit}>
      <input aria-label="What to add" placeholder="add milk, eggs and bread to groceries" bind:value={text} maxlength="2000" autocomplete="off" enterkeyhint="send" />
      <button class="btn small primary" type="submit" disabled={sending || !text.trim()}>Add</button>
    </form>

    {#if error && error !== '…'}<p class="share-error" role="alert">{error}</p>{/if}
    {#if outcome}
      <p class="say-result" class:review={outcome.kind === 'done' && outcome.result.review} class:queued={outcome.kind === 'queued'} class:refused={outcome.kind === 'refused'} role="status">
        {outcome.kind === 'done' ? outcome.result.message : outcome.message}
      </p>
    {/if}
    {#if waiting > 0}<p class="dim small">{waiting} waiting to send</p>{/if}

    <ul class="say-hints dim small">
      <li>“Add milk, eggs and bread to groceries”</li>
      <li>“Add milk to shoprite groceries” (goes under the Shoprite task)</li>
      <li>“Add call mom on friday at 9 AM”</li>
      <li>“Add check the oven tonight at 6 PM”</li>
    </ul>
    <p class="dim small">If it can't tell where something belongs it goes to “Needs review”, with a note and a reminder 5 minutes later.</p>
  </div>
</Sheet>
