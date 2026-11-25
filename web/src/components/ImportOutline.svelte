<script lang="ts">
  import { app } from '../app.svelte';
  import { MAX_IMPORT, parseOutline } from '../lib/outline';
  import { MAX_TASK_DEPTH } from '../lib/schema';

  let { listId, listName, under = null, assignee, onclose }: { listId: string; listName: string; under?: { id: string; title: string } | null; assignee?: string; onclose: () => void } = $props();

  /** Levels an import can use: all of them at the top of a list, fewer when it goes under a task. */
  const levels = $derived(under ? MAX_TASK_DEPTH - app.engine!.depth(under.id) : MAX_TASK_DEPTH);

  let text = $state('');
  let fileError = $state('');
  let fileName = $state('');
  /** Most preview rows shown; the rest are counted, not drawn (a long import would fill the screen). */
  const SHOWN = 14;

  const outline = $derived(parseOutline(text, levels));
  const total = $derived(outline.taskCount + outline.subCount);

  // Rows for the preview: every task in order, with how deep it sits (so the preview is indented like the result).
  const rows = $derived.by(() => {
    const out: { title: string; done: boolean; depth: number }[] = [];
    const walk = (nodes: typeof outline.tasks, depth: number): void => {
      for (const n of nodes) {
        out.push({ title: n.title, done: n.done, depth });
        walk(n.children, depth + 1);
      }
    };
    walk(outline.tasks, 1);
    return out;
  });

  /** The text of a chosen file. Older browsers (and Safari before 14) have no File.text(), so fall back to a reader. */
  function readText(file: File): Promise<string> {
    if (typeof file.text === 'function') return file.text();
    return new Promise((resolve, reject) => {
      const reader = new FileReader();
      reader.onload = () => resolve(String(reader.result ?? ''));
      reader.onerror = () => reject(reader.error);
      reader.readAsText(file);
    });
  }

  async function choose(ev: Event): Promise<void> {
    fileError = '';
    const input = ev.currentTarget as HTMLInputElement;
    const file = input.files?.[0];
    if (!file) return;
    if (file.size > 1_000_000) {
      fileError = 'That file is too big to be a checklist (over 1 MB).';
      input.value = '';
      return;
    }
    try {
      text = await readText(file);
      fileName = file.name;
    } catch {
      fileError = 'Could not read that file. Try copying its text and pasting it here.';
    }
    input.value = ''; // so choosing the same file again still fires
  }

  function run(): void {
    if (total === 0) return;
    app.run(() => {
      const ids = app.engine!.addOutline(listId, outline.tasks, under?.id ?? null, assignee);
      onclose();
      const tasks = outline.taskCount;
      const subs = outline.subCount;
      const what = `${tasks} task${tasks === 1 ? '' : 's'}${subs > 0 ? ` and ${subs} subtask${subs === 1 ? '' : 's'}` : ''}`;
      if (ids.length < total) app.say(`Imported ${ids.length} of ${total}; the rest could not be placed.`);
      else app.say(`Imported ${what}`, () => app.run(() => app.engine!.deleteMany(ids, false)));
    });
  }
</script>

<div class="look import">
  <h2>Import {under ? `under “${under.title}”` : `into “${listName}”`}</h2>
  <p class="dim small">
    Paste a checklist or an outline, or choose a file (.md or .txt). Indent a line to nest it under the one above (up to {levels} level{levels === 1 ? '' : 's'}{under ? ' here' : ''}). <code>[x]</code> marks a task done, and
    bullets, numbers and <code>#</code> headings are understood.
  </p>
  <!-- svelte-ignore a11y_autofocus -->
  <textarea class="notes bulk" bind:value={text} rows="8" aria-label="Outline to import" placeholder={'- Garage\n- Cleanup house\n  - Bedrooms\n  - Bathrooms\n- [x] Order cake'} autofocus></textarea>
  <div class="import-file">
    <label class="btn small">
      Choose a file…
      <input type="file" accept=".md,.markdown,.txt,text/plain,text/markdown" onchange={choose} aria-label="Choose a file to import" hidden />
    </label>
    {#if fileName}<span class="dim small">Loaded {fileName}. You can still edit it above.</span>{/if}
  </div>
  {#if fileError}<p class="problem" role="alert">{fileError}</p>{/if}

  {#if total > 0}
    <p class="import-summary" role="status">
      {outline.taskCount} task{outline.taskCount === 1 ? '' : 's'}{outline.subCount > 0 ? `, ${outline.subCount} subtask${outline.subCount === 1 ? '' : 's'}` : ''}{outline.doneCount > 0 ? `, ${outline.doneCount} already done` : ''}
    </p>
    <ul class="outline-preview" aria-label="Preview">
      {#each rows.slice(0, SHOWN) as r, i (i)}
        <li class:done={r.done} style:margin-left="{(r.depth - 1) * 18}px" data-depth={r.depth}><span aria-hidden="true">{r.done ? '☑' : '☐'}</span> {r.title}</li>
      {/each}
    </ul>
    {#if rows.length > SHOWN}<p class="dim small">…and {rows.length - SHOWN} more.</p>{/if}
  {/if}

  {#if outline.skippedTitle}<p class="dim small import-note">Left out the title line “{outline.skippedTitle}”.</p>{/if}
  {#if outline.folded > 0}
    <p class="dim small import-note">
      Tasks go {levels} level{levels === 1 ? '' : 's'} deep{under ? ' from here' : ''}, so {outline.folded} deeper line{outline.folded === 1 ? ' was' : 's were'} added next to {outline.folded === 1 ? 'its' : 'their'} parent, named like “Parent › Child”.
    </p>
  {/if}
  {#if outline.shortened > 0}<p class="dim small import-note">{outline.shortened} very long title{outline.shortened === 1 ? ' was' : 's were'} cut to 500 characters.</p>{/if}
  {#if outline.dropped > 0}<p class="problem">Only the first {MAX_IMPORT} lines will be imported; {outline.dropped} more were left out.</p>{/if}

  <button class="btn primary" disabled={total === 0} onclick={run}>{total === 0 ? 'Import' : `Import ${total} item${total === 1 ? '' : 's'}`}</button>
</div>
