// On a phone, everything that can be pressed is at least 44px each way (Apple's guide; Android's 48 counts the space
// around). A checkbox or radio inside a label counts as the label, since pressing the words presses it too.
import type { Page } from '@playwright/test';
import { newList, row, test, expect } from './app';

const screens = ['#/', '#/today', '#/upcoming', '#/search', '#/reminders', '#/settings', '#/settings/sharing', '#/trash', '#/help', '#/activity', '#/done'];

const measure = (page: Page) =>
  page.evaluate(() => {
    const out: string[] = [];
    for (const el of document.querySelectorAll<HTMLElement>('a[href], button, input:not([type=hidden]), [role=button], [role=menuitem], select')) {
      const target = el.matches('input[type=checkbox], input[type=radio]') && el.closest('label') ? el.closest('label')! : el;
      const r = target.getBoundingClientRect();
      const cs = getComputedStyle(target);
      if (r.width === 0 || r.height === 0 || cs.visibility === 'hidden' || cs.display === 'none') continue;
      if (r.bottom < 0 || r.right < 0 || r.left > innerWidth) continue;
      if (target.closest('[aria-hidden=true], .sheet-backdrop')) continue;
      if (r.width < 43.5 || r.height < 43.5) out.push(`${target.closest('.sheet.popup') ? 'popup ' : ''}${(el.getAttribute('aria-label') ?? el.textContent ?? el.tagName).trim().slice(0, 30)} ${Math.round(r.width)}×${Math.round(r.height)}`);
    }
    return out;
  });

test('everything pressed on a phone is big enough', async ({ page }, info) => {
  test.skip(!info.project.use.hasTouch, 'phones only');
  test.setTimeout(120_000);
  await newList(page, ['Milk', 'Eggs']);
  await row(page, 'Eggs').locator('.task-main').click();
  await page.locator('.date-chips .pick-date').click();
  await page.locator('.sheet.popup [aria-label="Previous month"]').click();
  await page.locator('.sheet.popup .cal-day').nth(10).click();
  const small: string[] = [];
  const popup = async (where: string) => {
    await page.waitForTimeout(400);
    // only what is in the popup: the page behind it cannot be pressed while it is up
    small.push(...(await measure(page)).filter((f) => f.startsWith('popup ')).map((f) => `${where}: ${f}`));
  };
  await page.getByRole('button', { name: '+ Add reminder' }).click();
  await popup('reminder popup');
  await page.getByRole('button', { name: /Pick date & time/ }).click();
  await page.getByRole('button', { name: 'Other…' }).click();
  await popup('reminder popup calendar');
  await page.getByRole('button', { name: /^Repeat/ }).click();
  await page.getByRole('combobox', { name: 'Repeat this reminder' }).selectOption('weekly');
  await popup('reminder popup, weekly');
  await page.getByRole('combobox', { name: 'Repeat this reminder' }).selectOption('monthly');
  await popup('reminder popup, monthly');
  await page.keyboard.press('Escape');
  await page.getByRole('button', { name: '+ Add reminder' }).click();
  await page.getByRole('button', { name: /On the due day/ }).click();
  await popup('reminder popup, due day');
  await page.keyboard.press('Escape');
  await page.locator('.date-chips .pick-date').click();
  await popup('due date popup');
  await page.keyboard.press('Escape');
  await page.getByRole('textbox', { name: 'Notes' }).fill('bring the forms');
  await page.getByRole('textbox', { name: 'Notes' }).blur();
  await page.getByRole('button', { name: 'History', exact: true }).click();
  await expect(page.getByText('Show the text')).toBeVisible();
  await popup('history popup');
  await page.keyboard.press('Escape');
  await page.locator('.sheet-close').click();
  const list = page.url();
  for (const where of ['list', ...screens]) {
    if (where === 'list') await page.goto(list);
    else await page.goto(`/${where}`);
    await page.waitForTimeout(500);
    const found = await measure(page);
    small.push(...found.map((f) => `${where}: ${f}`));
  }
  expect([...new Set(small)].join('\n')).toBe('');
});
