// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

vi.setConfig({ testTimeout: 20_000 });

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
});

async function plan() {
  ui = await boot();
  const e = ui.app.engine!;
  const list = e.createList('Home');
  const a = e.addTask(list, 'First', { index: -1 })!;
  const b = e.addTask(list, 'Second', { index: -1 })!;
  const c = e.addTask(list, 'Third', { index: -1 })!;
  const sub = e.addTask(list, 'Sub one', { parent: c, index: -1 })!;
  const sub2 = e.addTask(list, 'Sub two', { parent: c, index: -1 })!;
  await ui.go(`#/l/${list}`);
  return { e, list, a, b, c, sub, sub2 };
}
const order = (t: Awaited<ReturnType<typeof plan>>, parent: string | null = null) => t.e.tasks(t.list, parent, 'manual').map((x) => x.title);
const open = async (id: string) => {
  ui.app.openActions(id);
  await ui.settle();
};
const toTop = () => ui.find('.action-list button', 'Move to top');

describe('Move to top, from a task\'s menu', () => {
  it('puts the task first among its siblings, with a message and Undo that puts it back', async () => {
    const t = await plan();
    await open(t.c);
    await ui.click(toTop());
    expect(order(t)).toEqual(['Third', 'First', 'Second']);
    expect(ui.$('.toast')!.textContent).toContain('Moved to the top');
    expect(ui.$('.sheet')).toBeNull();
    await ui.click(ui.$('.toast button'));
    expect(order(t)).toEqual(['First', 'Second', 'Third']);
  });

  it('works for a subtask, among its own siblings only', async () => {
    const t = await plan();
    await open(t.sub2);
    await ui.click(toTop());
    expect(order(t, t.c)).toEqual(['Sub two', 'Sub one']);
    expect(order(t)).toEqual(['First', 'Second', 'Third']); // the top level is untouched
  });

  it('is not offered for the task already at the top', async () => {
    const t = await plan();
    await open(t.a);
    expect(toTop()).toBeNull();
    ui.app.actionsFor = null;
    await ui.settle();
    await open(t.sub);
    expect(toTop()).toBeNull();
  });

  it('is not offered when the list is sorted some other way, since only its own order has a top', async () => {
    const t = await plan();
    t.e.setSortMode(t.list, 'alpha');
    await ui.settle();
    await open(t.c);
    expect(toTop()).toBeNull();
  });
});

describe('the quick actions are grouped, with a rule between groups', () => {
  it('has the same actions in the same order, split into marking, placing, picking, and deleting', async () => {
    const t = await plan();
    await open(t.c);
    const parts: string[][] = [[]];
    for (const el of ui.$$('.action-list > *')) {
      if (el.matches('hr.action-sep')) parts.push([]);
      else parts[parts.length - 1].push(el.textContent!.trim());
    }
    expect(parts).toEqual([
      ['Mark done', 'Mark as important', 'Remind me…'],
      ['Keep on top', 'Move to top', 'Move…', 'Duplicate', 'Share link', 'Pin as shortcut'],
      ['Select tasks', 'Open details'],
      ['Delete'],
    ]);
  });
});

describe('the list menu and the account menu keep related things together', () => {
  const menuTexts = () =>
    ui.$$('[role="menu"] > *').map((el) => (el.matches('hr') ? '—' : el.matches('.menu-label') ? `# ${el.textContent!.trim()}` : el.textContent!.replace(/\s+/g, ' ').trim()));

  it('list menu: the first page is short, and Delete list is last in List settings, behind a rule with Archive', async () => {
    await plan();
    await ui.click(ui.$('button[aria-label="List options"]'));
    const first = menuTexts();
    expect(first[0]).toBe('Share…');
    expect(first.at(-1)).toBe('List settings');
    expect(first.filter((t) => t !== '—').length).toBeLessThanOrEqual(11);
    await ui.click(ui.$('.menu [data-page="settings"]'));
    const m = menuTexts();
    expect(m.slice(-3)).toEqual(['—', 'Archive list', 'Delete list']);
    // Copying and the activity log are together; pinning, renaming and appearance are with them.
    const i = m.indexOf('Rename list');
    expect(m.slice(i, i + 6)).toEqual(['Rename list', 'List appearance…', 'Pin to top', 'Duplicate list…', 'Copy as text', 'List activity']);
  });

  it('account menu: setup, then your data, then Sign out apart at the end', async () => {
    await plan();
    await ui.go('#/'); // the account menu is on the home page
    await ui.click(ui.$('button[aria-label="Account"]'));
    const m = menuTexts().filter((x) => !x.startsWith('ToDone '));
    const rules = m.map((x, i) => (x === '—' ? i : -1)).filter((i) => i >= 0);
    expect(rules.length).toBeGreaterThanOrEqual(3);
    expect(m.slice(-2)).toEqual(['—', 'Sign out']);
    const between = (a: string, b: string) => m.indexOf(a) < m.indexOf('—', m.indexOf(a)) && m.indexOf('—', m.indexOf(a)) < m.indexOf(b);
    expect(between('Settings', 'Trash')).toBe(true); // a rule between setup and your data
    expect(m.indexOf('Trash')).toBeLessThan(m.indexOf('Export my data'));
  });
});
