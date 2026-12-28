<script lang="ts">
  import type { ComponentProps } from 'svelte';
  import { alsoDone, describeCompletion } from '../lib/completion';
    import Icon from './Icon.svelte';
  import { keptOnTop } from '../lib/engine';
  import { app, listHash } from '../app.svelte';
  import { dragSort } from '../lib/dragsort';
  import { badgesFor, effectiveWhose, getWhose, type Whose } from '../lib/whose';
  import WhoseFilter from './WhoseFilter.svelte';
  import { tick, untrack } from 'svelte';
  import { isWide } from '../lib/wide';
  import { usingKeyboard } from '../lib/focusmode';
  import { loadHideDone, saveHideDone } from '../lib/hidedone';
  import { rowKeyAction } from '../lib/rowkeys';
  import { MAX_TASK_DEPTH } from '../lib/schema';
  import type { SortMode, Task } from '../lib/engine';
  import BulkAdd from './BulkAdd.svelte';
  import ImportOutline from './ImportOutline.svelte';
  import MealieImport from './MealieImport.svelte';
  import Composer from './Composer.svelte';
  import { releaseKeyboard } from '../lib/primekeyboard';
  import SelectBar from './SelectBar.svelte';
  import TaskActions from './TaskActions.svelte';
  import type { Spoken } from '../lib/spoken';
  import ListLook from './ListLook.svelte';
  import Menu from './Menu.svelte';
  import People from './People.svelte';
  import ZoomHeader from './ZoomHeader.svelte';
  import Sheet from './Sheet.svelte';
  import TaskRow from './TaskRow.svelte';
  import HoldTip from './HoldTip.svelte';
  import TaskSheet from './TaskSheet.svelte';
  import CategoriesManager from './CategoriesManager.svelte';
  import { sections, sectionCount, NO_CATEGORY } from '../lib/categories';
  import { SvelteSet } from 'svelte/reactivity';
  import { LevelScroll } from '../lib/levelscroll';
  import { listAsText } from '../lib/listtext';
  import TopBar from './TopBar.svelte';

  let { id, taskId, zoomId }: { id: string; taskId?: string; zoomId?: string } = $props();

  // Leaving the list ends picking several tasks and closes any open quick actions.
  $effect(() => () => {
    app.endSelect();
    app.actionsFor = null;
  });

  const SORTS: { mode: SortMode; label: string }[] = [
    { mode: 'manual', label: 'My order' },
    { mode: 'alpha', label: 'A → Z' },
    { mode: 'due', label: 'Due date' },
  ];

  let who = $state<Whose>(getWhose()); // Everyone, Me (only what is assigned to me) or one person (shared lists)
  function chooseWhose(v: Whose): void {
    who = v;
    app.chooseWhose(v);
    app.endSelect(); // what was picked may no longer be on screen
  }
  // Finished tasks stay where they were ticked. This only keeps them out of sight, on this device, until asked for.
  // svelte-ignore state_referenced_locally
  let hideDone = $state(loadHideDone(id));
  function toggleHideDone(): void {
    hideDone = !hideDone;
    saveHideDone(id, hideDone);
  }

  // The task whose subtasks are the page, when the list has been zoomed into one. A link straight to a nested task
  // lands on the level it is in, so closing its details shows it in place. A task that is gone (or hidden under a
  // deleted one) is not a place to be: the list's own top level shows instead.
  const zoom = $derived.by(() => {
    app.version;
    const e = app.engine!;
    const here = (tid: string | null | undefined): Task | null => {
      const t = tid ? e.task(tid) : undefined;
      return t && !t.deleted && t.listId === id && e.isVisible(t.id) ? t : null;
    };
    const z = here(zoomId);
    if (z) return z;
    // Arriving on a link to a nested task (search, a reminder, a notification) lands on its own level. Moving
    // around inside the app does not: opening a subtask's details leaves the list behind them where it was.
    const linked = taskId && app.sheetDepth === 0 ? e.task(taskId) : undefined;
    return linked?.parentId ? here(linked.parentId) : null;
  });
  /** Whether a new task here would still be within the nesting limit. */
  const canAddHere = $derived.by(() => {
    app.version;
    return !zoom || app.engine!.depth(zoom.id) < MAX_TASK_DEPTH;
  });
  // Tell the app which level is showing, so details opened from here keep it in their address.
  $effect(() => {
    app.shownZoom = zoom?.id ?? null;
    return () => {
      app.shownZoom = null;
    };
  });
  // On a wide screen, going into a task that has no subtasks shows its details beside the page: with nothing to list
  // the page is empty, and the details are what there is to see. Only going in does it, whether from this list (a ›)
  // or from another place (Today, Search, a reminder): the level a page shows just after it loads (a reload, or the
  // place put back on launch) and a link that already names a task's details are left as they are, and closing the
  // details does not bring them back.
  let seenLevel: string | null | undefined;
  $effect(() => {
    const now = zoom?.id ?? null;
    const first = seenLevel === undefined;
    // The first level this page shows counts as going in when the person got here by moving around the app.
    const wentIn = first ? untrack(() => app.navigations) > 0 && now !== null : now !== seenLevel;
    seenLevel = now;
    if (!wentIn || !now) return;
    // Opened to add its first subtask: the cursor goes to the add box, and nothing is put beside the page.
    if (app.addUnder === now) {
      app.addUnder = null;
      void tick().then(() => {
        addBar()?.focus({ preventScroll: true });
        releaseKeyboard();
      });
      return;
    }
    if (taskId || !isWide()) return;
    if (app.engine!.tasks(id, now).length === 0) untrack(() => app.openTask(id, now));
  });
  // Going into a task starts at the top of what is there; coming back out lands where you were in the level you left.
  const scrolls = new LevelScroll();
  let lastZoom: string | null = null;
  let leaving: string | null = null;
  // Before the page changes (while the old level is still on screen) note how far down it was.
  $effect.pre(() => {
    const now = zoom?.id ?? null;
    if (now !== lastZoom) {
      scrolls.leave(lastZoom, window.scrollY);
      leaving = lastZoom;
    }
  });
  $effect(() => {
    const now = zoom?.id ?? null;
    if (now !== lastZoom) {
      const from = leaving;
      lastZoom = now;
      // Back out of a deeper level: the level we left is somewhere beneath the one we are on.
      const e = app.engine!;
      const cameBack = from !== null && (now === null || e.ancestors(from).some((a) => a.id === now));
      document.scrollingElement?.scrollTo?.({ top: scrolls.arrive(now, cameBack) });
    }
  });

  // The rows on screen, in order, and the row (or add bar) that keys move between.
  const rowEls = (): HTMLElement[] => [...document.querySelectorAll<HTMLElement>('ul.tasks > li.task')];
  const mainOf = (row: Element | null | undefined): HTMLElement | null => row?.querySelector<HTMLElement>('.task-main') ?? null;
  const rowOfTask = (taskId: string): HTMLElement | undefined => rowEls().find((r) => r.dataset.id === taskId);
  const addBar = (): HTMLInputElement | null => document.querySelector<HTMLInputElement>('form.composer input');
  async function focusTask(taskId: string): Promise<void> {
    await tick();
    mainOf(rowOfTask(taskId))?.focus();
  }

  // Arriving at a level by keyboard (going in, going up, opening a list), the focus goes where you would look next: the
  // row you came out of when going up, otherwise the first row, otherwise the add bar. After a tap nothing moves.
  let focusedLevel: string | null | undefined;
  $effect(() => {
    const level = zoom?.id ?? null;
    if (level === focusedLevel) return;
    focusedLevel = level;
    if (!usingKeyboard()) return;
    const back = app.focusAfter;
    app.focusAfter = null;
    void tick().then(() => {
      if (active()) return; // something inside the page (the add bar, a sheet) already has the focus
      const target = (back ? mainOf(rowOfTask(back)) : null) ?? mainOf(rowEls()[0]) ?? addBar();
      target?.focus({ preventScroll: true });
    });
  });
  const active = (): boolean => !!document.activeElement && document.activeElement !== document.body && !!document.activeElement.closest('.composer, .sheet, [role="menu"]');

  /** Keys on the row that has the focus (see lib/rowkeys.ts). */
  function onRowKey(ev: KeyboardEvent): void {
    const row = (ev.target as Element | null)?.closest<HTMLElement>('li.task');
    const taskId = row?.dataset.id;
    if (!row || !taskId || app.selecting) return;
    const act = rowKeyAction(ev);
    if (!act) return;
    const e = app.engine!;
    const t = e.task(taskId);
    if (!t) return;
    const rows = rowEls();
    const at = rows.indexOf(row);
    ev.preventDefault();
    switch (act.kind) {
      case 'move': {
        const to = act.to === 'next' ? at + 1 : act.to === 'prev' ? at - 1 : act.to === 'first' ? 0 : rows.length - 1;
        if (to >= rows.length && act.to === 'next') addBar()?.focus(); // down past the last task is the add bar
        else mainOf(rows[Math.max(0, Math.min(rows.length - 1, to))])?.focus();
        break;
      }
      case 'into':
        app.zoomInto(t.listId, taskId);
        break;
      case 'up':
        app.goUp();
        break;
      case 'tick':
        if (!view?.canWork || (!t.completed && e.hasOpenBelow(taskId))) break; // open subtasks: a ring, nothing to tick
        app.toggleDone(taskId, !t.completed);
        app.announce(`${t.title}: ${t.completed ? 'not done' : 'done'}`);
        void focusTask(taskId);
        break;
      case 'star':
        if (!view?.canEdit) break;
        app.run(() => e.setImportant(taskId, !t.important));
        app.announce(`${t.title}: ${t.important ? 'not important' : 'important'}`);
        break;
      case 'details':
        app.openTask(t.listId, taskId);
        break;
      case 'menu':
        if (view?.canEdit) app.openActions(taskId);
        else app.openTask(t.listId, taskId);
        break;
      case 'delete': {
        if (!view?.canEdit) break;
        const next = rows[at + 1] ?? rows[at - 1]; // the focus goes to a neighbour, not to nowhere
        const nextId = next?.dataset.id;
        app.deleteTask(taskId);
        if (nextId) void focusTask(nextId);
        else void tick().then(() => addBar()?.focus());
        break;
      }
      case 'reorder': {
        if (!view?.canEdit || view.sort !== 'manual' || hideDone || view.filter !== 'all' || grouped || activeCat !== null) break; // only where what is on screen is every task, in your own order
        const to = at + act.by;
        if (to < 0 || to >= rows.length) break;
        const other = e.task(rows[to].dataset.id!);
        if (other && keptOnTop(other) !== keptOnTop(t)) break; // kept on top and the rest are ordered separately
        app.run(() => {
          if (!e.reorder(taskId, to)) app.say("Couldn't move that task; try again.");
        });
        app.announce(`${t.title}: moved ${act.by < 0 ? 'up' : 'down'}, now ${to + 1} of ${rows.length}`);
        void focusTask(taskId);
        break;
      }
    }
  }

  const view = $derived.by(() => {
    app.version;
    const e = app.engine!;
    if (!e.listIds().includes(id)) return null;
    const everyone = e.assignable(id).length > 0;
    const mine = (t: Task): boolean => t.assignee === e.userId;
    // A task that is not mine stays if something under it is (so that part is still reachable).
    const keep = (t: Task): boolean => mine(t) || e.descendants(t.id).some(mine);
    const people = everyone ? e.assignedPeople(id) : [];
    // A list only I use is all mine, whatever is chosen elsewhere.
    const filter = everyone ? effectiveWhose(who, people) : 'all';
    const wanted = (t: Task): boolean => t.assignee === filter || e.descendants(t.id).some((d) => d.assignee === filter);
    const all = e.tasks(id, zoom?.id ?? null);
    const rows = all
      .filter((t) => (filter === 'all' ? true : filter === 'me' ? keep(t) : wanted(t)))
      .map((t) => ({ task: t }));
    /**
     * While filtered, the tasks showing that are the filtered person's own (a parent shown only to reach one of them is
     * not). Actions on "the done tasks" and "all of them" stop at these. Undefined when everything is showing.
     */
    const matching = filter === 'all' ? undefined : rows.filter((r) => (filter === 'me' ? mine(r.task) : r.task.assignee === filter)).map((r) => r.task.id);
    return {
      matching,
      clearable: rows.filter((r) => r.task.completed && (!matching || matching.includes(r.task.id))).length,
      name: e.listName(id),
      role: e.role(id),
      canEdit: e.canEdit(id),
      canWork: e.canWork(id),
      sort: e.sortMode(id),
      shared: everyone,
      total: all.length,
      /** While Me or a person is showing, what is added is given to them, or it would vanish as it was typed. */
      addFor: e.assignable(id).find((p) => p.userId === (filter === 'me' ? e.userId : filter))?.userId,
      people,
      filter,
      badges: badgesFor(people),
      prefs: e.prefs(id),
      stats: e.stats(id, app.today()),
      info: e.listInfo(id),
      rows,
      doneCount: rows.filter((r) => r.task.completed).length,
      /** Some finished task here has an unfinished one after it, so "Move done to bottom" would change something. */
      doneAbove: e.hasDoneAbove(id, zoom?.id ?? null),
    };
  });

  // Show one category at a time (chips above the list). Only for this visit; a deleted category stops filtering by itself.
  let filterCat = $state<string | null>(null);
  const activeCat = $derived.by(() => {
    app.version;
    if (filterCat === null) return null;
    // "No category" has a chip only while something is in it: filing the last one ends that view, rather than leaving an empty list.
    if (filterCat === NO_CATEGORY) return view?.rows.some((r) => !r.task.completed && inCat(r.task) === NO_CATEGORY) ? filterCat : null;
    return app.engine!.categories(id).some((c) => c.id === filterCat) ? filterCat : null;
  });
  const inCat = (t: Task): string => {
    app.version;
    return app.engine!.categoryOf(t)?.id ?? NO_CATEGORY;
  };
  const byDone = $derived(view ? (hideDone ? view.rows.filter((r) => !r.task.completed) : view.rows) : []);
  const shown = $derived(activeCat === null ? byDone : byDone.filter((r) => inCat(r.task) === activeCat));
  // Categories: a list that has some is shown in a section for each (and one for what has none), unless this person
  // turned that off. A list with none looks exactly as it always did. Collapsing a section is only for this visit.
  const listCats = $derived.by(() => {
    app.version;
    return app.engine!.categories(id);
  });
  const grouped = $derived(!!view && !zoom && view.prefs.groupByCategory && listCats.length > 0);
  const secs = $derived.by(() => {
    app.version;
    return grouped ? sections(shown.map((r) => r.task), listCats, (t) => app.engine!.categoryOf(t), view?.prefs.noneAfter ?? 0) : [];
  });
  // The chips: every category (even a new empty one, so it is seen to exist) with its open tasks, and what has none.
  const chips = $derived.by(() => {
    app.version;
    if (!view || zoom || listCats.length === 0) return [];
    const open = new Map<string, number>();
    for (const r of view.rows) if (!r.task.completed) open.set(inCat(r.task), (open.get(inCat(r.task)) ?? 0) + 1);
    const out = listCats.map((c) => ({ key: c.id, name: c.name, color: c.color as string | undefined, n: open.get(c.id) ?? 0 }));
    if ((open.get(NO_CATEGORY) ?? 0) > 0) out.unshift({ key: NO_CATEGORY, name: 'No category', color: undefined, n: open.get(NO_CATEGORY)! });
    return out;
  });
  const collapsed = new SvelteSet<string>();
  let showCats = $state(false);
  const toggleGroup = (): void => app.run(() => app.engine!.setPrefs(id, { groupByCategory: !view!.prefs.groupByCategory }));

  /** What "Select all" picks: what is on screen, less parents shown only to reach the filtered person's tasks. */
  const pickable = $derived((grouped ? secs.filter((s) => !collapsed.has(s.key)).flatMap((s) => s.tasks) : shown.map((r) => r.task)).map((t) => t.id).filter((t) => !view?.matching || view.matching.includes(t)));

  const look = $derived.by(() => {
    app.version;
    return app.engine!.prefs(id);
  });

  const sheet = $derived.by(() => {
    app.version;
    if (!taskId) return null;
    const e = app.engine!;
    const t = e.task(taskId);
    if (!t || t.deleted || t.listId !== id) return null;
    return { task: t, subs: e.tasks(id, taskId) };
  });

  /** Put the whole list, or what is under a task, on the clipboard as plain text. */
  async function copyList(under: Task | null = null): Promise<void> {
    const e = app.engine!;
    const text = listAsText(under?.title ?? view!.name, (parent) => e.tasks(id, parent), under?.id ?? null);
    try {
      await navigator.clipboard.writeText(text);
      app.say(under ? 'Tasks copied' : 'List copied');
    } catch {
      app.say('Could not copy; your browser did not allow it');
    }
  }

  // A task that was open in the details and then moved (it becomes a new row) or was deleted leaves the address
  // pointing at nothing: close the details so Back and the page are not left on a task that is gone.
  $effect(() => {
    app.version;
    if (!taskId || sheet) return;
    const t = app.engine!.task(taskId);
    if (t?.deleted) app.closeTask(id, zoom?.id);
  });


  // Drag handles are always there while the list is in its own order (there is nothing to switch on). They go while done
  // tasks are hidden (what is on screen is then not every task, so a drop position would mean the wrong place), in any
  // sorted order (the order is not the person's to set), and when there is nothing to put in order.
  // Only with everything on screen: a place among the tasks shown is not a place among all of them.
  const reorderable = $derived(!!view && view.canEdit && view.sort === 'manual' && !hideDone && view.filter === 'all' && view.rows.length > 1 && !grouped && activeCat === null);


  let showPeople = $state(false);
  let showLook = $state(false);
  let bulk = $state<{ text: string; bottom?: boolean } | null>(null);
  let showImport = $state(false);
  /** What the Import sheet is importing from (the choice only exists when a Mealie is connected). */
  let importFrom = $state<'checklist' | 'mealie'>('checklist');
  let renaming = $state(false);
  let renameText = $state('');

  // Where what this person adds to this list goes: the top unless changed with the button in the box. It is their own
  // setting, kept with their account, so it is the same on their other devices and for what they say to their watch.
  const addBottom = $derived.by(() => {
    app.version;
    return app.engine!.prefs(id).addBottom;
  });
  const flipAddBottom = (): void => app.run(() => app.engine!.setPrefs(id, { addBottom: !addBottom }));
  function add(text: string, said: Spoken | null = null, categoryId?: string): boolean {
    // Adding while one category is shown puts the task in it (unless a #tag says otherwise).
    const into = categoryId ?? (activeCat && activeCat !== NO_CATEGORY && !zoom ? activeCat : undefined);
    const ok = app.addTyped(id, text, said, zoom?.id, view?.addFor, addBottom, into);
    // The end of a long list is off the screen: bring the new task into view, so it is seen to arrive.
    if (ok && addBottom && view?.sort === 'manual') void tick().then(() => rowEls().at(-1)?.scrollIntoView?.({ block: 'center' }));
    return ok;
  }

  function dropped(tid: string, index: number): void {
    app.run(() => {
      if (!app.engine!.reorder(tid, index)) app.say("Couldn't move that task; try again.");
    });
  }

  function clearFinished(): void {
    app.run(() => {
      const { count, undo } = app.engine!.clearFinished(id, zoom?.id ?? null, view?.matching);
      if (count > 0) app.say(`Cleared ${count} done ${count === 1 ? 'task' : 'tasks'}`, () => app.run(undo));
    });
  }

  function moveDoneDown(): void {
    app.run(() => {
      const { count, undo } = app.engine!.moveDoneToBottom(id, zoom?.id ?? null);
      if (count > 0) app.say(`Moved ${count} done ${count === 1 ? 'task' : 'tasks'} to the bottom`, () => app.run(undo));
    });
  }

  /** The unfinished subtasks under the task being looked at, at every level. */
  const openBelow = $derived.by(() => {
    app.version;
    return zoom ? app.engine!.descendants(zoom.id).filter((t) => !t.completed).length : 0;
  });

  // What the menu offers to do with done tasks. Hide/Show done is on its first page; the rest on the "Done tasks" page.
  const doneShown = $derived(!!view && (view.doneCount > 0 || hideDone));
  const canCheckAll = $derived(!!view && view.canWork && !!zoom && openBelow > 0 && view.filter === 'all');
  const canMoveDone = $derived(doneShown && view!.canEdit && view!.sort === 'manual' && view!.doneAbove && view!.filter === 'all');
  const canUncheckAll = $derived(doneShown && view!.canWork && view!.doneCount > 0 && view!.filter === 'all');
  const canClearDone = $derived(doneShown && view!.canEdit && view!.clearable > 0);

  /** Where the menu was, so the quick actions it opens appear there on a wide screen. */
  const menuButton = (): DOMRect | undefined => document.querySelector('button[aria-label="List options"]')?.getBoundingClientRect();
  /** Delete the task being looked at, and step out to where it was. */
  function deleteZoomed(): void {
    if (!zoom) return;
    const { id: task, parentId } = zoom;
    location.hash = listHash(id, { zoom: parentId });
    app.deleteTask(task);
  }
  function checkAll(): void {
    if (!zoom) return;
    const parent = zoom.id;
    app.run(() => {
      const n = app.engine!.descendants(parent).filter((t) => !t.completed).length;
      if (n === 0) return;
      const undo = app.engine!.setAllSubtasks(parent, true);
      app.say(alsoDone(`Checked ${n} subtask${n === 1 ? '' : 's'}`, undo.also), () => app.run(undo));
    });
  }

  function uncheckAll(): void {
    app.run(() => {
      const { count, reopened, undo } = app.engine!.uncheckAll(id, zoom?.id ?? null);
      const above = describeCompletion({ next: null, also: [], reopened }, app.today());
      if (count > 0) app.say(`Unchecked ${count} ${count === 1 ? 'item' : 'items'}${above ? `. ${above}` : ''}`, () => app.run(undo));
    });
  }

  function togglePref(field: 'pinned' | 'archived'): void {
    if (!view) return;
    const now = !view.prefs[field];
    const name = view.name;
    // Take the id now: leaving the list below unmounts this screen, and Undo (pressed later) must not read
    // the `id` prop again - by then it follows the route, which no longer names this list.
    const listId = id;
    app.run(() => {
      app.engine!.setPrefs(listId, { [field]: now });
      if (field === 'archived') {
        if (now) {
          location.hash = '#/';
          app.say(`Archived “${name}”`, () => app.run(() => app.engine!.setPrefs(listId, { archived: false })));
        } else app.say(`Restored “${name}”`);
      }
    });
  }

  const zoomPinned = $derived.by(() => {
    app.version;
    return !!zoom && app.engine!.isTaskPinned(zoom.id);
  });

  /** The name for a copy of this list, while it is being asked for. */
  let copyName = $state<string | null>(null);
  function startDuplicate(): void {
    copyName = `${view?.name ?? ''} copy`.slice(0, 200);
  }
  function finishDuplicate(ev: SubmitEvent): void {
    ev.preventDefault();
    const name = copyName?.trim();
    if (!name) return;
    const from = id; // going to the new list changes `id`
    copyName = null;
    app.run(() => {
      const made = app.engine!.duplicateList(from, name);
      location.hash = `#/l/${made}`;
      app.say(`Made “${name}”`);
    });
  }

  function startRename(): void {
    renameText = view?.name ?? '';
    renaming = true;
  }

  function finishRename(ev: SubmitEvent): void {
    ev.preventDefault();
    const n = renameText.trim();
    renaming = false;
    if (n && n !== view?.name) app.run(() => app.engine!.renameList(id, n));
  }

  function removeList(): void {
    if (!view || !confirm(`Delete “${view.name}” and everything in it?`)) return;
    const name = view.name;
    const listId = id; // see togglePref: Undo must not read the prop after this screen is gone
    app.run(() => {
      app.engine!.deleteList(listId);
      location.hash = '#/';
      app.say(`Deleted “${name}”`, () => app.run(() => app.engine!.restoreList(listId)));
    });
  }

  const summary = $derived.by(() => {
    if (!view) return '';
    const s = view.stats;
    if (s.tasks === 0) return 'No tasks yet';
    if (s.tasksLeft === 0) return `All ${s.tasks} done`;
    return `${s.tasksLeft} left`;
  });
</script>

{#if !view}
  <TopBar title="" back="#/" />
  <div class="empty-state">
    <p class="empty-title">This list isn't available</p>
    <p class="dim">It may have been deleted, or no longer shared with you.</p>
    <a class="btn" href="#/">Back to lists</a>
  </div>
{:else}
  <TopBar stacked searchList={id} sub={!!zoom} title={view.name} icon={look.icon} back={zoom ? listHash(id, { zoom: zoom.parentId }) : '#/'}>
    {#snippet actions()}
      <!-- A bottom sheet on a phone, a dropdown on a wide screen. Longer groups are pages of their own, with Back, so
           the first page fits without scrolling. -->
      <Menu label="List options" sheet>
        {#snippet children(close, nav)}
          <!-- A menu item that leads to another page of the menu. -->
          {#snippet more(page: string, icon: ComponentProps<typeof Icon>['name'], label: string)}
            <button role="menuitem" class="menu-page" aria-haspopup="menu" data-page={page} onclick={() => nav.go(page)}><Icon name={icon} />{label}</button>
          {/snippet}
          {#snippet back(title: string)}
            <button role="menuitem" class="menu-back" data-back onclick={() => nav.back()}>‹ Back</button>
            <div class="menu-label scope">{title}</div>
          {/snippet}
          {#snippet share()}{@render more('share', 'share', 'Share…')}{/snippet}
          {#snippet sort()}{@render more('sort', 'sort', `Sort: ${SORTS.find((s) => s.mode === view.sort)?.label}`)}{/snippet}
          {#snippet groupBy()}
            {#if listCats.length > 0}
              <button role="menuitemcheckbox" aria-checked={view.prefs.groupByCategory} onclick={() => { close(); toggleGroup(); }}><Icon name="group" />Group by category{#if view.prefs.groupByCategory}<span class="tick">✓</span>{/if}</button>
            {/if}
          {/snippet}
          <!-- What acts on the tasks of the level on screen: the list's, or a task's subtasks. -->
          {#snippet hide()}
            <!-- A plain item that says what it will do (not a tick-box). -->
            {#if doneShown}<button role="menuitem" onclick={() => { close(); toggleHideDone(); }}><Icon name={hideDone ? 'eye' : 'eyeoff'} />{hideDone ? 'Show done' : 'Hide done'}{view.doneCount > 0 ? ` (${view.doneCount})` : ''}</button>{/if}
          {/snippet}
          {#snippet adding()}
            {#if view.canEdit}
              {#if canAddHere}<button role="menuitem" onclick={() => { close(); bulk = { text: '', bottom: addBottom }; }}><Icon name="addmany" />Add several…</button>{/if}
              {#if canAddHere}<button role="menuitem" onclick={() => { close(); showImport = true; }}><Icon name="import" />{app.user?.mealie ? (zoom ? 'Import here…' : 'Import…') : zoom ? 'Import here…' : 'Import a checklist…'}</button>{/if}
              {#if pickable.length > 1 && !app.selecting}<button role="menuitem" onclick={() => { close(); app.startSelect(); }}><Icon name="checksquare" />Select tasks</button>{/if}
            {/if}
          {/snippet}
          {#snippet doneMore()}
            {#if canCheckAll || canMoveDone || canUncheckAll || canClearDone}{@render more('done', 'check', 'Done tasks')}{/if}
          {/snippet}

          {#if nav.page === 'share'}
            {@render back(`Share “${view.name}”`)}
            <button role="menuitem" onclick={() => { close(); showPeople = true; }}><Icon name="share" />{view.role === 'owner' ? 'Share & people' : 'People'}</button>
            <button role="menuitem" onclick={() => { close(); app.shareLink(id, null, view!.name); }}><Icon name="link" />Share link</button>
          {:else if nav.page === 'sort'}
            {@render back('Sort')}
            {#each SORTS as s (s.mode)}
              <button role="menuitemradio" aria-checked={view.sort === s.mode} onclick={() => { close(); app.engine!.setSortMode(id, s.mode); }}>
                <span class="tick">{view.sort === s.mode ? '✓' : ''}</span>{s.label}
              </button>
            {/each}
          {:else if nav.page === 'done'}
            {@render back(zoom ? `Done tasks in “${zoom.title}”` : 'Done tasks')}
            <!-- Check all, Uncheck all and Move done reach every task here, so they wait for everything to be showing. -->
            {#if canCheckAll}<button role="menuitem" onclick={() => { close(); checkAll(); }}><Icon name="check" />Check all ({openBelow})</button>{/if}
            {#if canMoveDone}<button role="menuitem" onclick={() => { close(); moveDoneDown(); }}><Icon name="bottom" />Move done to bottom</button>{/if}
            {#if canUncheckAll}<button role="menuitem" onclick={() => { close(); uncheckAll(); }}><Icon name="undo" />Uncheck all</button>{/if}
            {#if canClearDone}<button role="menuitem" class="danger" onclick={() => { close(); clearFinished(); }}><Icon name="trash" />Clear done ({view.clearable})</button>{/if}
          {:else if nav.page === 'settings'}
            {@render back(zoom ? `Whole list “${view.name}”` : 'List settings')}
            <!-- Inside a task the first page is about that task, so what is the whole list's is here. -->
            {#if zoom}
              {@render share()}
              {@render sort()}
              {@render groupBy()}
            {/if}
            {#if view.canEdit}
              <button role="menuitem" onclick={() => { close(); showCats = true; }}><Icon name="tag" />{listCats.length > 0 ? 'Categories…' : 'Add categories…'}</button>
            {/if}
            {#if view.role === 'owner'}<button role="menuitem" onclick={() => { close(); startRename(); }}><Icon name="rename" />Rename list</button>{/if}
            {#if view.role === 'owner'}<button role="menuitem" onclick={() => { close(); showLook = true; }}><Icon name="palette" />List appearance…</button>{/if}
            <button role="menuitem" onclick={() => { close(); togglePref('pinned'); }}><Icon name="pin" />{view.prefs.pinned ? 'Unpin from top' : 'Pin to top'}</button>
            <button role="menuitem" onclick={() => { close(); startDuplicate(); }}><Icon name="copy" />Duplicate list…</button>
            <button role="menuitem" onclick={() => { close(); void copyList(); }}><Icon name="copytext" />Copy as text</button>
            <button role="menuitem" onclick={() => { close(); location.hash = `#/activity/${id}`; }}><Icon name="activity" />List activity</button>
            <hr />
            <button role="menuitem" onclick={() => { close(); togglePref('archived'); }}><Icon name="archive" />{view.prefs.archived ? 'Restore from archive' : 'Archive list'}</button>
            {#if view.role === 'owner'}<button role="menuitem" class="danger" onclick={() => { close(); removeList(); }}><Icon name="trash" />Delete list</button>{/if}
          {:else if zoom}
            <div class="menu-label scope">This task: “{zoom.title}”</div>
            <button role="menuitem" data-actions onclick={() => { close(); app.openActions(zoom.id, 'menu', false, menuButton()); }}><Icon name="bolt" />Task actions…</button>
            <button role="menuitem" onclick={() => { close(); app.shareLink(id, zoom.id, zoom.title); }}><Icon name="link" />Share link</button>
            {#if view.canWork || doneShown || view.rows.length > 0}
              <div class="menu-label scope">Subtasks of “{zoom.title}”</div>
              {@render adding()}
              {#if view.rows.length > 0}<button role="menuitem" onclick={() => { close(); void copyList(zoom); }}><Icon name="copytext" />Copy tasks as text</button>{/if}
              {@render hide()}
              {@render doneMore()}
            {/if}
            <hr />
            {@render more('settings', 'settings', 'List settings')}
          {:else}
            {@render share()}
            {@render sort()}
            {@render groupBy()}
            {@render hide()}
            {#if view.canEdit}<hr />{/if}
            {@render adding()}
            <hr />
            {@render doneMore()}
            {@render more('settings', 'settings', 'List settings')}
          {/if}
        {/snippet}
      </Menu>
    {/snippet}
  </TopBar>

  {#if zoom}
    <ZoomHeader listId={id} task={zoom} />
  {:else}
  <div class="summary">
    <span class="summary-text">
      {summary}{#if view.stats.overdue > 0}<span class="overdue">&nbsp;·&nbsp;{view.stats.overdue} overdue</span>{/if}
    </span>
    {#if view.role !== 'owner'}
      <span class="badge">{`${view.role === 'viewer' ? 'viewer · ' : view.role === 'helper' ? 'helper · ' : ''}shared by ${view.info?.owner.displayName || view.info?.owner.username}`}</span>
    {/if}
    {#if view.stats.tasks > 0}<span class="bar" aria-hidden="true"><i style:width="{view.stats.percent}%"></i></span>{/if}
  </div>
  {/if}

  {#if view.shared}
    <div class="count-line list-who"><span class="grow"></span><WhoseFilter people={view.people} value={view.filter} onchange={chooseWhose} /></div>
  {/if}

  {#if view.rows.length === 0 && view.total > 0}
    <div class="empty-state">
      <p class="empty-title">{view.filter === 'me' ? 'Nothing here is assigned to you' : `Nothing here is assigned to ${view.people.find((p) => p.id === view.filter)?.name ?? 'them'}`}</p>
      <button class="link-btn" onclick={() => chooseWhose('all')}>Show everyone's</button>
    </div>
  {:else if view.rows.length === 0}
    <div class="empty-state">
      <p class="empty-title">{zoom ? 'Nothing under this yet' : 'Nothing here yet'}</p>
      <p class="dim">{view.canEdit ? (zoom ? (canAddHere ? 'Add a subtask below.' : `Tasks go ${MAX_TASK_DEPTH} levels deep, and this is the deepest.`) : 'Add your first task below.') : 'Tasks added to this list will show up here.'}</p>
    </div>
  {/if}

  {#if view.rows.length > 0 && view.doneCount === view.rows.length && !hideDone}
    <div class="empty-state slim">
      <p class="empty-title">All done 🎉</p>
      <!-- Finished with it? Say what next, here where it is noticed. Doing nothing keeps it as it is. -->
      {#if !zoom && view.filter === 'all' && (view.canWork || !view.prefs.archived)}
        <div class="row-actions all-done">
          {#if view.canWork}<button type="button" class="btn small" onclick={uncheckAll}>Start again</button>{/if}
          {#if !view.prefs.archived}<button type="button" class="btn small" onclick={() => togglePref('archived')}>Archive list</button>{/if}
        </div>
      {/if}
    </div>
  {/if}

  {#if chips.length > 0}
    <div class="cat-chips" role="group" aria-label="Show category">
      <button type="button" class="cat-chip-btn" aria-pressed={activeCat === null} onclick={() => (filterCat = null)}>All</button>
      {#each chips as c (c.key)}
        <button type="button" class="cat-chip-btn" aria-pressed={activeCat === c.key} onclick={() => (filterCat = activeCat === c.key ? null : c.key)}>
          <span class="cat-dot" class:none={!c.color} data-cat={c.color} aria-hidden="true"></span>{c.name}<span class="cat-count">{c.n}</span>
        </button>
      {/each}
    </div>
  {/if}
  {#if activeCat !== null && shown.length === 0}
    <p class="dim small cat-empty">Nothing in “{chips.find((c) => c.key === activeCat)?.name ?? 'this category'}” yet. Add a task below to put it here.</p>
  {/if}

  {#if shown.length > 0}
    {#if view.canEdit && shown.length > 0 && !zoom}<HoldTip />{/if}
    {#if grouped}
      {#each secs as sec (sec.key)}
        {@const open = !collapsed.has(sec.key)}
        <section class="cat-section" data-cat-section={sec.key}>
          <button type="button" class="cat-head" aria-expanded={open} onclick={() => (open ? collapsed.add(sec.key) : collapsed.delete(sec.key))}>
            <span class="cat-dot" class:none={!sec.category} data-cat={sec.category?.color} aria-hidden="true"></span>
            <span class="cat-name">{sec.category ? sec.category.name : 'No category'}</span>
            <span class="cat-count">{sectionCount(sec.tasks)}</span>
            <Icon name="chevron" size={16} />
          </button>
          {#if open}
            <!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
            <ul class="tasks" onkeydown={onRowKey}>
              {#each sec.tasks as t (t.id)}
                <TaskRow task={t} canEdit={view.canEdit} canWork={view.canWork} draggable={false} badges={view.badges} grouped />
              {/each}
            </ul>
          {/if}
        </section>
      {/each}
    {:else}
      <!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
      <!-- The keys are pressed on the focusable controls inside the rows and bubble up to here, one handler for the whole list. -->
      <ul class="tasks" onkeydown={onRowKey} use:dragSort={{ enabled: reorderable && !app.selecting, onDrop: dropped }}>
        {#each shown as row (row.task.id)}
          <TaskRow task={row.task} canEdit={view.canEdit} canWork={view.canWork} draggable={reorderable} badges={view.badges} />
        {/each}
      </ul>
    {/if}
  {/if}

  {#if hideDone && view.doneCount > 0}
    <p class="hidden-note dim small">{view.doneCount} done {view.doneCount === 1 ? 'task' : 'tasks'} hidden · <button class="link-btn" onclick={toggleHideDone}>Show</button></p>
  {/if}

  {#if view.canEdit && app.selecting}
    <SelectBar all={pickable} />
  {:else if view.canEdit}
    {#if canAddHere}
      <Composer label={zoom ? `New task under “${zoom.title}”` : 'New task'} placeholder={zoom ? 'Add subtask' : view.addFor ? `Add a task for ${view.filter === 'me' ? 'you' : (view.people.find((p) => p.id === view.addFor)?.name ?? 'them')}` : 'Add a task'} smart voice={view.name} bottom={addBottom} categories={zoom ? [] : listCats} onflip={view.sort === 'manual' ? flipAddBottom : undefined} onsubmit={add} onpastelist={(t) => (bulk = { text: t, bottom: addBottom })} />
    {/if}
  {/if}

  {#if showPeople}
    <Sheet title="People" onclose={() => (showPeople = false)}><People listId={id} /></Sheet>
  {/if}

  {#if bulk}
    <Sheet title="Add several tasks" onclose={() => (bulk = null)}><BulkAdd listId={id} assignee={view.addFor} parent={zoom?.id ?? null} bottom={bulk.bottom} initial={bulk.text} onclose={() => (bulk = null)} /></Sheet>
  {/if}

  {#if showImport}
    <Sheet title={app.user?.mealie ? 'Import' : 'Import a checklist'} onclose={() => { showImport = false; importFrom = 'checklist'; }}>
      {#if app.user?.mealie}
        <div class="import-source" role="group" aria-label="Import from">
          <button class="btn small" class:primary={importFrom === 'checklist'} aria-pressed={importFrom === 'checklist'} onclick={() => (importFrom = 'checklist')}>Checklist or file</button>
          <button class="btn small" class:primary={importFrom === 'mealie'} aria-pressed={importFrom === 'mealie'} onclick={() => (importFrom = 'mealie')}>Recipe from Mealie</button>
        </div>
      {/if}
      {#if importFrom === 'mealie' && app.user?.mealie}
        <MealieImport assignee={view.addFor} listId={id} listName={view.name} under={zoom ? { id: zoom.id, title: zoom.title } : null} onclose={() => { showImport = false; importFrom = 'checklist'; }} />
      {:else}
        <ImportOutline assignee={view.addFor} listId={id} listName={view.name} under={zoom ? { id: zoom.id, title: zoom.title } : null} onclose={() => { showImport = false; importFrom = 'checklist'; }} />
      {/if}
    </Sheet>
  {/if}


  {#if showCats}
    <Sheet title="Categories" onclose={() => (showCats = false)}><CategoriesManager listId={id} onclose={() => (showCats = false)} /></Sheet>
  {/if}

  {#if showLook}
    <Sheet title="List appearance" onclose={() => (showLook = false)}><ListLook listId={id} /></Sheet>
  {/if}

  {#if copyName !== null}
    <Sheet title="Duplicate list" onclose={() => (copyName = null)}>
      <form class="rename" onsubmit={finishDuplicate}>
        <h2>Duplicate list</h2>
        <p class="dim small">The same things, all unticked, without dates, reminders or who they were given to. The copy is yours alone.</p>
        <!-- svelte-ignore a11y_autofocus -->
        <input bind:value={copyName} maxlength="200" aria-label="Name for the copy" autofocus />
        <button class="btn primary" type="submit" disabled={!copyName.trim()}>Make the copy</button>
      </form>
    </Sheet>
  {/if}

  {#if renaming}
    <Sheet title="Rename list" onclose={() => (renaming = false)}>
      <form class="rename" onsubmit={finishRename}>
        <h2>Rename list</h2>
        <!-- svelte-ignore a11y_autofocus -->
        <input bind:value={renameText} maxlength="200" aria-label="List name" autofocus />
        <button class="btn primary" type="submit" disabled={!renameText.trim()}>Save</button>
      </form>
    </Sheet>
  {/if}

  {#if sheet}
    {#key sheet.task.id}<TaskSheet task={sheet.task} subs={sheet.subs} canEdit={view.canEdit} canWork={view.canWork} onclose={() => app.closeTask(id, zoom?.id)} />{/key}
  {/if}

  {#if app.actionsFor}
    <TaskActions taskId={app.actionsFor} onclose={() => (app.actionsFor = null)} />
  {/if}
{/if}
