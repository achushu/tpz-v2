// The organizer application's workflow: the steps of getting ready on the
// competition's page (20.16), the import as steps in their order (2.3, 2.4),
// what waits for the organizer counted on its tab (20.15), records that
// lead to one another through the address (20.14), the audit trail shown as
// soon as it is chosen (18.1), a competitor found by a search and entered
// from the roster, an entry moved straight to its place (13.1, 13.2), and a
// device's actions in the row under its own (19.7).
import { test, expect } from '@playwright/test';
import { writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { Server, joinInfo, openAdmin } from './server';

const laptop = { width: 1366, height: 768 };

test('organizer: getting ready, the import, badges, links between records, search and direct moves', async ({ browser }) => {
  test.setTimeout(240_000);
  const server = new Server(18213);
  const context = await browser.newContext({ viewport: laptop });
  const tablet = await browser.newContext({ viewport: { width: 1024, height: 768 } });
  try {
    const page = await openAdmin(server, context);
    const org = page.getByTestId('organizer');
    await expect(page.getByTestId('connection')).toHaveAttribute('data-state', 'connected', { timeout: 15_000 });
    const ring1 = (await joinInfo(server.url)).rings.find((r) => r.name === 'Ring 1')!;

    // ---- getting ready: each step with its state and the way to where it is done ----
    await expect(org).toHaveAttribute('data-page', 'setup');
    const ready = page.getByTestId('getting-ready');
    await expect(ready.getByTestId('ready-roster')).toHaveAttribute('data-done', 'yes');
    await expect(ready.getByTestId('ready-roster')).toContainText('24 in the roster');
    await expect(ready.getByTestId('ready-events')).toHaveAttribute('data-done', 'yes');
    // Ring 2 has events and no seats yet: the step is open and names it.
    await expect(ready.getByTestId('ready-seats')).toHaveAttribute('data-done', 'no');
    await expect(ready.getByTestId('ready-seats')).toContainText('to set up: Ring 2');
    await expect(ready.getByTestId('ready-join-code')).toHaveAttribute('data-done', 'optional');
    // Backups are on, but on the disk they are to guard against (17.5).
    await expect(ready.getByTestId('ready-backup')).toHaveAttribute('data-done', 'optional');
    await expect(ready.getByTestId('ready-backup')).toContainText("on this machine's disk");
    await expect(ready.getByTestId('ready-devices')).toContainText('0 of 12 seats');
    await expect(ready.getByTestId('ready-readiness').locator('.ready-detail')).toHaveText(/\S/);
    await ready.getByTestId('ready-seats').getByRole('link', { name: 'Ring 2' }).click();
    await expect(page).toHaveURL(/#rings\/ring-2$/);
    await expect(page.getByTestId('seats-ring-2')).toBeInViewport();
    // A join code set closes its step, which leads to it.
    await page.getByTestId('nav-setup').click();
    await ready.getByTestId('ready-join-code').getByRole('link').click();
    await expect(page).toHaveURL(/#settings\/join-code$/);
    await page.getByTestId('join-code').fill('wushu');
    await page.getByTestId('join-code-card-save').click();
    await expect(page.getByTestId('join-code-card')).toHaveAttribute('data-unsaved', 'no');
    await page.getByTestId('nav-setup').click();
    await expect(ready.getByTestId('ready-join-code')).toHaveAttribute('data-done', 'yes');
    await page.getByTestId('nav-settings').click();
    await page.getByTestId('join-code').fill('');
    await page.getByTestId('join-code-card-save').click();
    await expect(page.getByTestId('join-code-card')).toHaveAttribute('data-unsaved', 'no');

    // ---- a device in a seat is counted, and its actions open under its own row ----
    const device = await tablet.newPage();
    await device.goto(`${server.url}/?ring=${ring1.id}&seat=${ring1.seats.find((x) => x.label === 'Judge 1')!.id}`);
    await expect(device.getByTestId('shell')).toBeVisible();
    await page.getByTestId('nav-setup').click();
    await expect(ready.getByTestId('ready-devices')).toContainText('1 of 12 seats');
    await ready.getByTestId('ready-devices').getByRole('link', { name: 'Devices' }).click();
    await expect(page).toHaveURL(/#ops\/devices$/);
    const row = page.locator('tr[data-testid^="device-"]').filter({ hasText: 'Judge 1' });
    await expect(row).toHaveCount(1);
    await row.getByTestId('device-actions').click();
    await expect(page.locator('tr[data-testid^="device-"] + tr.device-actions-row').getByTestId('device-action-panel')).toBeVisible();
    await page.getByTestId('act-identify').click();
    await expect(device.getByTestId('identify')).toBeVisible();
    await row.getByTestId('device-actions').click();
    await expect(page.getByTestId('device-action-panel')).toHaveCount(0);
    // A tab of Operations is in the address, so Back returns to the one before.
    await page.getByTestId('ops-tab-readiness').click();
    await expect(page).toHaveURL(/#ops\/readiness$/);
    await expect(page.getByTestId('readiness')).toBeVisible();
    await page.goBack();
    await expect(page.getByTestId('device-list')).toBeVisible();

    // ---- an event whose ring cannot seat its ruleset leads to that ring's seats ----
    await page.getByTestId('nav-events').click();
    await page.getByTestId('ring-ring-2').getByTestId('to-seats').first().click();
    await expect(page).toHaveURL(/#rings\/ring-2$/);
    await expect(page.getByTestId('seats-ring-2')).toBeInViewport();

    // ---- the roster: an event entered leads to its card; a competitor is entered in another from here ----
    await page.getByTestId('nav-roster').click();
    const nora = page.getByTestId('competitor-s-204');
    await expect(nora.getByTestId('entered-int-tjq')).toHaveCount(0);
    await nora.getByTestId('edit-s-204').click();
    const form = page.getByTestId('competitor-form');
    await form.getByTestId('form-team').fill('Not saved yet');
    await form.getByTestId('enter-s-204').selectOption({ label: 'Intermediate Taijiquan' });
    await expect(nora.getByTestId('entered-int-tjq')).toHaveText('Intermediate Taijiquan');
    // The form stays open with what was typed, names the event, and no longer offers it.
    await expect(form.getByTestId('form-entered')).toContainText('Intermediate Taijiquan');
    await expect(form.getByTestId('enter-s-204').locator('option', { hasText: 'Intermediate Taijiquan' })).toHaveCount(0);
    await expect(form.getByTestId('form-team')).toHaveValue('Not saved yet');
    // What is not saved is asked about before the link is followed (20.19).
    await nora.getByTestId('entered-int-ds').click();
    await expect(page.getByTestId('leave-cards').locator('li')).toHaveCount(1);
    await page.getByTestId('leave-go').click();
    await expect(page).toHaveURL(/#events\/int-ds$/);
    await expect(org).toHaveAttribute('data-page', 'events');
    const detail = page.getByTestId('event-detail-int-ds');
    await expect(detail).toBeVisible();
    await expect(page.getByTestId('event-int-ds')).toBeInViewport();
    // A click anywhere on an event's row opens and closes its card as its name does; one on a button of the row does not.
    const board = page.getByTestId('event-int-ds');
    await board.getByTestId('event-number').click();
    await expect(detail).toHaveCount(0);
    await board.getByTestId('event-up').click();
    await expect(page.getByTestId('undo')).toContainText('move of');
    await expect(detail).toHaveCount(0);
    await page.getByTestId('undo').click();
    await board.getByTestId('event-start').click();
    await expect(detail).toBeVisible();

    // ---- an entry goes straight to a place in the order, and back with Undo ----
    const rows = detail.getByTestId('entries').locator('tr');
    const count = await rows.count();
    const last = (await rows.nth(count - 1).locator('td').nth(1).textContent())!.trim();
    await rows.nth(count - 1).getByTestId('entry-place').selectOption({ label: '1' });
    await expect(rows.first().locator('td').nth(1)).toHaveText(last);
    await expect(rows.first().getByTestId('entry-place')).toHaveValue('0');
    await page.getByTestId('undo').click();
    await expect(rows.nth(count - 1).locator('td').nth(1)).toHaveText(last);

    // ---- a competitor is found by a search: one left is the one chosen ----
    const choice = detail.getByTestId('entry-add-competitor');
    await detail.getByTestId('entry-add-competitor-search').fill('harbor');
    await expect(choice).toHaveValue('');
    await expect(choice.locator('option')).not.toHaveCount(1);
    await expect(choice.locator('option', { hasText: 'Red Lantern' })).toHaveCount(0);
    await detail.getByTestId('entry-add-competitor-search').fill('calloway');
    await expect(choice.locator('option:checked')).toHaveText('Aiden Calloway #101 · Harbor Wushu');
    await detail.getByTestId('entry-add').click();
    await expect(detail.getByTestId('entries')).toContainText('Aiden Calloway');
    // The same choice names the competitor a duplicate is merged into.
    await page.getByTestId('nav-roster').click();
    await page.getByTestId('edit-s-311').click();
    await page.getByTestId('competitor-form').getByTestId('merge-s-311').click();
    await page.getByTestId('merge-into-search').fill('sandoval');
    await expect(page.getByTestId('merge-into').locator('option:checked')).toHaveText('Viktor Sandoval #310 · North Star');
    await page.getByTestId('merge-dialog').getByTestId('confirm-no').click();
    await expect(page.getByTestId('competitor-s-311')).toBeVisible();

    // ---- import: one card, which grows by what the file needs ----
    // It is on the competition's own page, the file alone until one is chosen.
    await page.goto(server.url + '/admin#import');
    await expect(org).toHaveAttribute('data-page', 'setup');
    const card = page.getByTestId('import');
    await expect(card.locator('h2')).toHaveText('Import Competition');
    await expect(card.getByTestId('import-file')).toBeInViewport();
    await expect(card.getByTestId('preview')).toHaveCount(0);
    const csv = join(tmpdir(), 'tpz-e2e-flow.csv');
    writeFileSync(csv, 'First Name,Last Name,Gender,Experience,Event,School\nTessa,Varga,Female,Beginner,Beginner Nanquan,Jade Crane\n');
    await page.getByTestId('import-file').setInputFiles(csv);
    // A CSV has its columns to map before there is anything to preview.
    await expect(card.getByTestId('csv-mapping').locator('h3')).toHaveText('Map the columns');
    await expect(card.getByTestId('preview')).toHaveCount(0);
    await page.getByTestId('csv-ring').fill('Ring 2');
    await page.getByTestId('csv-convert').click();
    await expect(page.getByTestId('csv-converted')).toBeVisible();
    // What was made of it is checked and previewed at once.
    await expect(card.getByTestId('check-result')).toContainText('no problems');
    await expect(card.getByTestId('preview').locator('h3')).toHaveText('Preview');
    await page.getByTestId('import-apply').click();
    await expect(page.getByTestId('import-done')).toContainText('created');
    await page.getByTestId('import-next').getByRole('link', { name: 'Roster' }).click();
    await expect(page.getByTestId('competitors')).toContainText('Tessa Varga');

    // ---- the audit trail is shown as soon as it is chosen, and the choice is in the address ----
    await page.getByTestId('nav-audit').click();
    await page.getByTestId('audit-kind').selectOption('ring');
    await page.getByTestId('audit-id').selectOption({ label: 'Ring 1' });
    await expect(page.getByTestId('audit-entries')).toContainText('seat.claim');
    await expect(page).toHaveURL(new RegExp('#audit/ring/' + ring1.id + '$'));
    // Routines stand under their events, each by its competitor's name.
    await page.getByTestId('audit-kind').selectOption('routine');
    await expect(page.getByTestId('audit-entries')).toHaveCount(0);
    const daoshu = page.getByTestId('audit-id').locator('optgroup[label="Intermediate Daoshu"] option');
    await expect(daoshu.filter({ hasText: 'Aiden Calloway' })).toHaveText('Aiden Calloway');
    const entry = await daoshu.filter({ hasText: 'Aiden Calloway' }).getAttribute('value');
    await page.getByTestId('audit-id').selectOption(entry);
    await expect(page.getByTestId('audit-entries')).toContainText('entry.create');
    await page.goBack();
    await page.goBack();
    await expect(page.getByTestId('audit-kind')).toHaveValue('ring');
    await expect(page.getByTestId('audit-entries')).toContainText('seat.claim');
    // An address that names a record opens the page at it.
    await page.goto(server.url + '/admin#audit/routine/' + entry);
    await page.reload();
    await expect(page.getByTestId('audit-id')).toHaveValue(entry!);
    await expect(page.getByTestId('audit-entries')).toContainText('entry.create');

    // ---- what waits for the organizer is counted on its tab ----
    await expect(page.getByTestId('nav-rings-badge')).toHaveText('!');
    await expect(page.getByTestId('nav-ops-badge')).toHaveCount(0);
    await expect(page.getByTestId('nav-results-badge')).toHaveCount(0);
    await page.getByTestId('status-running').click();
    await expect(page.getByTestId('comp-status')).toHaveText('running');
    await tablet.close();
    await expect(page.getByTestId('nav-ops-badge')).toHaveText('1', { timeout: 90_000 });
    await page.getByTestId('nav-ops').click();
    await expect(page.getByTestId('ops-tab-alerts')).toContainText('(1)');
    // The steps of getting ready are for before the start.
    await page.getByTestId('nav-setup').click();
    await expect(page.getByTestId('setup')).toBeVisible();
    await expect(page.getByTestId('getting-ready')).toHaveCount(0);
  } finally {
    await tablet.close().catch(() => undefined);
    await context.close();
    await server.dispose();
  }
});
