<script lang="ts">
  // Where to move one task or several. It opens where they are now (the list they are in, scrolled to them, their
  // current parent marked), with the top of that list one tap away and the other lists behind "Change list". Used from
  // a task's menu and from picking several, so both look and behave the same.
  import { tick, untrack } from 'svelte';
  import { app } from '../app.svelte';
  import { commonList, moveRoots, moveTasks, placeRows, topWouldMove } from '../lib/moves';

  let { ids, onmoved }: { ids: string[]; onmoved: () => void } = $props();

  const e = () => app.engine!;
  const roots = $derived.by(() => {
    app.version;
    return moveRoots(e(), ids);
  });
  const from = $derived.by(() => {
    app.version;
    return commonList(e(), roots);
  });
  const lists = $derived.by(() => {
    app.version;
    if (roots.length === 0) return [];
    return e()
      .moveTargets(e().task(roots[0])!.listId, true)
      .map((id) => ({ id, name: e().listName(id), icon: e().prefs(id).icon, here: id === from }));
  });
  /** The list being looked at; null while choosing one (where they start when picked from several lists). */
  let dest = $state<string | null>(untrack(() => commonList(app.engine!, moveRoots(app.engine!, ids))));
  const rows = $derived.by(() => {
    app.version;
    return dest ? placeRows(e(), roots, dest) : [];
  });
  const destInfo = $derived(lists.find((l) => l.id === dest));
  const canTop = $derived.by(() => {
    app.version;
    return !!dest && topWouldMove(e(), roots, dest);
  });
  const one = $derived(roots.length === 1);

  // Bring where they are now into view (a list can be long).
  let box = $state<HTMLElement>();
  $effect(() => {
    dest;
    if (!box) return;
    void tick().then(() => {
      const here = box?.querySelector<HTMLElement>('[data-here]');
      if (box && here) box.scrollTop = Math.max(0, here.offsetTop - box.clientHeight / 2);
      else if (box) box.scrollTop = 0;
    });
  });

  function move(parent: string | null): void {
    const to = dest!;
    const moving = roots;
    app.run(() => {
      const r = moveTasks(e(), moving, to, parent);
      onmoved();
      if (r) app.say(r.message, () => app.run(r.undo));
    });
  }
  const indent = (depth: number): string => `${12 + Math.min(depth - 1, 6) * 20}px`;
</script>

{#if dest === null}
  <p class="dim small place-head">Which list?</p>
  <div class="action-list" role="group" aria-label="Move to">
    {#each lists as l (l.id)}<button type="button" onclick={() => (dest = l.id)}>{l.icon} {l.name}{l.here ? ' (this list)' : ''}</button>{/each}
  </div>
{:else}
  <div class="place-top">
    <span class="place-in">In <b>{destInfo?.icon} {destInfo?.name}</b></span>
    {#if lists.length > 1}<button type="button" class="link-btn" onclick={() => (dest = null)}>Change list</button>{/if}
  </div>
  <button type="button" class="btn place-first" disabled={!canTop} onclick={() => move(null)}>⤒ {dest === from ? 'Top of this list' : `Top of ${destInfo?.name}`}</button>
  <div class="action-list place-list" role="group" aria-label="Place in {destInfo?.name}" bind:this={box}>
    {#each rows as r (r.id)}
      {#if r.kind === 'moving'}
        <div class="place-row moving" data-here style:padding-left={indent(r.depth)}>
          {#if r.depth > 1}<span class="place-elbow" aria-hidden="true">↳</span>{/if}<span class="place-title">{r.title}</span><span class="place-here">{one ? 'this task' : 'moving'}</span>
        </div>
      {:else}
        <button type="button" class="place-row" class:here={r.kind === 'parent'} data-here={r.kind === 'parent' ? true : undefined} disabled={r.kind === 'parent'} style:padding-left={indent(r.depth)} onclick={() => move(r.id)}>
          {#if r.depth > 1}<span class="place-elbow" aria-hidden="true">↳</span>{/if}<span class="place-title">{r.title}</span>{#if r.kind === 'parent'}<span class="place-here">{one ? 'it is in here now' : 'they are in here now'}</span>{/if}
        </button>
      {/if}
    {/each}
    {#if rows.every((r) => r.kind === 'moving')}<p class="dim small place-none">Nothing here to put {one ? 'it' : 'them'} under.</p>{/if}
  </div>
  <p class="dim small">Tap a task to put {one ? 'this' : 'these'} under it. Everything under {one ? 'it' : 'them'} and your own reminders come too.</p>
{/if}
