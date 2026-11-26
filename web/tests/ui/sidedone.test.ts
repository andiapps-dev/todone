// @vitest-environment jsdom
// Reported: a finished list still showed among the live ones at the left of a computer screen, unlike on the home page.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

vi.setConfig({ testTimeout: 20_000 });

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => ui?.close());

async function lists() {
  ui = await boot();
  const e = ui.app.engine!;
  const groceries = e.createList('Groceries');
  e.addTask(groceries, 'Milk');
  const trip = e.createList('Trip');
  const bag = e.addTask(trip, 'Bag')!;
  e.createList('Empty');
  await ui.go('#/');
  return { e, groceries, trip, bag };
}
const names = (sel: string) => ui.$$(`${sel} .side-name`).map((n) => n.textContent!).sort();
const live = () => names('.side-lists');
const done = () => names('.side-completed');
const head = () => ui.$<HTMLButtonElement>('.side-done-head');
async function finish(t: Awaited<ReturnType<typeof lists>>) {
  t.e.complete(t.bag, true, ui.app.today());
  await ui.settle();
}

describe('a finished list at the left', () => {
  it('leaves the live lists for a folded Completed group', async () => {
    const t = await lists();
    expect(live()).toEqual(['Empty', 'Groceries', 'Trip']); // an empty list is not a finished one
    expect(head()).toBeNull();
    await finish(t);
    expect(live()).toEqual(['Empty', 'Groceries']);
    expect(head()!.textContent).toContain('Completed 1');
    expect(head()!.getAttribute('aria-expanded')).toBe('false');
    expect(done()).toEqual([]);
  });

  it('is shown by opening the group', async () => {
    const t = await lists();
    await finish(t);
    await ui.click(head());
    expect(done()).toEqual(['Trip']);
    await ui.click(head());
    expect(done()).toEqual([]);
  });

  it('still marks where you are while you look at it, under Completed', async () => {
    const t = await lists();
    await ui.go(`#/l/${t.trip}`);
    await finish(t); // ticking the last thing while on it
    expect(live()).toEqual(['Empty', 'Groceries']);
    expect(done()).toEqual(['Trip']);
    expect(ui.$('.side-completed a')!.getAttribute('aria-current')).toBe('page');
    await ui.go(`#/l/${t.groceries}`);
    expect(done()).toEqual([]);
  });

  it('leaves no empty Lists heading when every list is finished', async () => {
    const t = await lists();
    for (const id of t.e.listIds()) if (id !== t.trip) t.e.deleteList(id);
    await finish(t);
    expect(ui.$$('.sidebar div.side-label').map((l) => l.textContent)).not.toContain('Lists');
    expect(head()).not.toBeNull();
  });

  it('comes back when something in it is open again', async () => {
    const t = await lists();
    await finish(t);
    t.e.addTask(t.trip, 'Charger');
    await ui.settle();
    expect(live()).toEqual(['Empty', 'Groceries', 'Trip']);
    expect(head()).toBeNull();
  });
});
