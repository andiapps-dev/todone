<script lang="ts">
  // Counts and storage for this device: how much there is, how much room it takes up in the browser, and how the
  // family has been using it. Everything is worked out from the local copy, so it is right offline too.
  import { onMount } from 'svelte';
  import { app } from '../app.svelte';
  import { browserStorage, computeStats, formatBytes, type BrowserStorage } from '../lib/stats';
  import TopBar from './TopBar.svelte';

  const s = $derived.by(() => {
    app.version;
    return computeStats(app.engine!.statsInput(), app.nowMs, app.today());
  });

  let disk = $state<BrowserStorage | null>(null);
  onMount(async () => {
    disk = await browserStorage();
  });

  /** The kinds of stored record, in words: one and many. */
  const kinds: Record<string, [string, string?]> = { task: ['task'], category: ['category', 'categories'], list: ['list'], reminder: ['reminder'], listpref: ['list setting'] };
  const usedPct = $derived(disk?.usage != null && disk.quota ? Math.max(0.5, (disk.usage / disk.quota) * 100) : 0);
  const plural = (n: number, one: string, many = one + 's') => `${n} ${n === 1 ? one : many}`;
</script>

<TopBar title="Stats" back="#/" />

<section class="card stack-left" aria-label="Lists">
  <h2>Lists</h2>
  <ul class="stat-grid">
    <li><b>{s.lists.total}</b><span>lists</span></li>
    <li><b>{s.lists.mine}</b><span>yours</span></li>
    <li><b>{s.lists.sharedByMe}</b><span>you share</span></li>
    <li><b>{s.lists.sharedWithMe}</b><span>shared with you</span></li>
    <li><b>{s.lists.archived}</b><span>archived</span></li>
  </ul>
</section>

<section class="card stack-left" aria-label="Tasks">
  <h2>Tasks</h2>
  <ul class="stat-grid">
    <li><b>{s.tasks.total}</b><span>tasks in all</span></li>
    <li><b>{s.tasks.open}</b><span>to do</span></li>
    <li><b>{s.tasks.done}</b><span>done</span></li>
    <li><b>{s.tasks.subtasks}</b><span>subtasks</span></li>
    <li><b>{s.tasks.overdue}</b><span>overdue</span></li>
    <li><b>{s.tasks.dueToday}</b><span>due today</span></li>
    <li><b>{s.tasks.withDue}</b><span>have a due date</span></li>
    <li><b>{s.tasks.important}</b><span>important</span></li>
    <li><b>{s.tasks.repeating}</b><span>repeat</span></li>
    <li><b>{s.tasks.assigned}</b><span>given to someone</span></li>
    <li><b>{s.tasks.withLink}</b><span>saved links</span></li>
    <li><b>{s.tasks.withNotes}</b><span>have notes</span></li>
    <li><b>{s.tasks.reminders}</b><span>reminders</span></li>
    <li><b>{s.tasks.deepest}</b><span>levels deepest</span></li>
  </ul>
  <div class="stat-bar" role="img" aria-label={`${s.activity.percentDone} percent done`}><i style:width={`${s.activity.percentDone}%`}></i></div>
  <p class="dim small">{s.activity.percentDone}% of your tasks are done.</p>
</section>

<section class="card stack-left" aria-label="Activity">
  <h2>Activity</h2>
  <ul class="stat-grid">
    <li><b>{s.activity.addedWeek}</b><span>added this week</span></li>
    <li><b>{s.activity.doneWeek}</b><span>finished this week</span></li>
    <li><b>{s.activity.addedMonth}</b><span>added in 30 days</span></li>
    <li><b>{s.activity.doneMonth}</b><span>finished in 30 days</span></li>
  </ul>
  {#if s.activity.oldestOpenDays !== null}
    <p class="dim small">Your longest-waiting task was added {plural(s.activity.oldestOpenDays, 'day')} ago.</p>
  {/if}
  {#if s.activity.busiest}
    <p class="dim small">Most still to do: <b>{s.activity.busiest.name}</b> ({s.activity.busiest.open}).</p>
  {/if}
</section>

<section class="card stack-left" aria-label="Storage on this device">
  <h2>Storage on this device</h2>
  {#if disk?.usage != null && disk.quota}
    <p>
      <b>{formatBytes(disk.usage)}</b> used by ToDone <span class="dim">of about {formatBytes(disk.quota)} the browser allows</span>
    </p>
    <div class="stat-bar" role="img" aria-label="Share of the browser's allowance in use"><i style:width={`${usedPct}%`}></i></div>
  {:else if disk}
    <p class="dim">This browser does not say how much space the site uses.</p>
  {/if}
  <ul class="stat-grid">
    <li><b>{formatBytes(s.data.bytes)}</b><span>your lists and tasks (estimate)</span></li>
    <li><b>{s.data.rows}</b><span>stored records</span></li>
    {#if disk?.database != null}<li><b>{formatBytes(disk.database)}</b><span>database, as the browser counts it</span></li>{/if}
    {#if disk?.appFiles != null}<li><b>{formatBytes(disk.appFiles)}</b><span>app files kept for offline</span></li>
    {:else if disk?.files != null}<li><b>{formatBytes(disk.files)}</b><span>app files kept for offline (browser's figure)</span></li>{/if}
    <li><b>{s.data.pending}</b><span>changes waiting to sync</span></li>
  </ul>
  <p class="dim small">
    {Object.entries(s.data.rowCounts).map(([k, n]) => plural(n, ...(kinds[k] ?? [k]))).join(' · ')}
  </p>
  {#if disk?.appFiles != null && disk.files != null && disk.files > disk.appFiles * 3 && disk.files - disk.appFiles > 2 * 1024 * 1024}
    <p class="dim small">The files above are the real size of what ToDone keeps. Your browser counts {formatBytes(disk.files)} for them, probably space left from older versions of the app that it has not given back yet. That is the browser's own bookkeeping, and the total at the top includes it.</p>
  {/if}
  {#if disk?.persistent !== null && disk?.persistent !== undefined}
    <p class="dim small">{disk.persistent ? 'The browser has promised to keep this data even when space runs low.' : 'The browser may clear this data if the device runs very low on space. Anything already synced is safe on the server.'}</p>
  {/if}
</section>

<section class="card stack-left" aria-label="Space by list">
  <h2>By list</h2>
  <table class="stat-table">
    <thead><tr><th>List</th><th>To do</th><th>Done</th><th>Size</th></tr></thead>
    <tbody>
      {#each s.perList as l (l.id)}
        <tr><td><a href={`#/l/${l.id}`}>{l.name}</a></td><td>{l.open}</td><td>{l.done}</td><td>{formatBytes(l.bytes)}</td></tr>
      {/each}
    </tbody>
  </table>
  {#if s.tasks.inTrash > 0 || s.lists.inTrash > 0}
    <p class="dim small">Also kept for undo: {plural(s.tasks.inTrash, 'deleted task')}{s.lists.inTrash ? `, ${plural(s.lists.inTrash, 'deleted list')}` : ''}.</p>
  {/if}
</section>
