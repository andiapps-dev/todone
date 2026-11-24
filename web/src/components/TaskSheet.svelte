<script lang="ts">
  import { app } from '../app.svelte';
  import type { Task } from '../lib/engine';
  import { ago } from '../lib/activity';
  import { localZone, type Repeat } from '../lib/engine';
  import { alignFirst, describeRepeat, LAST_DAY, WEEKDAYS } from '../lib/repeat';
  import { looksLikeAList } from '../lib/bulk';
  import { describeDay, describeWhen, duePresets, dueAt, localInputToIso, REPEAT_LABELS, reminderPresets, tomorrowMorning } from '../lib/when';
  import { clockLabel, lastMorning, loadMorning } from '../lib/morning';
  import { onMount } from 'svelte';
  import BulkAdd from './BulkAdd.svelte';
  import Sheet from './Sheet.svelte';
  import { hostOf, normalizeLink } from '../lib/share';
  import { MAX_TASK_DEPTH } from '../lib/schema';
  import { describeTaskRepeat, type TaskRepeat } from '../lib/recurtask';
  const today = $derived(app.today());
  let linkText = $state('');
  let linkError = $state('');
  function addLink(ev: SubmitEvent): void {
    ev.preventDefault();
    const typed = linkText.trim();
    const url = normalizeLink(typed);
    if (!url) {
      linkError = 'That does not look like a web address. Paste the whole link, starting with https://';
      return;
    }
    linkError = '';
    app.run(() => e().setUrl(task.id, url));
    linkText = '';
  }
  const people = $derived.by(() => {
    app.version;
    return e().assignable(task.listId);
  });
  function setRepeat(r: TaskRepeat, every: number, days: number[]): void {
    app.run(() => e().setRepeat(task.id, r, every, days, app.today()));
  }
  function toggleRepeatDay(d: number): void {
    const days = task.repeatDays.includes(d) ? task.repeatDays.filter((x) => x !== d) : [...task.repeatDays, d].sort((a, b) => a - b);
    setRepeat(task.repeat, task.repeatEvery, days);
  }

  let { task, subs, canEdit, onclose }: { task: Task; subs: Task[]; canEdit: boolean; onclose: () => void } = $props();

  const e = () => app.engine!;
  const entries = $derived.by(() => {
    app.version;
    return e().reminderEntries(task.id);
  });
  /** The less common quick times, kept under "More options". */
  const morePresets = $derived(reminderPresets(app.nowMs, task.due).filter((p) => p.id !== '1h'));
  let repeat = $state<Repeat>('');
  let repeatOpen = $state(false);
  let customOpen = $state(false);
  let moreOpen = $state(false);
  /** The morning summary time: what "On the due day" means for this person. */
  let morning = $state(lastMorning());
  onMount(() => {
    void loadMorning(app.api).then((t) => (morning = t));
  });
  const eveningIso = $derived(dueAt(today, '19:00'));
  const quick = $derived.by(() => {
    const out: { id: string; label: string; iso: string }[] = [];
    const hour = reminderPresets(app.nowMs, null).find((p) => p.id === '1h');
    if (hour) out.push({ id: '1h', label: 'In 1 hour', iso: hour.iso });
    if (eveningIso && Date.parse(eveningIso) > app.nowMs) out.push({ id: 'evening', label: 'This evening', iso: eveningIso });
    out.push({ id: 'tomorrow', label: 'Tomorrow 9 AM', iso: tomorrowMorning(app.nowMs) });
    return out;
  });
  let days = $state<number[]>([]);
  let tzMode = $state<'follow' | 'fixed'>('follow');
  const zoneName = localZone();

  /** Say what was set, with an Undo, so the list growing is never the only sign. */
  function reminded(id: string, text: string): void {
    app.say(`Reminder set · ${text}`, () => app.run(() => e().removeReminder(id)));
  }
  function addReminder(iso: string | null): void {
    if (!iso) return;
    const chosen = repeat === 'weekly' || repeat === 'monthly' ? [...days] : [];
    app.run(() => {
      const id = e().addReminder(task.id, repeat ? alignFirst(iso, repeat, chosen) : iso, repeat, chosen, tzMode);
      reminded(id, describeWhen(iso, app.nowMs));
    });
  }
  /** "On the due day" at `clock` (the morning summary time unless a time was picked). */
  function addDueDayReminder(clock: string = morning): void {
    if (!task.due || !/^([01]\d|2[0-3]):[0-5]\d$/.test(clock)) return;
    app.run(() => {
      const id = e().addDueReminder(task.id, clock);
      reminded(id, `${describeDay(task.due!, today)} at ${clockLabel(clock)}`);
    });
  }
  let dueClock = $state('');
  let dueDayOpen = $state(false);
  function pickDate(ev: Event): void {
    const v = (ev.currentTarget as HTMLInputElement).value;
    app.run(() => e().setDue(task.id, v || null));
  }
  function toggleDay(d: number): void {
    days = days.includes(d) ? days.filter((x) => x !== d) : [...days, d];
  }
  function chooseRepeat(): void {
    days = []; // weekdays and days of the month do not carry over
  }
  const doneSubs = $derived(subs.filter((s) => s.completed).length);

  const who = $derived.by(() => {
    app.version;
    return e().taskWho(task.id);
  });
  const isSub = $derived(task.parentId !== null);
  /** The tasks above this one, outermost first (empty for a task in the list itself). */
  const trail = $derived.by(() => {
    app.version;
    return e().ancestors(task.id);
  });
  /** 1 for a task in the list itself; a task can have subtasks only until this reaches MAX_TASK_DEPTH. */
  const level = $derived.by(() => {
    app.version;
    return e().depth(task.id);
  });
  const canNest = $derived(level < MAX_TASK_DEPTH);
  /** Everything nested under this task at every level, not only its own subtasks. */
  const everything = $derived.by(() => {
    app.version;
    return e().progress(task.id);
  });
  /** How much is nested under each subtask, shown beside it. */
  const subProgress = $derived.by(() => {
    app.version;
    return new Map(subs.map((s) => [s.id, e().progress(s.id)] as const));
  });
  // Each subtask's own due date and reminder, shown beside it.
  const subMeta = $derived.by(() => {
    app.version;
    return new Map(subs.map((s) => [s.id, e().reminderAt(s.id)] as const));
  });

  let subTitle = $state('');
  let bulkText = $state<string | null>(null);
  const targets = $derived.by(() => {
    app.version;
    return e().moveTargets(task.listId, true).map((id) => ({ id, name: e().listName(id), prefs: e().prefs(id) }));
  });

  const dueChoices = $derived(duePresets(app.today()));

  function pasteSubs(ev: ClipboardEvent): void {
    const t = ev.clipboardData?.getData('text') ?? '';
    if (looksLikeAList(t)) {
      ev.preventDefault();
      bulkText = t;
    }
  }
  let editingSub = $state<string | null>(null);
  let subDraft = $state('');

  function saveTitle(ev: Event): void {
    const t = (ev.currentTarget as HTMLInputElement).value.trim();
    if (t && t !== task.title) app.run(() => e().setTitle(task.id, t));
    else (ev.currentTarget as HTMLInputElement).value = task.title;
  }

  function saveNotes(ev: Event): void {
    const d = (ev.currentTarget as HTMLTextAreaElement).value;
    if (d !== task.description) app.run(() => e().setDescription(task.id, d));
  }

  function remove(): void {
    // Take the id now: once the task is deleted this sheet's `task` goes away with
    // it, and Undo (pressed later) must not read it again.
    const id = task.id;
    const title = task.title;
    const below = e().descendants(id).length; // they go out of sight with it, and come back with Undo
    app.run(() => {
      e().deleteTask(id);
      onclose();
      app.say(below > 0 ? `Deleted “${title}” and ${below} subtask${below === 1 ? '' : 's'}` : 'Task deleted', () => app.run(() => e().restoreTask(id)));
    });
  }

  function addSub(ev: SubmitEvent): void {
    ev.preventDefault();
    const t = subTitle.trim();
    if (!t) return;
    app.run(() => {
      if (e().addTask(task.listId, t, { parent: task.id }) !== null) subTitle = '';
    });
  }

  function bulk(done: boolean): void {
    app.run(() => {
      const n = e().descendants(task.id).filter((s) => s.completed !== done).length; // at every level
      if (n === 0) return;
      const undo = e().setAllSubtasks(task.id, done);
      app.say(`${done ? 'Checked' : 'Unchecked'} ${n} subtask${n === 1 ? '' : 's'}`, () => app.run(undo));
    });
  }

  function startEditSub(s: Task): void {
    if (!canEdit) return;
    editingSub = s.id;
    subDraft = s.title;
  }

  function finishEditSub(s: Task): void {
    const t = subDraft.trim();
    editingSub = null;
    if (t && t !== s.title) app.run(() => e().setTitle(s.id, t));
  }
</script>

<Sheet title={task.title} {onclose} dock>
  {#if trail.length > 0}
    <nav class="crumbs" aria-label="Where this task is">
      <span class="crumbs-label">Part of</span>
      <!-- The last two ancestors; anything above them is folded into a "…" (the page behind shows the whole path). -->
      {#if trail.length > 2}
        <span class="crumb-more" title={trail.slice(0, -2).map((a) => a.title).join(' › ')}>…</span><span class="crumb-sep" aria-hidden="true">›</span>
      {/if}
      {#each trail.slice(-2) as a, i (a.id)}
        {#if i > 0}<span class="crumb-sep" aria-hidden="true">›</span>{/if}
        <button class="link-btn crumb" class:parent-link={a.id === trail[trail.length - 1].id} onclick={() => app.openTask(task.listId, a.id)} title={a.title}>{a.title}</button>
      {/each}
    </nav>
  {/if}
  <div class="sheet-title-row">
    <input
      class="check"
      type="checkbox"
      checked={task.completed}
      disabled={!canEdit}
      aria-label={task.completed ? 'Mark not done' : 'Mark done'}
      onchange={(ev) => app.toggleDone(task.id, ev.currentTarget.checked)}
    />
    <input class="sheet-title" value={task.title} disabled={!canEdit} aria-label="Task title" maxlength="500" onchange={saveTitle} onkeydown={(ev) => ev.key === 'Enter' && (ev.currentTarget as HTMLInputElement).blur()} />
    <button
      type="button"
      class="star-btn"
      class:on={task.important}
      disabled={!canEdit}
      aria-pressed={task.important}
      aria-label={task.important ? 'Remove from Important' : 'Mark as Important'}
      title={task.important ? 'Important' : 'Mark as important'}
      onclick={() => app.run(() => e().setImportant(task.id, !task.important))}>{task.important ? '★' : '☆'}</button>
  </div>

  {#if task.url}
    <div class="link-row">
      <a class="link-open" href={task.url} target="_blank" rel="noopener noreferrer" title={task.url}>
        <span aria-hidden="true">🔗</span><span class="link-host">{hostOf(task.url)}</span><span class="link-full dim small">{task.url}</span>
      </a>
      {#if canEdit}<button type="button" class="icon-btn small" aria-label="Remove the link" onclick={() => app.run(() => e().setUrl(task.id, null))}>✕</button>{/if}
    </div>
  {/if}

  {#if !task.url && canEdit}
    <form class="link-add" onsubmit={addLink}>
      <span aria-hidden="true">🔗</span>
      <input type="text" inputmode="url" bind:value={linkText} placeholder="Add a link" aria-label="Add a link" autocomplete="off" autocapitalize="off" spellcheck="false" />
      {#if linkText.trim()}<button type="submit" class="btn small">Add</button>{/if}
    </form>
    {#if linkError}<p class="dim small link-error" role="alert">{linkError}</p>{/if}
  {/if}

  <section class="when-section" aria-label="Due date and reminders">
    {#if people.length > 0}
    <div class="field-rows assign-rows">
      <label class="field-row">
        <span class="field-icon" aria-hidden="true">👤</span>
        <span class="field-label">Assigned to</span>
        <select value={task.assignee ?? ''} disabled={!canEdit} aria-label="Assigned to" onchange={(ev) => app.run(() => e().setAssignee(task.id, ev.currentTarget.value || null))}>
          <option value="">Nobody</option>
          {#each people as p (p.userId)}<option value={p.userId}>{p.userId === e().userId ? 'Me' : p.name}</option>{/each}
          {#if task.assignee && !people.some((p) => p.userId === task.assignee)}<option value={task.assignee}>{e().personName(task.assignee)} (no longer on the list)</option>{/if}
        </select>
      </label>
    </div>
    {/if}

    <div class="section-head"><h2>Due</h2></div>
    {#if canEdit}
      <div class="presets due-quick" role="group" aria-label="Due date shortcuts">
        {#each dueChoices as c (c.id)}
          <button type="button" class="chip-btn" class:on={task.due === c.date} aria-pressed={task.due === c.date} onclick={() => app.run(() => e().setDue(task.id, c.date))}>{c.label}</button>
        {/each}
        {#if task.due && !dueChoices.some((c) => c.date === task.due)}
          <label class="chip-btn on pick-date custom-due">{describeDay(task.due, today)}<input type="date" value={task.due} aria-label="Due date" onchange={pickDate} /></label>
        {:else}
          <label class="chip-btn ghost pick-date">Pick date…<input type="date" value={task.due ?? ''} aria-label="Due date" onchange={pickDate} /></label>
        {/if}
        {#if task.due}<button type="button" class="chip-btn" aria-label="Clear due date" onclick={() => app.run(() => e().setDue(task.id, null))}>No date</button>{/if}
      </div>
    {:else if task.due}
      <p class="dim small due-readonly">Due {describeDay(task.due, today)}</p>
    {:else}
      <p class="dim small due-readonly">No due date</p>
    {/if}

    <div class="field-rows">
      <button type="button" class="field-row tap repeat-row" aria-expanded={repeatOpen} disabled={!canEdit || (!task.due && !task.repeat)} onclick={() => (repeatOpen = !repeatOpen)}>
        <span class="field-icon" aria-hidden="true">↻</span>
        <span class="field-label">Repeat</span>
        <span class="row-value dim">{task.repeat ? describeTaskRepeat(task.repeat, task.repeatEvery, task.repeatDays) : task.due ? 'Never' : 'Needs a date'}</span>
        <span class="chev" class:open={repeatOpen} aria-hidden="true">›</span>
      </button>
      {#if repeatOpen}
        <div class="repeat-more">
          <label class="every">Repeats
            <select value={task.repeat} disabled={!canEdit} aria-label="Repeat" onchange={(ev) => setRepeat(ev.currentTarget.value as TaskRepeat, task.repeatEvery, task.repeatDays)}>
              <option value="">Doesn’t repeat</option>
              <option value="daily">Every day</option>
              <option value="weekly">Every week</option>
              <option value="monthly">Every month</option>
              <option value="yearly">Every year</option>
            </select>
          </label>
          {#if task.repeat}
            <label class="every">Every
              <input type="number" min="1" max="99" value={task.repeatEvery} disabled={!canEdit} aria-label="Repeat every" onchange={(ev) => setRepeat(task.repeat, Math.min(99, Math.max(1, Math.floor(Number(ev.currentTarget.value)) || 1)), task.repeatDays)} />
              {({ daily: 'day(s)', weekly: 'week(s)', monthly: 'month(s)', yearly: 'year(s)' } as Record<string, string>)[task.repeat]}
            </label>
            {#if task.repeat === 'weekly'}
              <div class="weekdays" role="group" aria-label="Repeat on">
                {#each WEEKDAYS as d, i (d)}
                  <button type="button" class="chip-btn" class:on={task.repeatDays.includes(i)} aria-pressed={task.repeatDays.includes(i)} disabled={!canEdit} onclick={() => toggleRepeatDay(i)}>{d}</button>
                {/each}
              </div>
            {/if}
            <p class="dim small">{describeTaskRepeat(task.repeat, task.repeatEvery, task.repeatDays)}{task.lastDone ? ` · last done ${describeDay(task.lastDone, today)}` : ''}. Tick it and it moves to its next date.</p>
          {/if}
        </div>
      {/if}
    </div>

    <section class="rem-section" aria-label="Reminders">
      <div class="section-head"><h2>Reminders{entries.length > 0 ? ` · ${entries.length}` : ''}</h2></div>
      <div class="field-rows">
        {#each entries as r (r.id)}
          <div class="field-row rem-row" class:seen={r.at !== null && r.ackedFor === r.at}>
            <span class="field-icon" aria-hidden="true">🔔</span>
            <span class="rem-text">
              {#if r.onDue}
                {r.at ? describeWhen(r.at, app.nowMs) : `On the due day, ${clockLabel(r.onDue)}`}<span class="tag"> {r.at ? 'on the due day' : 'waiting for a due date'}</span>
              {:else if r.at}
                {describeWhen(r.at, app.nowMs)}{r.repeat ? ` · ${describeRepeat(r.repeat, r.days)}` : ''}{r.repeat && r.tzMode !== 'follow' && r.tz ? ` · stays on ${r.tz}` : ''}
              {/if}{r.at !== null && r.ackedFor === r.at ? ' · seen' : ''}
            </span>
            <button type="button" class="icon-btn small" aria-label={`Remove the reminder${r.at ? ` for ${describeWhen(r.at, app.nowMs)}` : ''}`} onclick={() => app.run(() => e().removeReminder(r.id))}>✕</button>
          </div>
        {:else}
          <div class="field-row"><span class="dim">No reminders yet</span></div>
        {/each}
        <div class="field-row chips-row">
          <div class="presets" role="group" aria-label="Remind me">
            {#each quick as p (p.id)}
              <button type="button" class="chip-btn" onclick={() => addReminder(p.iso)}>{p.label}</button>
            {/each}
            <button type="button" class="chip-btn" disabled={!task.due} title={task.due ? `On the due day at ${clockLabel(morning)}, your morning summary time` : 'Give the task a due date first'} aria-expanded={dueDayOpen} onclick={() => (dueDayOpen = !dueDayOpen)}>On the due day…</button>
            <button type="button" class="chip-btn ghost" aria-expanded={customOpen} onclick={() => (customOpen = !customOpen)}>Custom…</button>
          </div>
        </div>
        {#if dueDayOpen}
        <div class="field-row due-day-row">
          <span class="field-icon" aria-hidden="true">📅</span>
          <span class="field-label">Due day at</span>
          <input type="time" aria-label="Time on the due day" value={dueClock || morning} disabled={!task.due} onchange={(ev) => (dueClock = ev.currentTarget.value)} />
          <button type="button" class="btn small" disabled={!task.due} title={task.due ? 'Follows the due date: every week, if the task repeats weekly' : 'Give the task a due date first'} onclick={() => { addDueDayReminder(dueClock || morning); dueDayOpen = false; }}>Add</button>
        </div>
        {/if}
        {#if customOpen}
          <label class="field-row wraps">
            <span class="field-icon" aria-hidden="true">🕘</span>
            <span class="field-label">Pick a time</span>
            <input type="datetime-local" aria-label="Reminder time" onchange={(ev) => { addReminder(localInputToIso(ev.currentTarget.value)); ev.currentTarget.value = ''; customOpen = false; }} />
          </label>
        {/if}
        <button type="button" class="field-row tap" aria-expanded={moreOpen} onclick={() => (moreOpen = !moreOpen)}>
          <span class="dim small more-label">More options</span>
          <span class="chev" class:open={moreOpen} aria-hidden="true">›</span>
        </button>
        {#if moreOpen}
          <div class="repeat-more more-options">
            {#if morePresets.length > 0}
              <div class="presets" role="group" aria-label="Other times">
                {#each morePresets as p (p.id)}<button type="button" class="chip-btn" onclick={() => addReminder(p.iso)}>{p.label}</button>{/each}
              </div>
            {/if}
            <label class="every">Repeat this reminder
              <select aria-label="Repeat new reminders" bind:value={repeat} onchange={chooseRepeat}>
                {#each Object.entries(REPEAT_LABELS) as [v, label] (v)}<option value={v}>{label}</option>{/each}
              </select>
            </label>
            {#if repeat !== ''}
              <label class="every">Time zone
                <select aria-label="Time zone for new reminders" bind:value={tzMode}>
                  <option value="follow">Follow my time zone</option>
                  <option value="fixed">Stay on {zoneName || 'this time zone'}</option>
                </select>
              </label>
            {/if}
            {#if repeat === 'weekly'}
              <div class="day-picker" role="group" aria-label="Days of the week">
                {#each WEEKDAYS as name, d (d)}
                  <button type="button" class="chip-btn day" class:on={days.includes(d)} aria-pressed={days.includes(d)} onclick={() => toggleDay(d)}>{name}</button>
                {/each}
              </div>
              <p class="dim small">{days.length === 0 ? 'No days picked: it repeats on the weekday of the time you choose.' : ''}</p>
            {:else if repeat === 'monthly'}
              <div class="day-picker month" role="group" aria-label="Days of the month">
                {#each Array.from({ length: 31 }, (_, i) => i + 1) as d (d)}
                  <button type="button" class="chip-btn day" class:on={days.includes(d)} aria-pressed={days.includes(d)} onclick={() => toggleDay(d)}>{d}</button>
                {/each}
                <button type="button" class="chip-btn day wide" class:on={days.includes(LAST_DAY)} aria-pressed={days.includes(LAST_DAY)} onclick={() => toggleDay(LAST_DAY)}>Last day</button>
              </div>
              <p class="dim small">{days.length === 0 ? 'No days picked: it repeats on the day of the month of the time you choose. A day a short month lacks (like the 31st) falls on its last day.' : ''}</p>
            {/if}
          </div>
        {/if}
      </div>
      {#if task.repeat && entries.length > 0}
        <p class="dim small rem-note">Reminders move with a repeating task: tick it and they go to its next date.</p>
      {/if}
    </section>
  </section>
  {#if canNest || subs.length > 0 || canEdit}
  <section class="subs-section" aria-label="Subtasks">
    {#if canNest || subs.length > 0}
    <div class="section-head">
      <h2>Subtasks{subs.length > 0 ? ` · ${doneSubs}/${subs.length}` : ''}</h2>
      {#if canEdit && subs.length > 0}
        <span class="bulk">
          <button class="link-btn" title={everything.total > subs.length ? 'Includes everything nested below' : undefined} onclick={() => bulk(true)}>Check all</button>
          <button class="link-btn" title={everything.total > subs.length ? 'Includes everything nested below' : undefined} onclick={() => bulk(false)}>Uncheck all</button>
        </span>
      {/if}
    </div>
    {#if everything.total > subs.length}
      <p class="dim small subs-total">{everything.done} of {everything.total} done, counting every level</p>
    {/if}
    <ul class="sub-list">
      {#each subs as s (s.id)}
        <li class="sub" class:done={s.completed}>
          <input class="check" type="checkbox" checked={s.completed} disabled={!canEdit} aria-label={`Mark “${s.title}” ${s.completed ? 'not done' : 'done'}`} onchange={(ev) => app.toggleDone(s.id, ev.currentTarget.checked)} />
          {#if editingSub === s.id}
            <!-- svelte-ignore a11y_autofocus -->
            <input class="sub-edit" bind:value={subDraft} onblur={() => finishEditSub(s)} onkeydown={(ev) => ev.key === 'Enter' && (ev.currentTarget as HTMLInputElement).blur()} autofocus aria-label="Subtask title" maxlength="500" />
          {:else}
            <button class="sub-title" disabled={!canEdit} onclick={() => startEditSub(s)}>{s.title}</button>
          {/if}
          {#if s.due || subMeta.get(s.id) || subProgress.get(s.id)?.total}
            <span class="chips">
              {#if subProgress.get(s.id)?.total}<span class="chip-s" title="Done, counting everything nested under it">☑ {subProgress.get(s.id)!.done}/{subProgress.get(s.id)!.total}</span>{/if}
              {#if s.due}<span class="chip-s" class:bad={!s.completed && s.due < app.today()}>{describeDay(s.due, app.today())}</span>{/if}
              {#if subMeta.get(s.id)}<span class="chip-s">🔔 {describeWhen(subMeta.get(s.id)!, app.nowMs)}</span>{/if}
            </span>
          {/if}
          <button class="icon-btn small" aria-label={`Details for “${s.title}”: due date, reminder`} title="Due date & reminder" onclick={() => app.openTask(task.listId, s.id)}>›</button>
          {#if canEdit}
            <button class="icon-btn small" aria-label={`Delete “${s.title}”`} onclick={() => app.run(() => { e().deleteTask(s.id); app.say('Subtask deleted', () => app.run(() => e().restoreTask(s.id))); })}>✕</button>
          {/if}
        </li>
      {/each}
    </ul>
    {/if}
    {#if canEdit && canNest}
      <form class="inline-add" onsubmit={addSub}>
        <span aria-hidden="true">＋</span>
        <input bind:value={subTitle} onpaste={pasteSubs} placeholder="Add a subtask" aria-label="New subtask" maxlength="500" enterkeyhint="done" autocomplete="off" />
      </form>
    {:else if canEdit}
      <p class="dim small deepest">This is as deep as tasks go ({MAX_TASK_DEPTH} levels). Add the next one beside this task instead.</p>
    {/if}
  </section>
  {/if}

  {#if canEdit || task.description}
    <section class="notes-section" aria-label="Notes">
      <label class="notes-label" for="task-notes">Notes</label>
      <textarea id="task-notes" class="notes" placeholder="Add notes" rows="3" maxlength="10000" disabled={!canEdit} value={task.description} onchange={saveNotes}></textarea>
    </section>
  {/if}

  {#if who}
    <p class="who dim small">
      {#if who.completedBy}Completed by <b>{who.completedBy}</b> · {ago(who.completedAtMs!, app.nowMs)}<br />{/if}
      Last changed by <b>{who.changedBy}</b> · {ago(who.changedAtMs, app.nowMs)}
    </p>
  {/if}

  {#if canEdit}
    <div class="sheet-foot">
      {#if targets.length > 0}
        <button type="button" class="link-btn move-btn" onclick={() => app.openActions(task.id, 'list')}>Move…</button>
      {:else}
        <span></span>
      {/if}
      <button type="button" class="link-btn" onclick={() => app.openActions(task.id)}>More…</button>
      <button type="button" class="trash-btn" aria-label={isSub ? 'Delete subtask' : 'Delete task'} title={isSub ? 'Delete subtask' : 'Delete task'} onclick={remove}>
        <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M3 6h18"/><path d="M8 6V4a1 1 0 0 1 1-1h6a1 1 0 0 1 1 1v2"/><path d="M19 6l-1 14a2 2 0 0 1-2 2H8a2 2 0 0 1-2-2L5 6"/><path d="M10 11v6M14 11v6"/></svg>
      </button>
    </div>
  {/if}

  {#if bulkText !== null}
    <Sheet title="Add several subtasks" onclose={() => (bulkText = null)}>
      <BulkAdd listId={task.listId} parent={task.id} initial={bulkText} onclose={() => (bulkText = null)} />
    </Sheet>
  {/if}
</Sheet>
