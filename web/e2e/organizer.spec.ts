// The organizer application (Phase 6): first start and sign-in, import with
// preview and confirmation, the CSV mapping, the boards with a guarded
// live change and undo, seats and layouts, operations with device actions,
// the audit trail and the timing page.
import { test, expect } from '@playwright/test';
import { mkdirSync, mkdtempSync, readFileSync, readdirSync, rmSync, writeFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { tmpdir } from 'node:os';
import { Server, device, joinInfo, scenario, signIn, type Device } from './server';

const laptop = { width: 1366, height: 768 };
const tablet = { width: 1024, height: 768 };

test('organizer: first start, import, boards, seats, operations, audit, timing', async ({ browser }) => {
  test.setTimeout(300_000);
  const server = new Server(18091);
  await server.start();
  const devices: Device[] = [];
  try {
    // ---- first start sets the account; the organizer signs in (21.3) ----
    const org = await device(browser, 'organizer', laptop, server.url + '/admin');
    devices.push(org);
    await expect(org.page.getByTestId('first-start')).toBeVisible();
    await signIn(org.page);
    await expect(org.page.getByTestId('organizer')).toBeVisible();
    await expect(org.page.getByTestId('connection')).toHaveAttribute('data-state', 'connected', { timeout: 15_000 });

    // ---- import: check, preview, confirm (2.4, 2.14) ----
    // Until there is a competition, its own page is the import that makes it.
    await expect(org.page.getByTestId('import')).toBeVisible();
    // A file is checked and previewed as soon as it is chosen.
    await org.page.getByTestId('import-file').setInputFiles(scenario('scenario.yaml'));
    await expect(org.page.getByTestId('check-result')).toContainText('no problems');
    // The first import into a competition with no records is counted by
    // record type; no record it creates has a row of its own.
    await expect(org.page.getByTestId('preview-created')).toContainText('Scenario Cup');
    await expect(org.page.getByTestId('created-ring')).toHaveText('Rings: 1');
    await expect(org.page.getByTestId('created-competitor')).toHaveText('Competitors: 5');
    await expect(org.page.getByTestId('created-event')).toHaveText('Events: 2');
    await expect(org.page.getByTestId('created-entry')).toHaveText('Entries: 5');
    await expect(org.page.locator('[data-testid^="item-"]')).toHaveCount(0);
    await org.page.getByTestId('import-apply').click();
    await expect(org.page.getByTestId('import-done')).toContainText(/1[0-9] created/);
    // A second import of the same file changes nothing (2.6).
    // It is chosen by a click, which empties the control: a browser does not report the same file chosen twice.
    const chooser = org.page.waitForEvent('filechooser');
    await org.page.getByTestId('import-file').click();
    await (await chooser).setFiles(scenario('scenario.yaml'));
    await expect(org.page.getByTestId('preview-counts')).toContainText(/create: 0 .*unchanged: 1[0-9]/);
    await expect(org.page.getByTestId('item-competitor-c1')).toHaveAttribute('data-action', 'skip');

    // ---- the CSV mapping (2.3): recognised headers, the key rule, a competition file ----
    const csv = join(tmpdir(), 'tpz-e2e-roster.csv');
    writeFileSync(csv, 'First Name,Last Name,Gender,Experience,Event,School\nMei,Chen,Female,Beginner,Beginner Nanquan,Northgate\nLei,Wu,Male,Beginner,Beginner Nanquan,\nMei,Chen,Female,Beginner,Beginner Daoshu,Northgate\nAnn,Lee,Female,Beginner,Beginner Daoshu,0x10\n');
    await org.page.getByTestId('import-file').setInputFiles(csv);
    await expect(org.page.getByTestId('csv-mapping')).toBeVisible();
    await expect(org.page.getByTestId('map-0')).toHaveValue('first_name');
    await expect(org.page.getByTestId('map-5')).toHaveValue('team');
    await expect(org.page.getByTestId('csv-key-rule')).toContainText('normalised name');
    await org.page.getByTestId('csv-ring').fill('Ring 1');
    await org.page.getByTestId('csv-convert').click();
    await expect(org.page.getByTestId('check-result')).toContainText('no problems');
    await expect(org.page.getByTestId('item-competitor-mei-chen-northgate')).toHaveAttribute('data-action', 'create');
    await expect(org.page.getByTestId('preview-counts')).toContainText(/create: [5-9]/);
    await org.page.getByTestId('import-apply').click();
    await expect(org.page.getByTestId('import-done')).toBeVisible();
    // A cell YAML would read as a number is written quoted and arrives as the text it was.
    await org.page.goto(server.url + '/admin#roster');
    await expect(org.page.getByTestId('competitor-ann-lee-0x10')).toContainText('0x10');

    // ---- settings: the displays' (14.10), what is compressed, the theme ----
    await org.page.getByTestId('nav-settings').click();
    await expect(org.page.getByTestId('comp-name')).toHaveValue('Scenario Cup');
    // Each reads as it stands until the organizer sets it, and a saved one is set.
    await expect(org.page.getByTestId('display-settings')).toBeVisible();
    await expect(org.page.getByTestId('setting-display-seconds')).toHaveValue('20');
    await expect(org.page.getByTestId('setting-display-scores')).toBeChecked();
    await expect(org.page.getByTestId('setting-display-randomize')).toBeChecked();
    await expect(org.page.getByTestId('setting-display-rank')).toBeChecked();
    await expect(org.page.getByTestId('setting-display-timer')).not.toBeChecked();
    await expect(org.page.getByTestId('setting-display-live-deductions')).not.toBeChecked();
    await expect(org.page.getByTestId('setting-display-live-difficulty')).not.toBeChecked();
    await org.page.getByTestId('setting-display-seconds').fill('5');
    await org.page.getByTestId('setting-display-rank').uncheck();
    await org.page.getByTestId('display-settings-save').click();
    await expect(org.page.getByTestId('display-settings-save')).toBeDisabled();
    await expect(org.page.getByTestId('setting-display-seconds')).toHaveValue('5');
    await expect(org.page.getByTestId('setting-display-rank')).not.toBeChecked();
    // What is sent compressed (22.1): each on until the organizer turns it
    // off, and the applications' files follow the setting at once.
    await expect(org.page.getByTestId('setting-compress-files')).toBeChecked();
    await expect(org.page.getByTestId('setting-compress-websocket')).toBeChecked();
    await expect(org.page.getByTestId('setting-compress-relay')).toBeChecked();
    const encoding = async () => (await org.page.request.get(server.url + '/app.css')).headers()['content-encoding'] || '';
    expect(await encoding()).toBe('gzip');
    await org.page.getByTestId('setting-compress-files').uncheck();
    await org.page.getByTestId('compression-save').click();
    await expect.poll(encoding).toBe('');
    await org.page.getByTestId('setting-compress-files').check();
    await org.page.getByTestId('compression-save').click();
    await expect.poll(encoding).toBe('gzip');
    // The theme (2.1, 20.6): the page keeps to the competition's, and a saved change shows at once.
    await expect(org.page.locator('html')).toHaveAttribute('data-theme', 'red');
    await org.page.getByTestId('comp-theme').selectOption('blue');
    await org.page.getByTestId('competition-save').click();
    await expect(org.page.locator('html')).toHaveAttribute('data-theme', 'blue');

    // ---- seats and layouts (4.2, 4.3) ----
    await org.page.goto(server.url + '/admin#rings');
    // Ring 1 has events and no judge seats yet: the tab is flagged until its layouts are valid.
    await expect(org.page.getByTestId('nav-rings-badge')).toHaveText('!');
    const ring1 = org.page.getByTestId('seats-ring-1');
    await ring1.getByTestId('judge-count').fill('10');
    await ring1.getByTestId('timekeeper-seat').check();
    await ring1.getByTestId('seats-ring-1-save').click();
    await expect(ring1.getByTestId('seat-table').locator('tbody tr')).toHaveCount(12);
    await expect(ring1.getByTestId('layout-iwuf-2024')).toContainText('valid');
    await expect(org.page.getByTestId('nav-rings-badge')).toHaveCount(0);
    await expect(ring1.getByTestId('layout-iwuf-2024').getByTestId('assign-1')).toHaveValue('A1');
    // An edited layout is validated; standing by is allowed; reset returns to the proposal.
    await ring1.getByTestId('layout-uswu-ten-point').getByTestId('assign-6').selectOption('score6');
    await ring1.getByTestId('layout-uswu-ten-point').getByTestId('layout-uswu-ten-point-save').click();
    await expect(ring1.getByTestId('layout-uswu-ten-point')).toContainText('edited');
    await expect(ring1.getByTestId('layout-uswu-ten-point').getByTestId('assign-6')).toHaveValue('score6');
    await ring1.getByTestId('layout-uswu-ten-point').getByTestId('layout-reset').click();
    await expect(ring1.getByTestId('layout-uswu-ten-point')).toContainText('proposed');
    await ring1.getByTestId('judge-name').first().fill('Judge Zhang');
    await ring1.getByTestId('seats-ring-1-save').click();
    await expect(ring1).toHaveAttribute('data-unsaved', 'no');
    await expect(ring1.getByTestId('judge-name').first()).toHaveValue('Judge Zhang');
    // The seat codes (4.7) are the signed-in organizer's: one on screen, a ring's to print.
    const drawn = (img: Element) => (img as HTMLImageElement).naturalWidth > 0;
    await ring1.getByTestId('seat-code').first().click();
    const shown = org.page.getByTestId('seat-code-dialog').locator('img');
    await expect(shown).toBeVisible();
    await expect.poll(() => shown.evaluate(drawn)).toBe(true);
    await org.page.getByTestId('seat-code-close').click();
    await expect(org.page.getByTestId('seat-code-dialog')).toHaveCount(0);
    // A code that cannot be fetched says so and nothing is printed, until it is tried again.
    await org.page.route('**/api/seat-code/*', (r) => r.abort(), { times: 1 });
    await ring1.getByTestId('seat-codes').click();
    await expect(org.page.getByTestId('seat-code-error')).toBeVisible();
    await expect(org.page.getByTestId('print-go')).toBeDisabled();
    await org.page.getByTestId('seat-code-retry').click();
    await expect(org.page.getByTestId('print-codes').locator('img')).toHaveCount(12);
    await expect(org.page.getByTestId('print-go')).toBeEnabled();
    await org.page.getByTestId('print-close').click();
    const seat = (await joinInfo(server.url)).rings[0].seats[0];
    expect((await fetch(`${server.url}/api/seat-code/${seat.id}`)).status).toBe(401);

    // ---- devices: a head judge and a judge join; the organizer sees them (19.1) ----
    const info = await joinInfo(server.url);
    const ring = info.rings.find((r) => r.name === 'Ring 1')!;
    const seatOf = (label: string) => ring.seats.find((s) => s.label === label)!;
    const head = await device(browser, 'head', laptop, `${server.url}/head?ring=${ring.id}&seat=${seatOf('Head judge').id}`);
    const judge = await device(browser, 'judge', tablet, `${server.url}/?ring=${ring.id}&seat=${seatOf('Judge 1').id}`);
    const spare = await device(browser, 'spare', tablet, `${server.url}/?ring=${ring.id}`);
    devices.push(head, judge, spare);
    await expect(head.page.getByTestId('head')).toBeVisible();
    // Seated or still at the join screen, a device keeps to the competition's theme (20.6).
    for (const d of [head, judge, spare]) await expect(d.page.locator('html')).toHaveAttribute('data-theme', 'blue');
    await expect(judge.page.getByTestId('shell')).toBeVisible();
    await spare.page.getByTestId('standby').click();
    await expect(spare.page.getByTestId('standby-note')).toBeVisible();
    // The head judge sitting down called the ring's first entry (5.10).
    await expect(judge.page.getByTestId('hdr-competitor')).toHaveText('Wei Zhang');

    await org.page.goto(server.url + '/admin#ops');
    const opsRing = org.page.getByTestId('ops-ring-ring-1');
    await expect(opsRing.getByTestId('ops-current')).toHaveText('Wei Zhang');
    await expect(opsRing.getByTestId('ops-seat-' + seatOf('Judge 1').id)).toHaveAttribute('data-rating', /good|unknown/, { timeout: 15_000 });
    // Display mode is the organizer's (14.5).
    await opsRing.getByTestId('display-mode').selectOption('blank');
    await opsRing.getByTestId('display-message').fill('Lunch');
    await opsRing.getByTestId('display-mode-set').click();
    const display = await device(browser, 'display', { width: 1920, height: 1080 }, `${server.url}/display/${ring.id}`);
    devices.push(display);
    await expect(display.page.getByTestId('blank')).toHaveText('Lunch');
    await opsRing.getByTestId('display-mode').selectOption('live');
    await opsRing.getByTestId('display-mode-set').click();
    await expect(display.page.getByTestId('floor')).toBeVisible();
    // Ready? is the organizer's request; each seat answers with one tap (19.13).
    await opsRing.getByTestId('ops-ready').click();
    for (const d of [judge, head]) {
      await expect(d.page.getByTestId('notice-ready')).toBeVisible();
      await d.page.getByTestId('ready-answer').click();
      await expect(d.page.getByTestId('notice-ready')).toHaveCount(0);
    }
    // Device actions: identify reaches the judge (19.7); standby placement into a seat (4.10).
    await org.page.getByTestId('ops-tab-devices').click();
    const judgeRow = org.page.locator('tr[data-testid^="device-"]').filter({ hasText: 'Judge 1' }).first();
    await judgeRow.getByTestId('device-actions').click();
    await org.page.getByTestId('act-identify').click();
    await expect(judge.page.getByTestId('identify')).toBeVisible();
    await org.page.getByTestId('act-message-text').fill('Please check your tablet stand');
    await org.page.getByTestId('act-message').click();
    await expect(judge.page.getByTestId('notices')).toContainText('tablet stand');
    const spareRow = org.page.locator('tr[data-testid^="device-"]').filter({ hasText: 'standby' }).first();
    await spareRow.getByTestId('device-actions').click();
    await org.page.getByTestId('act-seat').selectOption({ label: 'Ring 1 · Judge 2' });
    await org.page.getByTestId('act-seat-go').click();
    await expect(spare.page.getByTestId('shell')).toBeVisible();
    await expect(spare.page.getByTestId('hdr-seat')).toHaveText('Judge 2');
    // Readiness and alerts.
    await org.page.getByTestId('ops-tab-readiness').click();
    await expect(org.page.getByTestId('readiness-worst')).toBeVisible();
    await expect(org.page.getByTestId('readiness')).toContainText('Judge 3');
    // The ring's own items, its display among them, stay when the ring is chosen (19.11).
    await org.page.getByTestId('readiness-ring').selectOption({ label: 'Ring 1' });
    const readinessRow = (subject: string) => org.page.getByTestId('readiness').locator('tr').filter({ hasText: 'Ring 1' }).filter({ hasText: subject });
    await expect(readinessRow('Judge 3')).toHaveCount(1);
    await expect(readinessRow('Display')).toContainText('connected and good');
    await org.page.getByTestId('ops-tab-alerts').click();
    await expect(org.page.getByTestId('alerts')).toBeVisible();
    await org.page.getByTestId('nav-settings').click();
    await org.page.getByTestId('threshold-latency_degraded').fill('0.8');
    await org.page.getByTestId('thresholds-save').click();
    await expect(org.page.getByTestId('thresholds')).toHaveAttribute('data-unsaved', 'no');

    // ---- boards: a live-routine change is confirmed and told to the head judge (13.4); undo (13.9) ----
    await org.page.goto(server.url + '/admin#events');
    await org.page.getByTestId('event-adv-cq').getByTestId('event-open').click();
    const detail = org.page.getByTestId('event-detail-adv-cq');
    // The edit card opens in the row under the event's own.
    await expect(org.page.locator('[data-testid="event-adv-cq"] + tr').getByTestId('event-detail-adv-cq')).toBeVisible();
    await expect(detail.getByTestId('entry-adv-cq/c1')).toContainText('on the floor');
    await detail.getByTestId('entry-adv-cq/c1').getByTestId('entry-more').click();
    await org.page.getByTestId('entry-withdraw').click();
    await expect(org.page.getByTestId('guard-confirm')).toContainText('on the floor');
    await org.page.getByTestId('guard-confirm').getByTestId('confirm-yes').click();
    await expect(detail.getByTestId('entry-adv-cq/c1')).toContainText('withdrawn');
    await expect(head.page.getByTestId('notices')).toContainText('changed the current entry');
    await org.page.getByTestId('undo').click();
    await expect(detail.getByTestId('entry-adv-cq/c1')).not.toContainText('withdrawn');
    // Rename, reorder and a split as create plus move (13.1, 13.2).
    await detail.getByTestId('entry-adv-cq/c2').getByTestId('entry-up').click();
    await expect(detail.getByTestId('entries').locator('tr').first()).toContainText('Li Na');
    await detail.getByTestId('event-split').click();
    await org.page.getByTestId('split-name').fill('Advanced Changquan B');
    await org.page.getByTestId('split-adv-cq/c2').check();
    await org.page.getByTestId('split-go').click();
    await expect(org.page.getByTestId('event-advanced-changquan-b')).toBeVisible();
    await expect(detail.getByTestId('entries').locator('tr')).toHaveCount(1);
    // The judge's device followed every change live (13.3).
    await expect(judge.page.getByTestId('hdr-competitor')).toHaveText('Wei Zhang');

    // ---- roster: add and merge (13.1) ----
    await org.page.goto(server.url + '/admin#roster');
    // The form is a dialog the organizer types into: a click outside it leaves it open with
    // what was typed, and Escape is its Cancel.
    await org.page.getByTestId('competitor-add').click();
    await org.page.getByTestId('form-name').fill('Not kept');
    await org.page.getByTestId('competitor-form').click({ position: { x: 5, y: 5 } });
    await expect(org.page.getByTestId('form-name')).toHaveValue('Not kept');
    await org.page.keyboard.press('Escape');
    await expect(org.page.getByTestId('competitor-form')).toHaveCount(0);
    await expect(org.page.getByTestId('competitors')).not.toContainText('Not kept');
    await org.page.getByTestId('competitor-add').click();
    await org.page.getByTestId('form-name').fill('Wei Zhang (duplicate)');
    await org.page.getByTestId('form-save').click();
    await expect(org.page.getByTestId('competitors')).toContainText('Wei Zhang (duplicate)');
    await org.page.getByTestId('competitor-wei-zhang-duplicate').getByTestId('edit-wei-zhang-duplicate').click();
    await org.page.getByTestId('competitor-form').getByTestId('merge-wei-zhang-duplicate').click();
    await org.page.getByTestId('merge-into').selectOption({ label: 'Wei Zhang #101 · Northgate' });
    await org.page.getByTestId('merge-dialog').getByTestId('confirm-yes').click();
    await expect(org.page.getByTestId('competitors')).not.toContainText('Wei Zhang (duplicate)');
    // Entered text is text wherever it is shown (21.2): a name written as markup renders literally.
    await org.page.getByTestId('competitor-add').click();
    await org.page.getByTestId('form-name').fill('<b onmouseover="alert(1)">Markup</b> Name');
    await org.page.getByTestId('form-save').click();
    await expect(org.page.getByTestId('competitors')).toContainText('<b onmouseover="alert(1)">Markup</b> Name');
    expect(await org.page.getByTestId('competitors').locator('b').count()).toBe(0);

    // ---- rulesets: an invalid definition is refused with its problems (3.3) ----
    await org.page.goto(server.url + '/admin#rulesets');
    await expect(org.page.getByTestId('ruleset-uswu-ten-point-2')).toContainText('shipped');
    await org.page.getByTestId('ruleset-add-fold').locator('summary').click();
    await org.page.getByTestId('ruleset-source').fill('format: 1\nid: local\nversion: 1\nname: Local\n');
    await org.page.getByTestId('ruleset-add').click();
    await expect(org.page.getByTestId('ruleset-error')).toContainText('problem');

    // ---- audit and timing ----
    await org.page.goto(server.url + '/admin#audit');
    await org.page.getByTestId('audit-kind').selectOption('ring');
    await org.page.getByTestId('audit-id').selectOption({ label: 'Ring 1' });
    await org.page.getByTestId('audit-load').click();
    await expect(org.page.getByTestId('audit-entries')).toContainText('ring.next');
    await expect(org.page.getByTestId('audit-entries')).toContainText('seat.claim');
    await org.page.goto(server.url + '/admin#timing');
    await expect(org.page.getByTestId('timing-stats')).toContainText('0 excluded');
    await org.page.goto(server.url + '/admin#ops');
    const timed = org.page.getByTestId('timing-ring-' + ring.id);
    await expect(timed).toContainText('typical for ');
    await timed.getByTestId('break-new').click();
    await timed.getByTestId('break-from').fill('2026-11-07T12:30');
    await timed.getByTestId('break-add').click();
    await expect(timed).toContainText('Lunch');

    // ---- results page: all-around configuration, public results, the feed, a relay (24.1, 15.7, 25) ----
    await org.page.goto(server.url + '/admin#results');
    await expect(org.page.getByTestId('standings-adv-cq')).toContainText('No published results yet');
    await org.page.getByTestId('results-tab-all-around').click();
    await org.page.getByTestId('aa-enabled').check();
    await org.page.getByTestId('aa-count').fill('3');
    await org.page.getByTestId('aa-config-save').click();
    await expect(org.page.getByTestId('all-around')).toBeVisible();
    await expect(org.page.getByTestId('all-around')).toContainText('Best 3 scores count');
    await org.page.getByTestId('nav-settings').click();
    expect((await fetch(server.url + '/api/results')).status).toBe(403);
    await org.page.getByTestId('public-results').check();
    await org.page.getByTestId('public-names').selectOption('first-initial');
    await org.page.getByTestId('public-settings-save').click();
    await expect.poll(async () => (await fetch(server.url + '/api/results')).status).toBe(200);
    // The feed is off until turned on; a relay key is shown once (25.1, 25.5).
    await org.page.getByTestId('key-name').fill('Guest Wi-Fi');
    await org.page.getByTestId('key-issue').click();
    const relayKey = (await org.page.getByTestId('key-value').textContent())!.trim();
    expect(relayKey).toMatch(/^rk_/);
    // The list of relays, open all the while, gains the new key and follows the relay's fetches.
    const relayRow = org.page.getByTestId('relay-keys').locator('tbody tr', { hasText: 'Guest Wi-Fi' });
    await expect(relayRow).toContainText('never');
    expect((await fetch(server.feedURL, { headers: { Authorization: 'Bearer ' + relayKey } })).status).toBe(404);
    await org.page.getByTestId('public-feed').check();
    await org.page.getByTestId('public-settings-save').click();
    await expect.poll(async () => (await fetch(server.feedURL, { headers: { Authorization: 'Bearer ' + relayKey } })).status).toBe(200);
    const feed = (await (await fetch(server.feedURL, { headers: { Authorization: 'Bearer ' + relayKey } })).json()) as { format: string; revision: number; competition: { name: string } };
    expect(feed.format).toBe('tpz-feed');
    await expect(relayRow).not.toContainText('never', { timeout: 15_000 });
    expect(feed.competition.name).toBe('Scenario Cup');
    expect((await fetch(server.feedURL, { headers: { Authorization: 'Bearer nope' } })).status).toBe(401);
    // A relay serves the public page from its copy and says when it was updated (25.8, 25.11).
    await server.startRelay(relayKey);
    const viewer = await device(browser, 'viewer', { width: 390, height: 844 }, server.relayURL + '/');
    devices.push(viewer);
    await expect(viewer.page.getByTestId('results')).toHaveAttribute('data-mode', 'relay');
    await expect(viewer.page.getByTestId('results-title')).toHaveText('Scenario Cup', { timeout: 15_000 });
    await expect(viewer.page.getByTestId('relay-updated')).toHaveAttribute('data-stale', 'false');
    await expect(viewer.page.getByTestId('standings-adv-cq')).toBeVisible();
    expect((await fetch(server.relayURL + '/api/time')).status).toBe(404);
    // The relay's record reaches the operations view (25.14).
    await org.page.goto(server.url + '/admin#ops');
    await expect(org.page.getByTestId('ops-relays')).toContainText('Guest Wi-Fi', { timeout: 15_000 });
    await server.stopRelay();

    // ---- setup: backups to a folder, on demand and reported (17.5); the address card (1.3) ----
    await org.page.goto(server.url + '/admin#setup');
    await expect(org.page.getByTestId('address-url')).toHaveText(server.url);
    const backups = mkdtempSync(join(tmpdir(), 'tpz-e2e-backups-'));
    await org.page.getByTestId('nav-settings').click();
    mkdirSync(join(backups, 'usb'));
    const location = org.page.getByTestId('setting-backup-location');
    const saveBackup = org.page.getByTestId('backups-save');
    // Until one is set the location is beside the competition's folder; another counts once it is saved.
    await expect(location).toHaveValue(join(dirname(server.location), 'backups'));
    await expect(org.page.getByTestId('backup-now')).toBeEnabled();
    await expect(saveBackup).toBeDisabled();
    // The folder is chosen from the server's own; a folder that is not there opens the top.
    await location.fill(join(backups, 'missing'));
    await expect(org.page.getByTestId('backup-now')).toBeDisabled();
    await org.page.getByTestId('setting-backup-browse').click();
    await expect(org.page.getByTestId('folder-up')).toBeDisabled();
    await org.page.getByTestId('folder-cancel').click();
    await expect(location).toHaveValue(join(backups, 'missing'));
    await location.fill(backups);
    await org.page.getByTestId('setting-backup-browse').click();
    await expect(org.page.getByTestId('folder-path')).toHaveText(backups);
    await org.page.getByTestId('folder-list').getByRole('button', { name: 'usb' }).click();
    await expect(org.page.getByTestId('folder-path')).toHaveText(join(backups, 'usb'));
    await org.page.getByTestId('folder-choose').click();
    await expect(location).toHaveValue(join(backups, 'usb'));
    await org.page.getByTestId('setting-backup-browse').click();
    await org.page.getByTestId('folder-up').click();
    await expect(org.page.getByTestId('folder-path')).toHaveText(backups);
    await org.page.getByTestId('folder-choose').click();
    await expect(location).toHaveValue(backups);
    // One Save for the three settings, and none of them saved while one is no number.
    await org.page.getByTestId('setting-backup-interval').fill('');
    await expect(saveBackup).toBeDisabled();
    await org.page.getByTestId('setting-backup-interval').fill('20');
    await org.page.getByTestId('setting-backup-keep').fill('12');
    await saveBackup.click();
    await expect(saveBackup).toBeDisabled();
    await expect(org.page.getByTestId('backup-now')).toBeEnabled();
    await org.page.reload();
    await expect(location).toHaveValue(backups);
    await expect(org.page.getByTestId('setting-backup-interval')).toHaveValue('20');
    await expect(org.page.getByTestId('setting-backup-keep')).toHaveValue('12');
    await org.page.getByTestId('backup-now').click();
    await expect(org.page.getByTestId('backup-message')).toContainText('Backup written', { timeout: 15_000 });
    const files = readdirSync(backups).filter((f) => f.endsWith('.zip'));
    expect(files).toHaveLength(1);
    await expect(org.page.getByTestId('backup-status')).toContainText('Last backup');

    // ---- a replacement machine restores the backup at first start (17.6) ----
    const spareServer = new Server(18093);
    await spareServer.start();
    try {
      const org2 = await device(browser, 'organizer of the spare', laptop, spareServer.url + "/admin");
      devices.push(org2);
      await expect(org2.page.getByTestId('first-start')).toBeVisible();
      await org2.page.getByTestId('restore-file').setInputFiles(join(backups, files[0]));
      await org2.page.getByTestId('restore-submit').click();
      await expect(org2.page.getByTestId('restore-message')).toContainText('restored "Scenario Cup"', { timeout: 15_000 });
      // The page reloads to the competition's own sign-in; the account came with it.
      await expect(org2.page.getByTestId('sign-in')).toBeVisible({ timeout: 15_000 });
      await signIn(org2.page);
      await expect(org2.page.getByTestId('organizer')).toBeVisible();
      await org2.page.goto(spareServer.url + '/admin#roster');
      await expect(org2.page.getByTestId('competitors')).toContainText('Wei Zhang');
      // Once it holds a competition, the spare refuses another restore.
      const again = await fetch(spareServer.url + '/api/restore', { method: 'POST', body: readFileSync(join(backups, files[0])) });
      expect(again.status).toBe(409);
      // Reset (13.10): the dialog states the effect and can be declined; confirmed, the
      // competition is back in setup with its roster, and the log still replays.
      await org2.page.goto(spareServer.url + '/admin#setup');
      await expect(org2.page.getByTestId('setup').locator('section').first()).toHaveAttribute('data-testid', 'address');
      await org2.page.getByTestId('reset-competition').click();
      await expect(org2.page.getByTestId('reset-confirm')).toContainText('Scenario Cup');
      await org2.page.getByTestId('confirm-no').click();
      await expect(org2.page.getByTestId('reset-confirm')).toHaveCount(0);
      await org2.page.getByTestId('reset-competition').click();
      await org2.page.getByTestId('reset-password').fill('correct horse battery');
      await org2.page.getByTestId('confirm-yes').click();
      await expect(org2.page.getByTestId('reset-done')).toBeVisible();
      await expect(org2.page.getByTestId('comp-status')).toHaveText('setup');
      await org2.page.goto(spareServer.url + '/admin#roster');
      await expect(org2.page.getByTestId('competitors')).toContainText('Wei Zhang');
      spareServer.run('verify', spareServer.location);
    } finally {
      await spareServer.dispose();
      rmSync(backups, { recursive: true, force: true });
    }

    // ---- offline: controls are disabled with the reason (16.4) ----
    await server.stop();
    await expect(org.page.getByTestId('offline-banner')).toBeVisible({ timeout: 15_000 });
    await server.start();
    await expect(org.page.getByTestId('offline-banner')).toHaveCount(0, { timeout: 30_000 });
    await server.stop();
    server.run('verify', server.location);
  } finally {
    for (const d of devices) await d.context.close().catch(() => undefined);
    await server.dispose();
  }
});

test('organizer: a CSV with Chinese names meets the ring made by hand, and a changed team is the same competitor', async ({ browser }) => {
  const server = new Server(18284);
  await server.start();
  const { context, page } = await device(browser, 'organizer', laptop, server.url + '/admin');
  const choose = (name: string, text: string) => page.getByTestId('import-file').setInputFiles({ name, mimeType: 'text/plain', buffer: Buffer.from(text) });
  try {
    await signIn(page);
    await choose('cup.yaml', 'format: tpz-competition\nversion: 1\ncompetition: { name: "Script Cup", theme: red }\n');
    await page.getByTestId('import-apply').click();
    await expect(page.getByTestId('org-competition')).toHaveText('Script Cup');
    await page.getByTestId('nav-events').click();
    await page.getByTestId('ring-new-name').fill('场地一');
    await page.getByTestId('ring-create').click();
    await expect(page.getByTestId('ring-场地一')).toBeVisible();

    // ---- one rule for the keys made by hand and from a CSV (design §8.3) ----
    await page.getByTestId('nav-setup').click();
    await choose('roster.csv', 'Name,Event,School\n王小明,长拳,Lakeside\n王小明,刀术,Lakeside\n');
    await page.getByTestId('csv-ring').fill('场地一');
    await page.getByTestId('csv-convert').click();
    await expect(page.getByTestId('item-ring-场地一')).toHaveAttribute('data-action', 'skip');
    await expect(page.getByTestId('preview-counts')).toContainText(/create: 5 .*error: 0/);
    await page.getByTestId('import-apply').click();
    await expect(page.getByTestId('import-done')).toBeVisible();

    // ---- a link to a record whose key is not ASCII opens the record (20.14) ----
    await page.getByTestId('nav-roster').click();
    await page.getByTestId('entered-场地一/长拳').click();
    await expect(page.getByTestId('event-detail-场地一/长拳')).toBeVisible();
    await page.reload();
    await expect(page.getByTestId('event-detail-场地一/长拳')).toBeVisible();

    // ---- what was said of a file's rows is not said of the next file ----
    await page.getByTestId('nav-setup').click();
    await choose('roster.csv', 'Name,Event\n王小明,\n');
    await page.getByTestId('csv-convert').click();
    await expect(page.getByTestId('csv-problems')).toHaveText('row 2: no event');
    await choose('roster.csv', 'Name,Event\n王小明,长拳\n');
    await expect(page.getByTestId('csv-problems')).toHaveCount(0);

    // ---- a changed team: the answer is previewed before it is applied (2.8) ----
    await page.getByTestId('nav-setup').click();
    await choose('roster.csv', 'Name,Event,School\n王小明,长拳,Northgate\n王小明,刀术,Northgate\n');
    await page.getByTestId('csv-ring').fill('场地一');
    await page.getByTestId('csv-convert').click();
    await page.getByTestId('preview-changes').locator('summary').click();
    const apply = page.getByTestId('import-apply');
    await page.getByTestId('import-continue').check();
    await page.getByTestId('import-replan').click();
    await expect(apply).toBeEnabled();
    await page.getByTestId('resolve-王小明-northgate').selectOption('same');
    await expect(apply).toBeDisabled();
    await page.getByTestId('import-replan').click();
    await expect(page.getByTestId('item-competitor-王小明-northgate')).toHaveAttribute('data-action', 'change');
    await expect(page.getByTestId('item-entry-场地一/长拳/王小明-northgate')).toContainText('key: 场地一/长拳/王小明-lakeside → 场地一/长拳/王小明-northgate');
    await apply.click();
    await expect(page.getByTestId('import-done')).toContainText('0 created, 3 changed');
    await expect(page.getByTestId('import-error')).toHaveCount(0);
  } finally {
    await context.close();
    await server.dispose();
  }
});
