<script lang="ts">
  // A picture full screen: pinch, wheel or double-tap to zoom, drag to move it, turn it left or right (the turn is saved
  // on the attachment, so it is the same for everyone and next time), and arrows to the task's other pictures.
  import { onMount, untrack } from 'svelte';
  import { app } from '../app.svelte';
  import { FRESH, MAX_SCALE, fitScale, limit, toggleZoom, turned, zoomAt, type Size, type View } from '../lib/zoom';
  import { kindOf } from '../lib/attachments';
  import Icon from './Icon.svelte';

  let { id, onclose }: { id: string; onclose: () => void } = $props();
  const e = () => app.engine!;

  // svelte-ignore state_referenced_locally -- the viewer is remade (keyed) for a different picture, and the arrows move `current` itself
  let current = $state(id);
  const att = $derived.by(() => {
    app.version;
    return e().attachmentById(current);
  });
  /** The task's pictures, in order, for the arrows. */
  const pictures = $derived.by(() => {
    app.version;
    const a = e().attachmentById(current);
    return a ? e().attachments(a.taskId).filter((x) => kindOf(x.mime) === 'image') : [];
  });
  const at = $derived(pictures.findIndex((p) => p.id === current));
  const mayTurn = $derived(!!att && e().canWork(att.listId));

  let url = $state('');
  let problem = $state('');
  let nat = $state<Size>({ w: 0, h: 0 });
  let box = $state<Size>({ w: 0, h: 0 });
  let view = $state<View>(FRESH);
  let stage: HTMLElement | undefined = $state();

  const rotation = $derived(att?.rotation ?? 0);
  const fit = $derived(fitScale(nat, rotation, box));
  /** How big the picture is on screen at scale 1, turned. */
  const shown = $derived.by(() => {
    const t = turned(nat, rotation);
    return { w: t.w * fit, h: t.h * fit };
  });

  // Fetch the picture whenever the one being looked at changes; the blob URL is let go of when it is replaced.
  // It must depend on which file it is, not on the attachment object: that is a new object every time anything about it
  // changes (a turn, a rename, a sync), and fetching again then blanked the picture each time, which flashed.
  const fileId = $derived(att?.id ?? '');
  $effect(() => {
    if (!fileId) return;
    const a = untrack(() => att);
    if (!a) return;
    let live = true;
    let mine = '';
    problem = '';
    url = '';
    view = FRESH;
    e()
      .attachmentFile(a)
      .then((b) => {
        if (!live) return;
        mine = URL.createObjectURL(b);
        url = mine;
      })
      .catch(() => {
        if (live) problem = 'This picture is not on this device yet. Connect, then open it once and it stays for a day.';
      });
    return () => {
      live = false;
      if (mine) URL.revokeObjectURL(mine);
    };
  });
  // The picture went (someone removed it): nothing left to look at.
  $effect(() => {
    if (!att) onclose();
  });

  function measure(): void {
    if (stage) box = { w: stage.clientWidth, h: stage.clientHeight };
  }
  onMount(() => {
    measure();
    const watch = typeof ResizeObserver === 'function' && stage ? new ResizeObserver(measure) : null;
    if (watch && stage) watch.observe(stage);
    return () => watch?.disconnect();
  });
  const settle = (v: View): void => void (view = limit(v, shown, box));
  // Turning changes what fits: keep it in bounds.
  $effect(() => {
    rotation;
    shown;
    box;
    untrack(() => settle(view)); // reads and writes `view`: only a turn or a new size should run it, not its own change
  });

  const mid = (clientX: number, clientY: number): [number, number] => {
    const r = stage!.getBoundingClientRect();
    return [clientX - r.left - r.width / 2, clientY - r.top - r.height / 2];
  };

  // Pointers: one drags, two pinch. A double tap (or double click) zooms in and out.
  const down = new Map<number, { x: number; y: number }>();
  let pinch = 0;
  let lastTap = 0;
  function pdown(ev: PointerEvent): void {
    stage!.setPointerCapture(ev.pointerId);
    down.set(ev.pointerId, { x: ev.clientX, y: ev.clientY });
    if (down.size === 2) pinch = spread();
    if (down.size === 1) {
      const now = ev.timeStamp;
      if (now - lastTap < 300) {
        const [px, py] = mid(ev.clientX, ev.clientY);
        settle(toggleZoom(view, px, py));
        lastTap = 0;
      } else lastTap = now;
    }
  }
  const spread = (): number => {
    const [a, b] = [...down.values()];
    return Math.hypot(a.x - b.x, a.y - b.y);
  };
  function pmove(ev: PointerEvent): void {
    const was = down.get(ev.pointerId);
    if (!was) return;
    if (down.size === 1) {
      settle({ scale: view.scale, x: view.x + ev.clientX - was.x, y: view.y + ev.clientY - was.y });
      if (Math.abs(ev.clientX - was.x) + Math.abs(ev.clientY - was.y) > 3) lastTap = 0;
    }
    down.set(ev.pointerId, { x: ev.clientX, y: ev.clientY });
    if (down.size === 2 && pinch > 0) {
      const [a, b] = [...down.values()];
      const now = spread();
      const [px, py] = mid((a.x + b.x) / 2, (a.y + b.y) / 2);
      settle(zoomAt(view, now / pinch, px, py));
      pinch = now;
      lastTap = 0;
    }
  }
  function pup(ev: PointerEvent): void {
    down.delete(ev.pointerId);
    pinch = 0;
  }
  function wheel(ev: WheelEvent): void {
    ev.preventDefault();
    const [px, py] = mid(ev.clientX, ev.clientY);
    settle(zoomAt(view, Math.exp(-ev.deltaY * (ev.ctrlKey ? 0.01 : 0.002)), px, py));
  }
  const zoomBy = (f: number): void => settle(zoomAt(view, f, 0, 0));

  function turn(by: 90 | -90): void {
    if (att && mayTurn) app.run(() => e().rotateAttachment(att.id, by));
  }
  function step(by: number): void {
    const next = pictures[at + by];
    if (next) current = next.id;
  }

  let root: HTMLElement | undefined = $state();
  /** Tab stays inside the viewer: the page behind it is not reachable while it is open. */
  function trap(ev: KeyboardEvent): void {
    ev.stopPropagation(); // the details sheet underneath has a Tab trap of its own, which must not pull focus back out
    const items = [...(root?.querySelectorAll<HTMLElement>('button:not([disabled])') ?? [])];
    if (items.length === 0) return;
    const first = items[0];
    const last = items[items.length - 1];
    const here = document.activeElement;
    if (ev.shiftKey && (here === first || !root?.contains(here))) (ev.preventDefault(), last.focus());
    else if (!ev.shiftKey && (here === last || !root?.contains(here))) (ev.preventDefault(), first.focus());
  }

  function key(ev: KeyboardEvent): void {
    if (ev.key === 'Tab') return trap(ev);
    if (ev.ctrlKey || ev.metaKey || ev.altKey) return; // the browser's own shortcuts (reload, page zoom) are not ours
    if (ev.key === 'Escape') onclose();
    else if (ev.key === '+' || ev.key === '=') zoomBy(1.4);
    else if (ev.key === '-') zoomBy(1 / 1.4);
    else if (ev.key === '0') settle(FRESH);
    else if (ev.key === 'ArrowRight' && view.scale <= 1) step(1);
    else if (ev.key === 'ArrowLeft' && view.scale <= 1) step(-1);
    else if (ev.key === 'r') turn(90);
    else if (ev.key === 'R') turn(-90);
    else return;
    ev.preventDefault();
    ev.stopPropagation(); // the details sheet underneath must not see this Escape
  }
  let closeBtn: HTMLButtonElement | undefined = $state();
  onMount(() => {
    const opener = document.activeElement as HTMLElement | null;
    closeBtn?.focus();
    return () => opener?.isConnected && opener.focus({ preventScroll: true });
  });
</script>

<svelte:window onkeydowncapture={key} onresize={measure} />

<div bind:this={root} class="viewer" role="dialog" aria-modal="true" aria-label={att ? `Picture: ${att.name}` : 'Picture'}>
  <div class="viewer-bar">
    <button bind:this={closeBtn} type="button" class="viewer-btn" aria-label="Close the picture" onclick={onclose}><Icon name="x" size={22} /></button>
    <span class="viewer-name">{att?.name ?? ''}{pictures.length > 1 ? ` · picture ${at + 1} of ${pictures.length}` : ''}</span>
    {#if mayTurn}
      <button type="button" class="viewer-btn" aria-label="Turn left" title="Turn left (Shift R)" onclick={() => turn(-90)}>⟲</button>
      <button type="button" class="viewer-btn" aria-label="Turn right" title="Turn right (R)" onclick={() => turn(90)}>⟳</button>
    {/if}
    <button type="button" class="viewer-btn" aria-label="Zoom in" onclick={() => zoomBy(1.4)} disabled={view.scale >= MAX_SCALE}>+</button>
    <button type="button" class="viewer-btn" aria-label="Zoom out" onclick={() => zoomBy(1 / 1.4)} disabled={view.scale <= 1}>−</button>
  </div>
  <div bind:this={stage} class="viewer-stage" role="presentation" onpointerdown={pdown} onpointermove={pmove} onpointerup={pup} onpointercancel={pup} onwheel={wheel} >
    {#if url}
      <img
        src={url}
        alt={att?.name ?? ''}
        draggable="false"
        onload={(ev) => { const img = ev.currentTarget as HTMLImageElement; nat = { w: img.naturalWidth, h: img.naturalHeight }; settle(view); }}
        style:width={nat.w ? `${nat.w}px` : undefined}
        style:height={nat.h ? `${nat.h}px` : undefined}
        style:transform={`translate(-50%, -50%) translate(${view.x}px, ${view.y}px) scale(${fit * view.scale}) rotate(${rotation}deg)`}
      />
    {:else if problem}
      <p class="viewer-note" role="alert">{problem}</p>
    {:else}
      <p class="viewer-note">Loading…</p>
    {/if}
  </div>
  {#if pictures.length > 1 && view.scale <= 1}
    <button type="button" class="viewer-arrow prev" aria-label="Previous picture" disabled={at <= 0} onclick={() => step(-1)}>‹</button>
    <button type="button" class="viewer-arrow next" aria-label="Next picture" disabled={at >= pictures.length - 1} onclick={() => step(1)}>›</button>
  {/if}
</div>
