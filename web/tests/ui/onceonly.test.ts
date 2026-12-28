// @vitest-environment jsdom
// Found by looking for jobs written more than once: the same delete said different things depending on where it was
// done, and several things were copied between screens. Each is now in one place; these keep it that way.
import { readdirSync, readFileSync } from 'node:fs';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { isFinished, smartCounts } from '../../src/lib/views';
import { boot } from './harness';

vi.setConfig({ testTimeout: 20_000 });

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => ui?.close());

const src = (p: string) => readFileSync(`src/${p}`, 'utf8');
/** Components whose source matches: for "only here" checks. */
const components = (pattern: RegExp) => readdirSync('src/components').filter((f) => pattern.test(src(`components/${f}`)));

async function party() {
  ui = await boot();
  const e = ui.app.engine!;
  const list = e.createList('Party');
  const cake = e.addTask(list, 'Cake')!;
  const food = e.addTask(list, 'Food')!;
  e.addTask(list, 'Drinks', { parent: food });
  await ui.go(`#/l/${list}`);
  return { e, list, cake, food };
}
const toast = () => ui.$('.toast span')!.textContent;
const action = (text: string) => ui.find('.action-list button', text);

describe('deleting a task', () => {
  async function fromMenu(id: string) {
    ui.app.openActions(id);
    await ui.settle();
    await ui.click(action('Delete'));
  }
  async function fromDetails(list: string, id: string) {
    await ui.go(`#/l/${list}/t/${id}`);
    await ui.click(ui.$('.sheet-foot .trash-btn'));
  }

  it('says the same from its menu and from its details, with the name', async () => {
    const a = await party();
    await fromMenu(a.cake);
    expect(toast()).toBe('Deleted “Cake”');
    ui.close();
    const b = await party();
    await fromDetails(b.list, b.cake);
    expect(toast()).toBe('Deleted “Cake”');
    expect(ui.$('.sheet')).toBeNull();
  });

  it('says how many subtasks went with it, and Undo brings them back', async () => {
    const t = await party();
    await fromMenu(t.food);
    expect(toast()).toBe('Deleted “Food” and 1 subtask');
    await ui.click(ui.$('.toast button'));
    expect(t.e.tasks(t.list, t.food)).toHaveLength(1);
  });

  it('is written once', () => {
    expect(components(/\.deleteTask\(/).filter((f) => /(e\(\)|engine!?|\be)\.deleteTask\(/.test(src(`components/${f}`)))).toEqual([]);
  });
});

describe('pinning and duplicating', () => {
  it('are written once, and the menus ask the app', () => {
    expect(components(/setTaskPinned|\.duplicate\(|Pinned: find it|'Copied'/)).toEqual([]);
    // The list menu inside a task opens these same quick actions, so there is one place that has them.
    for (const f of ['TaskActions.svelte']) {
      expect(src(`components/${f}`)).toContain('app.togglePinned(');
      expect(src(`components/${f}`)).toContain('app.duplicateTask(');
    }
  });

  it('still work from a task\'s menu', async () => {
    const t = await party();
    ui.app.openActions(t.cake);
    await ui.settle();
    await ui.click(action('Pin as shortcut'));
    expect(t.e.isTaskPinned(t.cake)).toBe(true);
    expect(ui.$('.sheet')).toBeNull();
    await ui.click(ui.$('.toast button'));
    expect(t.e.isTaskPinned(t.cake)).toBe(false);
    ui.app.openActions(t.cake);
    await ui.settle();
    await ui.click(action('Duplicate'));
    expect(toast()).toBe('Copied');
    expect(t.e.tasks(t.list, null).map((x) => x.title)).toEqual(['Food', 'Cake', 'Cake']);
  });
});

// Found with it: the home page and the left nav each worked out the same things. They had once disagreed about
// finished lists.
describe('finished lists and the counts', () => {
  it('are one rule: tasks, and none left', () => {
    expect([isFinished({ tasks: 0, tasksLeft: 0 }), isFinished({ tasks: 3, tasksLeft: 1 }), isFinished({ tasks: 3, tasksLeft: 0 })]).toEqual([false, false, true]);
    for (const f of ['Lists.svelte', 'Sidebar.svelte']) {
      expect(src(`components/${f}`)).toContain('isFinished(stats)');
      expect(src(`components/${f}`)).toContain('smartCounts(');
      expect(src(`components/${f}`)).not.toMatch(/upcomingGroups|todayItems|importantItems/);
    }
  });

  it('count the same at the left as on the home page', async () => {
    const t = await party();
    t.e.setDue(t.cake, ui.app.today());
    t.e.setDue(t.food, '2000-01-01');
    t.e.setImportant(t.cake, true);
    await ui.go('#/');
    const home = ui.$$('.view-card .view-count').map((c) => c.textContent);
    const side = ui.$$('.sidebar .side-count').slice(0, 3).map((c) => c.textContent || '0');
    expect(home).toEqual(['2', '0', '1']);
    expect(side).toEqual(home);
    expect(smartCounts(t.e.searchIndex(), true, ui.app.today()).overdue).toBe(1);
  });

  it('take the computer width from one place', () => {
    expect(components(/matchMedia\('\(min-width/)).toEqual([]);
  });
});

// Found with it: four places drew the date choices, and the task menu did not show a date that was none of them.
describe('choosing a due date', () => {
  it('is one row of buttons and one drop-down', () => {
    expect(components(/duePresets\(/).sort()).toEqual(['DateChips.svelte', 'DateMenu.svelte']);
    expect(components(/<DateChips /).sort()).toEqual(['TaskActions.svelte', 'TaskSheet.svelte']);
    expect(components(/<DateMenu /).sort()).toEqual(['SelectBar.svelte', 'TaskView.svelte']);
  });

  it('shows a date of your own on the button, in the task\'s menu as in its details', async () => {
    const t = await party();
    t.e.setDue(t.cake, '2031-05-04');
    ui.app.openActions(t.cake);
    await ui.settle();
    const inMenu = ui.$('.presets[aria-label="Schedule"] .custom-due')!.textContent;
    expect(inMenu).toMatch(/May|2031/);
    await ui.click(ui.$('.sheet-close'));
    await ui.go(`#/l/${t.list}/t/${t.cake}`);
    expect(ui.$('.presets[aria-label="Due date shortcuts"] .custom-due')!.textContent).toBe(inMenu);
  });

  it('sets, shows and clears from the task\'s menu', async () => {
    const t = await party();
    ui.app.openActions(t.cake);
    await ui.settle();
    await ui.clickText('.presets[aria-label="Schedule"] .chip-btn', 'Tomorrow');
    expect(t.e.task(t.cake)!.due).not.toBeNull();
    ui.app.openActions(t.cake);
    await ui.settle();
    expect(ui.$('.presets[aria-label="Schedule"] .chip-btn.on')!.textContent).toBe('Tomorrow');
    await ui.click(ui.$('.presets[aria-label="Schedule"] button[aria-label^="No date"]'));
    expect(t.e.task(t.cake)!.due).toBeNull();
  });
});
