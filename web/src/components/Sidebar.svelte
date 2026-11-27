<script lang="ts">
  // The lists on the left of a wide screen (see "wide screens" in app.css; it is hidden on a phone, where the home
  // page does this job). One click switches list instead of going back and opening another.
  import { app } from '../app.svelte';
  import Icon from './Icon.svelte';
  import { importantItems, overdueItems, todayItems, upcomingGroups } from '../lib/views';

  const counts = $derived.by(() => {
    app.version;
    app.nowMs;
    const every = app.engine!.searchIndex();
    const items = app.justMe ? every.filter((i) => i.mine) : every; // as the pages they lead to show
    const day = app.today();
    const overdue = overdueItems(items, day).length;
    return {
      today: todayItems(items, day).length + overdue,
      overdue,
      upcoming: upcomingGroups(items, day).reduce((n, g) => n + g.items.length, 0),
      important: importantItems(items).length,
    };
  });

  // What is in the Trash (worked out from the local copy, so it is right offline too).
  const trashCount = $derived.by(() => {
    app.version;
    return app.engine!.trash(app.nowMs).length;
  });

  const dueNow = $derived.by(() => {
    app.version;
    return app.engine!.dueCount(app.nowMs);
  });

  const lists = $derived.by(() => {
    app.version;
    const e = app.engine!;
    const today = app.today();
    return e
      .listIds()
      .map((id) => {
        const stats = e.stats(id, today);
        // Finished once it has tasks and none are left: the same rule as the home page.
        return { id, name: e.listName(id), prefs: e.prefs(id), left: stats.tasksLeft, complete: stats.tasks > 0 && stats.tasksLeft === 0 };
      })
      .filter((l) => !l.prefs.archived)
      .sort((a, b) => Number(b.prefs.pinned) - Number(a.prefs.pinned));
  });
  // Finished lists are folded away under Completed, as on the home page. The one being looked at still shows there,
  // so there is always a mark of where you are.
  const active = $derived(lists.filter((l) => !l.complete));
  const completed = $derived(lists.filter((l) => l.complete));
  let completedOpen = $state(false);

  const shortcuts = $derived.by(() => {
    app.version;
    return app.engine!.pinnedTasks();
  });
  const zoomed = $derived(app.route.name === 'list' ? app.route.zoom : undefined);

  // The width can be dragged (or moved with the arrow keys on the handle) and is remembered on this device.
  const KEY = 'todone.sidebar.width';
  const DEFAULT = 264;
  const MIN = 200;
  const MAX = 480;
  const clamp = (n: number): number => Math.min(MAX, Math.max(MIN, Math.round(n)));
  let width = $state(DEFAULT);
  try {
    const saved = Number(localStorage.getItem(KEY));
    if (saved) width = clamp(saved);
  } catch {
    /* private window: the default width */
  }
  $effect(() => {
    document.documentElement.style.setProperty('--side', `${width}px`);
  });
  $effect(() => () => document.documentElement.style.removeProperty('--side'));
  function setWidth(n: number, remember = true): void {
    width = clamp(n);
    if (!remember) return;
    try {
      localStorage.setItem(KEY, String(width));
    } catch {
      /* not remembered */
    }
  }
  function drag(ev: PointerEvent): void {
    ev.preventDefault();
    const handle = ev.currentTarget as HTMLElement;
    handle.setPointerCapture?.(ev.pointerId);
    const move = (e: PointerEvent): void => setWidth(e.clientX, false);
    const up = (): void => {
      handle.removeEventListener('pointermove', move);
      handle.removeEventListener('pointerup', up);
      handle.removeEventListener('pointercancel', up);
      setWidth(width); // remember where it ended
    };
    handle.addEventListener('pointermove', move);
    handle.addEventListener('pointerup', up);
    handle.addEventListener('pointercancel', up);
  }
  function resizeKey(ev: KeyboardEvent): void {
    const step = ev.shiftKey ? 48 : 16;
    if (ev.key === 'ArrowLeft') setWidth(width - step);
    else if (ev.key === 'ArrowRight') setWidth(width + step);
    else if (ev.key === 'Home') setWidth(MIN);
    else if (ev.key === 'End') setWidth(MAX);
    else return;
    ev.preventDefault();
  }

  const here = $derived(app.route.name === 'list' ? app.route.id : app.route.name);
</script>

<nav class="sidebar" aria-label="Lists and views">
  <a class="brand sidebar-brand" href="#/">To<span>Done</span></a>
  <ul class="side-list">
    <li><a href="#/today" aria-current={here === 'today' ? 'page' : undefined}><span aria-hidden="true">☀️</span><span class="side-name">Today</span><span class="side-count" class:bad={counts.overdue > 0}>{counts.today || ''}</span></a></li>
    <li><a href="#/upcoming" aria-current={here === 'upcoming' ? 'page' : undefined}><span aria-hidden="true">📅</span><span class="side-name">Upcoming</span><span class="side-count">{counts.upcoming || ''}</span></a></li>
    <li><a href="#/important" aria-current={here === 'important' ? 'page' : undefined}><span aria-hidden="true">⭐</span><span class="side-name">Important</span><span class="side-count">{counts.important || ''}</span></a></li>
  </ul>
  {#if shortcuts.length > 0}
    <div class="side-label">Shortcuts</div>
    <ul class="side-list side-shortcuts">
      {#each shortcuts as p (p.id)}
        <li>
          <a href={`#/l/${p.listId}/z/${p.id}`} aria-current={zoomed === p.id ? 'page' : undefined} title={`${p.title} in ${p.listName}`}>
            <span class="side-pin" aria-hidden="true"><Icon name="pin" size={16} /></span><span class="side-name">{p.title}</span><span class="side-count">{p.total - p.done || ''}</span>
          </a>
        </li>
      {/each}
    </ul>
  {/if}
  {#snippet entry(l: (typeof lists)[number])}
    <li>
      <a href={`#/l/${l.id}`} aria-current={here === l.id ? 'page' : undefined} data-color={l.prefs.color}>
        {#if l.prefs.icon}<span aria-hidden="true">{l.prefs.icon}</span>{:else}<span class="side-dot" aria-hidden="true"></span>{/if}
        <span class="side-name">{l.name}</span><span class="side-count">{l.left || ''}</span>
      </a>
    </li>
  {/snippet}
  {#if active.length > 0 || completed.length === 0}<div class="side-label">Lists</div>{/if}
  <ul class="side-list side-lists">
    {#each active as l (l.id)}{@render entry(l)}{/each}
  </ul>
  {#if completed.length > 0}
    <button type="button" class="side-label side-done-head" aria-expanded={completedOpen} onclick={() => (completedOpen = !completedOpen)}>
      <span class="chev" class:open={completedOpen} aria-hidden="true">›</span> Completed <span class="side-count">{completed.length}</span>
    </button>
    <ul class="side-list side-completed">
      {#each completed.filter((l) => completedOpen || l.id === here) as l (l.id)}{@render entry(l)}{/each}
    </ul>
  {/if}
  <!-- Everything the home page's top bar and account menu lead to, so it is reachable from any page. -->
  <ul class="side-list side-more">
    <li><a href="#/search" aria-current={here === 'search' ? 'page' : undefined}><span aria-hidden="true">🔍</span><span class="side-name">Search</span></a></li>
    <li><a href="#/reminders" aria-current={here === 'reminders' ? 'page' : undefined}><span aria-hidden="true">🔔</span><span class="side-name">Reminders</span><span class="side-count bad">{dueNow || ''}</span></a></li>
    <li><a href="#/settings" aria-current={here === 'settings' ? 'page' : undefined}><span aria-hidden="true">⚙️</span><span class="side-name">Settings</span></a></li>
    <li><a href="#/help" aria-current={here === 'help' ? 'page' : undefined}><span aria-hidden="true">❔</span><span class="side-name">Help</span></a></li>
  </ul>
  <a class="side-trash" href="#/trash" aria-current={here === 'trash' ? 'page' : undefined}><Icon name="trash" size={18} /><span class="side-name">Trash</span><span class="side-count">{trashCount || ''}</span></a>
</nav>
<!-- A focusable separator is a window splitter (WAI-ARIA), which is interactive; Svelte cannot tell. -->
<!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions -->
<div
  class="side-resize"
  role="separator"
  aria-orientation="vertical"
  aria-label="Resize the lists panel"
  aria-valuemin={MIN}
  aria-valuemax={MAX}
  aria-valuenow={width}
  tabindex="0"
  title="Drag to resize; double-click to reset"
  onpointerdown={drag}
  onkeydown={resizeKey}
  ondblclick={() => setWidth(DEFAULT)}
></div>
