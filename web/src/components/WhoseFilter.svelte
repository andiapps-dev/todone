<script lang="ts">
  import { badgesFor, type Person, type Whose } from '../lib/whose';
  import Menu from './Menu.svelte';

  // Everyone | Me, then the other people: one person gets a segment of their own, two or more a People menu.
  let { people, value, onchange }: { people: Person[]; value: Whose; onchange: (v: Whose) => void } = $props();

  const badges = $derived(badgesFor(people));
  const picked = $derived(people.find((p) => p.id === value));
</script>

<span class="seg" role="group" aria-label="Whose tasks">
  <button type="button" class:on={value === 'all'} aria-pressed={value === 'all'} onclick={() => onchange('all')}>Everyone</button>
  <button type="button" class:on={value === 'me'} aria-pressed={value === 'me'} onclick={() => onchange('me')}>Me</button>
  {#if people.length === 1}
    <button type="button" class="person-seg" class:on={!!picked} aria-pressed={!!picked} onclick={() => onchange(picked ? 'all' : people[0].id)}>{people[0].name}</button>
  {:else if people.length >= 2}
    {#if picked}
      <button type="button" class="on more" aria-pressed="true" aria-label="Showing {picked.name}. Show everyone" onclick={() => onchange('all')}>{picked.name} ✕</button>
    {:else}
      <Menu label="Show one person's tasks" triggerClass="seg-more" align="right">
        {#snippet trigger()}People ▾{/snippet}
        {#snippet children(close)}
          {#each people as p (p.id)}
            <button role="menuitem" class="person" onclick={() => { close(); onchange(p.id); }}>
              {#if badges?.get(p.id)}<span class="av" style:background={badges.get(p.id)!.color} aria-hidden="true">{badges.get(p.id)!.short}</span>{:else}<span aria-hidden="true">👤</span>{/if}
              <span class="person-name">{p.name}</span><span class="dim small">{p.count}</span>
            </button>
          {/each}
        {/snippet}
      </Menu>
    {/if}
  {/if}
</span>
