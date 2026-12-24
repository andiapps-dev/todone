// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
});

const ME = { id: 'dddddddd-dddd-4ddd-8ddd-000000000001', username: 'sam', displayName: 'Sam' };
const SOUP = { id: '6ff9106b-6dbd-4c12-a4b8-96f699d1b5cd', slug: 'leek-soup', name: 'Leek Soup', time: '45 min', image: true };
const PIE = { id: '725f9e8a-f08f-4cb4-9430-68594d7fd42f', slug: 'apple-pie', name: 'Apple Pie', image: false };
const LINES = ['2 leeks', '1 litre stock', '1 tsp salt', '3 potatoes'];
const PAGE = 'https://mealie.example.com/g/home/r/leek-soup';

/** Each test gets its own list name: the device's database outlives a test, so an earlier test's list would be found first. */
let shopName = '';
let shops = 0;

type Reply = { status?: number; json?: unknown } | undefined;

/** Boot with a Mealie behind the server (or without), a list called Shoprite, and its three-dot menu not yet opened. */
async function shop(mealie = true, reply?: (path: string) => Reply) {
  ui = await boot({
    user: ME,
    setup: (s) => {
      s.on('/api/me', () => ({ json: { ...ME, ...(mealie ? { mealie: true } : {}) } }));
      s.on('/api/mealie/', () => {
        const path = s.calls[s.calls.length - 1].path;
        const custom = reply?.(path);
        if (custom) return custom;
        if (path.startsWith('/api/mealie/recipes?')) {
          const q = new URL(path, 'http://x').searchParams.get('q') ?? '';
          return { json: { recipes: [SOUP, PIE].filter((r) => r.name.toLowerCase().includes(q.toLowerCase())) } };
        }
        if (path === '/api/mealie/recipes/leek-soup') return { json: { ...SOUP, url: PAGE, ingredients: LINES } };
        return { status: 404, json: { error: 'that recipe was not found in Mealie' } };
      });
    },
  });
  shopName = `Shoprite ${++shops}`;
  await ui.add('New list name', shopName);
  return ui;
}
const menu = () => ui.click(ui.$('button[aria-label="List options"]'));
/** Let the search's short pause pass, and what it fetched be drawn. */
const later = async () => {
  await new Promise((r) => setTimeout(r, 400));
  await ui.settle();
};
/** `sub` is the Import group's name in the menu: "Import here…" inside a task (plain "Import" would also match "Mark as important"). */
const openMealie = async (sub = 'Import…') => {
  await menu();
  await ui.clickText('[role="menuitem"]', sub);
  await ui.clickText('.import-source button', 'Recipe from Mealie');
  await later();
};
const box = () => ui.$<HTMLInputElement>('input[aria-label="Search Mealie recipes"]');
const searches = () => ui.server.calls.filter((c) => c.path.startsWith('/api/mealie/recipes?')).map((c) => new URL(c.path, 'http://x').searchParams.get('q'));
const names = () => ui.$$('.mealie-name').map((n) => n.firstChild!.textContent!.trim());
const boxes = () => ui.$$<HTMLInputElement>('.mealie-ingredients input');
const firstRecipe = () => ui.click(ui.$$('.mealie-recipe')[0]);
const rows = () => {
  const e = ui.app.engine!;
  const shoprite = e.listIds().find((id) => e.listName(id) === shopName)!;
  const walk = (parent: string | null): ReturnType<typeof e.tasks> => e.tasks(shoprite, parent).flatMap((t) => [t, ...walk(t.id)]);
  return walk(null);
};

describe('importing a recipe from Mealie', () => {
  it('is not offered when the server is not connected to a Mealie, and the plain import is unchanged', async () => {
    await shop(false);
    await menu();
    expect(ui.find('[role="menuitem"]', 'Mealie')).toBeNull();
    expect(ui.find('[role="menuitem"]', 'Import a checklist')).not.toBeNull();
    await ui.clickText('[role="menuitem"]', 'Import a checklist');
    expect(ui.$('.import-source')).toBeNull(); // nothing to choose between
  });

  it('is one Import sheet with a choice of where from, the checklist first', async () => {
    await shop();
    await menu();
    expect(ui.find('[role="menuitem"]', 'Import a checklist')).toBeNull();
    await ui.clickText('[role="menuitem"]', 'Import…');
    expect(ui.$$('.import-source button').map((b) => b.textContent)).toEqual(['Checklist or file', 'Recipe from Mealie']);
    expect(ui.$('.import-source button[aria-pressed="true"]')!.textContent).toBe('Checklist or file');
    expect(ui.$('textarea[aria-label="Outline to import"]')).not.toBeNull();
    await ui.clickText('.import-source button', 'Recipe from Mealie');
    expect(ui.$('textarea[aria-label="Outline to import"]')).toBeNull();
    await later();
    expect(names()).toEqual(['Leek Soup', 'Apple Pie']);
    await ui.clickText('.import-source button', 'Checklist or file');
    expect(ui.$('textarea[aria-label="Outline to import"]')).not.toBeNull();
  });

  it('lists recipes with their pictures, and searches as you type', async () => {
    await shop();
    await openMealie();
    expect(names()).toEqual(['Leek Soup', 'Apple Pie']);
    // A picture is shown for the recipe that has one, served by this site; the other gets a plain stand-in.
    const imgs = ui.$$<HTMLImageElement>('.mealie-recipe img');
    expect(imgs.map((i) => i.getAttribute('src'))).toEqual([`/api/mealie/images/${SOUP.id}`]);
    expect(ui.$$('.mealie-noimg')).toHaveLength(1);
    expect(ui.$('.mealie-results')!.textContent).toContain('45 min');

    await ui.type(box(), 'pie');
    await ui.type(box(), 'apple');
    await later();
    expect(names()).toEqual(['Apple Pie']);
    // The pause means one search for what was typed, not one for every keystroke.
    expect(searches()).toEqual(['', 'apple']);

    await ui.type(box(), 'zzz');
    await later();
    expect(ui.$('.mealie')!.textContent).toContain('No recipes match “zzz”');
  });

  it('shows the ingredients ticked, with a link to the recipe, and imports only those left ticked', async () => {
    await shop();
    await openMealie();
    await firstRecipe();
    expect(ui.$('.mealie h2')!.textContent).toBe('Leek Soup');
    const link = ui.$<HTMLAnchorElement>('.mealie a')!;
    expect(link.href).toBe(PAGE);
    expect(link.target).toBe('_blank');
    expect(link.rel).toContain('noopener');
    expect(boxes().map((b) => b.checked)).toEqual([true, true, true, true]);
    expect(ui.$('.import-summary')!.textContent).toContain('4 of 4');

    await ui.click(boxes()[2]); // the salt is in the cupboard
    expect(ui.$('.import-summary')!.textContent).toContain('3 of 4');
    await ui.click(ui.find('button.primary', 'Import 3 ingredients'));

    expect(ui.$('.sheet')).toBeNull();
    const all = rows();
    const recipe = all.find((t) => t.title === 'Leek Soup')!;
    expect(recipe.url).toBe(PAGE);
    expect(recipe.parentId).toBeNull();
    const kids = all.filter((t) => t.parentId === recipe.id).sort((a, b) => (a.position < b.position ? -1 : 1));
    expect(kids.map((k) => k.title)).toEqual(['2 leeks', '1 litre stock', '3 potatoes']);
    expect(ui.$('.toast')!.textContent).toContain('Added “Leek Soup” with 3 ingredients');
  });

  it('Undo takes the recipe and all its ingredients back at once', async () => {
    await shop();
    await openMealie();
    await firstRecipe();
    await ui.click(ui.find('button.primary', 'Import 4 ingredients'));
    expect(rows()).toHaveLength(5);
    await ui.click(ui.$('.toast .link, .toast button'));
    expect(rows()).toHaveLength(0);
  });

  it('Back returns to the recipes with the search kept, and Cancel closes without adding anything', async () => {
    await shop();
    await openMealie();
    await ui.type(box(), 'leek');
    await later();
    await firstRecipe();
    expect(ui.$('.mealie-ingredients')).not.toBeNull();
    await ui.clickText('button', 'Back to recipes');
    expect(ui.$('.mealie-ingredients')).toBeNull();
    expect(box()!.value).toBe('leek');
    expect(names()).toEqual(['Leek Soup']);

    await firstRecipe();
    await ui.clickText('.mealie-actions button', 'Cancel');
    expect(ui.$('.sheet')).toBeNull();
    expect(rows()).toHaveLength(0);
  });

  it('Select none and Select all flip every ingredient, and nothing ticked cannot be imported', async () => {
    await shop();
    await openMealie();
    await firstRecipe();
    await ui.clickText('.mealie-pick button', 'Select none');
    expect(boxes().every((b) => !b.checked)).toBe(true);
    expect(ui.find('button.primary', 'Import')!.hasAttribute('disabled')).toBe(true);
    await ui.clickText('.mealie-pick button', 'Select all');
    expect(boxes().every((b) => b.checked)).toBe(true);
  });

  it('says plainly when Mealie cannot be reached', async () => {
    await shop(true, (path) => (path.startsWith('/api/mealie/recipes?') ? { status: 502, json: { error: 'Mealie could not be reached. Try again in a moment.' } } : undefined));
    await openMealie();
    expect(ui.$('.mealie [role="alert"]')!.textContent).toContain('Mealie could not be reached');
    expect(ui.$('.mealie-results')).toBeNull();
  });

  it('a recipe that has gone says so and stays on the list of recipes', async () => {
    await shop(true, (path) => (path === '/api/mealie/recipes/leek-soup' ? { status: 404, json: { error: 'that recipe was not found in Mealie' } } : undefined));
    await openMealie();
    await firstRecipe();
    expect(ui.$('.mealie [role="alert"]')!.textContent).toContain('not found in Mealie');
    expect(names()).toEqual(['Leek Soup', 'Apple Pie']);
  });

  it('goes under the task you are looking inside', async () => {
    await shop();
    await ui.add('New task', 'Dinner');
    const dinner = rows().find((t) => t.title === 'Dinner')!;
    await ui.go(`#/l/${dinner.listId}/z/${dinner.id}`);
    await openMealie('Import here…');
    await firstRecipe();
    expect(ui.$('.mealie')!.textContent).toContain('under “Dinner”');
    await ui.click(ui.find('button.primary', 'Import 4 ingredients'));
    const recipe = rows().find((t) => t.title === 'Leek Soup')!;
    expect(recipe.parentId).toBe(dinner.id);
  });

  it('says there is no room when the task you are inside is too deep for a recipe and its ingredients', async () => {
    await shop();
    const e = ui.app.engine!;
    const list = e.listIds().find((id) => e.listName(id) === shopName)!;
    let parent: string | null = null;
    for (let i = 0; i < 9; i++) parent = e.addTask(list, `Level ${i + 1}`, { parent })!; // the ninth leaves one level, which is not enough for two
    await ui.go(`#/l/${list}/z/${parent}`);
    await openMealie('Import here…');
    expect(ui.$('.mealie [role="alert"]')!.textContent).toContain('no room');
    expect(ui.$('.mealie-results')).toBeNull();
    expect(searches()).toEqual([]);
  });
});
