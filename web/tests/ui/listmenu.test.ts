// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
});

async function listWith(name: string, tasks: string[]) {
  ui = await boot();
  await ui.add('New list name', name);
  for (const t of tasks) await ui.add('New task', t);
  return ui;
}
const menu = async (item: string) => {
  await ui.click(ui.$('button[aria-label="List options"]'));
  await ui.clickText('[role="menuitem"], [role="menuitemradio"]', item);
};
const home = () => ui.click(ui.$('a.back-btn'));
const listNames = () => ui.$$('ul.lists:not(.completed) .list-name').map((n) => n.textContent!.trim());

describe('the list menu', () => {
  it('pins a list to the top and unpins it', async () => {
    await listWith('Groceries', ['Milk']);
    await menu('Pin to top');
    await home();
    expect(ui.$('.group-label')!.textContent!.toLowerCase()).toBe('pinned');
    await ui.click(ui.$('a.list-card'));
    await menu('Unpin from top');
    await home();
    expect(ui.$('.group-label')).toBeNull();
  });

  it('archives a list out of the main lists, and restores it', async () => {
    await listWith('Groceries', ['Milk']);
    await menu('Archive list');
    expect(location.hash).toBe('#/'); // archiving returns to the home page
    expect(listNames()).not.toContain('Groceries');
    await ui.click(ui.find('.group-head', 'Archived'));
    await ui.click(ui.$('ul.lists.completed a.list-card'));
    await menu('Restore from archive');
    if (location.hash !== '#/') await home();
    expect(listNames()).toContain('Groceries');
  });

  it('Undo after archiving puts the list back', async () => {
    await listWith('Groceries', ['Milk']);
    await menu('Archive list');
    expect(listNames()).not.toContain('Groceries');
    await ui.click(ui.$('.toast .link'));
    expect(listNames()).toContain('Groceries');
  });

  it('renames a list, but not to nothing', async () => {
    await listWith('Groceries', []);
    await menu('Rename list');
    const input = ui.$<HTMLInputElement>('input[aria-label="List name"]')!;
    expect(input.value).toBe('Groceries');
    await ui.type(input, '   ');
    expect(ui.find('.rename button', 'Save')!.hasAttribute('disabled')).toBe(true);
    await ui.type(input, 'Shopping');
    input.form!.requestSubmit();
    await ui.settle();
    expect(ui.$('header, .topbar, h1')!.textContent).toContain('Shopping');
    await home();
    expect(listNames()).toEqual(['Shopping']);
  });

  it('deletes a list after asking, and Undo brings it back', async () => {
    await listWith('Groceries', ['Milk']);
    vi.stubGlobal('confirm', () => false);
    await menu('Delete list');
    expect(location.hash).toMatch(/^#\/l\//); // declined: still here
    vi.stubGlobal('confirm', () => true);
    await menu('Delete list');
    expect(ui.text()).toContain('No lists yet');
    expect(ui.$('.toast')!.textContent).toContain('Deleted “Groceries”');
    await ui.click(ui.$('.toast .link'));
    expect(listNames()).toEqual(['Groceries']);
  });

  it('changes the sort order and marks the choice', async () => {
    await listWith('Groceries', ['Banana', 'apple', 'Cherry']);
    await ui.click(ui.$('button[aria-label="List options"]'));
    const radios = ui.$$('[role="menuitemradio"]');
    expect(radios.length).toBeGreaterThan(1);
    const alpha = radios.find((r) => /A → Z/.test(r.textContent!))!;
    expect(alpha).toBeTruthy();
    await ui.click(alpha);
    expect(ui.titles()).toEqual(['apple', 'Banana', 'Cherry']);
    await ui.click(ui.$('button[aria-label="List options"]'));
    expect(ui.$$('[role="menuitemradio"]').find((r) => r.getAttribute('aria-checked') === 'true')!.textContent).toContain('A → Z');
  });

  it('closes on Escape and on a click outside', async () => {
    await listWith('Groceries', []);
    await ui.click(ui.$('button[aria-label="List options"]'));
    expect(ui.$('[role="menu"]')).not.toBeNull();
    await ui.key(document.body, 'Escape');
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
    await ui.settle();
    expect(ui.$('[role="menu"]')).toBeNull();
    await ui.click(ui.$('button[aria-label="List options"]'));
    document.body.click();
    await ui.settle();
    expect(ui.$('[role="menu"]')).toBeNull();
  });

  it('shows people and recent activity', async () => {
    await listWith('Groceries', ['Milk']);
    await menu('Share & people');
    expect(ui.$('.sheet')!.textContent).toContain('People');
    await ui.key(document.body, 'Escape');
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
    await ui.settle();
    await menu('Recent activity');
    expect(ui.$('.sheet')!.textContent).toContain('You added “Milk”');
  });
});

describe('list appearance', () => {
  it('sets a color and icon that show on the home page card', async () => {
    await listWith('Groceries', ['Milk']);
    await menu('List appearance');
    await ui.click(ui.$('button.swatch[data-color="red"]'));
    await ui.click(ui.$$('button.icon-pick')[1]);
    expect(ui.$('button.swatch[data-color="red"]')!.getAttribute('aria-checked')).toBe('true');
    await ui.key(document.body, 'Escape');
    await home();
    const card = ui.$('a.list-card.colored[data-color="red"]');
    expect(card).not.toBeNull();
    expect(card!.textContent).toContain('🛒');
  });

  it('shows, hides, or inlines the done tasks', async () => {
    await listWith('Groceries', ['Milk', 'Eggs']);
    await ui.click(ui.$('li.task .check'));
    await menu('List appearance');
    await ui.clickText('.mode', 'bottom');
    await ui.key(document.body, 'Escape');
    expect(ui.$('ul.tasks.completed.inline li.task.done')).not.toBeNull();
    await menu('List appearance');
    await ui.clickText('.mode', 'Hidden');
    expect(ui.$('.hidden-note')!.textContent).toMatch(/1 done task hidden/);
    await ui.clickText('.mode', 'group');
    expect(ui.$('.group-head')).not.toBeNull();
  });
});

describe('done tasks', () => {
  it('Uncheck all and Clear done each report what they did and can be undone', async () => {
    await listWith('Groceries', ['Rice', 'Beans']);
    await ui.$$('li.task .check').forEach((c) => (c as HTMLElement).click());
    await ui.settle();
    await ui.click(ui.find('.group-head', 'Done'));
    await menu('Uncheck all');
    expect(ui.titles()).toEqual(['Rice', 'Beans']);
    expect(ui.$('.toast')!.textContent).toContain('Unchecked');
    await ui.$$('li.task .check').forEach((c) => (c as HTMLElement).click());
    await ui.settle();
    await menu('Clear done');
    expect(ui.text()).toContain('Cleared');
    expect(ui.$('.group-head')).toBeNull();
    await ui.click(ui.$('.toast .link'));
    expect(ui.$('.group-head')).not.toBeNull();
  });
});
