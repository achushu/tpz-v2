// The organizer application's settings saved one way (20.19): what is
// chosen is saved when it is chosen, what is typed with Save, which waits
// for a change. And what the server names (a status, a rating, an alert's
// kind, a command's kind, a theme) shown in the organizer's language (20.5).
import { test, expect, type Page } from '@playwright/test';
import { resolve } from 'node:path';
import { Server, joinInfo, root } from './server';

const laptop = { width: 1366, height: 768 };

test('organizer: settings saved one way, and the server\'s words in the language chosen', async ({ browser }) => {
  test.setTimeout(240_000);
  const server = new Server(18216);
  const context = await browser.newContext({ viewport: laptop });
  const tablet = await browser.newContext({ viewport: { width: 1024, height: 768 } });
  try {
    server.setup(resolve(root, 'examples', 'sample-competition.yaml'), [{ key: 'ring-1', judges: 10 }], {});
    await server.start();
    const page: Page = await context.newPage();
    page.on('pageerror', (e) => console.log(`page error: ${e.message}`));
    await page.goto(server.url + '/admin');
    await page.getByTestId('signin-name').fill('organizer');
    await page.getByTestId('signin-password').fill('correct horse battery');
    await page.getByTestId('signin-submit').click();
    await expect(page.getByTestId('connection')).toHaveAttribute('data-state', 'connected', { timeout: 15_000 });
    const ring1 = (await joinInfo(server.url)).rings.find((r) => r.name === 'Ring 1')!;

    // ---- a yes or no is a box, saved when it is ticked: no Save beside it ----
    await page.getByTestId('nav-display').click();
    const rank = page.getByTestId('setting-display-rank');
    await expect(rank).toHaveAttribute('type', 'checkbox');
    await expect(rank).toBeChecked();
    await expect(page.getByTestId('setting-display-rank-save')).toHaveCount(0);
    // A second page of the organizer's shows what the server holds: the box there follows.
    const watch = await context.newPage();
    await watch.goto(server.url + '/admin#display');
    await expect(watch.getByTestId('setting-display-rank')).toBeChecked();
    await rank.uncheck();
    await expect(watch.getByTestId('setting-display-rank')).not.toBeChecked();
    await rank.check();
    await expect(watch.getByTestId('setting-display-rank')).toBeChecked();
    // A choice from a list is saved when it is chosen.
    await expect(page.getByTestId('setting-display-language-save')).toHaveCount(0);
    await page.getByTestId('setting-display-language').selectOption('zh');
    await expect(watch.getByTestId('setting-display-language')).toHaveValue('zh');
    await page.getByTestId('setting-display-language').selectOption('en');
    await expect(watch.getByTestId('setting-display-language')).toHaveValue('en');
    // What is typed has Save, which waits for a change.
    await expect(page.getByTestId('setting-display-seconds-save')).toBeDisabled();
    await page.getByTestId('setting-display-seconds').fill('12');
    await expect(page.getByTestId('setting-display-seconds-save')).toBeEnabled();
    await page.getByTestId('setting-display-seconds-save').click();
    await expect(page.getByTestId('setting-display-seconds-save')).toBeDisabled();

    // ---- the same on the System page and the Competition page ----
    await page.getByTestId('nav-system').click();
    const files = page.getByTestId('setting-compress-files');
    await expect(files).toBeChecked();
    await watch.goto(server.url + '/admin#system');
    await expect(watch.getByTestId('setting-compress-files')).toBeChecked();
    await files.uncheck();
    await expect(watch.getByTestId('setting-compress-files')).not.toBeChecked();
    await files.check();
    await expect(watch.getByTestId('setting-compress-files')).toBeChecked();
    await watch.close();
    await page.getByTestId('nav-setup').click();
    await expect(page.getByTestId('setting-auto-advance')).toBeChecked();
    await expect(page.getByTestId('setting-auto-advance-save')).toHaveCount(0);
    // The competition's card and the labels: Save waits for a change there too.
    await expect(page.getByTestId('comp-save')).toBeDisabled();
    await expect(page.getByTestId('comp-theme').locator('option')).toHaveText(['Red', 'Blue', 'Green', 'Dark']);
    await page.getByTestId('comp-theme').selectOption('green');
    await expect(page.getByTestId('comp-save')).toBeEnabled();
    await page.getByTestId('comp-save').click();
    await expect(page.locator('html')).toHaveAttribute('data-theme', 'green');
    await expect(page.getByTestId('comp-save')).toBeDisabled();
    await expect(page.getByTestId('labels-save-gender')).toBeDisabled();
    await page.getByTestId('labels-gender').fill('Male, Female, Mixed');
    await expect(page.getByTestId('labels-save-gender')).toBeEnabled();
    await page.getByTestId('labels-save-gender').click();
    await expect(page.getByTestId('labels-save-gender')).toBeDisabled();

    // ---- a command is named in words, with the kind the log holds beside it ----
    await page.goto(server.url + '/admin#audit/ring/' + ring1.id);
    const created = page.getByTestId('audit-ring.create');
    await expect(created).toContainText('Ring created');
    await expect(created).toContainText('ring.create');

    // ---- in Chinese: the status, the themes, a break's name, a command, a rating, an alert's kind ----
    await expect(page.getByTestId('comp-status')).toHaveText('setup');
    await page.getByTestId('language').selectOption('zh');
    await expect(page.getByTestId('comp-status')).toHaveText('准备中');
    await expect(created).toContainText('创建场地');
    await expect(created).toContainText('ring.create');
    await page.getByTestId('nav-setup').click();
    await expect(page.getByTestId('comp-theme').locator('option')).toHaveText(['红色', '蓝色', '绿色', '深色']);
    await page.getByTestId('nav-ops').click();
    const timed = page.getByTestId('timing-ring-' + ring1.id);
    await timed.getByTestId('break-new').click();
    await expect(timed.getByTestId('break-label')).toHaveValue('午休');
    const device = await tablet.newPage();
    await device.goto(`${server.url}/?ring=${ring1.id}&seat=${ring1.seats.find((x) => x.label === 'Judge 1')!.id}`);
    await expect(device.getByTestId('shell')).toBeVisible();
    await page.getByTestId('ops-tab-devices').click();
    await expect(page.locator('tr[data-testid^="device-"] .rating').first()).toHaveText('良好', { timeout: 30_000 });
    await page.getByTestId('status-running').click();
    await expect(page.getByTestId('comp-status')).toHaveText('进行中');
    await tablet.close();
    await page.getByTestId('ops-tab-alerts').click();
    await expect(page.getByTestId('alerts').locator('.alert strong').first()).toHaveText('设备状况', { timeout: 90_000 });
  } finally {
    await tablet.close().catch(() => undefined);
    await context.close();
    await server.dispose();
  }
});
