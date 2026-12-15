// The install banner is one slim strip on an Android phone. An iPhone's carries one more line, because reminders
// only work there once the app is on the Home Screen, so that one is checked for saying so instead.
import { expect, test } from './app';

test('the install banner stays slim on a phone', async ({ page }, info) => {
  test.skip(!info.project.use.hasTouch, 'phones only');
  await page.goto('/#/');
  const banner = page.locator('aside.install-banner');
  if (!(await banner.isVisible().catch(() => false))) test.skip(true, 'not offered in this browser');
  const box = (await banner.boundingBox())!;
  if (info.project.name === 'iphone') await expect(banner).toContainText('reminders only arrive once ToDone is on your Home Screen');
  else expect(box.height, 'banner height').toBeLessThanOrEqual(110);
});
