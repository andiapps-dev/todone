<script lang="ts">
  // The add bar, pinned to the bottom of the screen where a thumb reaches it.
  // It stays focused after adding, so a shopping list can be typed in one go.
  let {
    label,
    placeholder,
    onsubmit,
    onpastelist,
    smart = false,
    voice,
  }: {
    label: string;
    placeholder: string;
    onsubmit: (text: string, said: Spoken | null) => boolean | void;
    onpastelist?: (text: string) => void;
    smart?: boolean;
    /** Show the microphone here, beside the send button; the value is where things go when the sentence names no list. */
    voice?: string;
  } = $props();

  import { onMount } from 'svelte';
  import { looksLikeAList } from '../lib/bulk';
  import { extract, type Spoken } from '../lib/spoken';
  import QuickPreview from './QuickPreview.svelte';
  import SayPanel from './SayPanel.svelte';

  // When the on-screen keyboard opens, iOS keeps the page the same size and
  // slides the visible area, which used to drag the bar (and the list) out of
  // view. Track the keyboard's height and lift the bar by exactly that much;
  // where the browser already resizes the page (Android), the gap is zero.
  onMount(() => {
    const vv = window.visualViewport;
    if (!vv) return;
    const update = () => {
      const gap = Math.max(0, Math.round(window.innerHeight - vv.height - vv.offsetTop));
      document.documentElement.style.setProperty('--kb', `${gap}px`);
    };
    vv.addEventListener('resize', update);
    vv.addEventListener('scroll', update);
    update();
    return () => {
      vv.removeEventListener('resize', update);
      vv.removeEventListener('scroll', update);
      document.documentElement.style.removeProperty('--kb');
    };
  });

  // The voice panel is a pop-up over the whole screen, so it is rendered after the bar, not inside it: the bar is
  // positioned with a transform, which would make a fixed pop-up inside it follow the bar instead of the screen.
  let listening = $state(false);
  let text = $state('');
  // Dates, times and repeats typed into the sentence ("call mom friday at 9am", "bins every tuesday") are picked out
  // and shown, so nothing is decided silently; the ✕ keeps the words exactly as typed.
  let literal = $state(false);
  const said = $derived.by((): Spoken | null => {
    if (!smart || literal) return null;
    const p = extract(text, new Date());
    return p.said !== '' && p.text !== '' ? p : null;
  });
  let input: HTMLInputElement | undefined = $state();

  // A single-line box would squash a pasted list into one long title: offer to
  // add each line separately instead.
  function paste(ev: ClipboardEvent): void {
    const t = ev.clipboardData?.getData('text') ?? '';
    if (onpastelist && looksLikeAList(t)) {
      ev.preventDefault();
      onpastelist(t);
    }
  }

  /** Escape leaves the add bar for the list above it (the first task, or the first list card), so the keyboard can get out. */
  function leave(ev: KeyboardEvent): void {
    if (ev.key !== 'Escape') return;
    ev.preventDefault();
    ev.stopPropagation();
    input?.blur();
    document.querySelector<HTMLElement>('ul.tasks > li.task .task-main, a.list-card')?.focus();
  }

  function submit(ev: SubmitEvent): void {
    ev.preventDefault();
    const t = text.trim();
    if (!t) return;
    if (onsubmit(t, said) !== false) {
      text = '';
      literal = false;
    }
    input?.focus();
  }
</script>

<form class="composer" onsubmit={submit}>
  {#if said}<QuickPreview {said} onkeep={() => (literal = true)} />{/if}
  <span class="composer-plus" aria-hidden="true">＋</span>
  <input bind:this={input} bind:value={text} onkeydown={leave} oninput={() => text === '' && (literal = false)} onpaste={paste} {placeholder} aria-label={label} maxlength="500" enterkeyhint="done" autocomplete="off" />
  {#if voice !== undefined}
    <button type="button" class="icon-btn" aria-label="Add by voice" onclick={() => (listening = true)}>
      <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><rect x="9" y="2" width="6" height="12" rx="3" /><path d="M5 11a7 7 0 0 0 14 0M12 18v4M8 22h8" /></svg>
    </button>
  {/if}
  <button type="submit" class="composer-send" aria-label="Add" disabled={!text.trim()}>↑</button>
</form>
{#if listening && voice !== undefined}<SayPanel defaultList={voice} listenNow onclose={() => (listening = false)} />{/if}
