<script lang="ts">
  // A list's categories: rename, recolour, delete or add. Each list has its own set. Deleting one leaves its tasks
  // without a category (and says how many), and Undo brings it back with them.
  import { onMount } from 'svelte';
  import { app } from '../app.svelte';
  import Icon from './Icon.svelte';
  import { CATEGORY_COLORS, MAX_CATEGORIES, MAX_CATEGORY_NAME } from '../lib/schema';

  let { listId, onclose }: { listId: string; onclose: () => void } = $props();

  const e = () => app.engine!;
  const cats = $derived.by(() => {
    app.version;
    return e().categories(listId);
  });
  const counts = $derived.by(() => {
    app.version;
    return e().categoryUse(listId);
  });
  let adding = $state('');
  let addBox = $state<HTMLInputElement>();
  // Opened to add the first one, or to add another: the cursor is in the box, and stays there after each one is added.
  onMount(() => addBox?.focus());

  function rename(id: string, ev: Event): void {
    const input = ev.currentTarget as HTMLInputElement;
    const c = e().category(id);
    if (!c || input.value.trim() === c.name) return;
    app.run(() => {
      try {
        e().renameCategory(id, input.value);
      } catch (err) {
        input.value = c.name;
        throw err;
      }
    });
  }
  function recolour(id: string, now: string): void {
    const next = CATEGORY_COLORS[(CATEGORY_COLORS.indexOf(now as (typeof CATEGORY_COLORS)[number]) + 1) % CATEGORY_COLORS.length];
    app.run(() => e().recolourCategory(id, next));
  }
  function move(id: string, by: -1 | 1): void {
    app.run(() => {
      const to = e().moveCategory(id, by);
      if (to !== null) app.announce(`${e().category(id)?.name}: now ${to + 1} of ${cats.length}`);
    });
  }
  function remove(id: string): void {
    const name = e().category(id)?.name ?? '';
    app.run(() => {
      const { count, undo } = e().deleteCategory(id);
      app.say(count > 0 ? `Deleted “${name}”; ${count} ${count === 1 ? 'task has' : 'tasks have'} no category now` : `Deleted “${name}”`, () => app.run(undo));
    });
  }
  function add(ev: SubmitEvent): void {
    ev.preventDefault();
    const n = adding.trim();
    if (!n) return;
    app.run(() => {
      e().createCategory(listId, n);
      adding = '';
      addBox?.focus();
    });
  }
</script>

<div class="cat-manage">
  <h2 class="actions-title">Categories in {e().listName(listId)}</h2>
  <p class="dim small">Each list has its own. A task is in one category at a time. The order here is the order of the sections. While a list is shown in sections its tasks can’t be dragged; turn off Group by category in the ⋯ menu to reorder them.</p>
  <ul class="cat-rows">
    {#each cats as c, i (c.id)}
      {@const n = counts.get(c.id) ?? 0}
      <li>
        <button type="button" class="cat-swatch" data-cat={c.color} aria-label={`Colour of “${c.name}”: ${c.color}. Tap for the next`} onclick={() => recolour(c.id, c.color)}></button>
        <input value={c.name} maxlength={MAX_CATEGORY_NAME} aria-label={`Name of category “${c.name}”`} onchange={(ev) => rename(c.id, ev)} />
        {#if cats.length > 1}
          <span class="cat-order">
            <button type="button" class="cat-move up" disabled={i === 0} aria-label={`Move “${c.name}” up`} onclick={() => move(c.id, -1)}><Icon name="chevron" size={16} /></button>
            <button type="button" class="cat-move" disabled={i === cats.length - 1} aria-label={`Move “${c.name}” down`} onclick={() => move(c.id, 1)}><Icon name="chevron" size={16} /></button>
          </span>
        {/if}
        <button type="button" class="link-btn danger" aria-label={`Delete “${c.name}”${n > 0 ? `; ${n} ${n === 1 ? 'task loses' : 'tasks lose'} it` : ''}`} onclick={() => remove(c.id)}>{n > 0 ? `Delete (${n} lose it)` : 'Delete'}</button>
      </li>
    {/each}
  </ul>
  {#if cats.length < MAX_CATEGORIES}
    <form class="cat-add" onsubmit={add}>
      <input bind:this={addBox} bind:value={adding} maxlength={MAX_CATEGORY_NAME} placeholder="New category" aria-label="New category" />
      <button class="btn" type="submit" disabled={!adding.trim()}>Add</button>
    </form>
  {:else}
    <p class="dim small">A list can have at most {MAX_CATEGORIES} categories.</p>
  {/if}
  <button type="button" class="btn primary" onclick={onclose}>Done</button>
</div>
