// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

vi.setConfig({ testTimeout: 20_000 });

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
});

/** A list "Home" with "Take out garbage" (with a subtask "Bins"), due today, starred, and with a reminder. */
async function setup() {
  ui = await boot();
  await ui.add('New list name', 'Home');
  await ui.add('New task', 'Take out garbage');
  const e = ui.app.engine!;
  const list = e.listIds()[0];
  const task = e.tasks(list, null)[0].id;
  const sub = e.addTask(list, 'Bins', { parent: task })!;
  e.setDue(task, ui.app.today());
  e.setImportant(task, true);
  e.addReminder(task, new Date(Date.now() + 3_600_000).toISOString());
  await ui.settle();
  return { e, list, task, sub };
}

/** Follow a link the way a tap does (jsdom does not fire hashchange for it). */
async function tap(el: Element | null | undefined) {
  expect(el).toBeTruthy();
  const a = el as HTMLAnchorElement;
  const href = a.getAttribute('href')!;
  await ui.go(href);
  return href;
}

describe('tapping a task in a view takes you to the task, as if you had tapped it in its list', () => {
  for (const [name, hash] of [
    ['Today', '#/today'],
    ['Important', '#/important'],
    ['Upcoming', '#/upcoming'],
  ] as const) {
    it(`${name}: the row's link goes into the task, not to a details sheet`, async () => {
      const { list, task } = await setup();
      if (name === 'Upcoming') ui.app.engine!.setDue(task, new Date(Date.now() + 3 * 86_400_000).toISOString().slice(0, 10));
      await ui.go(hash);
      const link = ui.find('a.task-main', 'Take out garbage');
      expect(link).not.toBeNull();
      const href = await tap(link);
      expect(href).toBe(`#/l/${list}/z/${task}`);
      expect(location.hash).toBe(`#/l/${list}/z/${task}`);
      expect(ui.$('.sheet')).toBeNull(); // no details sheet
      expect(ui.text()).toContain('Take out garbage');
      expect(ui.text()).toContain('Bins'); // its subtasks are the page, like going into it from the list
      expect(ui.$('.zoom-details')).not.toBeNull(); // details are one tap away, as in the list
    });
  }

  it('Back goes to the view you came from', async () => {
    const { list, task } = await setup();
    await ui.go('#/today');
    await ui.click(ui.find('a.task-main', 'Take out garbage'));
    await ui.go(`#/l/${list}/z/${task}`);
    await ui.go('#/today');
    expect(location.hash).toBe('#/today');
    expect(ui.find('a.task-main', 'Take out garbage')).not.toBeNull();
  });

  it('a subtask opens at its own page too, with its parent above it', async () => {
    const { e, list, sub } = await setup();
    e.setDue(sub, ui.app.today());
    await ui.settle();
    await ui.go('#/today');
    const href = await tap(ui.find('a.task-main', 'Bins'));
    expect(href).toBe(`#/l/${list}/z/${sub}`);
    expect(ui.$('.sheet')).toBeNull();
    expect(ui.text()).toContain('Bins');
    expect(ui.text()).toContain('Take out garbage'); // where it sits
  });

  it('Reminders: due now, upcoming and overdue all go into the task', async () => {
    const { e, list, task } = await setup(); // its reminder is an hour away: Upcoming
    const water = e.addTask(list, 'Water plants')!;
    e.addReminder(water, new Date(Date.now() - 5 * 60_000).toISOString()); // due now
    const late = e.addTask(list, 'Pay bill')!;
    e.setDue(late, '2000-01-02'); // overdue
    await ui.settle();
    const check = async (hash: string, title: string, id: string) => {
      await ui.go(hash);
      const links = ui.$$('a[href^="#/l/"]').filter((a) => a.textContent!.includes(title));
      expect(links.length, `${hash} lists ${title}`).toBeGreaterThan(0);
      for (const a of links) expect(a.getAttribute('href')).toBe(`#/l/${list}/z/${id}`);
    };
    await check('#/reminders', 'Water plants', water);
    await check('#/reminders/upcoming', 'Take out garbage', task);
    await check('#/reminders/overdue', 'Pay bill', late);
  });

  it('Search results go into the task', async () => {
    const { list, task } = await setup();
    await ui.go('#/search');
    await ui.type(ui.$('input[type="search"]'), 'garbage');
    const link = ui.find('a.task-main', 'Take out garbage');
    expect(link).not.toBeNull();
    expect(link!.getAttribute('href')).toBe(`#/l/${list}/z/${task}`);
  });

  it('the details are still one tap away from the task page', async () => {
    const { list, task } = await setup();
    await ui.go(`#/l/${list}/z/${task}`);
    await ui.click(ui.$('.zoom-details'));
    expect(ui.$('.sheet')).not.toBeNull();
    expect(ui.text()).toContain('Reminders');
  });
});
