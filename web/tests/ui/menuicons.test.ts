// @vitest-environment jsdom
// The list's ⋯ menu: every action has an icon, and an action has the same one here as in a task's quick actions.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
});

async function plan() {
  ui = await boot();
  const e = ui.app.engine!;
  const list = e.createList('Plans');
  const task = e.addTask(list, 'Trip')!;
  const a = e.addTask(list, 'a', { parent: task })!;
  e.addTask(list, 'b', { parent: task });
  e.complete(a, true, '2026-12-01');
  const done = e.addTask(list, 'finished')!;
  e.complete(done, true, '2026-12-01');
  e.addTask(list, 'other');
  return { e, list, task };
}
const openAt = async (hash: string) => {
  await ui.go('#/');
  await ui.go(hash);
  await ui.click(ui.$('button[aria-label="List options"]'));
};
/** Every menu item that is an action, on every page (the sort choices carry a tick instead). */
const items = () => {
  const out: HTMLElement[] = [];
  ui.eachMenuItem((b) => void (b.getAttribute('role') === 'menuitem' && out.push(b)));
  return out;
};
const menuDrawings = () => Object.fromEntries(items().map((b) => [b.textContent!.trim(), drawing(b)]));
const drawing = (el: Element) => el.querySelector('svg.icon path')?.getAttribute('d');
const named = (root: string) => Object.fromEntries(ui.$$(root).map((b) => [b.textContent!.trim(), drawing(b)]));

describe('icons in the list menu', () => {
  it('are on every action, in a list and inside a task', async () => {
    const t = await plan();
    for (const hash of [`#/l/${t.list}`, `#/l/${t.list}/z/${t.task}`]) {
      await openAt(hash);
      expect(items().length).toBeGreaterThan(8);
      expect(items().filter((b) => !drawing(b)).map((b) => b.textContent)).toEqual([]);
    }
  });

  it('are the same as the quick actions’ for the same action', async () => {
    const t = await plan();
    await openAt(`#/l/${t.list}/z/${t.task}`);
    const menu = menuDrawings();
    ui.app.openActions(t.task);
    await ui.settle();
    const quick = named('.action-list button');
    const shared = Object.keys(quick).filter((k) => k in menu);
    expect(shared.sort()).toEqual(['Share link']); // the task's other actions are only in the quick actions now
    for (const k of shared) expect(menu[k], k).toBe(quick[k]);
  });

  it('are all drawings of their own where the actions differ in kind', async () => {
    const t = await plan();
    await openAt(`#/l/${t.list}`);
    const menu = menuDrawings();
    const own = ['Share & people', 'Share link', 'Add several…', 'Import a checklist…', 'Copy as text', 'List activity', 'Rename list', 'List appearance…', 'Archive list'];
    const drawn = own.map((k) => menu[k]);
    expect(drawn.every(Boolean)).toBe(true);
    expect(new Set(drawn).size).toBe(own.length);
  });
});
