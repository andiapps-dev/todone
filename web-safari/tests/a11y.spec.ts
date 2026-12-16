// Automatic accessibility checks (axe) on the main screens, light and dark. They find missing names, wrong roles and
// weak contrast; they cannot tell whether the app makes sense when listened to.
import AxeBuilder from '@axe-core/playwright';
import type { Page } from '@playwright/test';
import { expect, listMenu, newList, row, test } from './app';

async function problems(page: Page, where: string): Promise<string[]> {
  await page.waitForTimeout(400); // let a panel finish sliding in, or its colours are read part way
  const r = await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa']).analyze();
  return r.violations.map((v) => `${where}: ${v.id} (${v.impact}) ×${v.nodes.length} e.g. ${v.nodes[0].target.join(' ')} — ${(v.nodes[0].failureSummary ?? '').split('\n')[1]?.trim()}`);
}

for (const scheme of ['light', 'dark'] as const) {
  test(`has no accessibility problems axe can find (${scheme})`, async ({ page }) => {
    await page.emulateMedia({ colorScheme: scheme, reducedMotion: 'reduce' });
    const found: string[] = [];
    await newList(page, ['to do', 'done already']);
    await row(page, 'done already').locator('input.check').click();
    const list = page.url();
    // One thing overdue, so Today shows what it shows then (its date, in red, beside a name that has to include it).
    await row(page, 'to do').locator('.task-main').click();
    await page.locator('.date-chips .pick-date').click();
    await page.locator('.sheet.popup [aria-label="Previous month"]').click();
    await page.locator('.sheet.popup .cal-day').nth(10).click();
    await page.locator('.sheet-close').click();
    found.push(...(await problems(page, 'a list')));
    await page.getByRole('button', { name: 'List options' }).click();
    found.push(...(await problems(page, 'list menu')));
    await page.keyboard.press('Escape');
    await listMenu(page, 'Select tasks');
    found.push(...(await problems(page, 'selecting')));
    await page.getByRole('button', { name: 'Cancel selecting' }).click();
    await row(page, 'to do').locator('.task-main').click();
    await expect(page.getByRole('dialog')).toBeVisible();
    found.push(...(await problems(page, 'task details')));
    await page.getByRole('button', { name: '+ Add reminder' }).click();
    found.push(...(await problems(page, 'reminder popup')));
    await page.getByRole('button', { name: /Pick date & time/ }).click();
    await page.getByRole('button', { name: 'Other…' }).click();
    found.push(...(await problems(page, 'reminder popup calendar')));
    await page.getByRole('button', { name: /^Repeat/ }).click();
    await page.getByRole('combobox', { name: 'Repeat this reminder' }).selectOption('monthly');
    found.push(...(await problems(page, 'reminder popup, repeating')));
    await page.keyboard.press('Escape');
    await page.getByRole('button', { name: '+ Add reminder' }).click();
    await page.getByRole('button', { name: /On the due day/ }).click();
    found.push(...(await problems(page, 'reminder popup, due day')));
    await page.keyboard.press('Escape');
    await page.locator('.date-chips .pick-date').click();
    found.push(...(await problems(page, 'due date popup')));
    await page.keyboard.press('Escape');
    // Notes give the history an entry with text to unfold.
    await page.getByRole('textbox', { name: 'Notes' }).fill('bring the forms');
    await page.getByRole('textbox', { name: 'Notes' }).blur();
    await page.getByRole('button', { name: 'History', exact: true }).click();
    await page.getByText('Show the text').click();
    found.push(...(await problems(page, 'history popup')));
    await page.keyboard.press('Escape');
    for (const [where, hash] of [['home', '#/'], ['today', '#/today'], ['search', '#/search'], ['settings', '#/settings']]) {
      await page.goto(list); // leave the details first
      await page.goto(`/${hash}`);
      found.push(...(await problems(page, where)));
    }
    expect(found.join('\n')).toBe('');
  });
}
