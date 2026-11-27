// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

vi.setConfig({ testTimeout: 20_000 });

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
  document.body.classList.remove('docked');
});

/** Pretend the window is (or is not) wide enough for details to sit beside the page. */
function screen(wide: boolean) {
  window.matchMedia = ((q: string) => ({ matches: wide && q.includes('960px'), media: q, addEventListener() {}, removeEventListener() {} })) as unknown as typeof window.matchMedia;
}

async function setup(wide: boolean) {
  ui = await boot();
  screen(wide); // after boot: it starts every test on a narrow screen
  await ui.add('New list name', 'Chores');
  const e = ui.app.engine!;
  const list = e.listIds()[0];
  const bare = e.addTask(list, 'Take out garbage')!;
  const parent = e.addTask(list, 'Spring clean')!;
  e.addTask(list, 'Windows', { parent });
  await ui.go(`#/l/${list}`);
  return { e, list, bare, parent };
}
const detailsOpen = () => ui.$('.sheet[role="dialog"]') !== null;

describe('going into a task on a wide screen', () => {
  it('with no subtasks, shows its details beside the page', async () => {
    const { list, bare } = await setup(true);
    expect(detailsOpen()).toBe(false);
    ui.app.zoomInto(list, bare);
    await ui.settle();
    await ui.settle(); // going in is one step, and showing the details is the next
    expect(location.hash).toContain(bare);
    expect(detailsOpen()).toBe(true);
    expect(ui.$('.sheet.docked')).not.toBeNull(); // beside the page, not over it
    expect(ui.$('.sheet')!.getAttribute('aria-label')).toBe('Take out garbage');
  });

  it('with subtasks, just shows them: the page already has something to look at', async () => {
    const { list, parent } = await setup(true);
    ui.app.zoomInto(list, parent);
    await ui.settle();
    expect(ui.text()).toContain('Windows');
    expect(detailsOpen()).toBe(false);
  });

  it('closing the details leaves the page as it is: it does not open them again', async () => {
    const { list, bare } = await setup(true);
    ui.app.zoomInto(list, bare);
    await ui.settle();
    expect(detailsOpen()).toBe(true);
    ui.app.closeTask(list, bare);
    await ui.settle();
    await ui.settle();
    expect(detailsOpen()).toBe(false);
    ui.app.say('something unrelated'); // other changes do not bring it back
    await ui.settle();
    expect(detailsOpen()).toBe(false);
  });

  it('adding a subtask from there leaves the details open', async () => {
    const { e, list, bare } = await setup(true);
    ui.app.zoomInto(list, bare);
    await ui.settle();
    e.addTask(list, 'Bins out', { parent: bare });
    await ui.settle();
    expect(detailsOpen()).toBe(true);
  });
});

describe('everywhere else it is left alone', () => {
  it('a phone-sized screen: the details would cover the page, so they wait to be asked for', async () => {
    const { list, bare } = await setup(false);
    ui.app.zoomInto(list, bare);
    await ui.settle();
    expect(detailsOpen()).toBe(false);
    expect(ui.text()).toContain('Nothing under this yet');
  });
});

describe('adding a subtask', () => {
  it('is done on the task\'s own page, never in its details, on a wide screen or a phone', async () => {
    for (const wide of [true, false]) {
      const { list, bare } = await setup(wide);
      ui.app.zoomInto(list, bare);
      await ui.settle();
      ui.app.openTask(list, bare);
      await ui.settle();
      expect(detailsOpen()).toBe(true);
      expect(ui.$('.sheet input[aria-label="New subtask"]')).toBeNull();
      expect(ui.$('input[aria-label^="New task under"]')).not.toBeNull(); // the page's own add bar
      ui.close();
      document.body.classList.remove('docked');
    }
  });
});

describe('going into a task from another place: Today, Search, a reminder', () => {
  async function fromToday(wide: boolean, withSubtask = false) {
    ui = await boot();
    screen(wide);
    await ui.add('New list name', 'Chores');
    const e = ui.app.engine!;
    const list = e.listIds()[0];
    const t = e.addTask(list, "Press David's clothes", { due: ui.app.today() })!;
    if (withSubtask) e.addTask(list, 'Shirts', { parent: t });
    await ui.go('#/today');
    await ui.click(ui.find('a.task-main', "Press David's clothes"));
    await ui.settle();
    return { list, t };
  }

  it('on a wide screen, a task with no subtasks shows its details beside Today, without leaving it', async () => {
    const { t } = await fromToday(true);
    expect(location.hash).toBe('#/today');
    expect(ui.app.peek).toBe(t);
    expect(ui.$('.sheet.docked')).not.toBeNull();
    expect(ui.$('.sheet')!.getAttribute('aria-label')).toBe("Press David's clothes");
  });

  it('a task with subtasks just shows them', async () => {
    await fromToday(true, true);
    expect(ui.text()).toContain('Shirts');
    expect(detailsOpen()).toBe(false);
  });

  it('on a phone too: tapping a task with no subtasks opens its details, and closing them comes back', async () => {
    const { t } = await fromToday(false);
    expect(location.hash).toContain(`/t/${t}`);
    expect(detailsOpen()).toBe(true);
    expect(ui.app.sheetDepth).toBe(1); // so closing goes back, to Today
    ui.app.closeTask(ui.app.engine!.listIds()[0]);
    for (let i = 0; i < 40 && location.hash !== '#/today'; i++) await ui.settle();
    expect(location.hash).toBe('#/today');
  });

  it('closing those details stays on Today, and leaving Today closes them', async () => {
    await fromToday(true);
    await ui.click(ui.$('.sheet-close'));
    expect(detailsOpen()).toBe(false);
    expect(location.hash).toBe('#/today');
    await ui.click(ui.find('a.task-main', "Press David's clothes"));
    expect(detailsOpen()).toBe(true);
    await ui.go('#/important');
    expect(detailsOpen()).toBe(false);
  });
});

describe('a page that has only just loaded', () => {
  it('has not been navigated yet, so what it first shows is not something the person went to', async () => {
    ui = await boot();
    expect(ui.app.navigations).toBe(0);
    await ui.go('#/today');
    expect(ui.app.navigations).toBeGreaterThan(0);
  });
});
