<script lang="ts">
  import { app } from '../app.svelte';
  import { LIST_COLORS } from '../lib/schema';

  let { listId }: { listId: string } = $props();

  const ICONS = ['', '🛒', '🏠', '🎁', '✈️', '🍽️', '💼', '📚', '🎉', '🧹', '💊', '🐶', '🚗', '💡', '⭐', '❤️'];
  const MODES = [
    { mode: 'group', label: 'Collapsed group', hint: 'Done tasks sit under “Done”' },
    { mode: 'bottom', label: 'At the bottom', hint: 'Done tasks stay in the list, last' },
    { mode: 'hide', label: 'Hidden', hint: 'Only open tasks are shown' },
  ] as const;

  const p = $derived.by(() => {
    app.version;
    return app.engine!.prefs(listId);
  });

  // The look belongs to the list: the owner chooses it and everyone on the list sees the same.
  const canChange = $derived.by(() => {
    app.version;
    return app.engine!.role(listId) === 'owner';
  });
  const ownerName = $derived.by(() => {
    app.version;
    const o = app.engine!.listInfo(listId)?.owner;
    return o?.displayName || o?.username || 'the owner';
  });

  const set = (v: Parameters<NonNullable<typeof app.engine>['setPrefs']>[1]) => app.run(() => app.engine!.setPrefs(listId, v));
</script>

<div class="look">
  <h2>List appearance</h2>
  {#if canChange}
    <p class="dim small">Everyone on this list sees the same color, icon and done-task display, and only you can change them.</p>
  {:else}
    <p class="dim small look-note" role="status">Set by {ownerName}. The owner of a list chooses how it looks, and it is the same for everyone on it.</p>
  {/if}

  <div class="section-head"><h3>Color</h3></div>
  <div class="swatches" role="radiogroup" aria-label="List color">
    {#each LIST_COLORS as c (c)}
      <button type="button" role="radio" aria-checked={p.color === c} aria-label={c || 'No color'} disabled={!canChange} class="swatch" class:on={p.color === c} data-color={c} onclick={() => set({ color: c })}>
        {#if c === ''}∅{/if}
      </button>
    {/each}
  </div>

  <div class="section-head"><h3>Icon</h3></div>
  <div class="icons" role="radiogroup" aria-label="List icon">
    {#each ICONS as i (i)}
      <button type="button" role="radio" aria-checked={p.icon === i} aria-label={i || 'No icon'} disabled={!canChange} class="icon-pick" class:on={p.icon === i} onclick={() => set({ icon: i })}>{i || '∅'}</button>
    {/each}
  </div>

  <div class="section-head"><h3>Done tasks</h3></div>
  <div class="modes" role="radiogroup" aria-label="Done tasks">
    {#each MODES as m (m.mode)}
      <button type="button" role="radio" aria-checked={p.doneMode === m.mode} disabled={!canChange} class="mode" class:on={p.doneMode === m.mode} onclick={() => set({ doneMode: m.mode })}>
        <span class="mode-label">{m.label}</span><span class="dim small">{m.hint}</span>
      </button>
    {/each}
  </div>

  <label class="switch-row">
    <input type="checkbox" checked={!p.hideDoneSubtasks} disabled={!canChange} onchange={(ev) => set({ hideDoneSubtasks: !ev.currentTarget.checked })} />
    <span>Show finished subtasks</span>
  </label>
</div>
