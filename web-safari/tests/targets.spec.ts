// On a phone, everything that can be pressed is at least 44px each way (Apple's guide; Android's 48 counts the space
// around). A checkbox or radio inside a label counts as the label, since pressing the words presses it too.
import { newList, row, test, expect } from './app';

const screens = ['#/', '#/today', '#/upcoming', '#/search', '#/reminders', '#/settings', '#/settings/sharing', '#/trash', '#/help', '#/activity', '#/done'];

test('everything pressed on a phone is big enough', async ({ page }, info) => {
  test.skip(!info.project.use.hasTouch, 'phones only');
  test.setTimeout(120_000);
  await newList(page, ['Milk', 'Eggs']);
  await row(page, 'Eggs').locator('.task-main').click();
  await page.locator('.date-chips .pick-date').click();
  await page.locator('.date-chips [aria-label="Previous month"]').click();
  await page.locator('.date-chips .cal-day').nth(10).click();
  await page.locator('.sheet-close').click();
  const list = page.url();
  const small: string[] = [];
  for (const where of ['list', ...screens]) {
    if (where === 'list') await page.goto(list);
    else await page.goto(`/${where}`);
    await page.waitForTimeout(500);
    const found = await page.evaluate(() => {
      const out: string[] = [];
      for (const el of document.querySelectorAll<HTMLElement>('a[href], button, input:not([type=hidden]), [role=button], [role=menuitem], select')) {
        const target = el.matches('input[type=checkbox], input[type=radio]') && el.closest('label') ? el.closest('label')! : el;
        const r = target.getBoundingClientRect();
        const cs = getComputedStyle(target);
        if (r.width === 0 || r.height === 0 || cs.visibility === 'hidden' || cs.display === 'none') continue;
        if (r.bottom < 0 || r.right < 0 || r.left > innerWidth) continue;
        if (target.closest('[aria-hidden=true], .sheet-backdrop')) continue;
        if (r.width < 43.5 || r.height < 43.5) out.push(`${(el.getAttribute('aria-label') ?? el.textContent ?? el.tagName).trim().slice(0, 30)} ${Math.round(r.width)}×${Math.round(r.height)}`);
      }
      return out;
    });
    small.push(...found.map((f) => `${where}: ${f}`));
  }
  expect([...new Set(small)].join('\n')).toBe('');
});
