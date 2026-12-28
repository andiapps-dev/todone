// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

vi.setConfig({ testTimeout: 20_000 });

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
});

const MAIL = 'https://outlook.live.com/owa/?ItemID=AAkA%2Fid&exvsurl=1&viewmodel=ReadMessageItem';

/** A task with subtasks (and a link, or not), and the page for the level inside it. */
async function inside(url: string | null) {
  ui = await boot();
  const e = ui.app.engine!;
  const list = e.createList('Follow up');
  const task = e.addTask(list, 'Invoice question', { index: -1, url })!;
  e.addTask(list, 'Reply to them', { parent: task, index: -1 });
  await ui.go(`#/l/${list}/z/${task}`);
  return { list, task };
}
const link = () => ui.$<HTMLAnchorElement>('.zoom-head .zoom-link a');

describe('the link of a task you are inside', () => {
  it('is shown under its title, and opens in a new tab', async () => {
    await inside(MAIL);
    const a = link()!;
    expect(a).not.toBeNull();
    expect(a.getAttribute('href')).toBe(MAIL);
    expect(a.target).toBe('_blank');
    expect(a.rel).toContain('noopener');
    expect(a.textContent).toContain('outlook.live.com');
    expect(a.getAttribute('aria-label')).toBe('Open the link for “Invoice question”');
  });

  it('is not shown when the task has no link', async () => {
    await inside(null);
    expect(ui.$('.zoom-head .zoom-link')).toBeNull();
  });

  it('is not shown on a list page, or inside a task further down that has no link of its own', async () => {
    const t = await inside(MAIL);
    const e = ui.app.engine!;
    const sub = e.tasks(t.list, t.task)[0];
    e.addTask(t.list, 'Deeper', { parent: sub.id, index: -1 });
    await ui.go(`#/l/${t.list}/z/${sub.id}`);
    expect(ui.$('.zoom-head .zoom-title')!.textContent).toBe('Reply to them');
    expect(link()).toBeNull(); // the parent's link is not repeated for its subtask
    await ui.go(`#/l/${t.list}`);
    expect(ui.$('.zoom-head')).toBeNull();
  });

  it('an app link (not a web address) opens in the same tab, as it does on the row', async () => {
    await inside('nn://note/123');
    const a = link()!;
    expect(a.getAttribute('href')).toBe('nn://note/123');
    expect(a.hasAttribute('target')).toBe(false);
  });
});
