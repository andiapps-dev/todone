// @vitest-environment jsdom
// Asked for: what to do with a list you are done with. When everything is ticked it offers to start again or archive;
// and a list can be duplicated to make a fresh one.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

vi.setConfig({ testTimeout: 20_000 });

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => ui?.close());

async function packing() {
  ui = await boot();
  const e = ui.app.engine!;
  const list = e.createList('Packing');
  const bag = e.addTask(list, 'Bag', { index: -1 })!;
  e.addTask(list, 'Socks', { parent: bag, index: -1 });
  e.addTask(list, 'Shirt', { parent: bag, index: -1 });
  const passport = e.addTask(list, 'Passport', { index: -1, url: 'https://example.com/renew', description: 'blue one', due: '2031-01-01' })!;
  e.setImportant(passport, true);
  e.addReminder(passport, '2031-01-01T09:00:00Z');
  await ui.go(`#/l/${list}`);
  return { e, list, bag, passport };
}
const offer = () => ui.$$('.all-done button').map((b) => b.textContent!.trim());
async function tickAll(t: Awaited<ReturnType<typeof packing>>) {
  for (const id of [t.bag, t.passport]) t.e.complete(id, true, ui.app.today());
  await ui.settle();
}

describe('when everything is done', () => {
  it('offers to start again or archive, and only then', async () => {
    const t = await packing();
    expect(offer()).toEqual([]);
    await tickAll(t);
    expect(offer()).toEqual(['Start again', 'Archive list']);
  });

  it('Start again unticks it all', async () => {
    const t = await packing();
    await tickAll(t);
    await ui.clickText('.all-done button', 'Start again');
    expect(t.e.tasks(t.list, null).every((x) => !x.completed)).toBe(true);
    expect(t.e.tasks(t.list, t.bag).every((x) => !x.completed)).toBe(true);
    expect(offer()).toEqual([]);
  });

  it('Archive list puts it away', async () => {
    const t = await packing();
    await tickAll(t);
    await ui.clickText('.all-done button', 'Archive list');
    expect(t.e.prefs(t.list).archived).toBe(true);
    expect(location.hash).toBe('#/');
  });

  it('offers nothing inside a task: it is the list that may be finished with', async () => {
    const t = await packing();
    t.e.complete(t.bag, true, ui.app.today());
    await ui.go(`#/l/${t.list}/z/${t.bag}`);
    expect(offer()).toEqual([]);
  });
});

describe('duplicating a list', () => {
  async function duplicate(name?: string) {
    await ui.click(ui.$('button[aria-label="List options"]'));
    await ui.clickText('[role="menuitem"]', 'Duplicate list…');
    const box = ui.$<HTMLInputElement>('input[aria-label="Name for the copy"]')!;
    expect(box.value).toBe('Packing copy');
    if (name) await ui.type(box, name);
    box.form!.requestSubmit();
    await ui.settle();
  }

  it('asks for a name, makes the same things unticked and in order, and goes there', async () => {
    const t = await packing();
    await tickAll(t);
    await duplicate('Packing for Boston');
    const made = t.e.listIds().find((id) => t.e.listName(id) === 'Packing for Boston')!;
    expect(location.hash).toBe(`#/l/${made}`);
    const top = t.e.tasks(made, null);
    expect(top.map((x) => x.title)).toEqual(['Bag', 'Passport']);
    expect(t.e.tasks(made, top[0].id).map((x) => x.title)).toEqual(['Socks', 'Shirt']);
    expect([...top, ...t.e.tasks(made, top[0].id)].every((x) => !x.completed)).toBe(true);
    const p = top[1];
    expect([p.important, p.url, p.description, p.due, p.repeat, p.assignee]).toEqual([true, 'https://example.com/renew', 'blue one', null, '', null]);
    expect(t.e.reminderCount(p.id)).toBe(0);
  });

  it('leaves the original exactly as it was', async () => {
    const t = await packing();
    await tickAll(t);
    const before = JSON.stringify(t.e.tasks(t.list, null));
    await duplicate();
    expect(JSON.stringify(t.e.tasks(t.list, null))).toBe(before);
  });

  it('keeps the look and does not carry over deleted things', async () => {
    const t = await packing();
    t.e.setPrefs(t.list, { color: 'blue', icon: '🧳' });
    t.e.deleteTask(t.passport);
    const made = t.e.duplicateList(t.list, 'Again');
    expect(t.e.prefs(made)).toMatchObject({ color: 'blue', icon: '🧳' });
    expect(t.e.tasks(made, null).map((x) => x.title)).toEqual(['Bag']);
  });
});
