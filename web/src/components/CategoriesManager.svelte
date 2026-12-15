<script lang="ts">
  // A list's categories: rename, recolour, delete or add. Each list has its own set. Deleting one leaves its tasks
  // without a category (and says how many), and Undo brings it back with them.
  import { onMount } from 'svelte';
  import { app } from '../app.svelte';
  import Icon from './Icon.svelte';
  import { dragSort } from '../lib/dragsort';
  import { NO_CATEGORY } from '../lib/categories';
  import { CATEGORY_CHOICES, MAX_CATEGORIES, MAX_CATEGORY_NAME } from '../lib/schema';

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
  // Which row has its colours open: one popup at a time, closed by choosing, by Escape, or by touching anywhere else.
  let picking = $state<string | null>(null);
  // The popup opens below its dot, or above it when there is not room underneath (the last rows, on a small screen).
  let popUp = $state(false);
  const POP_HEIGHT = 190;
  function togglePop(id: string, ev: MouseEvent): void {
    if (picking === id) {
      picking = null;
      return;
    }
    popUp = (ev.currentTarget as HTMLElement).getBoundingClientRect().bottom + POP_HEIGHT > window.innerHeight;
    picking = id;
  }
  function recolour(id: string, next: string): void {
    picking = null;
    app.run(() => e().recolourCategory(id, next));
  }
  // Escape closes the popup first (and only it): in the capture phase, so the sheet around it does not also close.
  function escape(ev: KeyboardEvent): void {
    if (ev.key !== 'Escape' || !picking) return;
    picking = null;
    ev.stopPropagation();
  }
  function outside(ev: PointerEvent): void {
    if (picking && !(ev.target as HTMLElement).closest('.cat-pop, .cat-swatch.current')) picking = null;
  }
  // The rows as this person sees the sections: "No category" is one of them, and can be moved like the others.
  const noneAfter = $derived.by(() => {
    app.version;
    return Math.min(e().prefs(listId).noneAfter, cats.length);
  });
  const rows = $derived.by(() => {
    const keys: string[] = cats.map((c) => c.id);
    keys.splice(noneAfter, 0, NO_CATEGORY);
    return keys;
  });
  function place(key: string, to: number): void {
    app.run(() => {
      e().placeCategoryRow(listId, key, to);
      const at = rows.indexOf(key);
      const name = key === NO_CATEGORY ? 'No category' : e().category(key)?.name;
      if (to !== at) app.announce(`${name}: now ${to + 1} of ${rows.length}`);
    });
  }
  function handleKey(ev: KeyboardEvent, key: string): void {
    const by = ev.key === 'ArrowUp' ? -1 : ev.key === 'ArrowDown' ? 1 : 0;
    const at = rows.indexOf(key);
    if (!by || at + by < 0 || at + by >= rows.length) return;
    ev.preventDefault();
    place(key, at + by);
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

<svelte:window onpointerdown={outside} onkeydowncapture={escape} />

<div class="cat-manage">
  <h2 class="actions-title">Categories in {e().listName(listId)}</h2>
  <p class="dim small">Each list has its own categories. Drag ⠿ to put the sections in order, including “No category”.</p>
  <ul class="cat-rows" use:dragSort={{ enabled: rows.length > 1, onDrop: place }}>
    {#each rows as key, i (key)}
      {#if key === NO_CATEGORY}
        <li data-id={key} class="cat-none-row">
          {#if rows.length > 1}<button type="button" class="handle cat-handle" data-handle aria-label={`Move “No category”: now ${i + 1} of ${rows.length}. Drag, or use the up and down arrow keys`} title="Drag to reorder" onkeydown={(ev) => handleKey(ev, key)}>⠿</button>{/if}
          <span class="cat-dot none" aria-hidden="true"></span>
          <span class="cat-none-name">No category <span class="dim small">· tasks not in any</span></span>
        </li>
      {:else}
        {@const c = cats.find((x) => x.id === key)!}
        {@const n = counts.get(c.id) ?? 0}
        <li data-id={key}>
          {#if rows.length > 1}<button type="button" class="handle cat-handle" data-handle aria-label={`Move “${c.name}”: now ${i + 1} of ${rows.length}. Drag, or use the up and down arrow keys`} title="Drag to reorder" onkeydown={(ev) => handleKey(ev, key)}>⠿</button>{/if}
          <button type="button" class="cat-swatch current" data-cat={c.color} aria-haspopup="true" aria-expanded={picking === c.id} aria-label={`Colour of “${c.name}”: ${c.color}. Change`} onclick={(ev) => togglePop(c.id, ev)}></button>
          <input value={c.name} maxlength={MAX_CATEGORY_NAME} aria-label={`Name of category “${c.name}”`} onchange={(ev) => rename(c.id, ev)} />
          {#if n > 0}<span class="cat-count">{n} {n === 1 ? 'task' : 'tasks'}</span>{/if}
          <button type="button" class="link-btn danger" aria-label={`Delete “${c.name}”${n > 0 ? `; ${n === 1 ? 'its task' : `its ${n} tasks`} will have no category` : ''}`} onclick={() => remove(c.id)}><Icon name="trash" size={16} />Delete</button>
          {#if picking === c.id}
            <div class="cat-pop" class:up={popUp} role="radiogroup" aria-label={`Colour of “${c.name}”`}>
              {#each CATEGORY_CHOICES as col (col)}
                <button type="button" role="radio" class="cat-swatch" data-cat={col} aria-checked={c.color === col} aria-label={col} onclick={() => recolour(c.id, col)}>{c.color === col ? '✓' : ''}</button>
              {/each}
            </div>
          {/if}
        </li>
      {/if}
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
