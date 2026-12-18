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
    bottom = false,
    onflip,
    categories = [],
  }: {
    label: string;
    placeholder: string;
    onsubmit: (text: string, said: Spoken | null, categoryId?: string) => boolean | void;
    onpastelist?: (text: string) => void;
    smart?: boolean;
    /** Show the microphone here, beside the send button; the value is where things go when the sentence names no list. */
    voice?: string;
    /** What is typed goes to the end of the list rather than the top. */
    bottom?: boolean;
    /** Offer the choice between the two: a button in the box, where the ＋ otherwise is. */
    onflip?: () => void;
    /** The list's categories: a trailing "#name" in what is typed files the new task in that one. */
    categories?: { id: string; name: string }[];
  } = $props();

  import { onMount } from 'svelte';
  import { looksLikeAList } from '../lib/bulk';
  import { followKeyboard } from '../lib/keyboardgap';
  import { extract, type Spoken } from '../lib/spoken';
  import { findTag, suggestTags } from '../lib/categorytag';
  import QuickPreview from './QuickPreview.svelte';
  import SayPanel from './SayPanel.svelte';
  import Icon from './Icon.svelte';

  // When the on-screen keyboard opens, iOS keeps the page the same size and slides the visible area, which used to
  // drag the bar (and the list) out of view: lift the bar by the keyboard's height (see lib/keyboardgap.ts).
  onMount(() => followKeyboard());

  // The voice panel is a pop-up over the whole screen, so it is rendered after the bar, not inside it: the bar is
  // positioned with a transform, which would make a fixed pop-up inside it follow the bar instead of the screen.
  let listening = $state(false);
  let text = $state('');
  // Dates, times and repeats typed into the sentence ("call mom friday at 9am", "bins every tuesday") are picked out
  // and shown, so nothing is decided silently; "Keep as typed" leaves the words exactly as they are.
  let literal = $state(false);
  const tag = $derived(findTag(text, categories));
  // While a "#" is being typed, offer the categories it could mean (a tap completes it).
  const tagHints = $derived(tag ? null : suggestTags(text, categories));
  function pickTag(name: string): void {
    if (!tagHints) return;
    text = text.slice(0, tagHints.from) + '#' + name + ' ';
    input?.focus();
  }
  const said = $derived.by((): Spoken | null => {
    if (!smart || literal) return null;
    const p = extract(tag ? tag.text : text, new Date());
    return p.said !== '' && p.text !== '' ? p : null;
  });
  let input: HTMLInputElement | undefined = $state();

  // After a change, say in words what the arrow now means, for a moment.
  let told = $state('');
  let hush: ReturnType<typeof setTimeout> | undefined;
  function flip(): void {
    const next = !bottom;
    onflip?.();
    told = next ? 'New tasks go to the bottom' : 'New tasks go to the top';
    clearTimeout(hush);
    hush = setTimeout(() => (told = ''), 2500);
  }
  onMount(() => () => clearTimeout(hush));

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
    const t = (tag ? tag.text : text).trim();
    if (!t) return;
    if (onsubmit(t, said, tag?.category.id) !== false) {
      text = '';
      literal = false;
    }
    input?.focus();
  }
</script>

<form class="composer" onsubmit={submit}>
  {#if tagHints}
    <div class="tag-hints" role="group" aria-label="Categories">
      {#each tagHints.matches as c (c.id)}
        <!-- Pressing it must not take the cursor, or the keyboard would drop. -->
        <button type="button" class="cat-chip-btn" onpointerdown={(ev) => ev.preventDefault()} onmousedown={(ev) => ev.preventDefault()} onclick={() => pickTag(c.name)}>#{c.name}</button>
      {/each}
    </div>
  {/if}
  {#if said}<QuickPreview {said} onkeep={() => (literal = true)} />{/if}
  <!-- Always in the page, so that a screen reader hears the words put into it. -->
  <span class="composer-told" class:on={(told !== '' || !!tag) && !said} role="status">{tag ? `Goes in “${tag.category.name}”` : told}</span>
  {#if onflip}
    <!-- Pressing it must not take the cursor, or the keyboard would drop in the middle of adding. -->
    <button type="button" class="composer-where" class:bottom aria-label={`New tasks go to the ${bottom ? 'bottom' : 'top'}. Change`} title={bottom ? 'Adding to the bottom' : 'Adding to the top'} onpointerdown={(ev) => ev.preventDefault()} onmousedown={(ev) => ev.preventDefault()} onclick={flip}><Icon name={bottom ? 'bottom' : 'top'} /></button>
  {:else}
    <span class="composer-plus" aria-hidden="true">＋</span>
  {/if}
  <input bind:this={input} bind:value={text} onkeydown={leave} oninput={() => text === '' && (literal = false)} onpaste={paste} {placeholder} aria-label={label} maxlength="500" enterkeyhint="done" autocomplete="off" />
  {#if voice !== undefined}
    <button type="button" class="icon-btn" aria-label="Add by voice" onclick={() => (listening = true)}>
      <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><rect x="9" y="2" width="6" height="12" rx="3" /><path d="M5 11a7 7 0 0 0 14 0M12 18v4M8 22h8" /></svg>
    </button>
  {/if}
  <button type="submit" class="composer-send" aria-label="Add" disabled={!text.trim()}>{bottom ? '↓' : '↑'}</button>
</form>
{#if listening && voice !== undefined}<SayPanel defaultList={voice} listenNow onclose={() => (listening = false)} />{/if}
