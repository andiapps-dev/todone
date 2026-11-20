<script lang="ts">
  import { app } from '../app.svelte';
  import { ago, describeEvent } from '../lib/activity';

  let { listId, onpick }: { listId: string; onpick?: () => void } = $props();

  const events = $derived.by(() => {
    app.version;
    return app.engine!.activity(listId);
  });
</script>

<div class="look">
  <h2>Recent activity</h2>
  {#if events.length === 0}
    <p class="dim">Nothing yet.</p>
  {:else}
    <ul class="activity">
      {#each events as ev (ev.key)}
        <li>
          <a href={`#/l/${listId}/t/${ev.taskId}`} class="act-text" onclick={() => onpick?.()}>{describeEvent(ev)}</a>
          <span class="dim small">{ago(ev.atMs, app.nowMs)}</span>
        </li>
      {/each}
    </ul>
    <p class="dim small">Shows the latest change to each part of a task, so a task checked and then unchecked appears once.</p>
  {/if}
</div>
