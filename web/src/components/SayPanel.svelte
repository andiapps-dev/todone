<script lang="ts">
  import { onDestroy, onMount } from 'svelte';
  import { app } from '../app.svelte';
  import { describeSpeechError, dropRecognizer, isSafariEngine, markRecognized, NO_SIGN_OF_LIFE_MS, NO_SPEECH_EVER_MS, recognizedBefore, resumeVoiceAfterReload, sharedRecognizer, explainNotAllowed, heard, micPermission, say, SayQueue, speechRecognizer, type SayOutcome, type SpeechRecognitionLike } from '../lib/say';
  import { hideVoiceCover, showVoiceCover } from '../lib/voicecover';
  import Sheet from './Sheet.svelte';
  import { cue, MARKS, readySound, signalOf } from '../lib/cue';

  /** listenNow: opened by tapping the microphone button, so start listening at once (the tap is the permission to). */
  /** autoStart: opened from the "Add by voice" launcher, so start listening without a tap if the browser lets us. */
  let { defaultList, onclose, autoStart = false, listenNow = false }: { defaultList: string; onclose: () => void; autoStart?: boolean; listenNow?: boolean } = $props();

  const Recognizer = speechRecognizer();
  let listening = $state(false);
  let sending = $state(false);
  let text = $state('');
  let error = $state('');
  let outcome = $state<SayOutcome | null>(null);
  let undoing = $state(false);
  let undone = $state('');
  let rec: SpeechRecognitionLike | null = null;
  const safari = isSafariEngine();
  let canReset = $state(false);
  function reloadForMicrophone(): void {
    resumeVoiceAfterReload(defaultList);
    showVoiceCover();
    location.reload();
  }
  let input: HTMLInputElement | undefined = $state();
  // What the browser reported, with times, shown when something goes wrong so it can be told what it did.
  let trace = $state<string[]>([]);
  let t0 = 0;
  const note = (what: string) => (trace = [...trace, `${((Date.now() - t0) / 1000).toFixed(1)}s ${what}`].slice(-12));
  let watchdog: ReturnType<typeof setTimeout> | undefined;
  const stillMine = (r: SpeechRecognitionLike) => rec === r;

  /** Stops an attempt that is not answering: forgets this recognizer so the next try gets a fresh one. */
  function giveUp(r: SpeechRecognitionLike): void {
    if (!stillMine(r)) return;
    rec = null;
    listening = false;
    detach(r);
    dropRecognizer();
    note('gave up');
    error = safari
      ? 'The microphone did not respond. Reload to reset it, or tap the box below and use the microphone on your keyboard.'
      : 'The microphone did not respond. Tap it to try again, or type instead.';
    if (safari) {
      canReset = true;
      input?.focus();
    }
  }

  /** Lets go of a recognizer without its late events touching this panel. */
  function detach(r: SpeechRecognitionLike): void {
    clearTimeout(watchdog);
    r.onresult = r.onerror = r.onend = null;
    r.onaudiostart = r.onspeechstart = null;
    try {
      r.stop();
    } catch {
      /* already stopped */
    }
  }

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
    undone = '';
    try {
      await app.engine?.sendPending(); // the server places it by what it knows: a just-changed setting, a new list
      outcome = await say(app.api, queue(), sentence, defaultList);
      cue(signalOf(outcome));
      if (outcome.kind === 'done') {
        text = '';
        void app.engine?.sync(); // show it straight away rather than waiting for the live update
      }
    } finally {
      sending = false;
    }
  }

  /** Heard it wrong: take back everything that sentence added. */
  async function undo(id: string): Promise<void> {
    undoing = true;
    try {
      const { removed } = await app.api.undoSay(id);
      undone = `Taken back: ${removed} ${removed === 1 ? 'task' : 'tasks'} removed.`;
      void app.engine?.sync();
    } catch {
      error = 'Could not undo that right now. You can delete the tasks from the list.';
    } finally {
      undoing = false;
    }
  }

  function openWhereItWent(listId: string): void {
    onclose();
    location.hash = `#/l/${listId}`;
  }

  function listen(automatic = false): void {
    if (!Recognizer || listening) return;
    readySound(); // during the tap, so the answer can be heard when it comes
    // Safari's recognizer only works once per page load (it reports audio and then nothing): reload, and the
    // panel reopens by itself for the same list.
    if (safari && recognizedBefore()) return reloadForMicrophone();
    error = '';
    canReset = false;
    outcome = null;
    undone = '';
    text = '';
    let last = { text: '', final: false };
    const r = sharedRecognizer(Recognizer);
    r.lang = navigator.language || 'en-US';
    r.interimResults = true; // show the words as they come
    r.continuous = false;
    r.maxAlternatives = 1;
    t0 = Date.now();
    trace = [];
    // Two stages: some sign the microphone started, then some speech or a result or the end.
    const alive = () => clearTimeout(watchdog);
    r.onaudiostart = () => {
      note('audio started');
      clearTimeout(watchdog);
      watchdog = setTimeout(() => giveUp(r), NO_SPEECH_EVER_MS);
    };
    r.onspeechstart = () => {
      note('speech heard');
      alive();
    };
    r.onresult = (e) => {
      note('result');
      alive();
      last = heard(e);
      text = last.text;
    };
    r.onerror = (e) => {
      note(`error ${e.error}`);
      alive();
      if (e.error === 'not-allowed') {
        // Say why, from the microphone's real permission state, not a guess.
        void micPermission().then((state) => (error = explainNotAllowed(state, automatic)));
        error = '…'; // stops the end handler sending nothing; replaced as soon as the state is known
      } else {
        error = describeSpeechError(e.error);
      }
    };
    r.onend = () => {
      note('ended');
      alive();
      if (!stillMine(r)) return;
      listening = false;
      rec = null;
      if (error) return;
      if (last.text) {
        markRecognized();
        void send(last.text);
      }
      else error = describeSpeechError('no-speech');
    };
    rec = r;
    listening = true;
    note('start');
    watchdog = setTimeout(() => giveUp(r), NO_SIGN_OF_LIFE_MS);
    try {
      r.start();
    } catch {
      clearTimeout(watchdog);
      dropRecognizer();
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
    hideVoiceCover(); // a page reloaded for Safari's microphone held a cover until now
    if (autoStart) listen(true);
    else if (listenNow) listen(false);
  });

  function submit(ev: SubmitEvent): void {
    ev.preventDefault();
    readySound();
    if (text.trim() && !sending) void send(text);
  }

  onDestroy(() => {
    // Closing the panel stops listening cleanly (not abort(), which leaves Safari's microphone stuck).
    if (rec) detach(rec);
    rec = null;
  });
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
      <input bind:this={input} aria-label="What to add" placeholder="add milk, eggs and bread to groceries" bind:value={text} maxlength="2000" autocomplete="off" enterkeyhint="send" />
      <button class="btn small primary" type="submit" disabled={sending || !text.trim()}>Add</button>
    </form>

    {#if safari && Recognizer && !error}
      <p class="dim small">On iPhone and Safari, if the microphone stops responding, tap the box below and use the microphone on your keyboard.</p>
    {/if}
    {#if error && error !== '…'}
      <p class="share-error" role="alert">{error}</p>
      {#if canReset}<button class="btn small" type="button" onclick={reloadForMicrophone}>Reload to reset the microphone</button>{/if}
      {#if trace.length}<details class="dim small"><summary>What the browser reported</summary>{trace.join(' · ')}</details>{/if}
    {/if}
    {#if outcome}
      <p class="say-result" class:review={outcome.kind === 'done' && outcome.result.review} class:queued={outcome.kind === 'queued'} class:refused={outcome.kind === 'refused'} role="status">
        {#if !undone}<span class="say-mark" aria-hidden="true">{MARKS[signalOf(outcome)]}</span>{/if}{undone || (outcome.kind === 'done' ? outcome.result.message : outcome.message)}
      </p>
      {#if outcome.kind === 'done' && !outcome.result.duplicate && !undone}
        {@const done = outcome}
        <div class="row-actions say-actions">
          <button class="btn small" type="button" onclick={() => openWhereItWent(done.result.listId)}>Open</button>
          <button class="btn small" type="button" disabled={undoing} onclick={() => undo(done.id)}>Undo</button>
        </div>
      {/if}
    {/if}
    {#if waiting > 0}<p class="dim small">{waiting} waiting to send</p>{/if}

    <ul class="say-hints dim small">
      <li>“Add milk, eggs and bread to groceries”</li>
      <li>“Add milk to shoprite groceries” (goes under the Shoprite task)</li>
      <li>“Add call mom on friday at 9 AM”</li>
      <li>“Add check the oven tonight at 6 PM”</li>
    </ul>
    <p class="dim small">If it can't tell where something belongs it goes in your Inbox under “To review”, with a note and a reminder 5 minutes later.</p>
  </div>
</Sheet>
