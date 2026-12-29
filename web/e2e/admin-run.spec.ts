// The organizer application's consolidations: the rulesets on the
// competition's own page (3.3), a ring's finish times, breaks and schedule
// on its card of the operations view (26.1, 26.7) with the statistics left
// on the Timing page (26.8), one list of the relays shown where they are
// watched and where their keys are managed (25.5, 25.14), and a tab of the
// results page named by the address.
import { test, expect } from '@playwright/test';
import { Server, joinInfo, minutesApart, openAdmin } from './server';

const laptop = { width: 1366, height: 768 };

test('organizer: rulesets with the competition, timing on the ring cards, one relay list', async ({ browser }) => {
  test.setTimeout(120_000);
  const server = new Server(18210);
  const context = await browser.newContext({ viewport: laptop });
  try {
    const page = await openAdmin(server, context);
    const org = page.getByTestId('organizer');
    await expect(page.getByTestId('connection')).toHaveAttribute('data-state', 'connected', { timeout: 15_000 });
    const rings = (await joinInfo(server.url)).rings;
    const ring1 = rings.find((r) => r.name === 'Ring 1')!;

    // ---- the rulesets are a part of the competition's page, which the events page leads to; adding one is folded away ----
    await expect(page.getByTestId('nav-rulesets')).toHaveCount(0);
    await page.getByTestId('nav-events').click();
    await expect(page.getByTestId('events')).toBeVisible();
    await expect(page.getByTestId('rulesets')).toHaveCount(0);
    await page.getByTestId('to-rulesets').click();
    await expect(page).toHaveURL(/#rulesets$/);
    await expect(org).toHaveAttribute('data-page', 'setup');
    await expect(page.getByTestId('ruleset-uswu-ten-point-2')).toContainText('shipped');
    await expect(page.getByTestId('ruleset-uswu-ten-point-2')).toBeInViewport();
    await page.reload();
    await expect(org).toHaveAttribute('data-page', 'setup');
    await expect(page.getByTestId('nav-setup')).toHaveClass(/on/);
    await expect(page.getByTestId('address')).toBeVisible();
    await expect(page.getByTestId('ruleset-uswu-ten-point-2')).toBeInViewport();
    await expect(page.getByTestId('ruleset-source')).toBeHidden();
    await page.getByTestId('ruleset-add-fold').locator('summary').click();
    await expect(page.getByTestId('ruleset-source')).toBeVisible();

    // ---- the Timing page keeps the settings and the statistics, and leads to the ring cards ----
    await page.getByTestId('nav-timing').click();
    await expect(page.getByTestId('timing-settings')).toBeVisible();
    await expect(page.getByTestId('timing-stats')).toContainText('0 excluded');
    await expect(page.locator('[data-testid^="timing-ring-"]')).toHaveCount(0);
    await expect(page.getByTestId('break-ring')).toHaveCount(0);
    await page.getByTestId('timing-elsewhere').locator('a').click();
    await expect(org).toHaveAttribute('data-page', 'ops');

    // ---- each ring's card: how long it takes, and once the day runs when it finishes, its schedule, its own breaks ----
    await expect(page.locator('[data-testid^="timing-ring-"]')).toHaveCount(rings.length);
    const timed = page.getByTestId('ops-ring-ring-1').getByTestId('timing-ring-' + ring1.id);
    await expect(timed.getByTestId('ring-length')).toHaveText(/^about /);
    await expect(timed.getByTestId('ring-finish')).toHaveCount(0);
    await page.getByTestId('status-running').click();
    await expect(timed.getByTestId('ring-finish')).toHaveText(/\d/);
    const schedule = timed.getByTestId('ring-schedule');
    await expect(schedule.locator('table').first()).toBeHidden();
    await schedule.locator('summary').click();
    await expect(schedule.locator('table').first()).toBeVisible();
    await expect(schedule).toContainText('typical for ');
    const finish = await timed.getByTestId('ring-finish').textContent();
    const movedBy = async () => minutesApart((await timed.getByTestId('ring-finish').textContent())!, finish!);
    await expect(timed.getByTestId('break-form')).toHaveCount(0);
    await timed.getByTestId('break-new').click();
    await expect(timed.getByTestId('break-add')).toBeDisabled();
    const soon = new Date(Date.now() + 10 * 60_000);
    const local = new Date(soon.getTime() - soon.getTimezoneOffset() * 60_000).toISOString().slice(0, 16);
    await timed.getByTestId('break-from').fill(local);
    await timed.getByTestId('break-add').click();
    await expect(timed.getByTestId('break')).toContainText('Lunch');
    await expect(timed.getByTestId('break-form')).toHaveCount(0);
    // The break is the ring's alone, and the ring's finish moves by it (26.7).
    await expect(page.getByTestId('ops-ring-ring-2').getByTestId('break')).toHaveCount(0);
    await expect.poll(movedBy).toBeGreaterThan(1);
    // The schedule the organizer opened stays open while the card is drawn again.
    await expect(schedule.locator('table').first()).toBeVisible();
    await timed.getByTestId('break-remove').click();
    await expect(timed.getByTestId('break')).toHaveCount(0);
    await expect.poll(movedBy).toBeLessThanOrEqual(1);

    // ---- a device is put in a seat with the same control on both pages ----
    await page.getByTestId('nav-rings').click();
    const seatRow = page.getByTestId('seats-ring-1').getByTestId('seat-table').locator('tbody tr').first();
    for (const part of ['assign-device', 'assign-when', 'assign-go']) await expect(seatRow.getByTestId(part), part).toBeVisible();
    await expect(seatRow.getByTestId('assign-go')).toBeDisabled();

    // ---- the relays: no list on Operations until there is a key; then the same list in both places ----
    await page.getByTestId('nav-ops').click();
    await expect(page.getByTestId('ops-relays')).toHaveCount(0);
    await page.goto(server.url + '/admin#settings/relays');
    await page.reload();
    await expect(org).toHaveAttribute('data-page', 'settings');
    await expect(page.getByTestId('relay-keys')).toBeInViewport();
    await page.getByTestId('key-name').fill('Hall Wi-Fi');
    await page.getByTestId('key-issue').click();
    const managed = page.getByTestId('relay-keys').locator('tbody tr', { hasText: 'Hall Wi-Fi' });
    await expect(managed).toContainText('never');
    await page.getByTestId('nav-ops').click();
    const watched = page.getByTestId('ops-relays').locator('tbody tr', { hasText: 'Hall Wi-Fi' });
    await expect(watched).toContainText('never');
    await expect(watched.getByTestId('key-revoke')).toHaveCount(0);
    await page.getByTestId('ops-relays-manage').click();
    await expect(page).toHaveURL(/#settings\/relays$/);
    await expect(managed).toBeVisible();

    // ---- a tab of the results page is in the address, so Back returns to the one before ----
    await page.getByTestId('nav-results').click();
    await page.getByTestId('results-tab-all-around').click();
    await expect(page).toHaveURL(/#results\/all-around$/);
    await expect(page.getByTestId('aa-config')).toBeVisible();
    await page.getByTestId('results-tab-standings').click();
    await expect(page).toHaveURL(/#results$/);
    await page.goBack();
    await expect(page.getByTestId('aa-config')).toBeVisible();
    await page.goBack();
    await expect(page).toHaveURL(/#results$/);
    await page.goBack();
    await expect(managed).toBeVisible();
    // A revoked key leaves the operations view and stays, marked, where keys are managed.
    await managed.getByTestId('key-revoke').click();
    await expect(managed).toContainText('revoked');
    await page.getByTestId('nav-ops').click();
    await expect(page.getByTestId('ops-relays')).toHaveCount(0);
  } finally {
    await context.close();
    await server.dispose();
  }
});
