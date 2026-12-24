// The organizer application's layout: the pages grouped by what the
// organizer is doing, the System page beside the competition's own, each
// setting on the page its effect shows on, the competition's status and its
// commands in the header (19.10), the page the application opens on, and the
// product's name as the way back to the home page (20.12).
import { test, expect } from '@playwright/test';
import { Server, openAdmin } from './server';

const laptop = { width: 1366, height: 768 };

test('organizer: grouped pages, the System page, the status in the header and the way home', async ({ browser }) => {
  test.setTimeout(120_000);
  const server = new Server(18200);
  const context = await browser.newContext({ viewport: laptop });
  try {
    const page = await openAdmin(server, context);
    const org = page.getByTestId('organizer');
    await expect(page.getByTestId('connection')).toHaveAttribute('data-state', 'connected', { timeout: 15_000 });

    // ---- a competition not yet started opens on its own page; the pages stand in their groups ----
    await expect(org).toHaveAttribute('data-page', 'setup');
    const pagesOf = (group: string) => page.getByTestId('nav-group-' + group).locator('a').evaluateAll((links) => links.map((a) => a.getAttribute('data-testid')));
    expect(await pagesOf('prepare')).toEqual(['nav-setup', 'nav-import', 'nav-roster', 'nav-events', 'nav-rings']);
    expect(await pagesOf('run')).toEqual(['nav-ops', 'nav-timing', 'nav-display']);
    expect(await pagesOf('results')).toEqual(['nav-results', 'nav-audit']);
    expect(await pagesOf('system')).toEqual(['nav-system']);
    await expect(page.getByTestId('nav-group-prepare')).toContainText('Prepare');
    await expect(page.getByTestId('nav-setup')).toHaveText('Competition');
    await expect(page.getByTestId('org-competition')).toHaveText('Sample Wushu Open');

    // ---- the competition's page keeps what is the competition's ----
    const setup = page.getByTestId('setup');
    await expect(setup.getByTestId('address')).toBeVisible();
    await expect(setup.getByTestId('comp-name')).toBeVisible();
    await expect(setup.getByTestId('setting-auto-advance')).toBeVisible();
    await expect(setup.getByTestId('reset-competition')).toBeVisible();
    for (const moved of ['backups', 'compression', 'account', 'update', 'thresholds', 'export-file', 'setting-join-code', 'setting-cycle', 'setting-outlier']) {
      await expect(setup.getByTestId(moved), moved).toHaveCount(0);
    }

    // ---- System: backups, exports, compression, device health, the account, the update ----
    await page.getByTestId('nav-system').click();
    const system = page.getByTestId('system');
    for (const card of ['backups', 'compression', 'thresholds', 'account', 'update']) {
      await expect(system.getByTestId(card), card).toBeVisible();
    }
    // One card for the backups: a backup now, then the exports, then the settings.
    const backups = system.getByTestId('backups');
    await expect(backups.getByTestId('backup-now')).toHaveText('Back up now');
    await expect(backups.getByRole('heading')).toHaveText(['Backups', 'Export', 'Settings']);
    await expect(backups.getByTestId('export-file')).toHaveText('Competition setup');
    await expect(backups.getByTestId('export-log')).toHaveText('Complete backup');
    await expect(backups.getByRole('button', { name: 'Save' })).toHaveCount(1);
    await system.getByTestId('threshold-latency_degraded').fill('0.8');
    await system.getByTestId('thresholds-save').click();
    await expect(system.getByTestId('thresholds')).toContainText('Saved');
    await expect(system.getByTestId('setting-compress-files')).toBeChecked();

    // ---- Operations has neither the thresholds nor a pause of its own ----
    await page.getByTestId('nav-ops').click();
    await expect(page.getByTestId('ops-tab-rings')).toBeVisible();
    await expect(page.getByTestId('ops-tab-thresholds')).toHaveCount(0);
    await expect(page.getByTestId('ops').getByRole('button', { name: 'Pause' })).toHaveCount(0);

    // ---- the join code is with the seats, the timing defaults with the estimates ----
    await page.getByTestId('nav-rings').click();
    await expect(page.getByTestId('join-code')).toBeVisible();
    await page.getByTestId('nav-timing').click();
    await expect(page.getByTestId('setting-cycle')).toHaveValue('150');
    await expect(page.getByTestId('setting-outlier')).toHaveValue('900');
    await page.getByTestId('setting-cycle').fill('120');
    await page.getByTestId('setting-cycle-save').click();
    await expect(page.getByTestId('setting-cycle-save')).toBeDisabled();
    await expect(page.getByTestId('timing-stats')).toContainText('default cycle 2m 0s');

    // ---- the status and its commands, on whatever page is open, and the page stays ----
    const status = page.getByTestId('comp-status');
    await expect(status).toHaveText('setup');
    await expect(page.getByTestId('status-running')).toHaveText('Start');
    await expect(page.getByTestId('status-finished')).toHaveCount(0);
    await page.getByTestId('status-running').click();
    await expect(status).toHaveText('running');
    await expect(org).toHaveAttribute('data-page', 'timing');
    await page.getByTestId('status-paused').click();
    await expect(status).toHaveText('paused');
    await expect(page.getByTestId('status-running')).toHaveText('Resume');
    await page.getByTestId('status-running').click();
    await expect(status).toHaveText('running');
    // Finish asks first.
    await page.getByTestId('status-finished').click();
    await expect(page.getByTestId('finish-confirm')).toBeVisible();
    await page.getByTestId('finish-confirm').getByTestId('confirm-no').click();
    await expect(page.getByTestId('finish-confirm')).toHaveCount(0);
    await expect(status).toHaveText('running');

    // ---- the page the application opens on follows the status ----
    await page.goto(server.url + '/admin');
    await page.reload();
    await expect(org).toHaveAttribute('data-page', 'ops');
    await expect(page.getByTestId('ops')).toBeVisible();
    await page.getByTestId('status-finished').click();
    await page.getByTestId('finish-confirm').getByTestId('confirm-yes').click();
    await expect(status).toHaveText('finished');
    await expect(org).toHaveAttribute('data-page', 'ops');
    await page.reload();
    await expect(org).toHaveAttribute('data-page', 'results');
    await expect(page.getByTestId('results-page')).toBeVisible();
    // An address that names a page is followed whatever the status.
    await page.goto(server.url + '/admin#roster');
    await page.reload();
    await expect(page.getByTestId('competitors')).toBeVisible();

    // ---- the product's name leads to the home page, and the admin panel is still signed in ----
    await page.getByTestId('brand').click();
    await expect(page).toHaveURL(server.url + '/');
    await expect(page.getByTestId('home-head')).toBeVisible();
    await page.getByTestId('home-admin-open').click();
    await expect(org).toBeVisible();
  } finally {
    await context.close();
    await server.dispose();
  }
});
