<script lang="ts">
  // How much of what is under a task is done, as a ring with the count inside. It stands where a checkbox would, on
  // a task that still has open subtasks: a task like that is finished by finishing what is under it, so there is
  // nothing here to tick by accident. (See TaskRow.)
  let { done, total }: { done: number; total: number } = $props();

  const R = 15;
  const C = 2 * Math.PI * R;
  const fraction = $derived(total > 0 ? Math.min(1, done / total) : 0);
  // Two digits either side fit inside the ring; more than that would not, so it says "99+" rather than shrinking.
  const text = $derived(total > 99 ? '99+' : `${done}/${total}`);
</script>

<span class="ring" data-done={done} data-total={total}>
  <svg viewBox="0 0 36 36" aria-hidden="true">
    <circle class="ring-track" cx="18" cy="18" r={R} />
    <circle class="ring-arc" cx="18" cy="18" r={R} stroke-dasharray={C} stroke-dashoffset={C * (1 - fraction)} />
  </svg>
  <b>{text}</b>
</span>
