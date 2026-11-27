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
  const from = e.createList('CapitalEdge');
  const to = e.createList('Tech Consulting');
  const cap = e.addTask(to, 'CapitalEdge', { index: -1 })!;
  const a = e.addTask(from, 'Quote', { index: -1 })!;
  const sub = e.addTask(from, 'Rates', { parent: a, index: -1 })!;
  const b = e.addTask(from, 'Policy', { index: -1 })!;
  const c = e.addTask(from, 'Claims', { index: -1 })!;
  await ui.go(`#/l/${from}`);
  return { e, from, to, cap, a, sub, b, c };
}
const action = (text: string) => ui.find('.action-list button', text);
const titles = (t: Awaited<ReturnType<typeof plan>>, parent: string | null) => t.e.tasks(t.to, parent, 'manual').map((x) => x.title);

describe('moving to another list, under a task there', () => {
  it('from the actions menu: pick the list, then the task to go under', async () => {
    const t = await plan();
    ui.app.openActions(t.a);
    await ui.settle();
    await ui.click(action('Move…'));
    await ui.click(ui.find('button', 'Change list'));
    await ui.click(ui.find('[aria-label="Move to"] button', 'Tech Consulting'));
    await ui.click(action('CapitalEdge'));
    await ui.settle();
    expect(titles(t, t.cap)).toEqual(['Quote']);
    expect(ui.$('.toast')!.textContent).toContain('under “CapitalEdge”');
  });

  it('a subtask can be moved to another list from its actions', async () => {
    const t = await plan();
    ui.app.openActions(t.sub);
    await ui.settle();
    await ui.click(action('Move…'));
    await ui.click(ui.find('button', 'Change list'));
    await ui.click(ui.find('[aria-label="Move to"] button', 'Tech Consulting'));
    expect(ui.$('.place-first')!.textContent).toContain('Top of Tech Consulting');
    await ui.click(ui.$('.place-first'));
    await ui.settle();
    expect(titles(t, null)).toContain('Rates');
  });

  it('from the details page, the same picker opens', async () => {
    const t = await plan();
    ui.app.openTask(t.from, t.b);
    await ui.settle();
    await ui.click(ui.find('button', 'Move…'));
    await ui.click(ui.find('button', 'Change list'));
    await ui.click(ui.find('[aria-label="Move to"] button', 'Tech Consulting'));
    await ui.click(action('CapitalEdge'));
    await ui.settle();
    expect(titles(t, t.cap)).toEqual(['Policy']);
    expect(document.body.style.overflow).toBe('');
  });
});

describe('moving everything at the top of a list at once', () => {
  it('Select all picks the whole level, and Move puts them under a task in the other list, in order', async () => {
    const t = await plan();
    ui.app.startSelect(t.a);
    await ui.settle();
    await ui.click(ui.find('button', 'Select all'));
    expect(ui.app.selected).toHaveLength(3);
    await ui.click(ui.$('button[aria-label="Move the selected tasks"]'));
    await ui.click(ui.find('button', 'Change list'));
    await ui.click(ui.find('[aria-label="Move to"] button', 'Tech Consulting'));
    await ui.click(action('CapitalEdge'));
    await ui.settle();
    expect(titles(t, t.cap)).toEqual(['Quote', 'Policy', 'Claims']);
    expect(t.e.tasks(t.to, t.cap, 'manual')[0] && t.e.descendants(t.e.tasks(t.to, t.cap, 'manual')[0].id).map((x) => x.title)).toEqual(['Rates']);
    expect(t.e.tasks(t.from, null, 'manual')).toEqual([]);
    expect(ui.app.selecting).toBe(false);
  });

  it('to the top of the list keeps their order', async () => {
    const t = await plan();
    ui.app.startSelect(t.a);
    await ui.settle();
    await ui.click(ui.find('button', 'Select all'));
    await ui.click(ui.$('button[aria-label="Move the selected tasks"]'));
    await ui.click(ui.find('button', 'Change list'));
    await ui.click(ui.find('[aria-label="Move to"] button', 'Tech Consulting'));
    await ui.click(ui.$('.place-first'));
    await ui.settle();
    expect(titles(t, null)).toEqual(['Quote', 'Policy', 'Claims', 'CapitalEdge']);
  });
});
