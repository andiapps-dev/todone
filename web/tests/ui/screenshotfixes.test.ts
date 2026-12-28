// @vitest-environment jsdom
// Small things found going through screenshots: wording, icons that looked alike, and what Help says. (What only a
// real browser can see, such as a cut-off label, is in e2e/polish.go.)
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
});

const day = (offset: number) => {
  const d = new Date();
  d.setDate(d.getDate() + offset);
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
};
const drawing = (b: Element | null) => b!.querySelector('svg.icon path')!.getAttribute('d');

describe('rescheduling what is overdue', () => {
  it('says "it" for one task and counts more than one', async () => {
    ui = await boot();
    const e = ui.app.engine!;
    const list = e.createList('Home');
    e.setDue(e.addTask(list, 'one')!, day(-2));
    await ui.go('#/today');
    await ui.click(ui.$('button[aria-label="Reschedule overdue tasks"]'));
    expect(ui.$('.section-bar .menu-label')!.textContent).toBe('Move it to');
    await ui.click(ui.$('button[aria-label="Reschedule overdue tasks"]'));
    e.setDue(e.addTask(list, 'two')!, day(-1));
    await ui.settle();
    await ui.click(ui.$('button[aria-label="Reschedule overdue tasks"]'));
    expect(ui.$('.section-bar .menu-label')!.textContent).toBe('Move all 2 to');
  });
});

describe('icons that used to look alike', () => {
  it('Task actions is not the Select tasks box, and Keep on top is not Move to top', async () => {
    ui = await boot();
    const e = ui.app.engine!;
    const list = e.createList('Plans');
    e.addTask(list, 'first');
    const task = e.addTask(list, 'Trip')!;
    e.addTask(list, 'a', { parent: task });
    e.addTask(list, 'b', { parent: task });
    await ui.go(`#/l/${list}/z/${task}`);
    await ui.click(ui.$('button[aria-label="List options"]'));
    const actions = drawing(ui.find('.menu [role="menuitem"]', 'Task actions…'));
    const select = drawing(ui.find('.menu [role="menuitem"]', 'Select tasks'));
    expect(actions).not.toBe(select);
    await ui.click(ui.$('button[aria-label="List options"]'));
    await ui.go(`#/l/${list}`);
    ui.app.openActions(e.tasks(list, null)[1].id);
    await ui.settle();
    const keep = drawing(ui.find('.action-list button', 'Keep on top'));
    const top = drawing(ui.find('.action-list button', 'Move to top'));
    expect(keep).not.toBe(top);
    expect(keep).toBe('M6 21V4h12l-2.5 4.5L18 13H6'); // a flag, not another arrow
  });
});

describe('Help', () => {
  const help = async () => {
    await ui.go('#/help');
    return ui.$('.help')!.textContent!.replace(/\s+/g, ' ');
  };

  it('covers sharing a link and copying as text, and where Keep on top really is', async () => {
    ui = await boot();
    const text = await help();
    expect(text).toContain('⋯ → Share… → Share link');
    expect(text).toContain('⋯ → List settings → Copy as text');
    expect(text).toContain('⋯ → Copy tasks as text');
    expect(text).toContain('press and hold the task');
    expect(text).not.toContain("in a task's ⋯ menu");
  });

  it('names Import as the menu does, with and without Mealie', async () => {
    ui = await boot();
    expect(await help()).toContain('Import a checklist… (inside a task, Import here…)');
    await ui.go('#/');
    ui.app.user = { ...ui.app.user!, mealie: true };
    const text = await help();
    expect(text).toContain('Import… (inside a task, Import here…)');
    expect(text).not.toContain('Import a checklist…');
  });
});
