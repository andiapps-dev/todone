// @vitest-environment jsdom
// Files on a task, as a person sees them: the section in the details, the 📎 on the row, and the picture viewer. The real
// screens and engine run against a stand-in server (see harness.ts); what the server does with a file is tested against
// the real one in tests/attachments.test.ts and e2e/attachments.go.
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

vi.setConfig({ testTimeout: 30_000 });

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

// A new person for every test: what a device keeps is in a database named for the person, and tests in a file share them.
let who = 0;
let ME = { id: '', username: 'sam', displayName: 'Sam' };
const OLGA = 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa';
const LIST = '11111111-1111-4111-8111-1111111111aa';
const TASK = '22222222-2222-4222-8222-2222222222a1';
const stamp = '0000000000001-0000-srv';
/** Ids are UUIDs: a short name for a file is turned into one. */
const uid = (n: string) => `00000000-0000-4000-8000-${[...n].map((c) => c.charCodeAt(0).toString(16)).join('').padStart(12, '0').slice(-12)}`;

type Role = 'owner' | 'editor' | 'helper' | 'viewer';
interface File_ {
  id: string;
  name: string;
  mime?: string;
  by?: string;
  thumb?: boolean;
  rotation?: number;
  at?: string;
}

const links = { url: [] as string[], opened: [] as string[], saved: [] as string[] };
beforeEach(() => {
  links.url = [];
  links.opened = [];
  links.saved = [];
  URL.createObjectURL = vi.fn((b: Blob) => {
    links.url.push(`blob:${b.size}`);
    return `blob:${links.url.length}`;
  });
  URL.revokeObjectURL = vi.fn();
  vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (this: HTMLAnchorElement) {
    links.saved.push(this.download);
  });
  vi.spyOn(window, 'open').mockImplementation((u) => {
    links.opened.push(String(u));
    return {} as Window;
  });
});

/** Boot as somebody with this role on Olga's list, with a task that already has these files (all added by `by`). */
async function asRole(role: Role, files: File_[] = [], limits = { maxBytes: 5 * 1048576, maxPerTask: 3 }, on = true) {
  ME = { id: `cccccccc-cccc-4ccc-8ccc-${String(++who).padStart(12, '0')}`, username: 'sam', displayName: 'Sam' };
  ui = await boot({
    user: ME,
    setup: (s) => {
      s.on('/api/me', () => ({ json: { ...ME, ...(on ? { attachments: limits } : {}) } }));
    },
  });
  const person = (userId: string, username: string, displayName: string, r: string) => ({ userId, username, displayName, role: r });
  const owner = role === 'owner' ? person(ME.id, 'sam', 'Sam', 'owner') : person(OLGA, 'olga', 'Olga', 'owner');
  const members = role === 'owner' ? [] : [person(ME.id, 'sam', 'Sam', role)];
  const field = (v: unknown, by?: string) => ({ value: v, stamp, ...(by ? { by } : {}) });
  ui.server.on('/api/sync/pull', () => ({
    json: {
      lists: [{ id: LIST, owner, role, version: 1, members }],
      entities: [
        { type: 'list', id: LIST, listId: LIST, fields: { name: field('Trip') }, rev: 1 },
        { type: 'task', id: TASK, listId: LIST, rev: 2, fields: { list_id: field(LIST), parent_id: field(null), title: field('Book flights'), position: field('V') } },
        ...files.map((f, i) => ({
          type: 'attachment',
          id: uid(f.id),
          listId: LIST,
          rev: 3,
          fields: {
            list_id: field(LIST),
            task_id: field(TASK),
            sha256: field(String(i).repeat(64), f.by === 'me' ? ME.id : (f.by ?? OLGA)),
            size: field(2048),
            mime: field(f.mime ?? 'text/plain'),
            added_at: field(f.at ?? `2026-12-22T10:00:0${i}.000Z`),
            name: field(f.name),
            ...(f.thumb ? { has_thumb: field(true) } : {}),
            ...(f.rotation ? { rotation: field(f.rotation) } : {}),
          },
        })),
      ],
      removed: [],
    },
  }));
  await ui.app.engine!.sync();
  await ui.go(`#/l/${LIST}`);
  return ui.app.engine!;
}
const openDetails = async () => ui.openDetails(ui.$('li.task'));
const names = () => ui.$$('.attach-row .attach-name').map((n) => n.textContent);
const toast = () => ui.$('.toast')?.textContent?.replace(/\s+/g, ' ').trim() ?? '';
const puts = () => ui.server.calls.filter((c) => c.method === 'PUT' && c.path.includes('/blobs/'));

/** Choose files the way the file picker does: the input's list is set, then it says it changed. */
async function choose(...files: File[]) {
  const input = ui.$<HTMLInputElement>('input.attach-file')!;
  Object.defineProperty(input, 'files', { value: files, configurable: true });
  input.dispatchEvent(new Event('change', { bubbles: true }));
  await ui.settle();
  await new Promise((r) => setTimeout(r, 30)); // reading the file and hashing it
  await ui.settle();
}
const text = (name: string, body = 'hello') => new File([body], name, { type: 'text/plain' });

describe('the Attachments section of a task', () => {
  it('lists the files with their size and who added them, and nothing offers to add where the server keeps none', async () => {
    await asRole('editor', [{ id: 'f1', name: 'Itinerary.pdf', mime: 'application/pdf' }]);
    await openDetails();
    expect(names()).toEqual(['Itinerary.pdf']);
    expect(ui.$('.attach-section h2')!.textContent).toBe('Attachments · 1');
    expect(ui.$('.attach-row')!.textContent).toContain('2 KB · Olga');
    ui.close();
    await asRole('editor', [{ id: 'f1', name: 'Itinerary.pdf' }], undefined, false);
    await openDetails();
    expect(ui.$('.attach-section')).toBeNull();
  });

  it('has no section for a viewer when there is nothing to see, and no way to add, rename or remove when there is', async () => {
    await asRole('viewer');
    await openDetails();
    expect(ui.$('.attach-section')).toBeNull();
    ui.close();
    await asRole('viewer', [{ id: 'f1', name: 'Map.png' }]);
    await openDetails();
    expect(names()).toEqual(['Map.png']);
    expect(ui.$('.add-attachment')).toBeNull();
    expect(ui.$('button[aria-label="Remove Map.png"]')).toBeNull();
    expect(ui.$('button[aria-label="Rename Map.png"]')).toBeNull();
  });

  it("lets a helper add files and remove only their own", async () => {
    await asRole('helper', [{ id: 'f1', name: 'Olgas.txt' }, { id: 'f2', name: 'Mine.txt', by: 'me' }]);
    await openDetails();
    expect(ui.$('.add-attachment')).not.toBeNull();
    expect(ui.$('button[aria-label="Remove Olgas.txt"]')).toBeNull();
    expect(ui.$('button[aria-label="Remove Mine.txt"]')).not.toBeNull();
  });

  it('adds a file, which goes up and shows on the row as 📎 1', async () => {
    const e = await asRole('owner');
    await openDetails();
    await choose(text('notes.txt'));
    await e.sync();
    await ui.settle();
    expect(names()).toEqual(['notes.txt']);
    expect(ui.$('.attach-row.waiting')).toBeNull(); // it went up
    expect(puts().length).toBeGreaterThanOrEqual(1);
    expect(e.attachments(TASK)).toHaveLength(1);
    await ui.click(ui.$('.sheet-close'));
    expect(ui.$('li.task .chips')!.textContent).toContain('📎 1');
  });

  it('keeps a file that could not go up yet, says so, and lets it be discarded', async () => {
    await asRole('owner');
    await openDetails();
    const fetched = globalThis.fetch;
    vi.stubGlobal('fetch', vi.fn(async (u: string, init?: RequestInit) => {
      if (init?.method === 'PUT') throw new TypeError('offline');
      return fetched(u, init);
    }));
    await choose(text('later.txt'));
    expect(ui.$('.attach-row.waiting')!.textContent).toContain('waiting to upload');
    expect(ui.$('.attach-section h2')!.textContent).toBe('Attachments · 1');
    await ui.click(ui.$('button[aria-label="Discard later.txt"]'));
    expect(ui.$('.attach-row')).toBeNull();
  });

  it('refuses a file that is too big, and a task that already has as many as it may', async () => {
    await asRole('owner', [], { maxBytes: 1048576, maxPerTask: 1 });
    await openDetails();
    await choose(new File([new Uint8Array(1048577)], 'huge.bin'));
    expect(toast()).toContain('That file is too big (the most is 1 MB).');
    await choose(text('one.txt'));
    expect(names()).toEqual(['one.txt']);
    expect(ui.$<HTMLButtonElement>('.add-attachment')!.disabled).toBe(true);
    expect(ui.$('.attach-section')!.textContent).toContain('A task can have at most 1 files.');
  });

  it('says what went wrong when a file cannot be prepared', async () => {
    const e = await asRole('owner');
    await openDetails();
    vi.spyOn(e, 'attach').mockRejectedValue(new Error('disk full'));
    await choose(text('x.txt'));
    expect(toast()).toBe('Could not attach that: disk full');
  });

  it('removes a file with an Undo, and renames one', async () => {
    await asRole('editor', [{ id: 'f1', name: 'Old name.txt' }]);
    await openDetails();
    await ui.click(ui.$('button[aria-label="Rename Old name.txt"]'));
    const box = ui.$<HTMLInputElement>('.attach-name-edit')!;
    expect(box.value).toBe('Old name.txt');
    await ui.type(box, 'New name.txt', 'change');
    expect(names()).toEqual(['New name.txt']);
    await ui.click(ui.$('button[aria-label="Rename New name.txt"]'));
    await ui.key(ui.$('.attach-name-edit'), 'Escape');
    expect(ui.$('.attach-name-edit')).toBeNull();
    expect(ui.$('.sheet')).not.toBeNull(); // Escape in the name box only leaves the box, not the details
    await ui.click(ui.$('button[aria-label="Remove New name.txt"]'));
    expect(ui.$('.attach-row')).toBeNull();
    expect(toast()).toContain('Removed “New name.txt”');
    await ui.click(ui.$('.toast button'));
    expect(names()).toEqual(['New name.txt']);
  });

  it('opens a file that is not a picture by saving it, and a PDF in a new tab', async () => {
    await asRole('editor', [{ id: 'f1', name: 'packing.txt' }, { id: 'f2', name: 'plan.pdf', mime: 'application/pdf' }]);
    await openDetails();
    await ui.click(ui.$('button[aria-label="Open packing.txt"]'));
    expect(links.saved).toEqual(['packing.txt']);
    await ui.click(ui.find('.attach-text', 'plan.pdf'));
    expect(links.opened).toHaveLength(1);
    // A browser that will not open a tab for it gets it saved instead.
    vi.mocked(window.open).mockImplementation(() => null);
    await ui.click(ui.find('.attach-text', 'plan.pdf'));
    expect(links.saved).toEqual(['packing.txt', 'plan.pdf']);
  });

  it('says so when a file is not on this device and cannot be fetched', async () => {
    await asRole('editor', [{ id: 'f1', name: 'packing.txt' }]);
    await openDetails();
    ui.server.on(`/api/lists/${LIST}/attachments/${uid('f1')}`, () => ({ status: 404, json: { error: 'gone' } }));
    await ui.click(ui.$('button[aria-label="Open packing.txt"]'));
    expect(toast()).toContain('not on this device yet');
    expect(links.saved).toEqual([]);
  });

  it('shows a thumbnail, turned the way the picture is turned, and an icon when there is none yet', async () => {
    await asRole('editor', [{ id: 'f1', name: 'a.png', mime: 'image/png', thumb: true, rotation: 90 }, { id: 'f2', name: 'b.png', mime: 'image/png', thumb: true }, { id: 'f3', name: 'c.bin', mime: 'application/zip' }]);
    ui.server.on(`/api/lists/${LIST}/attachments/${uid('f2')}/thumb`, () => ({ status: 503, json: {} })); // offline for this one
    await openDetails();
    await new Promise((r) => setTimeout(r, 30));
    await ui.settle();
    const imgs = ui.$$<HTMLImageElement>('.attach-thumb');
    expect(imgs).toHaveLength(1);
    expect(imgs[0].style.transform).toBe('rotate(90deg)');
    expect(ui.$$('.attach-icon').map((i) => i.textContent)).toEqual(['🖼', '📎']);
  });
});

/** An event carrying files, the way the browser's paste and drop do. */
function carrying(type: string, files: File[], prop: 'clipboardData' | 'dataTransfer') {
  const ev = new Event(type, { bubbles: true, cancelable: true });
  Object.defineProperty(ev, prop, { value: { types: files.length ? ['Files'] : ['text/plain'], files } });
  return ev;
}

describe('other ways to add a file', () => {
  it('attaches a picture pasted into the details, but leaves pasted words alone', async () => {
    await asRole('owner');
    await openDetails();
    const pasted = carrying('paste', [text('pasted.txt')], 'clipboardData');
    window.dispatchEvent(pasted);
    await new Promise((r) => setTimeout(r, 60));
    await ui.settle();
    expect(names()).toEqual(['pasted.txt']);
    expect(pasted.defaultPrevented).toBe(true);
    const words = carrying('paste', [], 'clipboardData');
    window.dispatchEvent(words);
    expect(words.defaultPrevented).toBe(false);
    const empty = carrying('paste', [], 'clipboardData');
    (empty as unknown as { clipboardData: { types: string[] } }).clipboardData.types = ['Files']; // said files, held none
    window.dispatchEvent(empty);
    expect(empty.defaultPrevented).toBe(false);
  });

  it('attaches a file dropped on the page, shows where it will land while it is over, and ignores anything else dragged', async () => {
    await asRole('owner');
    await openDetails();
    const over = carrying('dragover', [text('dropped.txt')], 'dataTransfer');
    window.dispatchEvent(over);
    await ui.settle();
    expect(over.defaultPrevented).toBe(true);
    expect(ui.$('.attach-section.dragging')).not.toBeNull();
    window.dispatchEvent(new Event('dragleave'));
    await ui.settle();
    expect(ui.$('.attach-section.dragging')).toBeNull();
    const elsewhere = carrying('dragover', [], 'dataTransfer'); // a piece of text, not a file
    window.dispatchEvent(elsewhere);
    expect(elsewhere.defaultPrevented).toBe(false);
    window.dispatchEvent(carrying('drop', [text('dropped.txt')], 'dataTransfer'));
    await new Promise((r) => setTimeout(r, 60));
    await ui.settle();
    expect(names()).toEqual(['dropped.txt']);
    window.dispatchEvent(carrying('drop', [], 'dataTransfer')); // nothing to take
  });

  it('does not take pasted or dropped files for a viewer', async () => {
    await asRole('viewer', [{ id: 'f1', name: 'Map.png' }]);
    await openDetails();
    const pasted = carrying('paste', [text('x.txt')], 'clipboardData');
    window.dispatchEvent(pasted);
    const dragged = carrying('dragover', [text('x.txt')], 'dataTransfer');
    window.dispatchEvent(dragged);
    window.dispatchEvent(carrying('drop', [text('x.txt')], 'dataTransfer'));
    await ui.settle();
    expect(pasted.defaultPrevented || dragged.defaultPrevented).toBe(false);
    expect(names()).toEqual(['Map.png']);
  });

  it('offers a camera button on a phone, and not on a computer', async () => {
    await asRole('owner');
    await openDetails();
    expect(ui.$('.add-photo')).toBeNull();
    ui.close();
    await asRole('owner');
    const was = window.matchMedia; // (boot gave it one that says no to everything; the sheet asks when it opens)
    window.matchMedia = ((q: string) => ({ matches: q.includes('coarse'), media: q, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {}, onchange: null, dispatchEvent: () => false })) as unknown as typeof window.matchMedia;
    try {
      await openDetails();
      expect(ui.$('.add-photo')).not.toBeNull();
      const input = ui.$<HTMLInputElement>('input.attach-camera')!;
      expect(input.accept).toBe('image/*');
      expect(input.getAttribute('capture')).toBe('environment');
      const click = vi.spyOn(input, 'click');
      await ui.click(ui.$('.add-photo'));
      expect(click).toHaveBeenCalled();
      Object.defineProperty(input, 'files', { value: [text('photo.txt')], configurable: true });
      input.dispatchEvent(new Event('change', { bubbles: true }));
      await new Promise((r) => setTimeout(r, 60));
      await ui.settle();
      expect(names()).toEqual(['photo.txt']);
    } finally {
      window.matchMedia = was;
    }
  });
});

/** Open the viewer on the first picture. */
async function viewer(files: File_[], role: Role = 'editor') {
  const e = await asRole(role, files);
  await openDetails();
  await ui.click(ui.$('.attach-open'));
  await new Promise((r) => setTimeout(r, 30));
  await ui.settle();
  const picture = ui.$<HTMLImageElement>('.viewer-stage img')!;
  Object.defineProperty(picture, 'naturalWidth', { value: 800 });
  Object.defineProperty(picture, 'naturalHeight', { value: 400 });
  // jsdom has no layout: give the stage a size so the picture can be fitted to it.
  const stage = ui.$('.viewer-stage')!;
  Object.defineProperty(stage, 'clientWidth', { value: 400, configurable: true });
  Object.defineProperty(stage, 'clientHeight', { value: 600, configurable: true });
  stage.getBoundingClientRect = () => ({ left: 0, top: 0, width: 400, height: 600, right: 400, bottom: 600, x: 0, y: 0, toJSON: () => ({}) });
  stage.setPointerCapture = () => {};
  window.dispatchEvent(new Event('resize'));
  picture.dispatchEvent(new Event('load'));
  await ui.settle();
  return { e, stage, picture: () => ui.$<HTMLImageElement>('.viewer-stage img')! };
}
const transform = () => ui.$<HTMLImageElement>('.viewer-stage img')!.style.transform;
const pointer = (type: string, id: number, x: number, y: number) => {
  const ev = new MouseEvent(type, { clientX: x, clientY: y, bubbles: true, cancelable: true });
  Object.defineProperty(ev, 'pointerId', { value: id });
  return ev;
};
const PICS: File_[] = [{ id: 'p1', name: 'one.png', mime: 'image/png' }, { id: 'p2', name: 'two.png', mime: 'image/png' }];

describe('the picture viewer', () => {
  it('opens a picture full screen, fitted to the screen, and closes with the button or Escape', async () => {
    await viewer(PICS);
    expect(ui.$('.viewer')!.getAttribute('aria-label')).toBe('Picture: one.png');
    expect(ui.$('.viewer-name')!.textContent).toBe('one.png · picture 1 of 2');
    expect(transform()).toContain('scale(0.5)'); // 800 wide into 400
    await ui.click(ui.$('button[aria-label="Close the picture"]'));
    expect(ui.$('.viewer')).toBeNull();
    await ui.click(ui.$('.attach-open'));
    expect(ui.$('.viewer')).not.toBeNull();
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
    await ui.settle();
    expect(ui.$('.viewer')).toBeNull();
  });

  it('says so when the picture is not on this device and cannot be fetched', async () => {
    await asRole('editor', [{ id: 'p1', name: 'one.png', mime: 'image/png' }]);
    ui.server.on(`/api/lists/${LIST}/attachments/${uid('p1')}`, () => ({ status: 404, json: {} })); // before the task opens, which fetches pictures ahead
    await openDetails();
    await ui.click(ui.$('.attach-open'));
    await new Promise((r) => setTimeout(r, 30));
    await ui.settle();
    expect(ui.$('.viewer-note')!.textContent).toContain('not on this device yet');
  });

  it('zooms with the wheel, the buttons and the keys, never past the ends, and puts it back', async () => {
    const { stage } = await viewer(PICS);
    const fit = transform();
    stage.dispatchEvent(new WheelEvent('wheel', { deltaY: -500, clientX: 200, clientY: 300, bubbles: true, cancelable: true }));
    await ui.settle();
    expect(transform()).not.toBe(fit);
    await ui.key(stage, '0');
    window.dispatchEvent(new KeyboardEvent('keydown', { key: '0', bubbles: true }));
    await ui.settle();
    expect(transform()).toBe(fit);
    await ui.click(ui.$('button[aria-label="Zoom in"]'));
    expect(transform()).not.toBe(fit);
    window.dispatchEvent(new KeyboardEvent('keydown', { key: '-', bubbles: true }));
    await ui.settle();
    expect(transform()).toBe(fit);
    expect(ui.$<HTMLButtonElement>('button[aria-label="Zoom out"]')!.disabled).toBe(true);
    window.dispatchEvent(new KeyboardEvent('keydown', { key: '+', bubbles: true }));
    window.dispatchEvent(new KeyboardEvent('keydown', { key: '=', bubbles: true }));
    await ui.settle();
    expect(transform()).not.toBe(fit);
    for (let i = 0; i < 20; i++) window.dispatchEvent(new KeyboardEvent('keydown', { key: '+', bubbles: true }));
    await ui.settle();
    expect(ui.$<HTMLButtonElement>('button[aria-label="Zoom in"]')!.disabled).toBe(true);
  });

  it('zooms with a double tap or double click, and drags a zoomed picture', async () => {
    const { stage } = await viewer(PICS);
    const fit = transform();
    // A mouse double-click is two presses and then a dblclick event: it must zoom once, not twice (which would cancel out).
    const doubleClick = () => {
      for (let i = 0; i < 2; i++) {
        stage.dispatchEvent(pointer('pointerdown', 1, 100, 100));
        stage.dispatchEvent(pointer('pointerup', 1, 100, 100));
      }
      stage.dispatchEvent(new MouseEvent('dblclick', { clientX: 100, clientY: 100, bubbles: true }));
    };
    doubleClick();
    await ui.settle();
    const zoomed = transform();
    expect(zoomed).not.toBe(fit);
    doubleClick();
    await ui.settle();
    expect(transform()).toBe(fit);
    // Two quick touches in one place zoom as well.
    stage.dispatchEvent(pointer('pointerdown', 1, 50, 50));
    stage.dispatchEvent(pointer('pointerup', 1, 50, 50));
    stage.dispatchEvent(pointer('pointerdown', 1, 50, 50));
    stage.dispatchEvent(pointer('pointerup', 1, 50, 50));
    await ui.settle();
    expect(transform()).not.toBe(fit);
    const before = transform();
    stage.dispatchEvent(pointer('pointerdown', 1, 200, 300));
    stage.dispatchEvent(pointer('pointermove', 1, 150, 280));
    stage.dispatchEvent(pointer('pointerup', 1, 150, 280));
    await ui.settle();
    expect(transform()).not.toBe(before); // it moved
    // A move from a finger that is not down does nothing.
    stage.dispatchEvent(pointer('pointermove', 9, 10, 10));
  });

  it('pinches with two fingers', async () => {
    const { stage } = await viewer(PICS);
    const fit = transform();
    stage.dispatchEvent(pointer('pointerdown', 1, 150, 300));
    stage.dispatchEvent(pointer('pointerdown', 2, 250, 300));
    stage.dispatchEvent(pointer('pointermove', 2, 350, 300)); // twice as far apart
    await ui.settle();
    expect(transform()).not.toBe(fit);
    stage.dispatchEvent(pointer('pointerup', 1, 150, 300));
    stage.dispatchEvent(pointer('pointerup', 2, 350, 300));
  });

  it('turns the picture, saves the turn for everyone, and a viewer cannot turn it', async () => {
    const { e } = await viewer(PICS);
    const loaded = links.url.length;
    const img = ui.$('.viewer-stage img');
    await ui.click(ui.$('button[aria-label="Turn right"]'));
    expect(e.attachmentById(uid('p1'))!.rotation).toBe(90);
    // turning must not fetch the picture again: that blanked it ("Loading…") and flashed on every turn
    expect(links.url.length).toBe(loaded);
    expect(ui.$('.viewer-stage img')).toBe(img);
    expect(ui.$('.viewer-note')).toBeNull();
    expect(transform()).toContain('rotate(90deg)');
    await ui.click(ui.$('button[aria-label="Turn left"]'));
    expect(e.attachmentById(uid('p1'))!.rotation).toBe(0);
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'r', bubbles: true }));
    await ui.settle();
    expect(e.attachmentById(uid('p1'))!.rotation).toBe(90);
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'R', bubbles: true }));
    await ui.settle();
    expect(e.attachmentById(uid('p1'))!.rotation).toBe(0);
    ui.close();
    await viewer(PICS, 'viewer');
    expect(ui.$('button[aria-label="Turn right"]')).toBeNull();
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'r', bubbles: true }));
    await ui.settle();
    expect(ui.app.engine!.attachmentById(uid('p1'))!.rotation).toBe(0);
  });

  it('keeps Tab inside the viewer, wrapping from the last button to the first and back', async () => {
    await viewer(PICS);
    await ui.settle();
    const buttons = [...ui.$$<HTMLButtonElement>('.viewer button:not([disabled])')];
    const tab = (shiftKey = false) => window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Tab', shiftKey, bubbles: true, cancelable: true }));
    buttons.at(-1)!.focus();
    tab();
    expect(document.activeElement).toBe(buttons[0]);
    tab(true);
    expect(document.activeElement).toBe(buttons.at(-1));
    buttons[1].focus();
    tab(); // in the middle the browser moves on by itself
    expect(document.activeElement).toBe(buttons[1]);
    (document.activeElement as HTMLElement).blur();
    tab(); // focus outside the viewer is brought back in
    expect(buttons).toContain(document.activeElement);
  });

  it('leaves the browser\'s own Ctrl and Cmd shortcuts alone', async () => {
    const { e } = await viewer(PICS);
    const fit = transform();
    for (const mods of [{ ctrlKey: true }, { metaKey: true }, { altKey: true }]) {
      for (const key of ['r', '+', '-', '0']) {
        const ev = new KeyboardEvent('keydown', { key, bubbles: true, cancelable: true, ...mods });
        window.dispatchEvent(ev);
        expect(ev.defaultPrevented).toBe(false);
      }
    }
    await ui.settle();
    expect(e.attachmentById(uid('p1'))!.rotation).toBe(0);
    expect(transform()).toBe(fit);
  });

  it('moves between the task\'s pictures with the arrows and the keys, and not past the ends', async () => {
    await viewer([...PICS, { id: 'doc', name: 'notes.txt' }]);
    expect(ui.$<HTMLButtonElement>('button[aria-label="Previous picture"]')!.disabled).toBe(true);
    await ui.click(ui.$('button[aria-label="Next picture"]'));
    expect(ui.$('.viewer-name')!.textContent).toBe('two.png · picture 2 of 2'); // the text file is not a picture
    expect(ui.$<HTMLButtonElement>('button[aria-label="Next picture"]')!.disabled).toBe(true);
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowLeft', bubbles: true }));
    await ui.settle();
    expect(ui.$('.viewer-name')!.textContent).toBe('one.png · picture 1 of 2');
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowRight', bubbles: true }));
    await ui.settle();
    expect(ui.$('.viewer-name')!.textContent).toBe('two.png · picture 2 of 2');
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowRight', bubbles: true })); // nothing after it
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'x', bubbles: true })); // a key it does not use goes on
    await ui.settle();
    expect(ui.$('.viewer-name')!.textContent).toBe('two.png · picture 2 of 2');
  });

  it('shows no arrows for one picture, and closes itself when someone removes the picture', async () => {
    const { e } = await viewer([PICS[0]]);
    expect(ui.$('.viewer-arrow')).toBeNull();
    e.removeAttachment(uid('p1'));
    ui.app.version++;
    await ui.settle();
    expect(ui.$('.viewer')).toBeNull();
  });
});
