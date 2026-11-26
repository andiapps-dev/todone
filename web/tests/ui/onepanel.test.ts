// @vitest-environment jsdom
// Reported: on a computer, clicking through a task's subtasks stacked their details on the right: closing showed the
// one before, and the one before that. There is one panel, showing the task last clicked.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

vi.setConfig({ testTimeout: 20_000 });

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  document.body.classList.remove('docked');
});

async function party(wide: boolean) {
  ui = await boot();
  window.matchMedia = ((q: string) => ({ matches: wide && q === '(min-width: 960px)', media: q, addEventListener() {}, removeEventListener() {} })) as unknown as typeof window.matchMedia;
  const e = ui.app.engine!;
  const list = e.createList('Plans');
  const p = e.addTask(list, 'Party')!;
  for (const t of ['Cake', 'Drinks', 'Chairs']) e.addTask(list, t, { parent: p, index: -1 });
  await ui.go(`#/l/${list}`);
  await ui.go(`#/l/${list}/z/${p}`);
  return { e, list, p };
}
const clickTask = async (title: string) => {
  await ui.click(ui.find('li.task', title)!.querySelector('.task-main'));
  await ui.settle();
};
const panels = () => ui.$$('.sheet[role="dialog"]').map((s) => s.getAttribute('aria-label'));
const close = async () => {
  await ui.click(ui.$('.sheet-close'));
  await ui.settle();
  await ui.settle(); // going back in history arrives a moment later
};

describe('on a computer', () => {
  it('shows one panel, for the task last clicked, and one close shuts it', async () => {
    const t = await party(true);
    const before = history.length;
    for (const x of ['Cake', 'Drinks', 'Chairs']) await clickTask(x);
    expect(panels()).toEqual(['Chairs']);
    expect(history.length).toBe(before + 1); // one step, however many were looked at
    await close();
    expect(panels()).toEqual([]);
    expect(location.hash).toBe(`#/l/${t.list}/z/${t.p}`); // still on the task's page
  });

  it('and again after it has been closed', async () => {
    await party(true);
    await clickTask('Cake');
    await close();
    await clickTask('Drinks');
    await clickTask('Chairs');
    await close();
    expect(panels()).toEqual([]);
  });

  it('works for details that were opened from a link', async () => {
    const t = await party(true);
    const cake = t.e.tasks(t.list, t.p)[0].id;
    await ui.go(`#/l/${t.list}/z/${t.p}/t/${cake}`);
    await clickTask('Drinks');
    expect(panels()).toEqual(['Drinks']);
    await close();
    expect(panels()).toEqual([]);
  });
});

describe('on a phone', () => {
  it('is unchanged: going from a task to the one above it, Back returns', async () => {
    const t = await party(false);
    await clickTask('Cake');
    await ui.click(ui.$('.sheet .parent-link'));
    await ui.settle();
    expect(panels()).toEqual(['Party']);
    await close();
    expect(panels()).toEqual(['Cake']);
    await close();
    expect(panels()).toEqual([]);
    expect(location.hash).toBe(`#/l/${t.list}/z/${t.p}`);
  });
});
