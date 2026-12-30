// The organizer application's layout: the pages grouped by what the
// organizer is doing, the settings on one page beside the competition's own
// (20.13, 20.19), the competition's status and its commands in the header
// (19.10), the page the application opens on, and the product's name as the
// way back to the home page (20.12).
import { test, expect } from '@playwright/test';
import { Server, device, joinInfo, openAdmin } from './server';

const laptop = { width: 1366, height: 768 };

test('organizer: grouped pages, the Settings and About pages, the status in the header and the way home', async ({ browser }) => {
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
    expect(await pagesOf('prepare')).toEqual(['nav-setup', 'nav-roster', 'nav-events', 'nav-rings']);
    expect(await pagesOf('run')).toEqual(['nav-ops', 'nav-timing']);
    expect(await pagesOf('results')).toEqual(['nav-results', 'nav-audit']);
    expect(await pagesOf('settings')).toEqual(['nav-settings', 'nav-guides', 'nav-about']);
    await expect(page.getByTestId('nav-group-prepare')).toContainText('Prepare');
    await expect(page.getByTestId('nav-setup')).toHaveText('Competition');
    await expect(page.getByTestId('org-competition')).toHaveText('Sample Wushu Open');

    // ---- the competition's page keeps what is the competition's ----
    const setup = page.getByTestId('setup');
    // The address's code is shown when it is asked for (1.3); a server on one address has no others.
    const address = setup.getByTestId('address');
    await expect(address).toContainText('Devices open this address.');
    await expect(address.getByTestId('address-url')).toHaveText([server.url]);
    await expect(address.getByTestId('address-others')).toHaveCount(0);
    await expect(address).not.toContainText('version');
    await expect(address.getByTestId('address-code')).toHaveCount(0);
    await address.getByRole('button', { name: 'QR code' }).click();
    await expect(address.getByTestId('address-code')).toBeVisible();
    await address.getByRole('button', { name: 'QR code' }).click();
    await expect(address.getByTestId('address-code')).toHaveCount(0);
    await expect(setup.getByTestId('import')).toBeVisible();
    await expect(setup.getByTestId('rulesets')).toBeVisible();
    await expect(setup.getByTestId('reset-competition')).toBeVisible();
    for (const moved of ['backups', 'compression', 'account', 'update', 'thresholds', 'export-file', 'comp-name', 'judging-settings', 'join-code', 'setting-cycle', 'setting-outlier']) {
      await expect(setup.getByTestId(moved), moved).toHaveCount(0);
    }

    // ---- Settings: every setting of the competition, the relays' keys and the account, in their order ----
    await page.getByTestId('nav-settings').click();
    const settings = page.getByTestId('settings');
    await expect(settings.getByTestId('backups')).toBeVisible();
    await expect(settings.getByTestId('thresholds')).toBeVisible();
    expect(await settings.locator('> section').evaluateAll((cards) => cards.map((c) => c.getAttribute('data-testid')))).toEqual([
      'competition', 'join-code-card', 'judging-settings', 'display-settings', 'compression', 'public-settings', 'relay-keys', 'backups', 'thresholds', 'account']);
    // One card for the backups: a backup now, then the exports, then the settings.
    const backups = settings.getByTestId('backups');
    await expect(backups.getByTestId('backup-now')).toHaveText('Back up now');
    await expect(backups.getByRole('heading')).toHaveText(['Backups', 'Export', 'Settings']);
    await expect(backups.getByTestId('export-file')).toHaveText('Competition setup');
    await expect(backups.getByTestId('export-log')).toHaveText('Complete backup');
    await expect(backups.getByRole('button', { name: 'Save' })).toHaveCount(1);
    await settings.getByTestId('threshold-latency_degraded').fill('0.8');
    await settings.getByTestId('thresholds-save').click();
    await expect(page.getByTestId('note-saved')).toBeVisible();
    await expect(settings.getByTestId('thresholds')).toHaveAttribute('data-unsaved', 'no');
    await expect(settings.getByTestId('setting-compress-files')).toBeChecked();

    // ---- About: the version, its update, and whose program it is ----
    const { version } = await (await fetch(server.url + '/api/address')).json() as { version: string };
    await page.getByTestId('nav-about').click();
    await expect(org).toHaveAttribute('data-page', 'about');
    await expect(page.getByTestId('running-version')).toHaveText(version);
    await expect(page.getByTestId('update')).toBeVisible();
    expect(await page.getByTestId('about').locator('> section').evaluateAll((cards) => cards.map((c) => c.getAttribute('data-testid')))).toEqual(['version', 'update', 'credits']);
    const credits = page.getByTestId('credits');
    await expect(credits).toContainText('Allen Chung');
    await expect(credits).toContainText('GNU General Public License, version 3');
    await expect(credits.getByRole('link', { name: 'github.com/achushu/tpz-v2' })).toHaveAttribute('href', 'https://github.com/achushu/tpz-v2');

    // ---- Operations has neither the thresholds nor a pause of its own ----
    await page.getByTestId('nav-ops').click();
    await expect(page.getByTestId('ops-tab-rings')).toBeVisible();
    await expect(page.getByTestId('ops-tab-thresholds')).toHaveCount(0);
    await expect(page.getByTestId('ops').getByRole('button', { name: 'Pause' })).toHaveCount(0);

    // ---- the timing defaults are with the estimates ----
    await page.getByTestId('nav-timing').click();
    await expect(page.getByTestId('setting-cycle')).toHaveValue('150');
    await expect(page.getByTestId('setting-outlier')).toHaveValue('900');
    await page.getByTestId('setting-cycle').fill('120');
    await page.getByTestId('timing-settings-save').click();
    await expect(page.getByTestId('timing-settings-save')).toBeDisabled();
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

// The readiness check asked for by itself as judging starts or goes on (19.12). Nobody is seated, so it has much to say.
test('organizer: Start and Resume say what the readiness check does not pass', async ({ browser }) => {
  test.setTimeout(120_000);
  const server = new Server(18208);
  const context = await browser.newContext({ viewport: laptop });
  try {
    const page = await openAdmin(server, context, '#timing');
    const org = page.getByTestId('organizer');
    const status = page.getByTestId('comp-status');
    const note = page.getByTestId('note-readiness');
    const resume = page.getByTestId('status-running');
    const pause = async () => {
      await page.getByTestId('status-paused').click();
      await expect(status).toHaveText('paused');
    };

    // ---- Start: what does not pass is said, and the page stays ----
    await expect(status).toHaveText('setup', { timeout: 15_000 });
    await resume.click();
    await expect(note).toContainText(/Readiness check: fail \d+/);
    await expect(org).toHaveAttribute('data-page', 'timing');
    await note.getByTestId('note-dismiss').click();
    await expect(note).toHaveCount(0);

    // ---- Resume says it again, a pause takes it away, and its link opens the list ----
    await pause();
    await resume.click();
    await expect(note).toBeVisible();
    await pause();
    await expect(note).toHaveCount(0);
    await resume.click();
    await note.getByTestId('note-link').click();
    await expect(page).toHaveURL(/#ops\/readiness$/);
    const list = page.getByTestId('readiness');
    await expect(list).toBeVisible();
    await expect(note).toHaveCount(0);

    // ---- with the list open there is no notice. The answers are numbered: the check made on Resume is
    // one of the first two after it, so once the list shows a later one, that check has been answered ----
    let asked = 0;
    await page.route('**/api/ops/readiness', (r) => r.fulfill({ json: { at: '', worst: 'fail', items: [{ subject: 'store', verdict: 'fail', detail: `answer ${++asked}.` }] } }));
    await pause();
    await resume.click();
    await expect(status).toHaveText('running');
    const before = asked;
    await expect.poll(async () => Number((await list.textContent())!.match(/answer (\d+)\./)?.[1] || 0), { timeout: 30_000 }).toBeGreaterThan(before + 1);
    await expect(note).toHaveCount(0);
    await page.unroute('**/api/ops/readiness');

    // ---- a check that could not be made gives the reason ----
    await page.getByTestId('nav-timing').click();
    await page.route('**/api/ops/readiness', (r) => r.fulfill({ status: 500, json: { error: 'the store did not answer' } }));
    await pause();
    await resume.click();
    await expect(note).toContainText('Readiness check: the store did not answer');
    await page.unroute('**/api/ops/readiness');

    // ---- everything passes: nothing is said, by the time a card saved afterwards has said its own ----
    await page.route('**/api/ops/readiness', (r) => r.fulfill({ json: { at: '', worst: 'pass', items: [{ subject: 'store', verdict: 'pass' }] } }));
    await pause();
    const answer = page.waitForResponse('**/api/ops/readiness');
    await resume.click();
    await answer;
    await page.getByTestId('setting-cycle').fill('120');
    await page.getByTestId('timing-settings-save').click();
    await expect(page.getByTestId('note-saved')).toBeVisible();
    await expect(page.getByTestId('notes').locator('.notice')).toHaveCount(1);
  } finally {
    await context.close();
    await server.dispose();
  }
});

// The address given out (1.3). The scenarios' server listens on one address alone, so the several
// of a laptop with a VPN and a virtual machine are answered here in its place.
test('organizer: another of the machine\'s addresses is given out', async ({ browser }) => {
  test.setTimeout(120_000);
  const server = new Server(18205);
  const context = await browser.newContext({ viewport: laptop });
  const names: Record<string, string> = { 'http://10.2.0.2:8080': 'ProtonVPN', 'http://192.168.56.1:8080': 'VMware VMnet1', 'http://192.168.1.20:8080': 'Wi-Fi' };
  const [vpn, vm, wifi] = Object.keys(names);
  let main = vpn, gone = '';
  const answer = () => ({ addresses: [main, ...Object.keys(names).filter((a) => a !== main && a !== gone)].map((a) => ({ address: a, interface: a === gone ? '' : names[a], main: a === main, here: a !== gone })) });
  await context.route('**/api/addresses', (r) => r.fulfill({ json: answer() }));
  await context.route('**/api/address', async (r) => {
    if (r.request().method() !== 'POST') return r.continue();
    main = (r.request().postDataJSON() as { address: string }).address;
    return r.fulfill({ json: answer() });
  });
  const codes: string[] = [];
  context.on('request', (r) => { if (r.url().includes('/api/address.png')) codes.push(decodeURIComponent(r.url().split('of=')[1])); });
  try {
    const page = await openAdmin(server, context);
    const card = page.getByTestId('address');
    const others = card.getByTestId('address-others');
    const use = (address: string) => others.getByRole('listitem').filter({ hasText: address }).getByRole('button', { name: 'Use this address' });

    // ---- the one given out, with its interface; the others folded away ----
    await expect(card.getByTestId('address-main')).toContainText('ProtonVPN');
    await expect(card.getByTestId('address-url')).toHaveText(vpn);
    await expect(others).toContainText('Other addresses (2)');
    await expect(use(wifi)).toBeHidden();
    await card.getByTestId('address-code-toggle').click();
    await expect(card.getByTestId('address-code')).toHaveAttribute('alt', vpn);

    // ---- with no seat held the choice acts at once, and the code follows ----
    await others.locator('summary').click();
    await use(wifi).click();
    await expect(card.getByTestId('address-url')).toHaveText(wifi);
    await expect(card.getByTestId('address-main')).toContainText('Wi-Fi');
    await expect(card.getByTestId('address-code')).toHaveAttribute('alt', wifi);
    await expect.poll(() => codes).toEqual([vpn, wifi]);
    await expect(use(vpn)).toBeVisible();
    await expect(page.getByTestId('address-confirm')).toHaveCount(0);

    // ---- with a seat held it asks first ----
    const ring = (await joinInfo(server.url)).rings[0];
    const judge = await device(browser, 'judge', laptop, `${server.url}/join?ring=${ring.id}&seat=${ring.seats.find((x) => x.label === 'Judge 1')!.id}`);
    await expect(page.getByTestId('ready-devices')).toContainText('1 of ', { timeout: 15_000 });
    await use(vm).click();
    await expect(page.getByTestId('address-confirm')).toContainText('1 device holds a seat.');
    await page.getByTestId('confirm-no').click();
    await expect(card.getByTestId('address-url')).toHaveText(wifi);
    await use(vm).click();
    await page.getByTestId('confirm-yes').click();
    await expect(card.getByTestId('address-url')).toHaveText(vm);
    await judge.context.close();

    // ---- an address the machine has lost is marked, and stays ----
    gone = vm;
    await expect(card.getByTestId('address-gone')).toHaveText('not on this machine now', { timeout: 15_000 });
    await expect(card.getByTestId('address-url')).toHaveText(vm);
  } finally {
    await context.close();
    await server.dispose();
  }
});
