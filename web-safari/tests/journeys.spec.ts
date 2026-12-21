import { add, expect, listMenu, newList, row, serverTitles, signIn, test, unique } from './app';

test('adds a list and tasks, ticks one, and it all reaches the server', async ({ page }) => {
  const milk = unique('Milk');
  await newList(page, [milk]);
  await row(page, milk).locator('input.check').click();
  await expect(row(page, milk).locator('input.check')).toBeChecked();
  await expect.poll(() => serverTitles(page)).toContain(milk);
  await page.reload();
  await expect(row(page, milk).locator('input.check')).toBeChecked();
});

test('finishes a parent when its last open subtask is deleted, and Undo reopens it', async ({ page }) => {
  const parent = unique('Party');
  await newList(page, [parent]);
  // Its own page, where subtasks are added (tapping a task with nothing under it opens its details instead).
  const id = await row(page, parent).getAttribute('data-id');
  await page.goto(`${page.url()}/z/${id}`);
  await add(page, /New task under/, 'first');
  await add(page, /New task under/, 'second');
  await row(page, 'first').locator('input.check').click();
  await listMenu(page, 'Select tasks');
  await row(page, 'second').locator('input.select').check();
  await page.getByRole('button', { name: 'Delete the selected tasks' }).click();
  await expect(page.locator('.toast')).toContainText('also done');
  await page.locator('.toast .link').click();
  await expect(row(page, 'second')).toBeVisible();
});

test('Select tasks from the list menu picks everything showing', async ({ page }) => {
  await newList(page, ['one', 'two', 'three']);
  await listMenu(page, 'Select tasks');
  await expect(page.locator('.select-bar .count')).toHaveText('Pick tasks');
  await page.getByRole('button', { name: 'Select all' }).click();
  await expect(page.locator('.select-bar .count')).toHaveText('3 selected');
  await page.getByRole('button', { name: 'Cancel selecting' }).click();
  await expect(page.locator('.select-bar')).toHaveCount(0);
});

test('keeps what was typed offline and sends it on reconnect', async ({ page, context }) => {
  await newList(page, ['before']);
  const offline = unique('offline');
  await context.setOffline(true);
  await add(page, 'New task', offline);
  await expect(row(page, offline)).toBeVisible();
  await context.setOffline(false);
  await expect.poll(() => serverTitles(page), { timeout: 20_000 }).toContain(offline);
});

test('opens with no network after one visit, with what was added', async ({ page, context }) => {
  const kept = unique('kept');
  await newList(page, [kept]);
  // Sent to the server means it was written on this device first, so the reload below cannot race the save to disk.
  await expect.poll(() => serverTitles(page), { timeout: 20_000 }).toContain(kept);
  await page.evaluate(() => navigator.serviceWorker.ready.then(() => true));
  await page.reload(); // now under the service worker
  await expect(row(page, kept)).toBeVisible();
  await context.setOffline(true);
  await page.reload();
  await expect(row(page, kept)).toBeVisible();
  await context.setOffline(false);
});

test('shows another device’s change without a reload', async ({ page, browser }, info) => {
  const name = await newList(page, ['mine']);
  const other = await browser.newContext(info.project.use);
  await signIn(other);
  const second = await other.newPage();
  await second.goto(page.url());
  await expect(row(second, 'mine')).toBeVisible();
  const theirs = unique('from the other');
  await add(second, 'New task', theirs);
  await expect(row(page, theirs), name).toBeVisible({ timeout: 20_000 });
  await other.close();
});

test('opens a task’s details, keeps the new name, and closes with Escape', async ({ page }) => {
  await newList(page, ['rename me']);
  await row(page, 'rename me').locator('.task-main').click();
  const sheet = page.getByRole('dialog');
  await expect(sheet).toBeVisible();
  const name = sheet.getByRole('textbox').first();
  await name.fill('renamed');
  await name.press('Tab');
  await page.keyboard.press('Escape');
  await expect(page.getByRole('dialog')).toHaveCount(0);
  await expect(row(page, 'renamed')).toBeVisible();
});

test('sends a signed-out visitor to sign in', async ({ page, context }) => {
  await context.clearCookies();
  await page.goto('/');
  await expect(page.getByRole('link', { name: /sign in/i }).or(page.getByRole('button', { name: /sign in/i })).first()).toBeVisible();
});

test('nothing makes the page scroll sideways', async ({ page }) => {
  await newList(page, [`a very long task name ${'without-any-breaks'.repeat(8)}`, 'short']);
  for (const hash of ['', '#/today', '#/settings']) {
    if (hash) await page.goto(`/${hash}`);
    const over = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
    expect(over, hash || 'the list').toBeLessThanOrEqual(0);
  }
});

test('keeps tasks on top, and the bar for selected tasks fits the screen', async ({ page }) => {
  await newList(page, ['third', 'second', 'first']);
  await listMenu(page, 'Select tasks');
  await row(page, 'third').locator('input.select').check();
  const over = await page.locator('.select-bar').evaluate((bar) => [...bar.querySelectorAll('button')].filter((b) => b.getBoundingClientRect().right > innerWidth || b.getBoundingClientRect().left < 0).length);
  expect(over, 'buttons off the screen').toBe(0);
  await page.getByRole('button', { name: /^On top/ }).click();
  await expect(page.locator('ul.tasks > li.task .title').first()).toHaveText('third');
  await expect(row(page, 'third').getByRole('img', { name: 'Kept on top' })).toBeVisible();
});
