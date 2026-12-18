<script lang="ts">
  import { app } from '../app.svelte';
  import { describeMismatch, STILL_MISMATCHED } from '../lib/buildcheck';
  import { clearAppFiles, reloadForUpdate } from '../lib/reloadapp';
  import { onMount } from 'svelte';
  import { hasUnsentText, reloadSoon } from '../lib/updates';

  // Shown, in the middle of the screen and over everything, when this page is not the build the server is running. It
  // cannot be dismissed: the only ways out are to reload (or, if the browser keeps serving old files, to clear them).
  // Everything behind it is switched off, and the page has already stopped sending changes.
  const m = $derived(app.buildMismatch);
  const text = $derived(m ? describeMismatch(m) : null);
  let busy = $state(false);
  let card: HTMLDivElement | undefined = $state();
  let reload: HTMLButtonElement | undefined = $state();

  onMount(() => {
    // The dialog itself gets the focus, not its button: someone typing when it appears must not have the next space or
    // Enter press Reload and throw away a half-written task. A screen reader reads the dialog; Tab reaches the button.
    card?.focus();
    // Nothing behind the dialog can be reached by keyboard, a screen reader or a tap.
    const behind = [...document.querySelectorAll('.sidebar, .shell')];
    for (const el of behind) el.setAttribute('inert', '');
    return () => {
      for (const el of behind) el.removeAttribute('inert');
    };
  });

  // The notice is the warning, not a question: reload by itself a moment after it appears. Only words typed into a box
  // and not yet sent hold it back (a reload would lose them). If a reload was already made for this build and the
  // browser still serves old files, it does not loop: the person is offered the way to clear them instead.
  let held = $state(false);
  $effect(() => {
    if (!m || app.stillMismatched) return;
    return reloadSoon(
      () => void reloadNow(),
      () => !document.hidden && [...document.querySelectorAll('input, textarea')].some((el) => hasUnsentText(el)),
      (h) => (held = h),
    );
  });

  async function reloadNow(): Promise<void> {
    if (!m || busy) return;
    busy = true;
    await reloadForUpdate(m.server.build, () => app.restart());
    busy = false; // only reached if the reload did not happen
  }
  async function clearNow(): Promise<void> {
    if (busy) return;
    busy = true;
    await clearAppFiles(() => app.restart());
    busy = false;
  }
</script>

{#if m && text}
  <div class="mismatch-scrim">
    <div class="mismatch-card" bind:this={card} tabindex="-1" role="alertdialog" aria-modal="true" aria-labelledby="mismatch-title" aria-describedby="mismatch-body">
      <div class="mismatch-icon" aria-hidden="true">⚠️</div>
      <h2 id="mismatch-title">{text.title}</h2>
      <p id="mismatch-body">{text.body}</p>
      {#if app.stillMismatched}
        <p class="mismatch-still" role="status">{STILL_MISMATCHED}</p>
        <button type="button" class="mismatch-btn" bind:this={reload} disabled={busy} onclick={clearNow}>{busy ? 'Clearing…' : 'Clear the app files and reload'}</button>
        <button type="button" class="mismatch-alt" disabled={busy} onclick={reloadNow}>Just reload</button>
      {:else}
        <p class="mismatch-still" role="status">{held ? 'Reloading as soon as you finish typing.' : 'Reloading now…'}</p>
        <button type="button" class="mismatch-btn" bind:this={reload} disabled={busy} onclick={reloadNow}>{busy ? 'Reloading…' : 'Reload now'}</button>
      {/if}
    </div>
  </div>
{/if}
