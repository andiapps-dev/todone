<script lang="ts">
  // On a touch screen the quick actions have no button on the row, so say once how to get them.
  const KEY = 'todone.tip.hold';
  const touch = typeof matchMedia === 'function' && matchMedia('(hover: none)').matches;
  const seen = (): boolean => {
    try {
      return localStorage.getItem(KEY) !== null;
    } catch {
      return true;
    }
  };
  let show = $state(touch && !seen());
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
  <p class="hold-tip dim small">Press and hold a task for dates, move and more. <button type="button" class="link-btn" onclick={dismiss}>Got it</button></p>
{/if}
