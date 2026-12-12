<script lang="ts">
  // Choosing the category for one task or several: the list's categories, "No category", and a way to make a new one
  // without leaving. Used from a task's menu and from picking several, so both look and behave the same.
  import { tick } from 'svelte';
  import { app } from '../app.svelte';
  import { CATEGORY_CHOICES, MAX_CATEGORIES, MAX_CATEGORY_NAME } from '../lib/schema';

  let { ids, onclose }: { ids: string[]; onclose: () => void } = $props();

  const e = () => app.engine!;
  const tasks = $derived.by(() => {
    app.version;
    return ids.map((i) => e().task(i)).filter((t) => t !== undefined && !t.deleted);
  });
  const listId = $derived(tasks[0]?.listId ?? '');
  const cats = $derived.by(() => {
    app.version;
    return listId ? e().categories(listId) : [];
  });
  /** The category all of them are in, 'none' when none of them is in one, or undefined when they differ. */
  const current = $derived.by(() => {
    app.version;
    const own = tasks.map((t) => e().categoryOf(t!)?.id ?? 'none');
    return own.length > 0 && own.every((o) => o === own[0]) ? own[0] : undefined;
  });
  let adding = $state(false);
  let name = $state('');
  let nameBox = $state<HTMLInputElement>();
  /** Open the form for a new category, with the cursor already in its name (a plain autofocus is not honoured by every phone). */
  async function startAdding(): Promise<void> {
    adding = true;
    await tick();
    nameBox?.focus();
  }
  let color = $state<string>('');
  const full = $derived(cats.length >= MAX_CATEGORIES);
  // Until one is chosen, a new category has the colour the list would give it next.
  const suggested = $derived(CATEGORY_CHOICES.find((c) => !cats.some((k) => k.color === c)) ?? CATEGORY_CHOICES[cats.length % CATEGORY_CHOICES.length]);

  function pick(categoryId: string | null): void {
    const list = [...ids];
    onclose();
    app.setCategory(list, categoryId);
  }
  function create(ev: SubmitEvent): void {
    ev.preventDefault();
    const n = name.trim();
    if (!n) return;
    const list = [...ids];
    const lid = listId;
    const c = color || suggested;
    app.run(() => {
      const made = e().createCategory(lid, n, c);
      onclose();
      app.setCategory(list, made);
    });
  }
</script>

<div class="action-list cat-list" role="radiogroup" aria-label="Category">
  <button type="button" role="radio" aria-checked={current === 'none'} class="cat-opt" onclick={() => pick(null)}>
    <span class="cat-dot none" aria-hidden="true"></span><span>No category</span><span class="cat-tick" aria-hidden="true">{current === 'none' ? '✓' : ''}</span>
  </button>
  {#each cats as c (c.id)}
    <button type="button" role="radio" aria-checked={current === c.id} class="cat-opt" onclick={() => pick(c.id)}>
      <span class="cat-dot" data-cat={c.color} aria-hidden="true"></span><span>{c.name}</span><span class="cat-tick" aria-hidden="true">{current === c.id ? '✓' : ''}</span>
    </button>
  {/each}
</div>
{#if adding}
  <form class="cat-new" onsubmit={create}>
    <!-- svelte-ignore a11y_autofocus -->
    <input bind:this={nameBox} bind:value={name} maxlength={MAX_CATEGORY_NAME} placeholder="Name of the new category" aria-label="Name of the new category" autofocus />
    <div class="swatches" role="radiogroup" aria-label="Colour">
      {#each CATEGORY_CHOICES as c (c)}
        <button type="button" role="radio" class="cat-swatch" data-cat={c} aria-checked={(color || suggested) === c} aria-label={c} onclick={() => (color = c)}>{(color || suggested) === c ? '✓' : ''}</button>
      {/each}
    </div>
    <button class="btn primary" type="submit" disabled={!name.trim()}>Create and use</button>
  </form>
{:else if full}
  <p class="dim small">A list can have at most {MAX_CATEGORIES} categories.</p>
{:else}
  <button type="button" class="link-btn" onclick={startAdding}>＋ New category…</button>
{/if}
