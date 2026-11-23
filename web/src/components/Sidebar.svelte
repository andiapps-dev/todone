<script lang="ts">
  // The lists on the left of a wide screen (see "wide screens" in app.css; it is hidden on a phone, where the home
  // page does this job). One click switches list instead of going back and opening another.
  import { app } from '../app.svelte';
  import Icon from './Icon.svelte';
  import { doneTodayItems, importantItems, overdueItems, todayItems, upcomingGroups } from '../lib/views';

  const counts = $derived.by(() => {
    app.version;
    app.nowMs;
    const items = app.engine!.searchIndex();
    const day = app.today();
    const overdue = overdueItems(items, day).length;
    return {
      today: todayItems(items, day).length + overdue,
      overdue,
      upcoming: upcomingGroups(items, day).reduce((n, g) => n + g.items.length, 0),
      important: importantItems(items).length,
      done: doneTodayItems(items, day).length,
    };
  });

  // What is in the Trash (worked out from the local copy, so it is right offline too).
  const trashCount = $derived.by(() => {
    app.version;
    return app.engine!.trash(app.nowMs).length;
  });

  const lists = $derived.by(() => {
    app.version;
    const e = app.engine!;
    const today = app.today();
    return e
      .listIds()
      .map((id) => ({ id, name: e.listName(id), prefs: e.prefs(id), left: e.stats(id, today).tasksLeft }))
      .filter((l) => !l.prefs.archived)
      .sort((a, b) => Number(b.prefs.pinned) - Number(a.prefs.pinned));
  });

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
    <li><a href="#/done" aria-current={here === 'done' ? 'page' : undefined}><span aria-hidden="true">✅</span><span class="side-name">Done today</span><span class="side-count">{counts.done || ''}</span></a></li>
  </ul>
  <div class="side-label">Lists</div>
  <ul class="side-list side-lists">
    {#each lists as l (l.id)}
      <li>
        <a href={`#/l/${l.id}`} aria-current={here === l.id ? 'page' : undefined} data-color={l.prefs.color}>
          {#if l.prefs.icon}<span aria-hidden="true">{l.prefs.icon}</span>{:else}<span class="side-dot" aria-hidden="true"></span>{/if}
          <span class="side-name">{l.name}</span><span class="side-count">{l.left || ''}</span>
        </a>
      </li>
    {/each}
  </ul>
  <a class="side-new" href="#/" onclick={() => (app.wantNewListFocus = true)}>＋ New list</a>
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
