// A UX review aid, not a regression test: skipped unless REVIEW=1 (./safari.sh passes it through when set). Visits the
// main screens on every device, in light and dark, writes a screenshot of each to out/review/ and measures things a
// reader would otherwise have to eyeball: sideways scrolling, tap targets too small to hit, text cut off.
import { mkdirSync, writeFileSync } from 'node:fs';
import { newList, row, test } from './app';

test.skip(!process.env.REVIEW, 'only for a UX review (REVIEW=1)');

const screens: [string, string][] = [
  ['home', '#/'], ['today', '#/today'], ['upcoming', '#/upcoming'], ['important', '#/important'], ['search', '#/search'],
  ['reminders', '#/reminders'], ['settings', '#/settings'], ['sharing', '#/settings/sharing'], ['trash', '#/trash'],
  ['stats', '#/stats'], ['help', '#/help'], ['activity', '#/activity'], ['done', '#/done'],
];

for (const scheme of ['light', 'dark'] as const) {
  test(`review (${scheme})`, async ({ page }, info) => {
    test.setTimeout(240_000);
    const dev = info.project.name;
    const dir = `out/review/${dev}-${scheme}`;
    mkdirSync(dir, { recursive: true });
    await page.emulateMedia({ colorScheme: scheme, reducedMotion: 'reduce' });
    const mobile = !!info.project.use.hasTouch;
    const report: Record<string, unknown> = {};
    const shot = async (name: string) => {
      await page.waitForTimeout(500);
      await page.screenshot({ path: `${dir}/${name}.png` });
      report[name] = await page.evaluate((min) => {
        const doc = document.documentElement;
        const small: string[] = [];
        for (const el of document.querySelectorAll<HTMLElement>('a[href], button, input:not([type=hidden]), [role=button], [role=menuitem], select')) {
          const r = el.getBoundingClientRect();
          const cs = getComputedStyle(el);
          if (r.width === 0 || r.height === 0 || cs.visibility === 'hidden' || cs.display === 'none') continue;
          if (r.bottom < 0 || r.top > innerHeight || r.right < 0 || r.left > innerWidth) continue;
          if (r.width < min || r.height < min) small.push(`${(el.getAttribute('aria-label') ?? el.textContent ?? el.tagName).trim().slice(0, 28)} ${Math.round(r.width)}×${Math.round(r.height)}`);
        }
        const clipped: string[] = [];
        for (const el of document.querySelectorAll<HTMLElement>('body *')) {
          if (el.scrollWidth > el.clientWidth + 2 && ['hidden', 'clip'].includes(getComputedStyle(el).overflowX) && el.clientWidth > 0 && getComputedStyle(el).textOverflow !== 'ellipsis') clipped.push(`${el.tagName.toLowerCase()}.${el.className}`.slice(0, 40));
        }
        return { sideways: doc.scrollWidth - doc.clientWidth, small, clipped: clipped.slice(0, 6) };
      }, mobile ? 44 : 24);
    };

    const name = await newList(page, ['Milk', 'Eggs', 'Call the dentist', 'Renew passport']);
    await row(page, 'Eggs').locator('.task-main').click();
    await page.locator('.date-chips .pick-date').click();
    await page.locator('.sheet.popup [aria-label="Previous month"]').click();
    await page.locator('.sheet.popup .cal-day').nth(10).click();
    await page.locator('.sheet-close').click();
    await row(page, 'Milk').locator('input.check').click();
    await shot('list');
    await page.getByRole('button', { name: 'List options' }).click();
    await shot('list-menu');
    await page.keyboard.press('Escape');
    await row(page, 'Call the dentist').locator('.task-main').click();
    await shot('task-details');
    await page.getByRole('button', { name: '+ Add reminder' }).click().catch(() => {});
    await shot('reminder-popup');
    await page.getByRole('button', { name: /Pick date & time/ }).click().catch(() => {});
    await shot('reminder-picker');
    await page.keyboard.press('Escape');
    void name;
    for (const [n, hash] of screens) {
      await page.goto(`/${hash}`);
      await shot(n);
    }
    writeFileSync(`${dir}/report.json`, JSON.stringify(report, null, 1));
  });
}
