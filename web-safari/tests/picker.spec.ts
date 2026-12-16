// Opening "Pick date & time…" brings the picker into view and keeps it short: the chosen time, Repeat and the Set
// button all fit on the screen at once, and the calendar only opens (still above Set) when the date row is pressed.
import { expect, newList, row, test } from './app';

test('the reminder picker opens short, with its calendar one tap away', async ({ page }, info) => {
  await newList(page, ['Eggs']);
  await row(page, 'Eggs').locator('.task-main').click();
  await page.getByRole('button', { name: /Pick date & time/ }).click();
  await page.waitForTimeout(500);

  const closed = await page.evaluate(() => {
    const set = document.querySelector('.rem-set')!.getBoundingClientRect();
    return { setBottom: set.bottom, vh: innerHeight, days: document.querySelectorAll('.rem-picker [data-day]').length };
  });
  expect(closed.days, 'the calendar is folded').toBe(0);
  expect(closed.setBottom, JSON.stringify(closed)).toBeLessThanOrEqual(closed.vh);
  await page.screenshot({ path: `out/picker-closed-${info.project.name}.png` });

  await page.getByRole('button', { name: 'Change date and time' }).click();
  await page.waitForTimeout(300);
  const m = await page.evaluate(() => {
    const day = document.querySelector('.rem-picker [data-day]')!.getBoundingClientRect();
    const foot = document.querySelector('.rem-foot')!.getBoundingClientRect();
    return { dayBottom: day.bottom, footTop: foot.top, vh: innerHeight };
  });
  // The first row of days, at least, is above the Set button.
  expect(m.dayBottom, JSON.stringify(m)).toBeLessThanOrEqual(m.footTop);
  await page.screenshot({ path: `out/picker-${info.project.name}.png` });
});
