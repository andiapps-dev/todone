<script lang="ts">
  // A list's categories: rename, recolour, delete or add. Each list has its own set. Deleting one leaves its tasks
  // without a category (and says how many), and Undo brings it back with them.
  import { app } from '../app.svelte';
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
    });
  }
</script>

<div class="cat-manage">
  <h2 class="actions-title">Categories in {e().listName(listId)}</h2>
  <p class="dim small">Each list has its own. A task is in one category at a time.</p>
  <ul class="cat-rows">
    {#each cats as c (c.id)}
      {@const n = counts.get(c.id) ?? 0}
      <li>
        <button type="button" class="cat-swatch" data-cat={c.color} aria-label={`Colour of “${c.name}”: ${c.color}. Tap for the next`} onclick={() => recolour(c.id, c.color)}></button>
        <input value={c.name} maxlength={MAX_CATEGORY_NAME} aria-label={`Name of category “${c.name}”`} onchange={(ev) => rename(c.id, ev)} />
        <button type="button" class="link-btn danger" aria-label={`Delete “${c.name}”${n > 0 ? `; ${n} ${n === 1 ? 'task loses' : 'tasks lose'} it` : ''}`} onclick={() => remove(c.id)}>{n > 0 ? `Delete (${n} lose it)` : 'Delete'}</button>
      </li>
    {/each}
  </ul>
  {#if cats.length < MAX_CATEGORIES}
    <form class="cat-add" onsubmit={add}>
      <input bind:value={adding} maxlength={MAX_CATEGORY_NAME} placeholder="New category" aria-label="New category" />
      <button class="btn" type="submit" disabled={!adding.trim()}>Add</button>
    </form>
  {:else}
    <p class="dim small">A list can have at most {MAX_CATEGORIES} categories.</p>
  {/if}
  <button type="button" class="btn primary" onclick={onclose}>Done</button>
</div>
