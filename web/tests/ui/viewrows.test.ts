// @vitest-environment jsdom
// Pages across lists (Today, Upcoming, Important, Search, Overdue) show a task with the same row as its list.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { readFileSync } from 'node:fs';
import { boot } from './harness';

vi.setConfig({ testTimeout: 20_000 });

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
});

const day = (offset: number) => {
  const d = new Date(Date.now() + offset * 86_400_000);
  const p = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}`;
};

/** "Trip" with two subtasks, one done, and "Milk" with none. Both starred and due `offset` days from today. */
async function seeded(offset = 0) {
  ui = await boot();
  const e = ui.app.engine!;
  const list = e.createList('Home');
  const trip = e.addTask(list, 'Trip')!;
  const pack = e.addTask(list, 'Pack', { parent: trip })!;
  e.addTask(list, 'Book', { parent: trip });
  e.setCompleted(pack, true);
  const milk = e.addTask(list, 'Milk')!;
  for (const id of [trip, milk]) {
    e.setDue(id, day(offset));
    e.setImportant(id, true);
  }
  await ui.settle();
  return { e, list, trip, milk };
}
const row = (id: string) => ui.$(`ul.results li.task[data-id="${id}"]`)!;

describe('a task looks the same on a page across lists as in its list', () => {
  for (const [name, hash, offset] of [
    ['Today', '#/today', 0],
    ['Upcoming', '#/upcoming', 3],
    ['Important', '#/important', 0],
    ['Search', '#/search', 0],
    ['Overdue reminders', '#/reminders/overdue', -3],
  ] as const) {
    it(`${name}: a ring for open subtasks, a checkbox without, and ⋯ and ›`, async () => {
      const { trip, milk } = await seeded(offset);
      await ui.go(hash);
      if (name === 'Search') {
        await ui.type(ui.$('input[type="search"]'), 'i'); // Trip and Milk
      }
      const ring = row(trip).querySelector('.ring')!;
      expect([ring.getAttribute('data-done'), ring.getAttribute('data-total')]).toEqual(['1', '2']);
      expect(row(trip).querySelector('input.check')).toBeNull(); // nothing to tick by accident
      expect(row(milk).querySelector('input.check')).not.toBeNull();
      expect(row(milk).querySelector('.ring')).toBeNull();
      for (const id of [trip, milk]) {
        expect(row(id).querySelector('.row-more')).not.toBeNull();
        expect(row(id).querySelector('.zoom-go')).not.toBeNull();
        expect(row(id).querySelector('.star-btn')).not.toBeNull();
        expect(row(id).querySelector('.chip-s.path')!.textContent).toBe('Home');
        expect(row(id).querySelector('.handle')).toBeNull();
      }
    });
  }

  it('the ring goes into the task', async () => {
    const { list, trip } = await seeded();
    await ui.go('#/today');
    await ui.click(row(trip).querySelector('.ring-btn'));
    expect(location.hash).toBe(`#/l/${list}/z/${trip}`);
  });

  it('the date the heading already says is not repeated, unless the task repeats', async () => {
    const { e, milk } = await seeded();
    await ui.go('#/today');
    expect(row(milk).textContent).not.toContain('Today');
    e.setRepeat(milk, 'daily');
    await ui.settle();
    expect(row(milk).textContent).toContain('↻ Today');
  });

  it('⋯ opens the quick actions, without the one that needs the list on screen', async () => {
    const { milk } = await seeded();
    await ui.go('#/today');
    await ui.click(row(milk).querySelector('.row-more'));
    const sheet = ui.$('.sheet')!;
    expect(sheet.textContent).toContain('Mark done');
    expect(sheet.textContent).toContain('Select several');
    expect(sheet.textContent).not.toContain('Move to top');
  });

  it('Open details from the quick actions shows that task in its list', async () => {
    const { list, milk } = await seeded();
    await ui.go('#/today');
    await ui.click(row(milk).querySelector('.row-more'));
    await ui.clickText('.sheet button', 'Open details');
    expect(location.hash).toBe(`#/l/${list}/t/${milk}`);
  });

  it('leaving the page closes the quick actions', async () => {
    const { milk } = await seeded();
    await ui.go('#/today');
    await ui.click(row(milk).querySelector('.row-more'));
    await ui.go('#/important');
    expect(ui.app.actionsFor).toBeNull();
    expect(ui.$('.sheet')).toBeNull();
  });
});

// jsdom does no layout, so this only holds the rules in place; the screenshots are what show it.
it('a long list path is cut short instead of running under the star', () => {
  const css = readFileSync('src/app.css', 'utf8');
  expect(css).toMatch(/\.task-main \{[^}]*grid-template-columns: minmax\(0, 1fr\)/);
  expect(css).toMatch(/\.chip-s\.path \{ min-width: 0; max-width: 100%;[^}]*text-overflow: ellipsis/);
});
