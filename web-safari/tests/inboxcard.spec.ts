// The Inbox card with Today, Upcoming and Important, in Safari's engine: four cards that fit on a phone, no repeat among
// the lists, checked by axe in light and dark, and photographed.
import AxeBuilder from '@axe-core/playwright';
import { add, expect, test } from './app';

for (const scheme of ['light', 'dark'] as const) {
  test(`the Inbox is a card beside Today, Upcoming and Important and fits (${scheme})`, async ({ page }, info) => {
    await page.emulateMedia({ colorScheme: scheme, reducedMotion: 'reduce' });
    await page.goto('/#/');
    const inboxCard = page.locator('.views a.view-card', { hasText: 'Inbox' });
    if ((await inboxCard.count()) === 0) {
      await add(page, 'New list name', 'Inbox');
      await page.goto('/#/');
    }
    await expect(page.locator('.views a.view-card .view-name')).toHaveText(['Today', 'Upcoming', 'Important', 'Inbox']);

    // The list the card opens is not repeated among the lists below.
    const href = await inboxCard.first().getAttribute('href');
    expect(href).toMatch(/^#\/l\//);
    await expect(page.locator(`a.list-card[href="${href}"]`)).toHaveCount(0);

    // Nothing runs off the side of the screen.
    const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
    expect(overflow).toBeLessThanOrEqual(0);
    const cards = await page.locator('.views a.view-card').evaluateAll((els) =>
      els.map((el) => {
        const name = el.querySelector('.view-name') as HTMLElement;
        return {
          top: Math.round(el.getBoundingClientRect().top),
          over: el.scrollWidth - el.clientWidth,
          nameOver: name.scrollWidth - name.clientWidth,
          oneLine: name.getBoundingClientRect().height < parseFloat(getComputedStyle(name).lineHeight || '0') * 1.5 || name.getBoundingClientRect().height < parseFloat(getComputedStyle(name).fontSize) * 2,
        };
      }),
    );
    // All four are in one row, and each name is whole, on one line.
    expect(new Set(cards.map((c) => c.top)).size, 'one row').toBe(1);
    for (const c of cards) {
      expect(c.over).toBeLessThanOrEqual(0);
      expect(c.nameOver).toBeLessThanOrEqual(0);
      expect(c.oneLine).toBe(true);
    }

    await page.screenshot({ path: info.outputPath(`${scheme}-home.png`) });
    const r = await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa']).analyze();
    expect(r.violations.map((v) => `${v.id}: ${v.nodes[0].target.join(' ')}`)).toEqual([]);

    // It opens the Inbox.
    await inboxCard.first().click();
    await expect(page).toHaveURL(/#\/l\//);
    await expect(page.getByRole('heading', { name: 'Inbox' })).toBeVisible();
  });
}
