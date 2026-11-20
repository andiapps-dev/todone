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

  const set = (v: Parameters<NonNullable<typeof app.engine>['setPrefs']>[1]) => app.run(() => app.engine!.setPrefs(listId, v));
</script>

<div class="look">
  <h2>List appearance</h2>
  <p class="dim small">These are your own settings; other people on the list keep theirs.</p>

  <div class="section-head"><h3>Color</h3></div>
  <div class="swatches" role="radiogroup" aria-label="List color">
    {#each LIST_COLORS as c (c)}
      <button type="button" role="radio" aria-checked={p.color === c} aria-label={c || 'No color'} class="swatch" class:on={p.color === c} data-color={c} onclick={() => set({ color: c })}>
        {#if c === ''}∅{/if}
      </button>
    {/each}
  </div>

  <div class="section-head"><h3>Icon</h3></div>
  <div class="icons" role="radiogroup" aria-label="List icon">
    {#each ICONS as i (i)}
      <button type="button" role="radio" aria-checked={p.icon === i} aria-label={i || 'No icon'} class="icon-pick" class:on={p.icon === i} onclick={() => set({ icon: i })}>{i || '∅'}</button>
    {/each}
  </div>

  <div class="section-head"><h3>Done tasks</h3></div>
  <div class="modes" role="radiogroup" aria-label="Done tasks">
    {#each MODES as m (m.mode)}
      <button type="button" role="radio" aria-checked={p.doneMode === m.mode} class="mode" class:on={p.doneMode === m.mode} onclick={() => set({ doneMode: m.mode })}>
        <span class="mode-label">{m.label}</span><span class="dim small">{m.hint}</span>
      </button>
    {/each}
  </div>

  <label class="switch-row">
    <input type="checkbox" checked={!p.hideDoneSubtasks} onchange={(ev) => set({ hideDoneSubtasks: !ev.currentTarget.checked })} />
    <span>Show finished subtasks</span>
  </label>
</div>
