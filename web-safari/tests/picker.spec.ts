// Reminders and due dates are picked in a popup over the task: it fits on the screen, the task behind it keeps its
// size, the calendar only shows when asked for, and the Set button is reachable.
import { expect, newList, row, test } from './app';

const box = (sel: string) => `(() => { const r = document.querySelector('${sel}').getBoundingClientRect(); return { top: r.top, bottom: r.bottom, left: r.left, right: r.right, vw: innerWidth, vh: innerHeight }; })()`;
type Box = { top: number; bottom: number; left: number; right: number; vw: number; vh: number };
const onScreen = (b: Box) => expect(b.top >= 0 && b.left >= 0 && b.bottom <= b.vh && b.right <= b.vw, JSON.stringify(b)).toBe(true);

test('reminders and due dates are picked in a popup that fits', async ({ page }, info) => {
  await newList(page, ['Eggs']);
  await row(page, 'Eggs').locator('.task-main').click();
  const section = page.locator('.rem-section');
  const before = (await section.boundingBox())!.height;

  await page.getByRole('button', { name: '+ Add reminder' }).click();
  await page.waitForTimeout(400);
  onScreen((await page.evaluate(box('.sheet.popup'))) as Box);
  expect((await section.boundingBox())!.height, 'the task behind did not grow').toBeCloseTo(before, 0);
  await expect(page.locator('.rem-popup [data-day]')).toHaveCount(0);
  await page.screenshot({ path: `out/popup-list-${info.project.name}.png` });

  await page.getByRole('button', { name: /Pick date & time/ }).click();
  await page.waitForTimeout(400);
  onScreen((await page.evaluate(box('.sheet.popup'))) as Box);
  onScreen((await page.evaluate(box('.rem-popup .rem-set'))) as Box);
  await page.screenshot({ path: `out/popup-custom-${info.project.name}.png` });
  // A real key press: Escape closes the popup and leaves the task open behind it.
  await page.keyboard.press('Escape');
  await expect(page.locator('.sheet.popup')).toHaveCount(0);
  await expect(section).toBeVisible();

  await page.getByRole('button', { name: 'Pick date…' }).click();
  await page.waitForTimeout(400);
  onScreen((await page.evaluate(box('.sheet.popup'))) as Box);
  await page.screenshot({ path: `out/popup-due-${info.project.name}.png` });
});

test('on the smallest phone the popup still fits, and Set can be reached and pressed', async ({ page }, info) => {
  test.skip(!info.project.use.hasTouch, 'phones only');
  await page.setViewportSize({ width: 320, height: 568 });
  await newList(page, ['Eggs']);
  await row(page, 'Eggs').locator('.task-main').click();
  await page.getByRole('button', { name: '+ Add reminder' }).click();
  await page.getByRole('button', { name: /Pick date & time/ }).click();
  await page.getByRole('button', { name: 'Other…' }).click();
  await page.waitForTimeout(400);
  onScreen((await page.evaluate(box('.sheet.popup'))) as Box);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), 'nothing scrolls sideways').toBe(true);
  // It is taller than this screen: it scrolls inside itself, down to the button.
  await page.locator('.rem-popup [aria-label="Next month"]').click();
  await page.locator('.rem-popup .cal-day').nth(9).click();
  await page.locator('.rem-popup .rem-set').click();
  await expect(page.locator('.sheet.popup')).toHaveCount(0);
  await expect(page.locator('.rem-row')).toHaveCount(1);
});
