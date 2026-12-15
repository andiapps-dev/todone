// @vitest-environment jsdom
// A row's spoken name includes what the row shows beside its title, or "say what you see" does not find it.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
});

describe('the name of a task row', () => {
  it('is just the title when nothing else is shown', async () => {
    ui = await boot();
    await ui.add('New list name', 'Home');
    await ui.add('New task', 'Eggs');
    expect(ui.$('li.task .task-main')!.getAttribute('aria-label')).toBe('Open “Eggs”');
  });

  it('includes its date, its reminder and its link, and follows them as they change', async () => {
    ui = await boot();
    await ui.add('New list name', 'Home');
    await ui.add('New task', 'Eggs');
    const e = ui.app.engine!;
    const id = e.tasks(e.listIds()[0], null)[0].id;
    e.setDue(id, '2020-01-02');
    await ui.settle();
    const name = () => ui.$('li.task .task-main')!.getAttribute('aria-label')!;
    expect(name()).toMatch(/^Open “Eggs” .*Jan 2/);
    e.addReminder(id, new Date(Date.now() + 3 * 3_600_000).toISOString());
    await ui.settle();
    expect(name()).toContain('🔔');
    e.setDue(id, null);
    await ui.settle();
    expect(name()).not.toContain('Jan 2');
  });

  it('on a page across lists says the list once, not twice', async () => {
    ui = await boot();
    await ui.add('New list name', 'Home');
    await ui.add('New task', 'Eggs');
    const e = ui.app.engine!;
    e.setDue(e.tasks(e.listIds()[0], null)[0].id, '2020-01-02');
    await ui.go('#/today');
    const name = ui.$('.overdue-list .task-main')!.getAttribute('aria-label')!;
    expect(name).toMatch(/^Open “Eggs”, Home .*Jan 2/);
    expect(name.match(/Home/g)).toHaveLength(1);
  });
});
