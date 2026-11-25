<script lang="ts">
  import { app } from '../app.svelte';
  import { MAX_BULK, parseLines } from '../lib/bulk';

  let { listId, parent = null, initial = '', assignee, bottom = false, onclose }: { listId: string; parent?: string | null; initial?: string; assignee?: string; bottom?: boolean; onclose: () => void } = $props();

  // The text starts as what was pasted; after that it is the person's to edit.
  // svelte-ignore state_referenced_locally
  let text = $state(initial);
  let commas = $state(false);

  const titles = $derived(parseLines(text, commas));
  const shown = $derived(titles.slice(0, MAX_BULK));
  const noun = $derived(parent ? 'subtask' : 'task');

  function add(): void {
    if (shown.length === 0) return;
    app.run(() => {
      const ids = app.engine!.addMany(listId, shown, { parent, assignee, bottom });
      onclose();
      if (ids.length < shown.length) app.say(`Added ${ids.length} of ${shown.length}; the rest could not be placed.`);
      else app.say(`Added ${ids.length} ${noun}${ids.length === 1 ? '' : 's'}`, () => app.run(() => app.engine!.deleteMany(ids, false)));
    });
  }
</script>

<div class="look">
  <h2>Add several {noun}s</h2>
  <p class="dim small">One per line. Bullets and numbers are removed for you, so you can paste a list from a note or message.</p>
  <!-- svelte-ignore a11y_autofocus -->
  <textarea class="notes bulk" bind:value={text} rows="8" aria-label="Tasks, one per line" placeholder={'Milk\nEggs\nBread'} autofocus></textarea>
  <label class="switch-row">
    <input type="checkbox" bind:checked={commas} />
    <span>Also split on commas <span class="dim small">(“milk, eggs” becomes two)</span></span>
  </label>
  {#if titles.length > MAX_BULK}<p class="problem">Only the first {MAX_BULK} will be added.</p>{/if}
  <button class="btn primary" disabled={shown.length === 0} onclick={add}>
    {shown.length === 0 ? 'Add' : `Add ${shown.length} ${noun}${shown.length === 1 ? '' : 's'}`}
  </button>
</div>
