// Layout that only a real browser can judge, each a fault once seen on a screen.
import type { Page } from '@playwright/test';
import { add, expect, newList, row, test, unique } from './app';

const LONG = 'Pick up the prescription from the pharmacy on Main Street and ask about the refill for next time';

/** A list shown in category sections, so each task with none offers a "Category" button on its row. */
async function sections(page: Page, tasks: string[]) {
  await newList(page, tasks);
  await page.getByRole('button', { name: 'List options' }).click();
  await page.getByRole('menuitem', { name: /Add categories/ }).click();
  await page.getByPlaceholder('New category').fill('Food');
  await page.keyboard.press('Enter');
  await page.getByRole('button', { name: 'Done', exact: true }).click();
  await expect(row(page, tasks[0]).locator('.cat-assign')).toBeVisible();
}

test('a long title keeps most of the row on a phone', async ({ page }, info) => {
  test.skip(!info.project.use.hasTouch, 'phones only');
  await sections(page, [LONG]);
  const line = (await row(page, LONG).locator('.task-line').boundingBox())!;
  const title = (await row(page, LONG).locator('.title').boundingBox())!;
  const category = (await row(page, LONG).locator('.cat-assign').boundingBox())!;
  expect(title.width).toBeGreaterThan(line.width * 0.55);
  expect(category.y).toBeGreaterThanOrEqual(title.y + title.height - 1); // under it, not beside it
});

test('every row of a long list of places keeps its own height', async ({ page }, info) => {
  await newList(page, ['A', 'B', 'C', 'D', 'E', 'F', 'G', 'H', 'I', 'J', LONG, 'Mover']);
  const line = row(page, 'Mover').locator('.task-line');
  if (info.project.use.hasTouch) await line.dispatchEvent('contextmenu');
  else {
    await line.hover();
    await row(page, 'Mover').locator('.row-more').click();
  }
  await page.locator('.sheet button', { hasText: 'Move…' }).click();
  await expect(page.locator('.place-row').first()).toBeVisible();
  const boxes = await page.locator('.place-row').evaluateAll((els) => els.map((e) => ({ top: e.getBoundingClientRect().top, bottom: e.getBoundingClientRect().bottom, needs: e.scrollHeight, has: e.clientHeight })));
  for (let i = 0; i < boxes.length; i++) {
    expect(boxes[i].needs, `row ${i} holds its text`).toBeLessThanOrEqual(boxes[i].has + 1);
    if (i > 0) expect(boxes[i].top, `row ${i} starts below the one before`).toBeGreaterThanOrEqual(boxes[i - 1].bottom - 1);
  }
});

test('a long list name in the sidebar ends in …, inside the sidebar', async ({ page }, info) => {
  test.skip(!!info.project.use.hasTouch, 'computers only');
  const name = unique('A list with a really very long name that cannot possibly fit beside the page');
  await page.goto('/#/');
  await add(page, 'New list name', name);
  const label = page.locator('.sidebar .side-name', { hasText: name });
  await expect(label).toBeVisible();
  const side = (await page.locator('.sidebar').boundingBox())!;
  const box = (await label.boundingBox())!;
  expect(box.x + box.width).toBeLessThanOrEqual(side.x + side.width);
  expect(await label.evaluate((e) => e.scrollWidth > e.clientWidth)).toBe(true);
});

test('a sheet is in the middle of a computer screen and at the foot of a phone', async ({ page }, info) => {
  await newList(page, ['Milk']);
  await page.getByRole('button', { name: 'List options' }).click();
  await page.getByRole('menuitem', { name: 'Add several…' }).click();
  await page.waitForTimeout(400);
  const box = (await page.locator('.sheet').boundingBox())!;
  const height = page.viewportSize()!.height;
  if (info.project.use.hasTouch) expect(Math.abs(box.y + box.height - height)).toBeLessThan(2);
  else expect(Math.abs(box.y + box.height / 2 - height / 2)).toBeLessThan(2);
  // and what scrolls under its ✕ does not show through it
  expect(await page.locator('.sheet-close').evaluate((e) => getComputedStyle(e).backgroundColor)).not.toBe('rgba(0, 0, 0, 0)');
});

// Midnight is staged in the past, as the server refuses changes stamped in its future, but only an hour or so back, as the
// app refuses changes stamped more than a day ahead of the device. So: the zone where the last full hour was midnight.
const midnight = Math.floor(Date.now() / 3_600_000) * 3_600_000;
const ahead = ((36 - new Date(midnight).getUTCHours()) % 24) - 12; // hours ahead of UTC
const zone = ahead === 0 ? 'UTC' : `Etc/GMT${ahead > 0 ? '-' : '+'}${Math.abs(ahead)}`; // the Etc names have the sign reversed

test.describe('over midnight', () => {
  test.use({ timezoneId: zone });

  test('a task due today is yesterday\'s once the day turns with the app open', async ({ page }) => {
    await page.clock.install({ time: new Date(midnight - 120_000) });
    await newList(page, ['Bins']);
    await row(page, 'Bins').locator('.task-main').click();
    await page.locator('.date-chips .chip-btn', { hasText: 'Today' }).click();
    await page.locator('.sheet-close').click();
    await expect(row(page, 'Bins').locator('.chips')).toContainText('Today');
    await page.clock.fastForward('05:00');
    await expect(row(page, 'Bins').locator('.chips')).toContainText('Yesterday');
  });
});

test('on a narrow phone no page title is broken in the middle of its word', async ({ page }, info) => {
  test.skip(!info.project.use.hasTouch, 'phones only');
  await page.setViewportSize({ width: 320, height: 640 });
  for (const hash of ['today', 'upcoming', 'important', 'reminders/due', 'settings', 'trash', 'stats', 'search', 'help']) {
    await page.goto(`/#/${hash}`);
    const title = page.locator('.bar-title');
    if (!(await title.count())) continue;
    await expect(title).toBeVisible();
    // A word broken in two is narrower than the word: measure it unbroken and see that it fits.
    const over = await title.evaluate((e: HTMLElement) => {
      const room = e.getBoundingClientRect().width;
      const probe = e.cloneNode(true) as HTMLElement;
      probe.style.cssText = 'position:absolute;width:min-content;overflow-wrap:normal;display:block;flex:none';
      e.parentElement!.append(probe);
      const word = probe.getBoundingClientRect().width;
      probe.remove();
      return word - room;
    });
    expect(over, `${hash}: the longest word fits`).toBeLessThanOrEqual(1);
  }
});

test('the message stays out of the way of a pop-up\'s title on a phone', async ({ page }, info) => {
  test.skip(!info.project.use.hasTouch, 'phones only');
  await newList(page, ['Milk']);
  await row(page, 'Milk').locator('.task-main').click();
  await page.getByRole('button', { name: '+ Add reminder' }).click();
  await page.locator('.rem-popup .when-item').first().click();
  await expect(page.locator('.toast')).toBeVisible();
  await page.locator('.rem-text').click();
  await page.locator('.sheet.popup .sheet-close').click({ trial: true }); // nothing lies over its ✕
});
