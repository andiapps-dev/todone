<script lang="ts">
  import SyncStatus from './SyncStatus.svelte';
  import TopBar from './TopBar.svelte';
  import { app } from '../app.svelte';
  import { NetworkError, type ConflictItem } from '../lib/api';
  import { describeField, describeValue } from '../lib/conflicts';

  const items = $derived.by(() => {
    app.version;
    const e = app.engine!;
    return app.conflicts.map((c) => ({
      c,
      what: c.entityType === 'list' ? 'list' : 'task',
      label: e.entityLabel(c.entityType, c.entityId),
      field: describeField(c.field),
      mine: describeValue(c.field, c.yourValue),
      theirs: describeValue(c.field, c.keptValue),
    }));
  });

  /** Changes that never reached the server. */
  const unsaved = $derived.by(() => {
    app.version;
    return [...app.engine!.unsaved()].reverse(); // newest first
  });

  async function copy(text: string[]): Promise<void> {
    try {
      await navigator.clipboard.writeText(text.join('\n'));
      app.say('Copied.');
    } catch {
      app.say('Could not copy. Select the text and copy it yourself.');
    }
  }

  let busy = $state(false);

  async function dismiss(c: ConflictItem): Promise<boolean> {
    try {
      await app.api.dismissConflict(c.id);
      app.conflicts = app.conflicts.filter((x) => x.id !== c.id);
      return true;
    } catch (e) {
      app.say(e instanceof NetworkError ? 'Connect to the internet to finish this.' : (e as Error).message);
      return false;
    }
  }

  async function keepTheirs(c: ConflictItem): Promise<void> {
    busy = true;
    await dismiss(c);
    busy = false;
  }

  async function useMine(c: ConflictItem): Promise<void> {
    busy = true;
    let ok = true;
    app.run(() => {
      try {
        app.engine!.overwrite(c.entityType, c.entityId, c.field, JSON.parse(c.yourValue));
      } catch (e) {
        ok = false;
        throw e;
      }
    });
    if (ok && (await dismiss(c))) app.say('Your version is back.');
    busy = false;
  }
</script>

<TopBar title={unsaved.length > 0 ? 'Not saved or replaced' : 'Replaced edits'} back="#/">
  {#snippet actions()}<SyncStatus />{/snippet}
</TopBar>
{#if unsaved.length > 0}
  <h2 class="connect-h">Couldn’t be saved</h2>
  <p class="dim small">These changes of yours were not saved and nobody else has them. Copy anything you want to keep.</p>
  <ul class="conflicts unsaved">
    {#each unsaved as u (u.id)}
      <li class="card">
        <p class="what">{u.what}{u.list ? ` in “${u.list}”` : ''}</p>
        <p class="dim small">{u.why}</p>
        {#each u.text as t (t)}<p class="typed">{t}</p>{/each}
        <div class="actions">
          {#if u.text.length > 0}<button class="btn" onclick={() => copy(u.text)}>Copy text</button>{/if}
          <button class="btn primary" onclick={() => app.engine!.dismissUnsaved([u.id])}>Dismiss</button>
        </div>
      </li>
    {/each}
  </ul>
  {#if unsaved.length > 1}
    <p class="center"><button class="btn small" onclick={() => app.engine!.dismissUnsaved(unsaved.map((u) => u.id))}>Dismiss all</button></p>
  {/if}
  {#if items.length > 0}<h2 class="connect-h">Replaced by someone else</h2>{/if}
{/if}
{#if items.length > 0 || unsaved.length === 0}
  <p class="dim small">Someone else changed these at the same time as you, and their change was kept. You can keep theirs or put yours back.</p>
{/if}

{#if items.length === 0}
  {#if unsaved.length === 0}<p class="center dim empty">No replaced edits.</p>{/if}
{:else}
  <ul class="conflicts">
    {#each items as it (it.c.id)}
      <li class="card">
        <p class="what">
          The {it.field} of {it.what} <b>{it.label ? `“${it.label}”` : '(no longer available)'}</b>
        </p>
        <dl>
          <dt>Yours</dt>
          <dd class="mine">{it.mine}</dd>
          <dt>Kept</dt>
          <dd class="theirs">{it.theirs}</dd>
        </dl>
        <div class="actions">
          <button class="btn" disabled={busy} onclick={() => keepTheirs(it.c)}>Keep theirs</button>
          <button class="btn primary" disabled={busy || !it.label} onclick={() => useMine(it.c)}>Use mine</button>
        </div>
      </li>
    {/each}
  </ul>
{/if}
