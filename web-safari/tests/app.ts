// Signing in and the few things every test does.
import { expect, test as base, type BrowserContext, type Page } from '@playwright/test';

const users = JSON.parse(process.env.TODONE_USERS ?? '{}') as Record<string, { id: string; token: string }>;

export async function signIn(context: BrowserContext, who = 'sam'): Promise<void> {
  await context.addCookies([{ name: 'todone_session', value: users[who].token, url: process.env.TODONE_BASE! }]);
}

/** Fails a test on an error the page did not handle. */
export const test = base.extend<{ errors: string[] }>({
  errors: [
    async ({ page, context }, use, info) => {
      // OPEN QUESTION (2026-12-01): in the desktop profile of Playwright's Linux WebKit, the Settings page stops
      // responding altogether once the app asks for this browser's push subscription. It is not known whether real
      // Safari on a Mac does. Answered with "none" here so the rest of Settings can be tested; remove this once it
      // has been tried on a Mac.
      if (info.project.name === 'mac') await context.addInitScript(() => { if (window.PushManager) PushManager.prototype.getSubscription = async () => null; });
      const errors: string[] = [];
      // WebKit reports a request that failed for want of a network (or was cut off by a reload) as a page error with
      // this wording, though the app catches it. Everything else counts.
      page.on('pageerror', (e) => void (e.message.includes('due to access control checks') || errors.push(e.message)));
      await signIn(context);
      await use(errors);
      expect(errors, 'errors the page did not handle').toEqual([]);
    },
    { auto: true },
  ],
});
export { expect };

let n = 0;
export const unique = (name: string): string => `${name} ${Date.now().toString(36)}-${n++}`;

export async function add(page: Page, label: string | RegExp, text: string): Promise<void> {
  const box = page.getByRole('textbox', { name: label });
  await box.fill(text);
  await box.press('Enter');
}

/** A new list, opened, holding these tasks (the first given ends up at the bottom). */
export async function newList(page: Page, tasks: string[] = []): Promise<string> {
  const name = unique('Safari');
  await page.goto('/#/');
  await add(page, 'New list name', name);
  if (!/#\/l\//.test(page.url())) await page.getByText(name, { exact: true }).first().click();
  await expect(page).toHaveURL(/#\/l\//);
  for (const t of tasks) {
    await add(page, 'New task', t);
    await expect(row(page, t)).toBeVisible();
  }
  return name;
}

export const row = (page: Page, title: string) => page.locator('li.task', { has: page.locator(':scope > .task-line .title', { hasText: title }) });

/** The titles the server holds for this person, so a test can tell what really got there. */
export async function serverTitles(page: Page): Promise<string[]> {
  const res = await page.request.post('/api/sync/pull', { data: { cursors: {} } });
  const body = (await res.json()) as { entities: { type: string; fields: Record<string, { value: unknown }> }[] };
  return body.entities.filter((e) => e.type === 'task' && e.fields.deleted?.value !== true).map((e) => String(e.fields.title?.value));
}

/** Open the list's ⋯ menu and turn to the page that has this item: longer groups are pages of their own, with Back. */
export const openMenuAt = async (page: Page, item: string | RegExp) => {
  await page.getByRole('button', { name: 'List options' }).click();
  const wanted = page.getByRole('menuitem', { name: item });
  await expect(page.locator('.menu [role^=menuitem]').first()).toBeVisible();
  if (await wanted.count()) return wanted;
  const pages = await page.locator('.menu [data-page]').evaluateAll((els) => els.map((e) => e.getAttribute('data-page')!));
  for (const id of pages) {
    await page.locator(`.menu [data-page="${id}"]`).click();
    if (await wanted.count()) return wanted;
    await page.locator('.menu [data-back]').click();
  }
  throw new Error(`nothing in the list menu says ${item}`);
};

export const listMenu = async (page: Page, item: string | RegExp) => {
  await (await openMenuAt(page, item)).click();
};
