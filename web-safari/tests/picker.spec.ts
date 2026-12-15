// Opening "Pick date & time…" brings the picker into view: its calendar is on the screen, not left below the fold
// behind the Set button, so nobody has to know to scroll for it.
import { expect, newList, row, test } from './app';

test('the reminder picker opens with its calendar in sight', async ({ page }, info) => {
  await newList(page, ['Eggs']);
  await row(page, 'Eggs').locator('.task-main').click();
  await page.getByRole('button', { name: /Pick date & time/ }).click();
  await page.waitForTimeout(500);
  const m = await page.evaluate(() => {
    const day = document.querySelector('.rem-picker [data-day]')!.getBoundingClientRect();
    const foot = document.querySelector('.rem-foot')!.getBoundingClientRect();
    return { dayBottom: day.bottom, footTop: foot.top, vh: innerHeight };
  });
  // The first row of days, at least, is above the Set button.
  expect(m.dayBottom, JSON.stringify(m)).toBeLessThanOrEqual(m.footTop);
  await page.screenshot({ path: `out/picker-${info.project.name}.png` });
});
