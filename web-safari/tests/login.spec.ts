// Signing in with a username and password (the server runs with AUTH_MODE=local, as lena). The sign-in page is plain
// HTML the server writes, so what matters in a real engine is that it can be used on a phone: fields big enough to press,
// text big enough that iPhone Safari does not zoom in on focus, nothing wider than the screen, and the password manager's
// hints present.
import type { Page } from '@playwright/test';
import { expect, test } from './app';

const PASSWORD = 'a long test password';

test.beforeEach(async ({ context }) => {
  await context.clearCookies(); // the harness signs in as someone else
});

const fits = (page: Page) => page.evaluate(() => document.documentElement.scrollWidth <= innerWidth);

test('the sign-in page can be used on this device', async ({ page }) => {
  await page.goto('/auth/login');
  const user = page.getByLabel('Username');
  const pass = page.getByLabel('Password');
  await expect(user).toHaveAttribute('autocomplete', 'username');
  await expect(pass).toHaveAttribute('autocomplete', 'current-password');
  expect(await fits(page)).toBe(true);
  for (const el of [user, pass, page.getByRole('button', { name: 'Sign in' })]) {
    const box = (await el.boundingBox())!;
    expect(box.height, 'tall enough to press').toBeGreaterThanOrEqual(43.5);
    expect(box.x + box.width, 'inside the screen').toBeLessThanOrEqual(page.viewportSize()!.width);
  }
  // iPhone Safari zooms into a field whose text is under 16px.
  for (const el of [user, pass]) expect(await el.evaluate((e) => parseFloat(getComputedStyle(e).fontSize))).toBeGreaterThanOrEqual(16);
  expect(await page.locator('body').evaluate((e) => getComputedStyle(e).color)).not.toBe(await page.locator('body').evaluate((e) => getComputedStyle(e).backgroundColor));
});

test('a wrong password says so, and the right one opens the app', async ({ page }) => {
  await page.goto('/auth/login?return=%2F%23%2Fsettings');
  await page.getByLabel('Username').fill('lena');
  await page.getByLabel('Password').fill('not the password');
  await page.getByRole('button', { name: 'Sign in' }).click();
  await expect(page.getByRole('alert')).toContainText("That username and password don't match.");
  await expect(page.getByLabel('Username')).toHaveValue('lena'); // kept, so only the password is typed again
  await page.getByLabel('Password').fill(PASSWORD);
  await page.getByRole('button', { name: 'Sign in' }).click();
  await expect(page).toHaveURL(/#\/settings/);
  // Settings offers a password change only on a server that keeps passwords.
  await expect(page.getByRole('heading', { name: 'Password' })).toBeVisible();
});

test('an admin can add a person and is handed a link', async ({ page }, info) => {
  await page.goto('/auth/login');
  await page.getByLabel('Username').fill('Lena');
  await page.getByLabel('Password').fill(PASSWORD);
  await page.getByRole('button', { name: 'Sign in' }).click();
  await page.goto('/#/admin');
  const name = `kim${Date.now().toString(36)}`.slice(0, 20) + info.project.name.slice(0, 3);
  await page.getByLabel('Username').fill(name);
  await page.getByRole('button', { name: 'Add and get a link' }).click();
  const link = page.getByRole('textbox', { name: 'Sign-in link' });
  await expect(link).toHaveValue(/\/auth\/link\//);
  // The person opens it in their own browser and chooses a password.
  const url = await link.inputValue();
  await page.context().clearCookies();
  await page.goto(url);
  await page.getByLabel('New password', { exact: true }).fill('kims own password');
  await page.getByLabel('Type it again').fill('kims own password');
  await page.getByRole('button', { name: 'Save and sign in' }).click();
  await expect(page).toHaveURL(/\/#?\/?$/);
  await expect(page.getByRole('textbox', { name: 'New list name' })).toBeVisible();
  // The link was spent.
  await page.context().clearCookies();
  await page.goto(url);
  await expect(page.getByText('This link has expired')).toBeVisible();
});

test('an admin can rename and block someone, who is then refused until unblocked', async ({ page }, info) => {
  const signInAs = async (who: string, password: string) => {
    await page.context().clearCookies();
    await page.goto('/auth/login');
    await page.getByLabel('Username').fill(who);
    await page.getByLabel('Password').fill(password);
    await page.getByRole('button', { name: 'Sign in' }).click();
  };
  const card = (who: string) => page.locator('li.admin-person').filter({ hasText: who });

  // Lena adds someone, who chooses a password from the link.
  await signInAs('lena', PASSWORD);
  await page.goto('/#/admin');
  const name = `nia${Date.now().toString(36)}`.slice(0, 20) + info.project.name.slice(0, 3);
  await page.getByLabel('Username').fill(name);
  await page.getByRole('button', { name: 'Add and get a link' }).click();
  const url = await page.getByRole('textbox', { name: 'Sign-in link' }).inputValue();
  await page.context().clearCookies();
  await page.goto(url);
  await page.getByLabel('New password', { exact: true }).fill('nias own password');
  await page.getByLabel('Type it again').fill('nias own password');
  await page.getByRole('button', { name: 'Save and sign in' }).click();
  await expect(page.getByRole('textbox', { name: 'New list name' })).toBeVisible();

  // Lena changes the name shown for her, then blocks her.
  await signInAs('lena', PASSWORD);
  await page.goto('/#/admin');
  await card(name).getByRole('button', { name: 'Change name' }).click();
  await page.getByLabel(`Name for ${name}`).fill('Nia Park');
  await page.getByRole('button', { name: 'Save' }).click();
  await expect(card(name).getByText('Nia Park')).toBeVisible();
  await card(name).getByRole('button', { name: 'Block' }).click();
  await expect(card(name).getByText('blocked')).toBeVisible();

  // Blocked, she cannot sign in, even with the right password.
  await signInAs(name, 'nias own password');
  await expect(page.getByRole('alert')).toContainText('An admin has turned off your access');

  // Unblocked, she can.
  await signInAs('lena', PASSWORD);
  await page.goto('/#/admin');
  await card(name).getByRole('button', { name: 'Unblock' }).click();
  await expect(card(name).getByRole('button', { name: 'Block' })).toBeVisible();
  await signInAs(name, 'nias own password');
  await expect(page.getByRole('textbox', { name: 'New list name' })).toBeVisible();
});
