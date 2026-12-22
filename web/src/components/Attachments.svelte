<script lang="ts">
  // The files on one task: a thumbnail (or an icon) and a name for each, tap to open, and Add file. A file added while
  // offline shows as waiting and goes up at the next sync. Only what this person may do is offered: a viewer sees the
  // files, a helper adds some and removes their own, an editor removes any.
  import { onMount } from 'svelte';
  import { app } from '../app.svelte';
  import { kindOf, sizeLabel } from '../lib/attachments';
  import type { Attachment } from '../lib/engine';
  import Icon from './Icon.svelte';

  let { taskId, canAdd, canEdit }: { taskId: string; canAdd: boolean; canEdit: boolean } = $props();
  const e = () => app.engine!;

  const enabled = $derived(!!e().attachmentLimits);
  const files = $derived.by(() => {
    app.version;
    return e().attachments(taskId);
  });
  const waiting = $derived.by(() => {
    app.version;
    return e().pendingFiles(taskId);
  });
  const room = $derived.by(() => {
    app.version;
    return e().attachRoom(taskId);
  });
  const total = $derived(files.length + waiting.length);
  const max = $derived(e().attachmentLimits?.maxPerTask ?? 0);
  const mayRemove = (a: Attachment): boolean => canEdit || (canAdd && a.addedBy === e().userId);

  // Open a task and its thumbnails, then its pictures, are fetched in the background so they are there when tapped.
  onMount(() => {
    void e().warmAttachments(taskId);
  });

  // Thumbnails are blobs from this device's cache, shown through object URLs that are let go of when they go.
  let thumbs = $state<Record<string, string>>({});
  const made = new Map<string, string>();
  $effect(() => {
    const wanted = files.filter((a) => a.hasThumb);
    for (const a of wanted) {
      if (made.has(a.sha)) continue;
      made.set(a.sha, '');
      e()
        .attachmentFile(a, true)
        .then((b) => {
          const url = URL.createObjectURL(b);
          made.set(a.sha, url);
          thumbs = { ...thumbs, [a.sha]: url };
        })
        .catch(() => made.delete(a.sha)); // offline and not cached: the icon shows, and it is tried again next time
    }
  });
  onMount(() => () => {
    for (const url of made.values()) if (url) URL.revokeObjectURL(url);
  });

  let picker = $state<HTMLInputElement>();
  let camera = $state<HTMLInputElement>();
  let busy = $state(false);
  /** A phone or tablet (a finger, not a mouse): where a camera button makes sense. */
  const touch = typeof matchMedia === 'function' && matchMedia('(pointer: coarse)').matches;
  /** Something is being dragged over the section. */
  let dragging = $state(false);

  async function addFiles(list: File[]): Promise<void> {
    if (list.length === 0 || busy) return;
    busy = true;
    try {
      for (const f of list) {
        const why = await e().attach(taskId, f);
        if (why) {
          app.say(why);
          break;
        }
      }
    } catch (err) {
      app.say(`Could not attach that: ${(err as Error).message}`);
    } finally {
      busy = false;
    }
  }
  async function chosen(ev: Event): Promise<void> {
    const input = ev.currentTarget as HTMLInputElement;
    const list = [...(input.files ?? [])];
    input.value = ''; // the same file can be chosen again
    await addFiles(list);
  }

  // A picture or file pasted anywhere in the details is attached (words pasted into a box are left alone), and a file dropped
  // on the window is too. Only while these details are open and the person may add files.
  const hasFiles = (t: DataTransfer | null): boolean => !!t && Array.from(t.types ?? []).includes('Files');
  function pasted(ev: ClipboardEvent): void {
    if (!canAdd || !hasFiles(ev.clipboardData)) return;
    const list = [...(ev.clipboardData?.files ?? [])];
    if (list.length === 0) return;
    ev.preventDefault();
    void addFiles(list);
  }
  function over(ev: DragEvent): void {
    if (!canAdd || !hasFiles(ev.dataTransfer)) return;
    ev.preventDefault();
    dragging = true;
  }
  function dropped(ev: DragEvent): void {
    dragging = false;
    if (!canAdd || !hasFiles(ev.dataTransfer)) return;
    ev.preventDefault();
    void addFiles([...(ev.dataTransfer?.files ?? [])]);
  }

  async function open(a: Attachment): Promise<void> {
    const kind = kindOf(a.mime);
    if (kind === 'image') {
      app.viewing = { attachmentId: a.id };
      return;
    }
    try {
      const blob = await e().attachmentFile(a);
      const url = URL.createObjectURL(blob);
      if (kind === 'pdf') {
        // A new tab shows it in the browser's own PDF viewer; if the browser will not, it is saved instead.
        if (window.open(url, '_blank', 'noopener') === null) save(url, a.name);
      } else save(url, a.name);
      setTimeout(() => URL.revokeObjectURL(url), 60_000);
    } catch {
      app.say('That file is not on this device yet. Connect, then open it once to keep it here.');
    }
  }
  function save(url: string, name: string): void {
    const link = document.createElement('a');
    link.href = url;
    link.download = name;
    document.body.appendChild(link);
    link.click();
    link.remove();
  }

  let renaming = $state<string | null>(null);
  function rename(ev: Event, a: Attachment): void {
    const name = (ev.currentTarget as HTMLInputElement).value;
    renaming = null;
    app.run(() => e().renameAttachment(a.id, name));
  }
  function remove(a: Attachment): void {
    const undo = e().removeAttachment(a.id);
    app.say(`Removed “${a.name}”`, () => app.run(undo));
  }
  const icon = (mime: string): string => (kindOf(mime) === 'pdf' ? '📄' : kindOf(mime) === 'image' ? '🖼' : '📎');
</script>

<svelte:window onpaste={pasted} ondragover={over} ondragleave={() => (dragging = false)} ondrop={dropped} />

{#if enabled && (total > 0 || canAdd)}
  <section class="attach-section" class:dragging aria-label="Attachments">
    <div class="section-head"><h2>Attachments{total > 0 ? ` · ${total}` : ''}</h2></div>
    <div class="field-rows">
      {#each files as a (a.id)}
        <div class="field-row attach-row">
          <button type="button" class="attach-open" aria-label={`Open ${a.name}`} onclick={() => open(a)}>
            {#if thumbs[a.sha]}
              <img class="attach-thumb" src={thumbs[a.sha]} alt="" style:transform={`rotate(${a.rotation}deg)`} />
            {:else}
              <span class="attach-icon" aria-hidden="true">{icon(a.mime)}</span>
            {/if}
          </button>
          {#if renaming === a.id}
            <!-- svelte-ignore a11y_autofocus -->
            <input class="attach-name-edit" type="text" value={a.name} maxlength="255" aria-label="File name" autofocus onchange={(ev) => rename(ev, a)} onblur={() => (renaming = null)} onkeydown={(ev) => { if (ev.key === 'Escape') { renaming = null; ev.stopPropagation(); } }} />
          {:else}
            <button type="button" class="attach-text" onclick={() => open(a)}>
              <span class="attach-name">{a.name}</span>
              <span class="dim small">{sizeLabel(a.size)} · {e().personLabel(a.addedBy)}</span>
            </button>
          {/if}
          {#if mayRemove(a)}
            <button type="button" class="icon-btn small" aria-label={`Rename ${a.name}`} title="Rename" onclick={() => (renaming = a.id)}><Icon name="rename" size={18} /></button>
            <button type="button" class="icon-btn small danger" aria-label={`Remove ${a.name}`} title="Remove" onclick={() => remove(a)}><Icon name="trash" size={18} /></button>
          {/if}
        </div>
      {/each}
      {#each waiting as p (p.id)}
        <div class="field-row attach-row waiting">
          <span class="attach-icon" aria-hidden="true">⏳</span>
          <span class="attach-text">
            <span class="attach-name">{p.name}</span>
            <span class="dim small">{sizeLabel(p.size)} · waiting to upload</span>
          </span>
          <button type="button" class="icon-btn small danger" aria-label={`Discard ${p.name}`} title="Discard" onclick={() => void e().discardPending(p.id)}><Icon name="trash" size={18} /></button>
        </div>
      {/each}
      {#if canAdd}
        <div class="field-row chips-row">
          <input bind:this={picker} class="attach-file" type="file" multiple hidden onchange={chosen} />
          <button type="button" class="chip-btn add-attachment" disabled={busy || room <= 0} onclick={() => picker?.click()}>{busy ? 'Adding…' : '+ Add file'}</button>
          {#if touch}
            <input bind:this={camera} class="attach-camera" type="file" accept="image/*" capture="environment" hidden onchange={chosen} />
            <button type="button" class="chip-btn add-photo" disabled={busy || room <= 0} onclick={() => camera?.click()}>📷 Take photo</button>
          {/if}
          {#if room <= 0}<span class="dim small">A task can have at most {max} files.</span>{/if}
        </div>
      {/if}
    </div>
  </section>
{/if}
