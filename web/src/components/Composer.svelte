<script lang="ts">
  // The add bar, pinned to the bottom of the screen where a thumb reaches it.
  // It stays focused after adding, so a shopping list can be typed in one go.
  let {
    label,
    placeholder,
    onsubmit,
    onpastelist,
  }: { label: string; placeholder: string; onsubmit: (text: string) => boolean | void; onpastelist?: (text: string) => void } = $props();

  import { onMount } from 'svelte';
  import { looksLikeAList } from '../lib/bulk';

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

  let text = $state('');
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

  function submit(ev: SubmitEvent): void {
    ev.preventDefault();
    const t = text.trim();
    if (!t) return;
    if (onsubmit(t) !== false) text = '';
    input?.focus();
  }
</script>

<form class="composer" onsubmit={submit}>
  <span class="composer-plus" aria-hidden="true">＋</span>
  <input bind:this={input} bind:value={text} onpaste={paste} {placeholder} aria-label={label} maxlength="500" enterkeyhint="done" autocomplete="off" />
  <button type="submit" class="composer-send" aria-label="Add" disabled={!text.trim()}>↑</button>
</form>
