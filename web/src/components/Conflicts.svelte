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

<TopBar title="Replaced edits" back="#/">
  {#snippet actions()}<SyncStatus />{/snippet}
</TopBar>
<p class="dim small">Someone else changed these at the same time as you, and their change was kept. You can keep theirs or put yours back.</p>

{#if items.length === 0}
  <p class="center dim empty">No replaced edits.</p>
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
