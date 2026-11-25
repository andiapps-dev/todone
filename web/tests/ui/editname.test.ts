// @vitest-environment jsdom
// Asked for: tapping an item should put the cursor in its name, so editing it takes one tap. On a phone, where the
// details rise over the screen; on a computer they sit beside the list and the cursor is left alone.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

vi.setConfig({ testTimeout: 20_000 });

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
  document.querySelectorAll('.keyboard-holder').forEach((el) => el.remove());
});

async function groceries() {
  ui = await boot();
  const e = ui.app.engine!;
  const list = e.createList('Groceries');
  const eggs = e.addTask(list, 'Eggs')!;
  await ui.go(`#/l/${list}`);
  return { e, list, eggs };
}
const box = () => ui.$<HTMLTextAreaElement>('.sheet .sheet-title')!;
const tap = () => ui.click(ui.$('li.task .task-main'));

describe('tapping an item', () => {
  it('opens it with the cursor at the end of its name', async () => {
    await groceries();
    await tap();
    expect(document.activeElement).toBe(box());
    expect([box().selectionStart, box().selectionEnd]).toEqual([4, 4]);
  });

  it('does the same from Today', async () => {
    const t = await groceries();
    t.e.setDue(t.eggs, ui.app.today());
    await ui.go('#/today');
    await ui.click(ui.find('a.task-main', 'Eggs'));
    expect(document.activeElement).toBe(box());
  });

  it('is what puts the cursor there: arriving by a link (a notification) does not raise the keyboard', async () => {
    const t = await groceries();
    await ui.go(`#/l/${t.list}/t/${t.eggs}`);
    expect(box()).not.toBeNull();
    expect(document.activeElement).not.toBe(box());
    await ui.click(ui.$('.sheet-close'));
    await tap(); // and a tap after that still does
    expect(document.activeElement).toBe(box());
  });

  it('keeps what was typed when the details close without the box losing focus (Back)', async () => {
    const t = await groceries();
    await tap();
    box().value = 'Eggs, large';
    await ui.go(`#/l/${t.list}`);
    expect(t.e.task(t.eggs)!.title).toBe('Eggs, large');
  });

  it('does not undo someone else\'s rename that arrived while it was open', async () => {
    const t = await groceries();
    await tap();
    t.e.setTitle(t.eggs, 'Free range eggs'); // as arriving from another device
    await ui.settle();
    await ui.go(`#/l/${t.list}`);
    expect(t.e.task(t.eggs)!.title).toBe('Free range eggs');
  });

  it('leaves the cursor alone on a wide screen, from the list and from Today', async () => {
    const t = await groceries();
    window.matchMedia = ((q: string) => ({ matches: q === '(min-width: 960px)', media: q, addEventListener() {}, removeEventListener() {} })) as unknown as typeof window.matchMedia;
    await tap();
    expect(box()).not.toBeNull();
    expect(document.activeElement).not.toBe(box());
    await ui.click(ui.$('.sheet-close'));
    t.e.setDue(t.eggs, ui.app.today());
    await ui.go('#/today');
    await ui.click(ui.find('a.task-main', 'Eggs'));
    expect(document.activeElement).not.toBe(box());
  });

  it('holds the keyboard up during the tap on a phone, and lets go once the name has the cursor', async () => {
    const seen: string[] = [];
    await groceries();
    window.matchMedia = ((q: string) => ({ matches: q === '(pointer: coarse)', media: q, addEventListener() {}, removeEventListener() {} })) as unknown as typeof window.matchMedia;
    document.addEventListener('focusin', (ev) => seen.push((ev.target as HTMLElement).className), true);
    await tap();
    expect(seen[0]).toBe('keyboard-holder');
    expect(seen.at(-1)).toBe('sheet-title');
    expect(document.querySelector('.keyboard-holder')).toBeNull();
  });
});
