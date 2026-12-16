// Dates written into a new task's words are picked out in real browsers too: the preview says what was understood,
// the saved task has the date without the words in its title, and what only looks like a date is left alone.
import { expect, newList, row, serverTitles, test } from './app';

test('next month, a part of the day, every other Tuesday and remind me are understood as typed', async ({ page }) => {
  await newList(page);
  const box = page.getByRole('textbox', { name: 'New task' });

  await box.fill('Pay rent next month');
  await expect(page.locator('.quick-preview .quick-title')).toHaveText('Pay rent');
  await expect(page.locator('.quick-doubt')).toContainText('I took “next month” to mean');
  await box.press('Enter');
  await expect(row(page, 'Pay rent')).toBeVisible();

  await box.fill('Gym tomorrow morning');
  await expect(page.locator('.quick-doubt')).toContainText('I used 9:00 AM');
  await box.press('Enter');

  await box.fill('Take out the trash every other tuesday');
  await expect(page.locator('.quick-preview')).toContainText('Every 2 weeks on Tue');
  await box.press('Enter');

  await box.fill('Remind me to call mom friday');
  await box.press('Enter');

  // What only looks like a date is not changed.
  await box.fill('Buy 2 may flowers');
  await expect(page.locator('.quick-preview')).toHaveCount(0);
  await box.press('Enter');

  await expect.poll(() => serverTitles(page)).toEqual(expect.arrayContaining(['Pay rent', 'Gym', 'Take out the trash', 'Call mom', 'Buy 2 may flowers']));
});
