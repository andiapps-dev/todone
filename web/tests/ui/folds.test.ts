// @vitest-environment jsdom
// Shortcuts and Lists can be folded away, at the left of a computer screen and on the home page.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

vi.setConfig({ testTimeout: 20_000 });

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
});

async function home(before?: () => void) {
  ui = await boot({ before });
  const e = ui.app.engine!;
  const groceries = e.createList('Groceries');
  const milk = e.addTask(groceries, 'Milk')!;
  e.setTaskPinned(milk, true);
  await ui.go('#/');
  return { e, groceries, milk };
}
const sideHead = (name: string) => ui.find('.sidebar .side-head', name) as HTMLButtonElement;
const homeHead = (name: string) => ui.find('button.group-label', name) as HTMLButtonElement;
const sideLists = () => ui.$$('.side-lists .side-name').length;
const sidePins = () => ui.$$('.side-shortcuts .side-name').length;
const homeLists = () => ui.$$('a.list-card').length;
const homePins = () => ui.$$('a.quick-pin').length;

describe('folding Shortcuts and Lists', () => {
  it('starts open, and each folds on its own at the left', async () => {
    await home();
    expect([sidePins(), sideLists()]).toEqual([1, 1]);
    expect(sideHead('Shortcuts').getAttribute('aria-expanded')).toBe('true');
    await ui.click(sideHead('Shortcuts'));
    expect([sidePins(), sideLists()]).toEqual([0, 1]);
    expect(sideHead('Shortcuts').getAttribute('aria-expanded')).toBe('false');
    expect(sideHead('Shortcuts').textContent).toContain('1'); // what is folded away is counted
    await ui.click(sideHead('Lists'));
    expect([sidePins(), sideLists()]).toEqual([0, 0]);
    await ui.click(sideHead('Lists'));
    await ui.click(sideHead('Shortcuts'));
    expect([sidePins(), sideLists()]).toEqual([1, 1]);
  });

  it('marks the heading when what you are looking at is folded away under it', async () => {
    const t = await home();
    await ui.go(`#/l/${t.groceries}`);
    await ui.click(sideHead('Lists'));
    expect(sideLists()).toBe(0);
    expect(sideHead('Lists').classList.contains('here')).toBe(true);
    await ui.click(sideHead('Shortcuts'));
    expect(sideHead('Shortcuts').classList.contains('here')).toBe(false);
    await ui.go(`#/l/${t.groceries}/z/${t.milk}`);
    expect(sideHead('Shortcuts').classList.contains('here')).toBe(true);
  });

  it('folds on the home page too, even with no shortcuts or pinned lists', async () => {
    const t = await home();
    await ui.click(homeHead('Shortcuts'));
    expect([homePins(), homeLists()]).toEqual([0, 1]);
    await ui.click(homeHead('Lists'));
    expect([homePins(), homeLists()]).toEqual([0, 0]);
    t.e.setTaskPinned(t.milk, false);
    await ui.settle();
    expect(homeHead('Lists')).not.toBeNull(); // or the lists could never be brought back
    await ui.click(homeHead('Lists'));
    expect(homeLists()).toBe(1);
  });

  it('is remembered on this device', async () => {
    await home(() => {
      localStorage.setItem('todone.folded.side.lists', '1');
      localStorage.setItem('todone.folded.home.shortcuts', '1');
    });
    expect([sidePins(), sideLists()]).toEqual([1, 0]);
    expect([homePins(), homeLists()]).toEqual([0, 1]);
    await ui.click(sideHead('Lists'));
    expect(localStorage.getItem('todone.folded.side.lists')).toBeNull();
    await ui.click(homeHead('Lists'));
    expect(localStorage.getItem('todone.folded.home.lists')).toBe('1');
  });
});
