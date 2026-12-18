<script lang="ts">
  // On a touch screen the quick actions have no button on the row, so say how to get them: until it is dismissed or
  // the quick actions have been used, but only on the first few pages, so it never nags.
  const KEY = 'todone.tip.hold';
  const SHOWN = 'todone.tip.hold.shown';
  const MAX_SHOWINGS = 3;
  const touch = typeof matchMedia === 'function' && matchMedia('(hover: none)').matches;
  function read(key: string): string | null {
    try {
      return localStorage.getItem(key);
    } catch {
      return '1'; // no storage: do not show something that cannot be dismissed
    }
  }
  const times = Number(read(SHOWN) ?? 0);
  const first = touch && read(KEY) === null && times < MAX_SHOWINGS;
  let show = $state(first);
  if (first) {
    try {
      localStorage.setItem(SHOWN, String(times + 1));
    } catch {
      /* it will show again */
    }
  }
  function dismiss(): void {
    show = false;
    try {
      localStorage.setItem(KEY, '1');
    } catch {
      /* asked again next time */
    }
  }
</script>

{#if show}
  <p class="hold-tip dim small"><span>Press and hold a task for dates, move and more.</span> <button type="button" class="link-btn" onclick={dismiss}>Got it</button></p>
{/if}
