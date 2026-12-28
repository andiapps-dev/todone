// @vitest-environment jsdom
// What a screen reader or voice control gets: buttons answer to the words on them, and menus hold only menu things.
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
  const a = e.addTask(list, 'one')!;
  e.addTask(list, 'two');
  await ui.go(`#/l/${list}`);
  return { e, list, a };
}
/** Every button or link whose spoken name leaves out the words on it. */
const mismatched = (root: string) =>
  ui.$$(`${root} button[aria-label], ${root} a[aria-label]`).flatMap((el) => {
    const shown = el.textContent!.trim().toLowerCase();
    return /[a-z]{2}/.test(shown) && !el.getAttribute('aria-label')!.toLowerCase().includes(shown) ? [`${el.getAttribute('aria-label')} shows ${shown}`] : [];
  });

describe('names that match the words on screen', () => {
  it('in the bar while selecting, whether the picked are important or not', async () => {
    const t = await plan();
    ui.app.startSelect(t.a);
    await ui.settle();
    expect(mismatched('.select-bar')).toEqual([]);
    t.e.setImportant(t.a, true);
    await ui.settle();
    expect(ui.$('.select-bar')!.textContent).toContain('Unstar');
    expect(mismatched('.select-bar')).toEqual([]);
  });

  it('on the ToDone name at the top of the home screen', async () => {
    await plan();
    await ui.go('#/');
    expect(mismatched('.topbar')).toEqual([]);
  });
});

describe('the list menu', () => {
  it('holds only menu items, groups and separators, with the parts that open being items themselves', async () => {
    const t = await plan();
    t.e.addTask(t.list, 'under', { parent: t.a });
    for (const hash of [`#/l/${t.list}`, `#/l/${t.list}/z/${t.a}`]) {
      await ui.go('#/');
      await ui.go(hash);
      await ui.click(ui.$('button[aria-label="List options"]'));
      const menu = ui.$('[role="menu"]')!;
      expect(menu.querySelectorAll('details, summary')).toHaveLength(0);
      const strays = [...menu.querySelectorAll('button')].filter((b) => !/^menuitem/.test(b.getAttribute('role') ?? ''));
      expect(strays.map((b) => b.textContent)).toEqual([]);
    }
  });

  it('turns to another page and back without closing, and Escape goes back before it closes', async () => {
    await plan();
    await ui.click(ui.$('button[aria-label="List options"]'));
    await ui.click(ui.$('.menu [data-page="settings"]'));
    expect(ui.$('[role="menu"] [data-back]')).not.toBeNull();
    await ui.click(ui.$('.menu [data-back]'));
    expect(ui.$('.menu [data-page="settings"]')).not.toBeNull();
    await ui.click(ui.$('.menu [data-page="settings"]'));
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
    await ui.settle();
    expect(ui.$('.menu [data-page="settings"]')).not.toBeNull(); // back, still open
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
    await ui.settle();
    expect(ui.$('[role="menu"]')).toBeNull();
    // Opened again, it starts on its first page.
    await ui.click(ui.$('button[aria-label="List options"]'));
    await ui.click(ui.$('.menu [data-page="settings"]'));
    document.body.click();
    await ui.settle();
    await ui.click(ui.$('button[aria-label="List options"]'));
    expect(ui.$('.menu [data-back]')).toBeNull();
  });

  it('closes when the dimmed page behind the sheet is tapped', async () => {
    await plan();
    await ui.click(ui.$('button[aria-label="List options"]'));
    await ui.click(ui.$('.menu-backdrop'));
    expect(ui.$('[role="menu"]')).toBeNull();
  });
});
