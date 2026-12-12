// @vitest-environment jsdom
// Categories in a list: sections, the chips, the picker and the manager. A list with none looks as it always did.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';
import { moveTasks } from '../../src/lib/moves';

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
});

async function shop() {
  ui = await boot();
  const e = ui.app.engine!;
  const list = e.createList('Groceries');
  const produce = e.createCategory(list, 'Produce');
  e.createCategory(list, 'Dairy');
  const apples = e.addTask(list, 'apples')!;
  const milk = e.addTask(list, 'milk')!;
  const misc = e.addTask(list, 'batteries')!;
  e.setCategory([apples], produce);
  e.setCategory([milk], e.categories(list)[1].id);
  await ui.go('#/');
  await ui.go(`#/l/${list}`);
  return { e, list, apples, milk, misc, produce };
}
const heads = () => ui.$$('.cat-head').map((h) => h.querySelector('.cat-name')!.textContent);
const menuItems = () => ui.$$('[role="menu"] [role^="menuitem"]');
const menu = async () => {
  await ui.click(ui.$('button[aria-label="List options"]'));
  return menuItems().map((b) => b.textContent!.trim());
};
const opt = (text: string) => ui.$$('.cat-opt').find((b) => b.textContent!.includes(text))!;

describe('a list with categories', () => {
  it('shows a section per category, with what has none first, and collapses one on tap', async () => {
    await shop();
    expect(heads()).toEqual(['No category', 'Produce', 'Dairy']);
    expect(ui.$$('li.task').length).toBe(3);
    await ui.click(ui.$$('.cat-head')[1]);
    expect(ui.$$('li.task').length).toBe(2);
    expect(ui.$$('.cat-head')[1].getAttribute('aria-expanded')).toBe('false');
  });

  it('offers a Category button on a task with none, which opens the picker and files it', async () => {
    const t = await shop();
    await ui.click(ui.$('.cat-assign'));
    expect(ui.$('.sheet')!.textContent).toContain('Category');
    await ui.click(opt('Dairy'));
    expect(t.e.categoryOf(t.e.task(t.misc)!)!.name).toBe('Dairy');
    expect(heads()).toEqual(['Produce', 'Dairy']);
    expect(ui.$('.cat-assign')).toBeNull();
  });

  it('can make a new category from the picker and use it at once', async () => {
    const t = await shop();
    await ui.click(ui.$('.cat-assign'));
    await ui.click(ui.$$('.sheet button').find((b) => b.textContent!.includes('New category'))!);
    await ui.type(ui.$('.cat-new input'), 'Household');
    await ui.click(ui.$('.cat-new button[type="submit"]'));
    expect(t.e.categoryOf(t.e.task(t.misc)!)!.name).toBe('Household');
  });

  it('can be turned off from the menu: one flat list, each task with its category as a label', async () => {
    const t = await shop();
    const items = await menu();
    expect(items.some((i) => i.startsWith('Group by category'))).toBe(true);
    expect(items).toContain('Categories…');
    await ui.click(menuItems().find((b) => b.textContent!.startsWith('Group by'))!);
    expect(ui.$$('.cat-head').length).toBe(0);
    expect(ui.$$('.cat-chip').map((c) => c.textContent)).toEqual(expect.arrayContaining(['Produce', 'Dairy']));
    expect(t.e.prefs(t.list).groupByCategory).toBe(false);
  });

  it('is managed in a sheet: rename, delete says how many lose it, and the tasks show none', async () => {
    const t = await shop();
    await menu();
    await ui.click(menuItems().find((b) => b.textContent === 'Categories…')!);
    const inputs = ui.$$('.cat-rows input') as HTMLInputElement[];
    expect(inputs.map((i) => i.value)).toEqual(['Produce', 'Dairy']);
    await ui.type(inputs[0], 'Fruit & veg', 'change');
    expect(t.e.category(t.produce)!.name).toBe('Fruit & veg');
    const del = ui.$$('.cat-rows .link-btn')[0];
    expect(del.textContent).toBe('Delete');
    expect(ui.$$('.cat-rows .cat-count')[0].textContent).toBe('1 task'); // how many it holds, said apart from the button
    expect(del.getAttribute('aria-label')).toBe('Delete “Fruit & veg”; its task will have no category');
    await ui.click(del);
    expect(t.e.categories(t.list).map((c) => c.name)).toEqual(['Dairy']);
    expect(t.e.categoryOf(t.e.task(t.apples)!)).toBeUndefined();
  });

  it('reorders by a drag handle, with the arrow keys too, and "No category" is a row that moves like the others', async () => {
    const t = await shop();
    await menu();
    await ui.click(menuItems().find((b) => b.textContent === 'Categories…')!);
    const rowNames = () => ui.$$('.cat-rows li').map((li) => (li.querySelector('input') as HTMLInputElement | null)?.value ?? 'No category');
    expect(rowNames()).toEqual(['No category', 'Produce', 'Dairy']);
    expect(ui.$$('.cat-move').length).toBe(0); // no arrow buttons any more
    const handles = () => ui.$$('.cat-rows [data-handle]') as HTMLButtonElement[];
    expect(handles().length).toBe(3);
    const key = async (el: HTMLElement, k: string) => {
      el.dispatchEvent(new KeyboardEvent('keydown', { key: k, bubbles: true, cancelable: true }));
      await ui.settle();
    };
    await key(handles()[2], 'ArrowUp'); // Dairy up
    expect(t.e.categories(t.list).map((c) => c.name)).toEqual(['Dairy', 'Produce']);
    expect(rowNames()).toEqual(['No category', 'Dairy', 'Produce']);
    await key(handles()[0], 'ArrowUp'); // already first: nothing
    expect(rowNames()).toEqual(['No category', 'Dairy', 'Produce']);
    await key(handles()[0], 'ArrowDown'); // No category below Dairy
    expect(rowNames()).toEqual(['Dairy', 'No category', 'Produce']);
    await key(handles()[1], 'ArrowDown');
    await key(handles()[2], 'Enter'); // other keys do nothing
    expect(rowNames()).toEqual(['Dairy', 'Produce', 'No category']);
    await ui.click(ui.$$('.cat-manage > button.primary')[0]);
    expect(heads()).toEqual(['Dairy', 'Produce', 'No category']);
  });

  it('with a single category, it can still go above or below "No category"', async () => {
    const t = await shop();
    t.e.deleteCategory(t.e.categories(t.list)[1].id);
    await menu();
    await ui.click(menuItems().find((b) => b.textContent === 'Categories…')!);
    expect(ui.$$('.cat-rows [data-handle]').length).toBe(2);
    t.e.placeCategoryRow(t.list, 'none', 1);
    await ui.settle();
    expect(ui.$$('.cat-rows li').map((li) => (li.querySelector('input') as HTMLInputElement | null)?.value ?? 'No category')).toEqual(['Produce', 'No category']);
  });

  it('changes a colour from a popup of the list colours, which closes on a choice, Escape or a tap elsewhere', async () => {
    const t = await shop();
    await menu();
    await ui.click(menuItems().find((b) => b.textContent === 'Categories…')!);
    expect(ui.$('.cat-pop')).toBeNull();
    await ui.click(ui.$$('.cat-swatch.current')[0]);
    const options = ui.$$('.cat-pop [role="radio"]');
    expect(options.map((o) => o.getAttribute('aria-label'))).toEqual(['red', 'orange', 'yellow', 'green', 'teal', 'blue', 'purple', 'pink', 'gray']);
    await ui.click(options[3]);
    expect(t.e.category(t.produce)!.color).toBe('green');
    expect(ui.$('.cat-pop')).toBeNull();
    await ui.click(ui.$$('.cat-swatch.current')[0]);
    expect(ui.$('.cat-pop')).not.toBeNull();
    await ui.click(ui.$$('.cat-swatch.current')[0]); // the same dot again closes it
    expect(ui.$('.cat-pop')).toBeNull();
    await ui.click(ui.$$('.cat-swatch.current')[1]);
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
    await ui.settle();
    expect(ui.$('.cat-pop')).toBeNull();
    await ui.click(ui.$$('.cat-swatch.current')[1]);
    document.body.dispatchEvent(new Event('pointerdown', { bubbles: true }));
    await ui.settle();
    expect(ui.$('.cat-pop')).toBeNull();
  });

  it('adds a Category button to the bar while picking several, and sets them all', async () => {
    const t = await shop();
    ui.app.startSelect(t.misc);
    await ui.settle();
    ui.app.selected = [t.misc, t.apples];
    await ui.settle();
    await ui.click(ui.$('.sb-btn[aria-label="Set the category of the selected tasks"]'));
    await ui.click(opt('Dairy'));
    expect(t.e.categoryOf(t.e.task(t.misc)!)!.name).toBe('Dairy');
    expect(t.e.categoryOf(t.e.task(t.apples)!)!.name).toBe('Dairy');
  });

  it('is in a task’s quick actions as Category…, naming the current one', async () => {
    const t = await shop();
    ui.app.openActions(t.apples);
    await ui.settle();
    expect(ui.$$('.action-list button').map((b) => b.textContent)).toContain('Category… (Produce)');
  });
});

describe('gaps found in review', () => {
  it('puts the cursor in the name box when a new category is started from the picker', async () => {
    await shop();
    await ui.click(ui.$('.cat-assign'));
    await ui.click(ui.$$('.sheet button').find((b) => b.textContent!.includes('New category'))!);
    expect(document.activeElement).toBe(ui.$('.cat-new input'));
  });

  it('puts the cursor in the add box of the manager, and keeps it there after each one is added', async () => {
    ui = await boot();
    const e = ui.app.engine!;
    const list = e.createList('Inbox');
    await ui.go('#/');
    await ui.go(`#/l/${list}`);
    await menu();
    await ui.click(menuItems().find((b) => b.textContent === 'Add categories…')!);
    const box = ui.$('.cat-add input') as HTMLInputElement;
    expect(document.activeElement).toBe(box);
    await ui.type(box, 'Read');
    await ui.click(ui.$('.cat-add button[type="submit"]'));
    expect(e.categories(list).map((c) => c.name)).toEqual(['Read']);
    expect(document.activeElement).toBe(ui.$('.cat-add input'));
    expect((ui.$('.cat-add input') as HTMLInputElement).value).toBe('');
  });

  it('lets a task’s own details change its category', async () => {
    const t = await shop();
    await ui.go(`#/l/${t.list}/t/${t.misc}`);
    const select = ui.$('select[aria-label="Category"]') as HTMLSelectElement;
    expect(select.value).toBe('');
    select.value = t.produce;
    select.dispatchEvent(new Event('change', { bubbles: true }));
    await ui.settle();
    expect(t.e.categoryOf(t.e.task(t.misc)!)!.name).toBe('Produce');
  });

  it('does not select what is hidden in a collapsed section when selecting all', async () => {
    const t = await shop();
    await ui.click(ui.$$('.cat-head')[1]); // Produce
    ui.app.startSelect(t.misc);
    await ui.settle();
    await ui.click(ui.$$('.select-bar .link-btn').find((b) => b.textContent === 'Select all')!);
    expect([...ui.app.selected].sort()).toEqual([t.misc, t.milk].sort());
  });
});

describe('a list with no categories', () => {
  it('shows nothing extra: no sections, no chips, no Category buttons, only “Add categories…” in the menu', async () => {
    ui = await boot();
    const e = ui.app.engine!;
    const list = e.createList('Trip');
    e.addTask(list, 'passport');
    await ui.go('#/');
    await ui.go(`#/l/${list}`);
    expect(ui.$$('.cat-head, .cat-assign, .cat-chip').length).toBe(0);
    const items = await menu();
    expect(items).toContain('Add categories…');
    expect(items.some((m) => m.startsWith('Group by'))).toBe(false);
    ui.app.openActions(e.tasks(list, null)[0].id);
    await ui.settle();
    expect(ui.$$('.action-list button').some((b) => b.textContent!.startsWith('Category'))).toBe(false);
  });
});

describe('showing one category at a time', () => {
  const chipNames = () => ui.$$('.cat-chip-btn').map((b) => b.textContent!.trim());
  const chip = (name: string) => ui.$$('.cat-chip-btn').find((b) => b.textContent!.startsWith(name))!;
  const titles = () => ui.$$('li.task .title').map((t) => t.textContent);

  it('has a chip per category with its open count, and a tap shows only that category', async () => {
    await shop();
    expect(chipNames()).toEqual(['All', 'No category1', 'Produce1', 'Dairy1']);
    await ui.click(chip('Produce'));
    expect(titles()).toEqual(['apples']);
    expect(chip('Produce').getAttribute('aria-pressed')).toBe('true');
    await ui.click(chip('Produce')); // again: back to everything
    expect(titles().length).toBe(3);
    await ui.click(chip('No category'));
    expect(titles()).toEqual(['batteries']);
    await ui.click(chip('All'));
    expect(titles().length).toBe(3);
  });

  it('shows a new empty category as a chip, says it is empty, and adding there files the task in it', async () => {
    const t = await shop();
    const made = t.e.createCategory(t.list, 'Frozen');
    await ui.settle();
    expect(chipNames()).toContain('Frozen0');
    await ui.click(chip('Frozen'));
    expect(ui.$('.cat-empty')!.textContent).toContain('Nothing in “Frozen”');
    await ui.type(ui.$('.composer input'), 'peas');
    await ui.click(ui.$('.composer-send'));
    expect(t.e.categoryOf(t.e.tasks(t.list, null).find((x) => x.title === 'peas')!)!.id).toBe(made);
  });

  it('files a task in the category named by a trailing #tag, without the tag in its title', async () => {
    const t = await shop();
    await ui.type(ui.$('.composer input'), 'oat milk #dairy');
    expect(ui.$('.composer-told')!.textContent).toContain('Goes in “Dairy”');
    await ui.click(ui.$('.composer-send'));
    const made = t.e.tasks(t.list, null).find((x) => x.title === 'oat milk')!;
    expect(t.e.categoryOf(made)!.name).toBe('Dairy');
  });

  it('leaves the "No category" view when the last uncategorised task is filed', async () => {
    const t = await shop();
    await ui.click(chip('No category'));
    expect(titles()).toEqual(['batteries']);
    t.e.setCategory([t.misc], t.produce);
    await ui.settle();
    expect(titles().length).toBe(3);
    expect(chip('All').getAttribute('aria-pressed')).toBe('true');
  });

  it('suggests categories while a # is typed, and a tap completes the tag', async () => {
    const t = await shop();
    await ui.type(ui.$('.composer input'), 'oat milk #da');
    const hint = ui.$$('.tag-hints button');
    expect(hint.map((b) => b.textContent)).toEqual(['#Dairy']);
    await ui.click(hint[0]);
    expect(ui.$('.tag-hints')).toBeNull();
    expect(ui.$('.composer-told')!.textContent).toContain('Goes in “Dairy”');
    await ui.click(ui.$('.composer-send'));
    expect(t.e.categoryOf(t.e.tasks(t.list, null).find((x) => x.title === 'oat milk')!)!.name).toBe('Dairy');
  });
});

describe('moving tasks to a list that lacks their categories', () => {
  it('names the one it loses, or says how many', async () => {
    const t = await shop();
    const there = t.e.createList('Elsewhere');
    const one = moveTasks(t.e, [t.apples], there)!;
    expect(one.message).toContain('“Produce” is not a category in Elsewhere');
    const two = moveTasks(t.e, [t.milk, t.misc], there)!;
    expect(two.message).toContain('“Dairy” is not a category in Elsewhere'); // batteries has none
    const back = t.e.createList('Back');
    t.e.createCategory(back, 'Other');
    const apples = t.e.tasks(there, null).find((x) => x.title === 'apples')!;
    t.e.setCategory([apples.id], t.e.createCategory(there, 'Produce'));
    t.e.setCategory([t.e.tasks(there, null).find((x) => x.title === 'milk')!.id], t.e.createCategory(there, 'Dairy'));
    const both = moveTasks(t.e, t.e.tasks(there, null).map((x) => x.id), back)!;
    expect(both.message).toContain('2 of their categories are not in Back');
  });
});
