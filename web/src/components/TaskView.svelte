<script lang="ts">
  import { app, listHash } from '../app.svelte';
  import TaskRow from './TaskRow.svelte';
  import SelectBar from './SelectBar.svelte';
  import SearchButton from './SearchButton.svelte';
  import Bell from './Bell.svelte';
  import PickDate from './PickDate.svelte';
  import HoldTip from './HoldTip.svelte';
  import { onViewKey } from '../lib/viewkeys';
  import { describeDay, describeDayLong, duePresets } from '../lib/when';
  import { doneTodayItems, importantItems, overdueItems, todayItems, upcomingGroups } from '../lib/views';
  import type { SearchItem } from '../lib/search';
  import { badgesFor, belongs, effectiveWhose, getWhose, peopleOf, type Whose } from '../lib/whose';
  import WhoChip from './WhoChip.svelte';
  import WhoseFilter from './WhoseFilter.svelte';
  import Menu from './Menu.svelte';
  import SyncStatus from './SyncStatus.svelte';
  import TopBar from './TopBar.svelte';

  let { kind }: { kind: 'today' | 'important' | 'upcoming' } = $props();

  /**
   * Everyone / Me / one person: Me shows what is assigned to me (and what is on lists only I use), a person what is
   * assigned to them, and in Done what that person finished. Everyone / Me is remembered on this device. The control
   * only shows when something on the page is not mine, so someone with only private lists never sees it.
   */
  let who = $state<Whose>(getWhose());
  function chooseWhose(v: Whose): void {
    who = v;
    app.chooseWhose(v);
    app.endSelect(); // what was picked may no longer be on screen
  }

  const today = $derived(app.today());
  const all = $derived.by(() => {
    app.version;
    app.nowMs;
    return app.engine!.searchIndex();
  });
  const allOverdue = $derived(kind === 'today' ? overdueItems(all, today) : []);
  const everyoneDone = $derived(kind === 'today' ? doneTodayItems(all, today) : []);
  const othersDid = $derived(everyoneDone.some((i) => !i.doneByMe));
  const allItems = $derived(kind === 'today' ? todayItems(all, today) : kind === 'important' ? importantItems(all) : []);
  const allGroups = $derived(kind === 'upcoming' ? upcomingGroups(all, today) : []);
  const people = $derived(peopleOf([...allOverdue, ...allItems, ...allGroups.flatMap((g) => g.items)]));
  /** Only then is the control worth offering. */
  const othersOnPage = $derived(othersDid || [...allOverdue, ...allItems, ...allGroups.flatMap((g) => g.items)].some((i) => !i.mine));
  const filter = $derived(othersOnPage ? effectiveWhose(who, people) : 'all');
  const badges = $derived(badgesFor(people));
  const keep = (list: SearchItem[]): SearchItem[] => (filter === 'all' ? list : list.filter((i) => belongs(filter, i.assignee, i.mine)));
  const overdue = $derived(keep(allOverdue));
  const items = $derived(keep(allItems));
  const done = $derived(
    filter === 'all' ? everyoneDone : filter === 'me' ? everyoneDone.filter((i) => i.doneByMe) : everyoneDone.filter((i) => i.doneBy === people.find((p) => p.id === filter)?.name),
  );
  const groups = $derived(allGroups.map((g) => ({ ...g, items: keep(g.items) })).filter((g) => g.items.length > 0));
  const total = $derived(overdue.length + items.length + groups.reduce((n, g) => n + g.items.length, 0));
  const title = $derived(kind === 'today' ? 'Today' : kind === 'upcoming' ? 'Upcoming' : 'Important');
  const empty = $derived(
    filter === 'me' && allOverdue.length + allItems.length + allGroups.length > 0
      ? ['Nothing assigned to you', 'Tap Everyone to see the rest.']
      : kind === 'today'
      ? everyoneDone.length > 0
        ? ['All clear for today', 'Nothing is left that is due today.']
        : ['Nothing for today', 'Tasks that are due or overdue, or have a reminder today, show up here.']
      : kind === 'upcoming'
        ? ['Nothing coming up', 'Tasks due in the next 7 days show up here, day by day.']
        : ['Nothing marked important', 'Tap the star on a task to keep it here.'],
  );

  function toggle(id: string, done: boolean): void {
    app.toggleDone(id, done);
  }
  const where = (it: SearchItem): string => `${it.listName}${it.path ? ` › ${it.path}` : ''}`;
  const taskOf = (id: string) => {
    app.version;
    return app.engine!.task(id);
  };
  /** What can be picked here: the open tasks on the page that may be changed. */
  const pickable = $derived([...items, ...overdue, ...groups.flatMap((g) => g.items)].filter((i) => app.engine!.canEdit(i.listId)).map((i) => i.id));
  function clock(ms: number): string {
    return new Date(ms).toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' });
  }
  /** Move everything overdue to a day at once, with Undo. */
  function rescheduleOverdue(date: string, label: string): void {
    app.run(() => {
      const { count, undo } = app.engine!.reschedule(overdue.map((i) => i.id), date);
      if (count > 0) app.say(`Moved ${count} overdue task${count === 1 ? '' : 's'} to ${label}`, () => app.run(undo));
    });
  }
</script>

<!-- The same row as in the list, saying which list the task is in. A repeating task that was done is open again, so it
     has its own row here: it must not look like something still to do. -->
{#snippet doneRow(it: SearchItem)}
  {@const task = taskOf(it.id)}
  {#snippet when()}<span class="chip-s">{clock(it.doneMs!)}{it.shared || !it.doneByMe ? ` · ${it.doneBy}` : ''}</span>{/snippet}
  {#if it.repeated}
    <li class="task done">
      <span class="check repeat-done" role="img" aria-label="Done, and repeating" title="Done; it repeats, so it is open again for next time">↻</span>
      <a class="task-main" href={listHash(it.listId, { zoom: it.id })} onclick={(ev) => app.openFromView(ev, it.listId, it.id)}>
        <span class="title">{it.title}</span>
        <span class="chips">
          <span class="chip-s path" title={where(it)}>{where(it)}</span>
          {@render when()}
          {#if it.assignedToOther}<WhoChip id={it.assignee} name={it.assigneeName ?? 'Someone'} {badges} />{/if}
        </span>
      </a>
    </li>
  {:else if task}
    <TaskRow {task} canEdit={app.engine!.canEdit(it.listId)} canWork={app.engine!.canWork(it.listId)} draggable={false} {badges} from={where(it)} extra={when} />
  {/if}
{/snippet}

{#snippet row(it: SearchItem, headingDay: string | undefined)}
  {@const task = taskOf(it.id)}
  {#if task}
    <TaskRow {task} canEdit={app.engine!.canEdit(it.listId)} canWork={app.engine!.canWork(it.listId)} draggable={false} {badges} from={where(it)} {headingDay} />
  {/if}
{/snippet}

<TopBar {title} back="#/">
  {#snippet actions()}<SearchButton /><Bell /><SyncStatus />{/snippet}
</TopBar>

<div class="count-line">
  <p class="dim small result-count" aria-live="polite">{total === 0 ? '' : `${total} ${total === 1 ? 'task' : 'tasks'}`}</p>
  {#if pickable.length > 1 && !app.selecting}<button type="button" class="link-btn small pick-several" onclick={() => app.startSelect()}>Select</button>{/if}
  {#if othersOnPage}<WhoseFilter {people} value={filter} onchange={chooseWhose} />{/if}
</div>
{#if total > 0}<HoldTip />{/if}

<!-- svelte-ignore a11y_no_static_element_interactions -->
<div onkeydown={onViewKey}>

{#if total === 0}
  <div class="empty-state slim"><p class="empty-title">{empty[0]}</p><p class="dim">{empty[1]}</p></div>
{:else}
  {#if kind === 'today' && items.length > 0}
    {#if overdue.length > 0 || everyoneDone.length > 0}<h2 class="section">Today <span class="count">{items.length}</span></h2>{/if}
    <ul class="tasks results">{#each items as it (it.id)}{@render row(it, today)}{/each}</ul>
  {:else if kind === 'important'}
    <ul class="tasks results">{#each items as it (it.id)}{@render row(it, undefined)}{/each}</ul>
  {/if}

  {#if overdue.length > 0}
    <div class="section-bar">
      <h2 class="section bad-text">Overdue <span class="count">{overdue.length}</span></h2>
      <Menu label="Reschedule overdue tasks" icon="Reschedule" triggerClass="text-menu">
        {#snippet children(close)}
          <div class="menu-label">Move all {overdue.length} to</div>
          {#each duePresets(today) as p (p.id)}
            <button role="menuitem" onclick={() => { close(); rescheduleOverdue(p.date, p.label.toLowerCase()); }}>{p.label}</button>
          {/each}
          <PickDate kind="menu-pick" label="Move overdue tasks to a date" onpick={(d) => { close(); rescheduleOverdue(d, describeDay(d, today)); }} />
        {/snippet}
      </Menu>
    </div>
    <ul class="tasks results overdue-list">{#each overdue as it (it.id)}{@render row(it, undefined)}{/each}</ul>
  {/if}

  {#each groups as g (g.date)}
    <h2 class="section">{describeDayLong(g.date, today)} <span class="count">{g.items.length}</span></h2>
    <ul class="tasks results">{#each g.items as it (it.id)}{@render row(it, g.date)}{/each}</ul>
  {/each}
{/if}

{#if kind === 'today' && done.length > 0}
  <details class="done-section">
    <summary><h2 class="section">Done <span class="count">{done.length}</span></h2></summary>
    <ul class="tasks results done-list">{#each done as it (it.id)}{@render doneRow(it)}{/each}</ul>
  </details>
{/if}
</div>

{#if app.selecting}
  <div class="select-space"></div>
  <SelectBar all={pickable} />
{/if}
