// The organizer's password (21.8): changed from the System page with the
// current one, which signs the account's other devices out; and set at the
// server machine with `tpz passwd`, without the current one, while the server
// runs, which signs out every device.
import { test, expect, type Browser, type Page } from '@playwright/test';
import { spawnSync } from 'node:child_process';
import { Server, binary } from './server';

const laptop = { width: 1366, height: 768 };

async function admin(browser: Browser, server: Server): Promise<Page> {
  const context = await browser.newContext({ viewport: laptop });
  const page = await context.newPage();
  page.on('pageerror', (e) => console.log(`page error: ${e.message}`));
  await page.goto(server.url + '/admin#system');
  return page;
}

async function signIn(page: Page, password: string): Promise<void> {
  await page.getByTestId('signin-name').fill('organizer');
  await page.getByTestId('signin-password').fill(password);
  await page.getByTestId('signin-submit').click();
}

async function change(page: Page, current: string, password: string, repeat = password): Promise<void> {
  await page.getByTestId('account-current').fill(current);
  await page.getByTestId('account-new').fill(password);
  await page.getByTestId('account-repeat').fill(repeat);
  await page.getByTestId('account-change').click();
}

test('organizer: the password is changed with the current one, and set again at the server machine', async ({ browser }) => {
  test.setTimeout(120_000);
  const server = new Server(18150);
  await server.start();
  const pages: Page[] = [];
  try {
    const office = await admin(browser, server);
    pages.push(office);
    await expect(office.getByTestId('first-start')).toBeVisible();
    await signIn(office, 'correct horse battery');
    await expect(office.getByTestId('account')).toBeVisible();
    // A second device signed in with the same account.
    const other = await admin(browser, server);
    pages.push(other);
    await expect(other.getByTestId('sign-in')).toBeVisible();
    await signIn(other, 'correct horse battery');
    await expect(other.getByTestId('connection')).toHaveAttribute('data-state', 'connected', { timeout: 15_000 });

    // ---- what changes nothing ----
    const message = office.getByTestId('account-message');
    await change(office, 'correct horse battery', 'short');
    await expect(message).toHaveText('The password must be at least 8 characters.');
    await change(office, 'correct horse battery', 'new password here', 'new password there');
    await expect(message).toHaveText('The two new passwords are not the same.');
    await change(office, 'a guess at it', 'new password here');
    await expect(message).toHaveText('The current password is wrong.');
    await expect(message).toHaveAttribute('data-ok', 'no');
    await expect(other.getByTestId('organizer')).toBeVisible();

    // ---- the change: this device stays, the other is back at the sign-in ----
    await change(office, 'correct horse battery', 'new password here');
    await expect(message).toHaveAttribute('data-ok', 'yes');
    await expect(office.getByTestId('account-current')).toHaveValue('');
    await expect(other.getByTestId('sign-in')).toBeVisible({ timeout: 15_000 });
    await expect(office.getByTestId('organizer')).toBeVisible();
    await expect(office.getByTestId('connection')).toHaveAttribute('data-state', 'connected', { timeout: 15_000 });
    await signIn(other, 'correct horse battery');
    await expect(other.getByTestId('signin-error')).toBeVisible();
    await signIn(other, 'new password here');
    await expect(other.getByTestId('organizer')).toBeVisible();

    // ---- forgotten: set at the server machine, the server running ----
    const r = spawnSync(binary, ['passwd', '-location', server.location], { input: 'a third password\n', encoding: 'utf8' });
    expect(r.status, r.stderr).toBe(0);
    expect(r.stdout).toContain('"organizer"');
    expect(r.stdout).toContain('2 of its sessions ended');
    expect(r.stdout + r.stderr).not.toContain('a third password');
    // The server finds the sessions gone at its next tick and closes their connections.
    await expect(office.getByTestId('sign-in')).toBeVisible({ timeout: 30_000 });
    await expect(other.getByTestId('sign-in')).toBeVisible({ timeout: 30_000 });
    await signIn(office, 'new password here');
    await expect(office.getByTestId('signin-error')).toBeVisible();
    await signIn(office, 'a third password');
    await expect(office.getByTestId('organizer')).toBeVisible();
    await expect(office.getByTestId('account')).toBeVisible();
  } finally {
    for (const p of pages) await p.context().close();
    await server.dispose();
  }
});
