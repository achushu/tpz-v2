// Rows that can be reordered (13.1, 13.2, 20.21): every one has both arrows,
// and the one with nowhere to go, up on the first row and down on the last,
// is disabled.
import { test, expect, type Locator, type Page } from '@playwright/test';
import { resolve } from 'node:path';
import { Server, root } from './server';

test('organizer: the first and last rows keep both arrows, one of them disabled', async ({ browser }) => {
  test.setTimeout(120_000);
  const server = new Server(18219);
  const context = await browser.newContext({ viewport: { width: 1366, height: 768 } });
  try {
    server.setup(resolve(root, 'examples', 'sample-competition.yaml'), [{ key: 'ring-1', judges: 10 }], {});
    await server.start();
    const page: Page = await context.newPage();
    page.on('pageerror', (e) => console.log(`page error: ${e.message}`));
    await page.goto(server.url + '/admin#events/int-ds');
    await page.getByTestId('signin-name').fill('organizer');
    await page.getByTestId('signin-password').fill('correct horse battery');
    await page.getByTestId('signin-submit').click();
    await expect(page.getByTestId('events')).toBeVisible();

    // Each row of a list has both arrows; only the first's up and the last's down are disabled.
    const arrows = async (rows: Locator, up: string, down: string) => {
      const n = await rows.count();
      expect(n).toBeGreaterThan(1);
      await expect(rows.getByTestId(up)).toHaveCount(n);
      await expect(rows.getByTestId(down)).toHaveCount(n);
      for (let i = 0; i < n; i++) {
        if (i === 0) await expect(rows.nth(i).getByTestId(up)).toBeDisabled(); else await expect(rows.nth(i).getByTestId(up)).toBeEnabled();
        if (i === n - 1) await expect(rows.nth(i).getByTestId(down)).toBeDisabled(); else await expect(rows.nth(i).getByTestId(down)).toBeEnabled();
      }
    };

    // ---- the rings ----
    const first = page.getByTestId('ring-ring-1');
    const last = page.getByTestId('ring-ring-2');
    await expect(first.getByTestId('ring-up')).toBeDisabled();
    await expect(first.getByTestId('ring-down')).toBeEnabled();
    await expect(last.getByTestId('ring-up')).toBeEnabled();
    await expect(last.getByTestId('ring-down')).toBeDisabled();

    // ---- a ring's events ----
    await arrows(first.locator('tr[data-testid^="event-"]'), 'event-up', 'event-down');

    // ---- an event's entries ----
    const entries = page.getByTestId('event-detail-int-ds').getByTestId('entries').locator('tr');
    await arrows(entries, 'entry-up', 'entry-down');
    // A row moved to the end takes the end's arrows, and the row it passed the ones it left.
    const n = await entries.count();
    const moved = (await entries.nth(n - 2).locator('td').nth(1).textContent())!.trim();
    await entries.nth(n - 2).getByTestId('entry-down').click();
    await expect(entries.nth(n - 1).locator('td').nth(1)).toHaveText(moved);
    await arrows(entries, 'entry-up', 'entry-down');
    // An entry withdrawn is not moved, and has no arrows.
    await entries.nth(0).getByTestId('entry-withdraw').click();
    await expect(entries.nth(0).getByTestId('entry-reinstate')).toBeVisible();
    await expect(entries.nth(0).getByTestId('entry-up')).toHaveCount(0);
    await expect(entries.nth(0).getByTestId('entry-down')).toHaveCount(0);
  } finally {
    await context.close();
    await server.dispose();
  }
});
