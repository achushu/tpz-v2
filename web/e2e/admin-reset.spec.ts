// Reset competition takes the organizer's password, checked by the server
// (13.10, 21.9), and a competitor is merged from its own Edit form (13.1).
import { test, expect, type Page } from '@playwright/test';
import { resolve } from 'node:path';
import { Server, root } from './server';

test('organizer: a reset needs the password; Merge is in the competitor\'s Edit form', async ({ browser }) => {
  test.setTimeout(120_000);
  const server = new Server(18222);
  const context = await browser.newContext({ viewport: { width: 1366, height: 768 } });
  try {
    server.setup(resolve(root, 'examples', 'sample-competition.yaml'), [{ key: 'ring-1', judges: 10 }], {});
    await server.start();
    const page: Page = await context.newPage();
    page.on('pageerror', (e) => console.log(`page error: ${e.message}`));
    await page.goto(server.url + '/admin#setup');
    await page.getByTestId('signin-name').fill('organizer');
    await page.getByTestId('signin-password').fill('correct horse battery');
    await page.getByTestId('signin-submit').click();
    await expect(page.getByTestId('connection')).toHaveAttribute('data-state', 'connected', { timeout: 15_000 });
    await page.getByTestId('status-running').click();
    await expect(page.getByTestId('comp-status')).toHaveText('running');

    // ---- the reset: nothing without the password ----
    const dialog = page.getByTestId('reset-confirm');
    await page.getByTestId('reset-competition').click();
    await expect(dialog.getByTestId('reset-password')).toBeFocused();
    await expect(dialog.getByTestId('confirm-yes')).toBeDisabled();
    // A wrong password: the dialog stays and says so, the field is emptied, nothing is reset.
    await dialog.getByTestId('reset-password').fill('a guess at it');
    await dialog.getByTestId('confirm-yes').click();
    await expect(dialog.getByTestId('reset-error')).toHaveText('That password is wrong. Nothing was reset.');
    await expect(dialog.getByTestId('reset-password')).toHaveValue('');
    await expect(dialog.getByTestId('confirm-yes')).toBeDisabled();
    await expect(page.getByTestId('comp-status')).toHaveText('running');
    // A click outside does not close a dialog that is typed into; Cancel does, and resets nothing.
    await dialog.getByTestId('confirm-no').click();
    await expect(dialog).toHaveCount(0);
    await expect(page.getByTestId('reset-done')).toHaveCount(0);
    await expect(page.getByTestId('comp-status')).toHaveText('running');
    // The dialog opens empty again, and the right password resets, with Enter.
    await page.getByTestId('reset-competition').click();
    await expect(dialog.getByTestId('reset-password')).toHaveValue('');
    await expect(dialog.getByTestId('reset-error')).toHaveCount(0);
    await dialog.getByTestId('reset-password').fill('correct horse battery');
    await dialog.getByTestId('reset-password').press('Enter');
    await expect(dialog).toHaveCount(0);
    await expect(page.getByTestId('reset-done')).toBeVisible();
    await expect(page.getByTestId('comp-status')).toHaveText('setup');

    // ---- Merge is in the Edit form, not on the row ----
    await page.getByTestId('nav-roster').click();
    const row = page.getByTestId('competitor-s-311');
    await expect(row.getByTestId('edit-s-311')).toBeVisible();
    await expect(row.getByTestId('merge-s-311')).toHaveCount(0);
    await row.getByTestId('edit-s-311').click();
    const form = page.getByTestId('competitor-form');
    await form.getByTestId('merge-s-311').click();
    await expect(form).toHaveCount(0);
    const merge = page.getByTestId('merge-dialog');
    await expect(merge).toContainText('Merge');
    await expect(merge.getByTestId('merge-into').locator('option[value]')).not.toHaveCount(0);
    // Into a competitor of no event of theirs: two entries of one event are not made one.
    await merge.getByTestId('merge-into-search').fill('calloway');
    await expect(merge.getByTestId('merge-into').locator('option:checked')).toHaveText('Aiden Calloway #101 · Harbor Wushu');
    await merge.getByTestId('confirm-yes').click();
    await expect(merge).toHaveCount(0);
    // Retired, the competitor leaves the list until the retired are shown.
    await expect(row).toHaveCount(0);
    await page.getByTestId('roster').getByRole('checkbox').check();
    await expect(row).toHaveClass(/retired/);
    // A competitor that is retired is merged into nothing: its form has no Merge.
    await row.getByTestId('edit-s-311').click();
    await expect(form).toBeVisible();
    await expect(form.getByTestId('merge-s-311')).toHaveCount(0);
    // Nor has the form of a competitor being added.
    await form.getByTestId('form-name').press('Escape');
    await page.getByTestId('competitor-add').click();
    await expect(form.locator('[data-testid^="merge-"]')).toHaveCount(0);
  } finally {
    await context.close();
    await server.dispose();
  }
});
