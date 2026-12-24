<script lang="ts">
  // Import a recipe's ingredients from Mealie: search by name, pick a recipe, untick what is already in the cupboard,
  // import. The recipe becomes a task that opens its page in Mealie, with the ingredients as its subtasks.
  import { onDestroy, onMount } from 'svelte';
  import { app } from '../app.svelte';
  import { HttpError, type MealieDetail, type MealieRecipe } from '../lib/api';
  import type { OutlineNode } from '../lib/outline';
  import { MAX_TASK_DEPTH } from '../lib/schema';

  let { listId, listName, under = null, assignee, onclose }: { listId: string; listName: string; under?: { id: string; title: string } | null; assignee?: string; onclose: () => void } = $props();

  /** Levels left to import into: the recipe is one and its ingredients the next, so two are needed. */
  const levels = $derived(under ? MAX_TASK_DEPTH - app.engine!.depth(under.id) : MAX_TASK_DEPTH);
  const SEARCH_DELAY = 300;

  let query = $state('');
  let results = $state<MealieRecipe[] | null>(null);
  let searching = $state(false);
  let problem = $state('');
  let detail = $state<MealieDetail | null>(null);
  let opening = $state('');
  let ticked = $state<boolean[]>([]);
  let broken = $state<Record<string, boolean>>({});

  // Each search takes the next number; only the latest answer is shown, so a slow early search cannot replace a later one.
  let latest = 0;
  let timer: ReturnType<typeof setTimeout> | undefined;
  onDestroy(() => clearTimeout(timer));

  const say = (e: unknown): string => (e instanceof HttpError ? e.message : 'Could not reach the server. Check your connection and try again.');

  async function search(): Promise<void> {
    const mine = ++latest;
    searching = true;
    problem = '';
    try {
      const found = await app.api!.mealieSearch(query.trim());
      if (mine !== latest) return;
      results = found;
    } catch (e) {
      if (mine !== latest) return;
      results = null;
      problem = say(e);
    } finally {
      if (mine === latest) searching = false;
    }
  }

  function typed(): void {
    clearTimeout(timer);
    timer = setTimeout(() => void search(), SEARCH_DELAY);
  }

  onMount(() => {
    if (levels >= 2) void search(); // with nothing typed yet, the first recipes are listed
  });

  async function open(r: MealieRecipe): Promise<void> {
    opening = r.slug;
    problem = '';
    try {
      const d = await app.api!.mealieRecipe(r.slug);
      detail = d;
      ticked = d.ingredients.map(() => true);
    } catch (e) {
      problem = say(e);
    } finally {
      opening = '';
    }
  }

  function back(): void {
    detail = null;
    problem = '';
  }

  const count = $derived(ticked.filter(Boolean).length);

  function run(): void {
    const d = detail!; // only reachable from the recipe's own page
    const kids: OutlineNode[] = d.ingredients.filter((_, i) => ticked[i]).map((title) => ({ title, done: false, children: [] }));
    app.run(() => {
      const ids = app.engine!.addOutline(listId, [{ title: d.name, done: false, children: kids, url: d.url }], under?.id ?? null, assignee);
      onclose();
      if (ids.length < kids.length + 1) app.say(`Imported ${Math.max(ids.length - 1, 0)} of ${kids.length} ingredients; the rest could not be placed.`);
      else app.say(`Added “${d.name}” with ${kids.length} ingredient${kids.length === 1 ? '' : 's'}`, () => app.run(() => app.engine!.deleteMany(ids, false)));
    });
  }
</script>

<div class="look import mealie">
  {#if levels < 2}
    <h2>Import from Mealie</h2>
    <p class="problem" role="alert">There is no room to nest a recipe's ingredients here. Open the list itself and import there.</p>
  {:else if detail}
    <button class="btn small" onclick={back}>← Back to recipes</button>
    <h2>{detail.name}</h2>
    <p class="small"><a href={detail.url} target="_blank" rel="noopener noreferrer">Open this recipe in Mealie ↗</a></p>
    <p class="dim small">
      The recipe is added {under ? `under “${under.title}”` : `to “${listName}”`} as a task, with the ingredients ticked below as its subtasks.
    </p>
    {#if detail.ingredients.length === 0}
      <p class="dim">This recipe has no ingredients listed.</p>
    {:else}
      <div class="mealie-pick">
        <span class="import-summary" role="status">{count} of {detail.ingredients.length} ingredient{detail.ingredients.length === 1 ? '' : 's'} to import</span>
        <button class="btn small" onclick={() => (ticked = ticked.map(() => count < ticked.length))}>{count < ticked.length ? 'Select all' : 'Select none'}</button>
      </div>
      <ul class="mealie-ingredients" aria-label="Ingredients">
        {#each detail.ingredients as line, i (i)}
          <li><label><input type="checkbox" bind:checked={ticked[i]} /> <span>{line}</span></label></li>
        {/each}
      </ul>
    {/if}
    <div class="mealie-actions">
      <button class="btn" onclick={onclose}>Cancel</button>
      <button class="btn primary" disabled={count === 0} onclick={run}>{count === 0 ? 'Import' : `Import ${count} ingredient${count === 1 ? '' : 's'}`}</button>
    </div>
  {:else}
    <h2>Import {under ? `under “${under.title}”` : `into “${listName}”`} from Mealie</h2>
    <!-- svelte-ignore a11y_autofocus -->
    <input type="search" bind:value={query} oninput={typed} placeholder="Search recipes by name" aria-label="Search Mealie recipes" enterkeyhint="search" autocomplete="off" autofocus />
    {#if problem}<p class="problem" role="alert">{problem}</p>{/if}
    {#if searching && results === null}
      <p class="dim" role="status">Searching…</p>
    {:else if results !== null}
      {#if results.length === 0}
        <p class="dim" role="status">No recipes match “{query.trim()}”.</p>
      {:else}
        <ul class="mealie-results" aria-label="Recipes" aria-busy={searching}>
          {#each results as r (r.id)}
            <li>
              <button class="mealie-recipe" disabled={opening !== ''} onclick={() => open(r)}>
                {#if r.image && !broken[r.id]}
                  <img src={app.api!.mealieImage(r.id)} alt="" loading="lazy" onerror={() => (broken[r.id] = true)} />
                {:else}
                  <span class="mealie-noimg" aria-hidden="true">🍲</span>
                {/if}
                <span class="mealie-name">{r.name}{#if r.time}<span class="dim small"> · {r.time}</span>{/if}</span>
                {#if opening === r.slug}<span class="dim small">Opening…</span>{/if}
              </button>
            </li>
          {/each}
        </ul>
      {/if}
    {/if}
    <div class="mealie-actions"><button class="btn" onclick={onclose}>Cancel</button></div>
  {/if}
</div>
