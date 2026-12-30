// Faults found by the interface review of 16 December 2026, over the sample
// competition's ten-point ring: one routine of a pair published while the
// other runs, an adjustment typed but not added, two judges' devices changed
// over, the age-group labels, and a tie whose competitors change while it is
// being resolved; then the organizer's pages and what the screens show while
// the server is away.
import { test, expect, type Browser, type BrowserContext, type Page } from '@playwright/test';
import { resolve } from 'node:path';
import { Server, joinInfo, root, signIn, when } from './server';

const tablet = { width: 1024, height: 768 };
const laptop = { width: 1366, height: 768 };

test('a pair published in turn, a typed adjustment, devices changed over, age groups, a changing tie', async ({ browser }) => {
  const server = new Server(18105);
  const contexts: BrowserContext[] = [];
  const errors: string[] = [];
  const open = async (b: Browser, viewport: { width: number; height: number }, path: string): Promise<Page> => {
    const context = await b.newContext({ viewport });
    contexts.push(context);
    const page = await context.newPage();
    page.on('pageerror', (e) => errors.push(e.message));
    await page.goto(server.url + path);
    return page;
  };
  try {
    server.setup(resolve(root, 'examples', 'sample-competition.yaml'), [{ key: 'ring-1', judges: 10 }, { key: 'ring-2', judges: 5 }], { auto_advance: false });
    await server.start();
    const ring = (await joinInfo(server.url)).rings.find((r) => r.name === 'Ring 2')!;
    const seatID = (label: string) => ring.seats.find((s) => s.label === label)!.id;
    const sit = async (label: string, viewport = tablet) => {
      const page = await open(browser, viewport, `/?ring=${ring.id}&seat=${seatID(label)}`);
      await expect(page.getByTestId('connection')).toHaveAttribute('data-state', 'connected', { timeout: 15_000 });
      return page;
    };
    const head = await sit('Head judge', laptop);
    const timekeeper = await sit('Timekeeper');
    const judges: Page[] = [];
    for (let i = 1; i <= 5; i++) judges.push(await sit('Judge ' + i));
    const score = async (entry: string, value: string) => {
      for (const j of judges) {
        const scope = j.getByTestId('routine-' + entry);
        for (const ch of value.replace('.', '')) await scope.locator(`[data-key="${ch}"]`).click();
        await scope.getByTestId('submit').click();
        await expect(scope.getByTestId('submitted-value')).toHaveText(value);
      }
    };

    // ---- each routine of a pair keeps its Stop until it is itself published (23.6, 23.7) ----
    const partner = head.getByTestId('order').locator('.row', { has: head.locator('[data-testid^="order-pair-"]') }).first();
    await partner.hover();
    await partner.locator('.pair').click();
    await expect(head.locator('[data-testid^="hj-routine-"]')).toHaveCount(2);
    await timekeeper.getByTestId('start').click();
    const stops = timekeeper.locator('[data-testid^="stop-"]');
    await expect(stops).toHaveCount(2);
    const [first, second] = await stops.evaluateAll((els) => els.map((e) => e.getAttribute('data-testid')!.replace('stop-', '')));
    await timekeeper.getByTestId('stop-' + first).click();
    await score(first, '8.50');

    // ---- an adjustment typed but not added is in the confirmation (11.5), on its own card only ----
    const card = head.getByTestId('hj-routine-' + first);
    await card.getByTestId('adjust-open').click();
    await card.getByTestId('adjust-amount').fill('0.10');
    await card.getByTestId('adjust-reason').fill('late start');
    await card.getByTestId('publish').click();
    await expect(head.getByTestId('publish-typed')).toHaveText('An adjustment is typed but not added: 0.10 late start');
    await head.getByTestId('publish-cancel').click();
    await card.getByTestId('adjust-amount').fill('');
    await card.getByTestId('adjust-reason').fill('');
    await card.getByTestId('publish').click();
    await expect(head.getByTestId('publish-result')).toHaveText('8.50');
    await expect(head.getByTestId('publish-typed')).toHaveCount(0);
    await head.getByTestId('publish-confirm').click();
    await expect(card.getByTestId('published-value')).toBeVisible();

    await expect(timekeeper.getByTestId('stop-' + first)).toHaveCount(0);
    await timekeeper.getByTestId('stop-' + second).click();
    await expect(timekeeper.getByTestId('timer-' + second).getByTestId('timer-state')).toContainText('Stopped');
    await score(second, '8.50');
    await head.getByTestId('hj-routine-' + second).getByTestId('publish').click();
    await head.getByTestId('publish-confirm').click();
    await expect(head.getByTestId('order-' + second)).toHaveAttribute('data-state', 'published');

    // ---- the age groups are listed and kept wherever they are edited (2.9, 13.1) ----
    const org = await open(browser, laptop, '/admin');
    await signIn(org);
    // One more comes from a file that holds only labels, which is added to the lists.
    await org.getByTestId('nav-setup').click();
    await org.getByTestId('import-file').setInputFiles({ name: 'labels.yaml', mimeType: 'application/yaml', buffer: Buffer.from('format: tpz-competition\nversion: 1\nlabels:\n  age-group: [Senior]\n') });
    await expect(org.getByTestId('new-labels')).toContainText('Senior (0)');
    await org.getByTestId('import-apply').click();
    await expect(org.getByTestId('import-done')).toBeVisible();
    await org.getByTestId('nav-roster').click();
    await org.getByTestId('edit-s-101').click();
    await expect(org.getByTestId('form-age_group')).toHaveValue('Adult');
    await org.getByTestId('form-age_group').selectOption('Senior');
    await org.getByTestId('competitor-form-save').click();
    await expect(org.getByTestId('competitor-s-101')).toContainText('Senior');
    await org.getByTestId('nav-events').click();
    await org.getByTestId('event-beg-cq-a').getByTestId('event-open').click();
    await expect(org.getByTestId('detail-label-age_group')).toHaveValue('Adult');
    await org.getByTestId('detail-label-age_group').selectOption('Senior');
    await org.getByTestId('event-detail-beg-cq-a-save').click();
    // The undo is offered once the server has accepted the change; until then a reload would lose it.
    await expect(org.getByTestId('undo')).toContainText('Beginner Changquan Adult');
    await org.reload();
    await org.getByTestId('event-beg-cq-a').getByTestId('event-open').click();
    await expect(org.getByTestId('detail-label-age_group')).toHaveValue('Senior');
    await expect(org.getByTestId('error')).toHaveCount(0);

    // ---- two judges' devices changed over: each shows its new seat by itself (4.5, 20.10) ----
    await org.getByTestId('nav-rings').click();
    const row = (label: string) => org.getByTestId('seat-row-' + seatID(label));
    const deviceIn = async (label: string) => (await row(label).getByTestId('seat-device').locator('small').textContent())!.trim();
    const one = await deviceIn('Judge 1');
    const two = await deviceIn('Judge 2');
    const assign = async (label: string, device: string) => {
      const select = row(label).getByTestId('assign-device');
      await select.selectOption((await select.locator(`option[value^="${device}"]`).getAttribute('value'))!);
      await row(label).getByTestId('assign-go').click();
      await expect(row(label).getByTestId('seat-device')).toContainText(device);
    };
    await assign('Judge 2', one);
    await expect(judges[1].getByTestId('replaced')).toBeVisible();
    await assign('Judge 1', two);
    await expect(judges[0].getByTestId('hdr-seat')).toHaveText('Judge 2');
    await expect(judges[1].getByTestId('replaced')).toHaveCount(0);
    await expect(judges[1].getByTestId('hdr-seat')).toHaveText('Judge 1');
    await expect(judges[1].getByTestId('connection')).toHaveAttribute('data-state', 'connected');

    // ---- a tie whose competitors change after an order was chosen (15.2) ----
    // The pair and the next routine of the first event are on 8.50, and the order is chosen for the
    // three. The organizer's page follows a publication from the ring within a second or so (22.2)
    // and offers the tie of the pair before that, so each reading of the dialog is one made when
    // it lists the routine just published.
    const next = async () => {
      const before = await head.locator('[data-testid^="hj-routine-"]').first().getAttribute('data-testid');
      await head.getByTestId('next').click();
      await expect(head.getByTestId(before!)).toHaveCount(0);
      await expect(head.locator('[data-testid^="hj-routine-"]')).toHaveCount(1);
      return (await head.locator('[data-testid^="hj-routine-"]').getAttribute('data-testid'))!.replace('hj-routine-', '');
    };
    const publish = async (entry: string) => {
      await score(entry, '8.50');
      await head.getByTestId('hj-routine-' + entry).getByTestId('publish').click();
      await head.getByTestId('publish-confirm').click();
      await expect(head.getByTestId('order-' + entry)).toHaveAttribute('data-state', 'published');
    };
    const third = await next();
    await publish(third);
    await org.getByTestId('nav-results').click();
    await expect(org.getByTestId('resolve-tie')).toHaveCount(1);
    await org.getByTestId('resolve-tie').click();
    const listed = () => org.getByTestId('resolve-dialog').locator('li').evaluateAll((els) => els.map((e) => e.getAttribute('data-testid')!.replace('resolve-', '')));
    const tied = await when(listed, (ids) => ids.includes(third), 'the tie to list the routine just published');
    await org.getByTestId('resolve-down').first().click();
    expect((await listed())[0]).toBe(tied[1]);
    await org.getByTestId('resolve-dialog').getByRole('button', { name: 'Cancel' }).click();
    // One of the tied leaves and another comes: as many as before, but not the same.
    const admin = await open(browser, laptop, '/admin');
    await signIn(admin);
    await admin.getByTestId('nav-events').click();
    await admin.getByTestId('event-beg-cq-y').getByTestId('event-open').click();
    await admin.locator('[data-testid^="entry-beg-cq-y"][data-state="published"]').first().getByTestId('entry-more').click();
    await admin.getByTestId('entry-withdraw').click();
    await admin.getByTestId('guard-confirm').getByTestId('confirm-yes').click();
    const fourth = await next();
    await publish(fourth);
    await expect(org.getByTestId('resolve-tie')).toBeVisible();
    await org.getByTestId('resolve-tie').click();
    const now = await when(listed, (ids) => ids.includes(fourth), 'the tie to list the routine just published');
    expect(now).toHaveLength(tied.length);
    expect(now).not.toEqual(tied);
    await org.getByTestId('resolve-reason').fill('drawn by lot');
    await org.getByTestId('resolve-save').click();
    await expect(org.getByTestId('resolution')).toContainText('drawn by lot');
    expect(errors).toEqual([]);
  } finally {
    for (const c of contexts) await c.close().catch(() => undefined);
    await server.dispose();
  }
});

test('undo, merging events, entry keys, failed checks, empty settings, an outage, the wake lock, a competition being set up', async ({ browser }) => {
  const server = new Server(18108);
  const empty = new Server(18111);
  const contexts: BrowserContext[] = [];
  const errors: string[] = [];
  const open = async (url: string, viewport = laptop): Promise<Page> => {
    const context = await browser.newContext({ viewport });
    contexts.push(context);
    const page = await context.newPage();
    // Stands in for the browser's wake lock, counting the locks held.
    await page.addInitScript(() => {
      const w = window as unknown as { locks: number };
      w.locks = 0;
      Object.defineProperty(navigator, 'wakeLock', { value: { request: async () => {
        w.locks++;
        const released: (() => void)[] = [];
        return { release: async () => { w.locks--; released.forEach((f) => f()); }, addEventListener: (_: string, f: () => void) => released.push(f) };
      } } });
    });
    page.on('pageerror', (e) => errors.push(e.message));
    await page.goto(url);
    return page;
  };
  try {
    server.setup(resolve(root, 'examples', 'sample-competition.yaml'), [{ key: 'ring-1', judges: 10 }, { key: 'ring-2', judges: 5 }], { auto_advance: false, display_result_seconds: 120 });
    await server.start();
    const ring = (await joinInfo(server.url)).rings.find((r) => r.name === 'Ring 2')!;
    const seatID = (label: string) => ring.seats.find((s) => s.label === label)!.id;
    const sit = (label: string, viewport = tablet) => open(`${server.url}/?ring=${ring.id}&seat=${seatID(label)}`, viewport);

    // ---- the screen is kept on from the moment a seat is taken (20.7) ----
    const timekeeper = await open(server.url + '/', tablet);
    const locks = () => timekeeper.evaluate(() => (window as unknown as { locks: number }).locks);
    await timekeeper.getByTestId('ring-' + ring.id).click();
    await expect(timekeeper.getByTestId('join-seats')).toBeVisible();
    expect(await locks()).toBe(0);
    await timekeeper.getByTestId('seat-' + seatID('Timekeeper')).click();
    await expect(timekeeper.getByTestId('shell')).toBeVisible();
    await expect.poll(locks).toBe(1);

    // ---- a running clock and a result go on showing while the server is away (14.4, 16.4) ----
    const head = await sit('Head judge', laptop);
    const display = await open(`${server.url}/display/${ring.id}`, { width: 1920, height: 1080 });
    const judges: Page[] = [];
    for (let i = 1; i <= 5; i++) judges.push(await sit('Judge ' + i));
    const current = async () => (await head.locator('[data-testid^="hj-routine-"]').first().getAttribute('data-testid'))!.replace('hj-routine-', '');
    const first = await current();
    for (const j of judges) {
      for (const ch of '850') await j.locator(`[data-key="${ch}"]`).click();
      await j.getByTestId('submit').click();
      await expect(j.getByTestId('submitted-value')).toHaveText('8.50');
    }
    await head.getByTestId('publish').click();
    await head.getByTestId('publish-confirm').click();
    await expect(display.getByTestId('result')).toContainText('8.50');
    await head.getByTestId('next').click();
    await expect(head.getByTestId('hj-routine-' + first)).toHaveCount(0);
    // On the timekeeper's screen too: a Start for the routine before is refused.
    await expect(timekeeper.getByTestId('timer-' + first)).toHaveCount(0);
    await expect(timekeeper.getByTestId('start')).toBeEnabled();
    await timekeeper.getByTestId('start').click();
    const seconds = async () => { const [m, s] = (await timekeeper.getByTestId('clock').textContent())!.split(':'); return Number(m) * 60 + Number(s); };
    await expect.poll(seconds).toBeGreaterThan(1);
    await server.stop();
    await expect(timekeeper.getByTestId('connection')).not.toHaveAttribute('data-state', 'connected');
    const before = await seconds();
    expect(before).toBeGreaterThan(1);
    await expect.poll(seconds).toBeGreaterThan(before + 1);
    await expect(display.getByTestId('result')).toContainText('8.50');
    await server.start();
    await expect(timekeeper.getByTestId('connection')).toHaveAttribute('data-state', 'connected', { timeout: 20_000 });

    // ---- undoing a split that moved a published entry asks first, and can be left (13.4, 13.9) ----
    const org = await open(server.url + '/admin');
    await signIn(org);
    await org.getByTestId('nav-events').click();
    const card = async (key: string) => {
      if (!(await org.getByTestId('event-detail-' + key).count())) await org.getByTestId('event-' + key).getByTestId('event-open').click();
      return org.getByTestId('event-detail-' + key);
    };
    const moved = (await card('beg-cq-y')).locator('[data-state="published"]');
    const published = (await moved.getAttribute('data-testid'))!.replace('entry-', '');
    await org.getByTestId('event-split').click();
    await org.getByTestId('split-' + published).check();
    await org.getByTestId('split-go').click();
    await org.getByTestId('guard-confirm').getByTestId('confirm-yes').click();
    await expect(moved).toHaveCount(0);
    await org.getByTestId('undo').click();
    await expect(org.getByTestId('undo-confirm')).toContainText('published result');
    await org.getByTestId('undo-confirm').getByTestId('confirm-no').click();
    await expect(org.getByTestId('undo-confirm')).toHaveCount(0);
    await org.getByTestId('undo').click();
    await org.getByTestId('undo-confirm').getByTestId('confirm-yes').click();
    await expect(moved).toHaveCount(1);
    await expect(org.getByTestId('error')).toHaveCount(0);

    // ---- an entry is moved to another event only until it has a score, the open dialog included (13.1) ----
    const actions = org.getByTestId('entry-actions');
    await moved.getByTestId('entry-more').click();
    await expect(actions.getByTestId('entry-withdraw')).toBeVisible();
    await expect(actions.getByTestId('entry-move')).toHaveCount(0);
    await actions.getByRole('button', { name: 'Cancel' }).click();
    const floor = (await card('beg-cq-y')).locator('tr.current');
    await floor.getByTestId('entry-more').click();
    await expect(actions.getByTestId('entry-move')).toBeVisible();
    for (const ch of '850') await judges[0].locator(`[data-key="${ch}"]`).click();
    await judges[0].getByTestId('submit').click();
    await expect(actions.getByTestId('entry-move')).toHaveCount(0);
    await expect(actions.getByTestId('entry-withdraw')).toBeVisible();
    await actions.getByRole('button', { name: 'Cancel' }).click();

    // ---- merging events: a competitor in both stops it before anything moves; otherwise all move (13.2) ----
    const youth = await card('beg-cq-y');
    const entries = await youth.getByTestId('entries').locator('tr').count();
    await youth.getByTestId('event-merge-into').selectOption({ label: 'Beginner Broadsword' });
    await youth.getByTestId('event-merge').click();
    await expect(org.getByTestId('error')).toContainText('Nothing was moved');
    await expect(youth.getByTestId('entries').locator('tr')).toHaveCount(entries);
    const adultRows = (await card('beg-cq-a')).getByTestId('entries').locator('tr');
    await expect(adultRows.first()).toBeVisible(); // count() does not wait for the card to be drawn
    const adults = await adultRows.count();
    const source = await card('beg-cq-y');
    await source.getByTestId('event-merge-into').selectOption({ label: 'Beginner Changquan Adult' });
    await source.getByTestId('event-merge').click();
    // The published entry and the one on the floor each have their question, asked once.
    await expect(async () => {
      const ask = org.getByTestId('guard-confirm').getByTestId('confirm-yes');
      if (await ask.count()) await ask.click({ timeout: 500 });
      expect(await org.getByTestId('event-detail-beg-cq-y').count()).toBe(0);
    }).toPass({ timeout: 15_000 });
    await expect((await card('beg-cq-a')).getByTestId('entries').locator('tr')).toHaveCount(adults + entries);

    // ---- competitors with Chinese names and no bib can be entered in one event (2.8) ----
    await org.getByTestId('nav-roster').click();
    for (const name of ['陈美', '吴磊']) {
      await org.getByTestId('competitor-add').click();
      await org.getByTestId('form-name').fill(name);
      await org.getByTestId('form-save').click();
      await expect(org.getByTestId('competitors')).toContainText(name);
    }
    await org.getByTestId('nav-events').click();
    const nanquan = await card('beg-nq');
    for (const name of ['陈美', '吴磊']) {
      await nanquan.getByTestId('entry-add-competitor').selectOption({ label: name });
      await nanquan.getByTestId('entry-add').click();
      await expect(nanquan.getByTestId('entries')).toContainText(name);
    }

    // ---- an emptied number is not zero ----
    await org.getByTestId('nav-settings').click();
    const delay = org.getByTestId('setting-auto-advance-seconds');
    await delay.fill('');
    await expect(org.getByTestId('judging-settings-save')).toBeDisabled();
    await delay.fill('0');
    await expect(org.getByTestId('judging-settings-save')).toBeEnabled();

    // ---- a check that could not be made is no clean file, and can be made again (2.4) ----
    await org.getByTestId('judging-settings-discard').click();
    await org.getByTestId('nav-setup').click();
    const unfinished = { name: 'unfinished.yaml', mimeType: 'application/yaml', buffer: Buffer.from('format: tpz-competition\nversion: 1\n') };
    await org.route('**/api/check', (r) => r.abort());
    await org.getByTestId('import-file').setInputFiles(unfinished);
    await expect(org.getByTestId('import-error')).toHaveText('The server could not be reached.');
    await expect(org.getByTestId('check-result')).toHaveCount(0);
    await expect(org.getByTestId('preview')).toHaveCount(0);
    await org.unroute('**/api/check');
    await org.getByTestId('import-file').setInputFiles(unfinished);
    await expect(org.getByTestId('check-result')).toBeVisible();
    await expect(org.getByTestId('import-error')).toHaveCount(0);

    // ---- a competition being set up: no ring yet, then a ring without seats (4.6) ----
    await empty.start();
    const home = await open(empty.url + '/');
    await expect(home.getByTestId('home-no-rings')).toHaveText('No competition is open yet.');
    // Refused and trying again, the page says so once.
    await home.waitForTimeout(6000);
    await expect(home.getByTestId('notices').getByText('import a competition file first')).toHaveCount(1);
    const setup = await open(empty.url + '/admin');
    await signIn(setup);
    await setup.getByTestId('import-file').setInputFiles(resolve(root, 'examples', 'basic-competition.yaml'));
    await setup.getByTestId('import-apply').click();
    await expect(home.getByTestId('home-no-rings')).toHaveText('This competition has no rings yet.', { timeout: 15_000 });
    await expect(home.getByTestId('notices')).toHaveCount(0);
    await setup.getByTestId('nav-events').click();
    await setup.getByTestId('ring-new-name').fill('Ring A');
    await setup.getByTestId('ring-create').click();
    await home.getByRole('button', { name: 'Ring A' }).click();
    await expect(home.getByTestId('join-seats')).toBeVisible();
    expect(errors).toEqual([]);
  } finally {
    for (const c of contexts) await c.close().catch(() => undefined);
    await server.dispose();
    await empty.dispose();
  }
});

test('a pair timed and audited apart, a rename undone, the last all-around event, the display mode, an alert', async ({ browser }) => {
  const server = new Server(18114);
  const contexts: BrowserContext[] = [];
  const errors: string[] = [];
  const open = async (path: string, viewport = laptop): Promise<Page> => {
    const context = await browser.newContext({ viewport });
    contexts.push(context);
    const page = await context.newPage();
    page.on('pageerror', (e) => errors.push(e.message));
    await page.goto(server.url + path);
    return page;
  };
  try {
    server.setup(resolve(root, 'examples', 'sample-competition.yaml'), [{ key: 'ring-1', judges: 10 }, { key: 'ring-2', judges: 5 }], { auto_advance: false });
    await server.start();
    const ring = (await joinInfo(server.url)).rings.find((r) => r.name === 'Ring 2')!;
    const sit = (label: string, viewport = tablet) => open(`/?ring=${ring.id}&seat=${ring.seats.find((s) => s.label === label)!.id}`, viewport);
    const head = await sit('Head judge', laptop);
    const timekeeper = await sit('Timekeeper');
    const judges: Page[] = [];
    for (let i = 1; i <= 5; i++) judges.push(await sit('Judge ' + i));

    // ---- one routine of a pair timed again alone, its partner's time standing (6.4, 23.6) ----
    const partner = head.getByTestId('order').locator('.row', { has: head.locator('[data-testid^="order-pair-"]') }).first();
    await partner.hover();
    await partner.locator('.pair').click();
    const cards = head.locator('[data-testid^="hj-routine-"]');
    await expect(cards).toHaveCount(2);
    const [first, second] = await cards.evaluateAll((els) => els.map((e) => e.getAttribute('data-testid')!.replace('hj-routine-', '')));
    const names = await head.getByTestId('who').allTextContents();
    await expect(head.getByTestId('start')).toHaveText(['Start both', 'Start both']);
    await expect(timekeeper.getByTestId('start')).toHaveText('Start both');
    await timekeeper.getByTestId('start').click();
    for (const e of [first, second]) await timekeeper.getByTestId('stop-' + e).click();
    await timekeeper.getByTestId('reset-' + second).click();
    await timekeeper.getByTestId('reset-confirm').getByTestId('confirm-yes').click();
    await expect(timekeeper.getByTestId('start')).toHaveCount(0);
    await expect(timekeeper.getByTestId('start-' + second)).toHaveText('Start');
    await expect(head.getByTestId('hj-routine-' + second).getByTestId('start')).toHaveText('Start');
    await timekeeper.getByTestId('start-' + second).click();
    await expect(timekeeper.getByTestId('timer-late')).toHaveCount(0);
    await expect(timekeeper.getByTestId('timer-' + second).getByTestId('timer-state')).toContainText('Running');
    await expect(timekeeper.getByTestId('timer-' + first).getByTestId('timer-state')).toContainText('Stopped');
    await timekeeper.getByTestId('stop-' + second).click();

    // ---- the pair published together: each routine's audit has its own calculation (18.3, 23.7) ----
    for (const j of judges) {
      for (const [entry, digits] of [[first, '850'], [second, '720']]) {
        const scope = j.getByTestId('routine-' + entry);
        for (const ch of digits) await scope.locator(`[data-key="${ch}"]`).click();
        await scope.getByTestId('submit').click();
        await expect(scope.getByTestId('submitted-value')).toBeVisible();
      }
    }
    await head.getByTestId('publish-both').first().click();
    await head.getByTestId('publish-confirm').click();
    await expect(head.getByTestId('order-' + second)).toHaveAttribute('data-state', 'published');
    const org = await open('/admin');
    await signIn(org);
    await org.getByTestId('nav-audit').click();
    await org.getByTestId('audit-kind').selectOption('routine');
    await org.getByTestId('audit-id').selectOption(second);
    await org.getByTestId('audit-load').click();
    const replays = org.getByTestId('replays').locator('button');
    await expect(replays).toHaveCount(1);
    await expect(replays).toContainText('7.20');
    await replays.click();
    await expect(org.getByTestId('replay').locator('strong')).toHaveText('7.20');
    // Another choice shows its own trail in place of the last one's, with no result opened.
    await org.getByTestId('audit-id').selectOption(first);
    await expect(replays).toHaveCount(1);
    await expect(replays).toContainText('8.50');
    await expect(org.getByTestId('replay')).toHaveCount(0);
    // An event's trail offers both, each by name.
    await org.getByTestId('audit-kind').selectOption('event');
    await org.getByTestId('audit-id').selectOption({ label: 'Beginner Changquan Youth' });
    await org.getByTestId('audit-load').click();
    await expect(replays).toHaveCount(2);
    for (const e of [first, second]) expect(names.join(' ')).toContain((await org.getByTestId('replay-' + e).textContent())!.split(' · ')[1]);

    // ---- undoing a rename puts the name back in its box (13.9) ----
    await org.getByTestId('nav-events').click();
    await org.getByTestId('event-beg-ds').getByTestId('event-open').click();
    await org.getByTestId('detail-name').fill('Broadsword B');
    await org.getByTestId('event-detail-beg-ds-save').click();
    await expect(org.getByTestId('event-beg-ds')).toContainText('Broadsword B');
    await org.getByTestId('undo').click();
    await expect(org.getByTestId('detail-name')).toHaveValue('Beginner Broadsword');
    await expect(org.getByTestId('event-detail-beg-ds-save')).toBeDisabled();

    // ---- the last all-around event ticked stays (24.1) ----
    await org.getByTestId('nav-results').click();
    await org.getByTestId('results-tab-all-around').click();
    const boxes = org.locator('[data-testid^="aa-event-"]');
    await expect(boxes.first()).toBeVisible(); // count() does not wait for the tab to be drawn
    for (let n = await boxes.count() - 1; n > 0; n--) await boxes.nth(n).uncheck();
    await expect(boxes.first()).toBeDisabled();
    await expect(boxes.first()).toBeChecked();
    await expect(org.getByTestId('aa-events-one')).toBeVisible();
    await boxes.nth(1).check();
    await expect(boxes.first()).toBeEnabled();
    await org.getByTestId('aa-config-save').click();
    await expect(org.getByTestId('aa-config')).toHaveAttribute('data-unsaved', 'no');
    await expect(boxes.and(org.locator(':checked'))).toHaveCount(2);

    // ---- Operations shows what a display was set to, and names an alert's ring (14.5, 19.4) ----
    await org.getByTestId('nav-ops').click();
    const card = org.getByTestId('ops-ring-ring-2');
    await expect(card.getByTestId('display-mode')).toHaveValue('live');
    await card.getByTestId('display-mode').selectOption('blank');
    await card.getByTestId('display-message').fill('Lunch');
    await card.getByTestId('display-mode-set').click();
    await org.getByTestId('nav-results').click();
    await org.getByTestId('nav-ops').click();
    await expect(card.getByTestId('display-mode')).toHaveValue('blank');
    await expect(card.getByTestId('display-message')).toHaveValue('Lunch');
    await judges[4].context().close();
    await org.getByTestId('ops-tab-alerts').click();
    await expect(org.getByTestId('alerts').locator('.alert').first()).toContainText('Ring 2', { timeout: 60_000 });
    await expect(org.getByTestId('alerts')).not.toContainText(ring.id);
    expect(errors).toEqual([]);
  } finally {
    for (const c of contexts) await c.close().catch(() => undefined);
    await server.dispose();
  }
});

// A code deleted and typed again (8.8) while the server's answer is on its way. Its messages are
// held, and then let through as far as the view in which the mark has no code: that is older than
// what the judge typed, so it must not take Submit back, or a tap on it just then is lost.
test('a code typed again before the server has caught up', async ({ browser }) => {
  const server = new Server(18125);
  const contexts: BrowserContext[] = [];
  const errors: string[] = [];
  let holding = false;
  const held: string[] = [];
  let deliver: (m: string) => void = () => undefined;
  /** The code of the one mark in a view of the ring; null for any other message. */
  const codeIn = (m: string): string | null => {
    const view = JSON.parse(m) as { type: string; data?: { current?: { inputs?: { Marks?: { code?: string }[] | null } }[] | null } };
    const marks = view.type === 'view' ? view.data?.current?.[0]?.inputs?.Marks : null;
    return marks && marks.length === 1 ? marks[0].code || '' : null;
  };
  try {
    server.setup(resolve(root, 'examples', 'sample-competition.yaml'), [{ key: 'ring-1', judges: 10 }, { key: 'ring-2', judges: 5 }], { auto_advance: false });
    await server.start();
    const ring = (await joinInfo(server.url)).rings.find((r) => r.name === 'Ring 1')!;
    const sit = async (seat: string, slow = false): Promise<Page> => {
      const context = await browser.newContext({ viewport: tablet });
      contexts.push(context);
      const page = await context.newPage();
      page.on('pageerror', (e) => errors.push(e.message));
      if (slow) {
        await page.routeWebSocket(/\/ws$/, (ws) => {
          deliver = (m) => ws.send(m);
          ws.connectToServer().onMessage((m) => { if (holding) held.push(String(m)); else ws.send(m); });
        });
      }
      await page.goto(`${server.url}/?ring=${ring.id}&seat=${seat}`);
      await expect(page.getByTestId('connection')).toHaveAttribute('data-state', 'connected', { timeout: 15_000 });
      return page;
    };
    await sit(ring.seats.find((s) => s.kind === 'head')!.id);
    const judge = await sit(ring.seats.find((s) => (s.position || '').startsWith('A'))!.id, true);
    const submit = judge.getByTestId('done');
    const code = judge.getByTestId('mark-code');
    const point = judge.getByTestId('mark-point'); // drawn from the server's view
    // The first tap counts however soon after the page has loaded it comes (8.1).
    await judge.getByTestId('mark').click();
    await code.fill('10');
    await expect(point).toHaveAttribute('data-code', '10');
    await expect(submit).toBeEnabled();

    holding = true;
    await code.fill('');
    await expect(submit).toBeDisabled();
    await expect.poll(() => held.some((m) => codeIn(m) === '')).toBe(true);
    await code.fill('10');
    await expect.poll(() => held.some((m) => codeIn(m) === '10')).toBe(true);
    await expect(submit).toBeEnabled();
    for (let code: string | null = null; code !== '';) {
      const m = held.shift()!;
      code = codeIn(m);
      deliver(m);
    }
    await expect(point).toHaveAttribute('data-code', '');
    expect(await submit.isEnabled()).toBe(true);
    await expect(submit).toHaveText('Submit (1 deduction)');
    await submit.click();
    while (held.length) deliver(held.shift()!);
    holding = false;
    await expect(submit).toHaveText('Done');
    await expect(point).toHaveAttribute('data-code', '10');
    expect(errors).toEqual([]);
  } finally {
    for (const c of contexts) await c.close().catch(() => undefined);
    await server.dispose();
  }
});

// The address can change between the organizer's page being drawn and its listening for that, as
// when a link is followed the moment it appears. The page must show what the address says.
test('an address changed while the organizer page opens is followed', async ({ browser }) => {
  const server = new Server(18135);
  const context = await browser.newContext({ viewport: laptop });
  try {
    server.setup(resolve(root, 'examples', 'sample-competition.yaml'), [{ key: 'ring-1', judges: 10 }], {});
    await server.start();
    const page = await context.newPage();
    await page.addInitScript(() => {
      // Runs as soon as the page is in the document, before any of its effects.
      const drawn = new MutationObserver(() => {
        if (!document.querySelector('[data-testid="organizer"]')) return;
        drawn.disconnect();
        location.hash = 'roster';
      });
      drawn.observe(document, { childList: true, subtree: true });
    });
    await page.goto(server.url + '/admin');
    await signIn(page);
    await expect(page).toHaveURL(/#roster$/);
    await expect(page.getByTestId('competitors')).toBeVisible();
  } finally {
    await context.close();
    await server.dispose();
  }
});
