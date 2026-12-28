// Categories in Safari's engine: the screens that are new (sections, the picker, the manager, the select bar with its
// extra button), checked by axe in light and dark, and photographed so they can be looked at.
import AxeBuilder from '@axe-core/playwright';
import type { Page } from '@playwright/test';
import { add, expect, listMenu, newList, openMenuAt, row, test } from './app';

async function problems(page: Page, where: string): Promise<string[]> {
  await page.waitForTimeout(400);
  const r = await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa']).analyze();
  return r.violations.map((v) => `${where}: ${v.id} (${v.impact}) ×${v.nodes.length} e.g. ${v.nodes[0].target.join(' ')} — ${(v.nodes[0].failureSummary ?? '').split('\n')[1]?.trim()}`);
}

for (const scheme of ['light', 'dark'] as const) {
  test(`categories: the whole journey, with no axe problems and a picture of each screen (${scheme})`, async ({ page }, info) => {
    await page.emulateMedia({ colorScheme: scheme, reducedMotion: 'reduce' });
    const found: string[] = [];
    const shot = (name: string) => page.screenshot({ path: info.outputPath(`${scheme}-${name}.png`) });
    await newList(page, ['batteries', 'milk', 'apples']);

    // Add categories from the menu: the cursor is in the box and stays there.
    await listMenu(page, 'Add categories…');
    const box = page.getByRole('textbox', { name: 'New category' });
    await expect(box).toBeFocused();
    for (const name of ['Produce', 'Dairy']) {
      await box.fill(name);
      await box.press('Enter');
      await expect(page.getByRole('textbox', { name: `Name of category “${name}”` })).toBeVisible();
      await expect(box).toBeFocused();
    }
    await shot('manager');
    found.push(...(await problems(page, 'manager')));
    await page.getByRole('button', { name: 'Done' }).click();

    // Everything has none yet: a dashed Category button on each row.
    await expect(page.locator('.cat-assign')).toHaveCount(3); // everything has none yet: a dashed Category button on each row
    await row(page, 'apples').locator('.cat-assign').click();
    await shot('picker');
    found.push(...(await problems(page, 'picker')));
    await page.getByRole('radio', { name: 'Produce' }).click();
    await row(page, 'milk').locator('.cat-assign').click();
    await page.getByRole('radio', { name: 'Dairy' }).click();

    await expect(page.locator('.cat-head')).toHaveText([/No category/, /Produce/, /Dairy/]);
    await shot('sections');
    found.push(...(await problems(page, 'sections')));

    // A new category made from the picker, with the cursor in its name.
    await page.locator('.cat-assign').first().click();
    await page.getByRole('button', { name: /New category/ }).click();
    const name = page.getByRole('textbox', { name: 'Name of the new category' });
    await expect(name).toBeFocused();
    await name.fill('Household');
    await shot('new-category');
    await page.getByRole('button', { name: 'Create and use' }).click();
    await expect(page.locator('.cat-head')).toHaveText([/Produce/, /Dairy/, /Household/]);

    // Picking several: the bar has its extra button and everything still fits.
    await listMenu(page, 'Select tasks');
    await page.getByRole('button', { name: 'Select all' }).click();
    await expect(page.getByRole('button', { name: 'Set the category of the selected tasks' })).toBeVisible();
    const box2 = await page.locator('.select-bar').boundingBox();
    const buttons = await page.locator('.select-bar .sb-btn').evaluateAll((els) => els.map((e) => e.getBoundingClientRect().width));
    expect(Math.min(...buttons), 'every button in the bar is wide enough to tap').toBeGreaterThan(40);
    expect(box2!.width).toBeLessThanOrEqual(page.viewportSize()!.width);
    await shot('select-bar');
    found.push(...(await problems(page, 'select bar')));
    await page.getByRole('button', { name: 'Cancel selecting' }).click();

    // Collapsed sections, and the flat view.
    await page.locator('.cat-head', { hasText: 'Produce' }).click();
    await expect(row(page, 'apples')).toHaveCount(0);
    await shot('collapsed');
    await page.getByRole('button', { name: 'List options' }).click();
    await page.getByRole('menuitemcheckbox', { name: /Group by category/ }).click();
    await expect(page.locator('.cat-head')).toHaveCount(0);
    await expect(row(page, 'milk').locator('.cat-chip')).toHaveText('Dairy');
    await shot('flat');
    found.push(...(await problems(page, 'flat')));

    // The details sheet.
    await row(page, 'milk').locator('.task-main').click();
    await expect(page.getByRole('combobox', { name: 'Category' })).toHaveValue(/.+/);
    await shot('details');
    found.push(...(await problems(page, 'details')));
    expect(found.join('\n')).toBe('');
  });
}

test('categories: a list with none shows nothing extra', async ({ page }) => {
  await newList(page, ['plain']);
  await add(page, 'New task', 'second');
  await expect(page.locator('.cat-head, .cat-assign, .cat-chip')).toHaveCount(0);
  await page.getByRole('button', { name: 'List options' }).click();
  await expect(page.getByRole('menuitemcheckbox', { name: /Group by category/ })).toHaveCount(0); // not on the first page
  await page.keyboard.press('Escape');
  await expect(await openMenuAt(page, 'Add categories…')).toBeVisible();
  await expect(page.getByRole('menuitemcheckbox', { name: /Group by category/ })).toHaveCount(0); // nor under List settings
});
