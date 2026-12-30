// Day-of changes on the boards (Requirement 13): every change to the roster,
// the events and the rings is taken back by Undo, which puts what was moved
// where it stood (13.9); an event goes to a place in any ring in one step
// (13.2, 20.17); a ring whose current entry is withdrawn goes on from where it
// stood (5.3); a competitor is entered while added, and withdrawn from every
// event still to come; and the board shows how far each event is, when it is
// estimated to start (26.1), the entries its ring has passed (13.11) and those
// whose competitor is due in two rings at about the same time (26.12).
import { resolve } from 'node:path';
import { test, expect, type Browser, type Locator, type Page } from '@playwright/test';
import { Server, device, joinInfo, minutesApart, root, signIn } from './server';

const laptop = { width: 1366, height: 768 };

/** The sample competition with seats in both rings, and the organizer signed in on the events board. */
async function openBoard(server: Server, page: Page, settings: Record<string, unknown> = {}): Promise<void> {
  server.setup(resolve(root, 'examples', 'sample-competition.yaml'), [{ key: 'ring-1', judges: 10 }, { key: 'ring-2', judges: 5 }], settings);
  await server.start();
  await page.goto(server.url + '/admin#events');
  await signIn(page);
  await expect(page.getByTestId('events')).toBeVisible();
}

const keys = (page: Page, ring: string) => page.getByTestId('ring-' + ring).locator('tr[data-testid^="event-"]:not(.event-detail-row)').evaluateAll((rows) => rows.map((r) => r.getAttribute('data-testid')!.slice(6)));

async function card(page: Page, event: string) {
  const detail = page.getByTestId('event-detail-' + event);
  if (!(await detail.count())) await page.getByTestId('event-' + event).getByTestId('event-open').click();
  await expect(detail).toBeVisible();
  return detail;
}

/** The rings with their events in order, and the entries of the events named, with those withdrawn marked. */
async function board(page: Page, ...events: string[]): Promise<string> {
  const lines = [];
  for (const ring of ['ring-1', 'ring-2']) lines.push(ring + ': ' + (await keys(page, ring)).join(' '));
  for (const event of events) {
    const rows = (await card(page, event)).getByTestId('entries').locator('tr');
    lines.push(event + ': ' + (await rows.evaluateAll((all) => all.map((r) => r.getAttribute('data-testid')!.slice(6) + (r.classList.contains('retired') ? '-' : '')))).join(' '));
  }
  return lines.join('\n');
}

/** The head judge and the judges of ring 2, whose ruleset takes one score from each. */
async function ringTwo(server: Server, browser: Browser) {
  const ring = (await joinInfo(server.url)).rings.find((r) => r.name === 'Ring 2')!;
  const sit = (label: string) => device(browser, label, laptop, `${server.url}/${label === 'Head judge' ? 'head' : ''}?ring=${ring.id}&seat=${ring.seats.find((x) => x.label === label)!.id}`);
  const devices = [await sit('Head judge')];
  for (let i = 1; i <= 5; i++) devices.push(await sit('Judge ' + i));
  const [head, ...judges] = devices.map((d) => d.page);
  const row = (event: string, name: string) => head.getByTestId('order').locator('> div', { has: head.getByText(event, { exact: true }) }).locator('.row', { hasText: name });
  return {
    head, row,
    /** Calls a competitor of an event to the floor, wherever the ring stands. */
    call: async (event: string, name: string) => {
      await row(event, name).click();
      await expect(row(event, name)).toHaveClass(/current/);
    },
    /** Scores and publishes the routine on the floor. */
    publish: async () => {
      const entry = (await head.locator('[data-testid^="hj-routine-"]').getAttribute('data-testid'))!.replace('hj-routine-', '');
      for (const j of judges) {
        const scope = j.getByTestId('routine-' + entry);
        for (const key of '850') await scope.locator(`[data-key="${key}"]`).click();
        await scope.getByTestId('submit').click();
      }
      // A score goes to the server once its undo window is over (7.10).
      for (const j of judges) await expect(j.getByTestId('routine-' + entry).getByTestId('submitted-value')).toHaveText('8.50');
      await head.getByTestId('hj-routine-' + entry).getByTestId('publish').click();
      await head.getByTestId('publish-confirm').click();
      await expect(head.getByTestId('order-' + entry)).toHaveAttribute('data-state', 'published');
    },
    close: async () => { for (const d of devices) await d.context.close(); },
  };
}

test('organizer: every change on the boards is undone, to the place it had', async ({ browser }) => {
  test.setTimeout(180_000);
  const server = new Server(18230);
  const context = await browser.newContext({ viewport: laptop });
  try {
    const page = await context.newPage();
    await openBoard(server, page);
    const undo = page.getByTestId('undo');

    // Makes a change, sees the board change and Undo name it, and sees the board as it was after Undo.
    const thereAndBack = async (what: string, label: string, events: string[], change: () => Promise<unknown>) => {
      await test.step(what, async () => {
        const before = await board(page, ...events);
        await change();
        await expect(undo).toHaveText('Undo: ' + label);
        await expect.poll(() => board(page, ...events.slice(0, 1)), { message: what }).not.toBe(before.split('\n').slice(0, 2 + Math.min(events.length, 1)).join('\n'));
        await undo.click();
        await expect.poll(() => board(page, ...events), { message: what + ', undone' }).toBe(before);
        await expect(undo).toHaveCount(0);
        await expect(page.getByTestId('error')).toHaveCount(0);
      });
    };
    const row = (event: string) => page.getByTestId('event-' + event);
    const entry = (key: string) => page.getByTestId('entry-' + key);

    await thereAndBack('an event moved up', 'move of Beginner Broadsword', [], () => row('beg-ds').getByTestId('event-up').click());
    await thereAndBack('an event moved down', 'move of Beginner Changquan Youth', [], () => row('beg-cq-y').getByTestId('event-down').click());
    await thereAndBack('an event given another ring from its card', 'move of Beginner Changquan Adult', ['beg-cq-a'], async () => {
      await page.getByTestId('event-move').click();
      await page.getByTestId('move-ring-ring-1').click();
      await page.getByTestId('place-last').click();
    });
    await thereAndBack('an entry moved up', 'move of Ines Carvalho', ['beg-cq-y'], () => entry('beg-cq-y/s-303').getByTestId('entry-up').click());
    await thereAndBack('an entry moved down', 'move of Ines Carvalho', ['beg-cq-y'], () => entry('beg-cq-y/s-303').getByTestId('entry-down').click());
    await thereAndBack('an entry moved to another event', 'move of Ines Carvalho', ['beg-cq-y'], async () => {
      await entry('beg-cq-y/s-303').getByTestId('entry-more').click();
      await page.getByTestId('entry-actions').getByTestId('entry-move').selectOption({ label: 'Beginner Changquan Adult' });
      await expect(page.getByTestId('entry-actions')).toHaveCount(0);
    });

    // An entry added is gone again: it had no history yet (13.9).
    await test.step('an entry added', async () => {
      const detail = await card(page, 'int-ds');
      await detail.getByTestId('entry-add-competitor-search').fill('calloway');
      await detail.getByTestId('entry-add').click();
      await expect(entry('int-ds/s-101')).not.toHaveClass(/retired/);
      await expect(undo).toHaveText('Undo: entry of Aiden Calloway');
      await undo.click();
      await expect(entry('int-ds/s-101')).toHaveCount(0);
      await expect(undo).toHaveCount(0);
    });

    await thereAndBack('an event split', 'split of Beginner Changquan Youth', ['beg-cq-y'], async () => {
      await page.getByTestId('event-split').click();
      for (const x of ['s-302', 's-303', 's-306']) await page.getByTestId('split-beg-cq-y/' + x).check();
      await page.getByTestId('split-go').click();
      await expect.poll(async () => (await keys(page, 'ring-2')).length).toBe(6);
    });
    // The entries go back among one that was withdrawn, and stays so.
    await entry('beg-cq-y/s-302').getByTestId('entry-more').click();
    await page.getByTestId('entry-withdraw').click();
    await expect(entry('beg-cq-y/s-302')).toHaveClass(/retired/);
    await test.step('an event merged into another', async () => {
      const before = await board(page, 'beg-cq-a', 'beg-cq-y');
      await page.getByTestId('event-merge-into').selectOption({ label: 'Beginner Changquan Adult' });
      await page.getByTestId('event-merge').click();
      await expect(row('beg-cq-y')).toHaveCount(0);
      await expect(undo).toHaveText('Undo: merge of Beginner Changquan Youth');
      await undo.click();
      await expect.poll(async () => (await row('beg-cq-y').count()) ? board(page, 'beg-cq-a', 'beg-cq-y') : '').toBe(before);
      await expect(undo).toHaveText('Undo: withdrawal of Chloe Bergstrom');
    });

    await test.step('an event given another ruleset', async () => {
      const ruleset = (await card(page, 'int-tjq')).getByTestId('detail-ruleset');
      await ruleset.selectOption('iwuf-2024/2');
      await page.getByTestId('event-detail-int-tjq-save').click();
      await expect(undo).toHaveText('Undo: edit of Intermediate Taijiquan');
      await expect(ruleset).toHaveValue('iwuf-2024/2');
      await undo.click();
      await expect(ruleset).toHaveValue('iwuf-2024-ab/2');
    });

    // ---- the roster: a competitor added, and one merged into another ----
    await page.getByTestId('nav-roster').click();
    await page.getByTestId('competitor-add').click();
    await page.getByTestId('form-name').fill('Late Arrival');
    await page.getByTestId('form-save').click();
    const added = page.getByTestId('competitor-late-arrival');
    await expect(added).toBeVisible();
    await expect(undo).toHaveText('Undo: adding Late Arrival');
    await undo.click();
    await expect(added).toHaveCount(0);

    const merged = page.getByTestId('competitor-s-311');
    const into = page.getByTestId('competitor-s-206');
    const entered = [await merged.locator('.entered a').allTextContents(), await into.locator('.entered a').allTextContents()];
    await page.getByTestId('edit-s-311').click();
    await page.getByTestId('competitor-form').getByTestId('merge-s-311').click();
    await page.getByTestId('merge-into-search').fill('tanabe');
    await page.getByTestId('merge-dialog').getByTestId('confirm-yes').click();
    await expect(merged).toHaveCount(0);
    await expect(into.locator('.entered a')).toHaveCount(entered[0].length + entered[1].length);
    await expect(undo).toHaveText('Undo: merge of Rowan Fitzgerald');
    await undo.click();
    await expect(merged.locator('.entered a')).toHaveText(entered[0]);
    await expect(into.locator('.entered a')).toHaveText(entered[1]);
    await expect(page.getByTestId('error')).toHaveCount(0);
  } finally {
    await context.close();
    await server.dispose();
  }
});

test('organizer: an event goes to a place in any ring in one step, and the ring it leaves goes on', async ({ browser }) => {
  test.setTimeout(120_000);
  const server = new Server(18234);
  const context = await browser.newContext({ viewport: laptop });
  try {
    const page = await context.newPage();
    await openBoard(server, page);
    const move = async (event: string, ring: string, place: string) => {
      await (await card(page, event)).getByTestId('event-move').click();
      const dialog = page.getByTestId('move-dialog');
      await dialog.getByTestId('move-ring-' + ring).click();
      await dialog.getByTestId(place).click();
      await expect(dialog).toHaveCount(0);
    };
    const one = ['adv-cq-m', 'adv-cq-f', 'int-tjq', 'int-ds'];
    const two = ['beg-cq-y', 'beg-cq-a', 'beg-ds', 'beg-gs', 'beg-nq'];
    const rings = (a: string[], b: string[]) => expect.poll(async () => [await keys(page, 'ring-1'), await keys(page, 'ring-2')]).toEqual([a, b]);
    await rings(one, two);

    // ---- the events of a ring are numbered in its order, one retired having no number ----
    const numbers = (ring: string) => expect.poll(() => page.getByTestId('ring-' + ring).getByTestId('event-number').allTextContents());
    await numbers('ring-1').toEqual(['1', '2', '3', '4']);
    await numbers('ring-2').toEqual(['1', '2', '3', '4', '5']);
    await (await card(page, 'beg-cq-a')).getByTestId('event-merge-into').selectOption({ label: 'Beginner Changquan Youth' });
    await page.getByTestId('event-merge').click();
    await numbers('ring-2').toEqual(['1', '2', '3', '4']);
    await page.getByTestId('show-retired').check();
    await numbers('ring-2').toEqual(['1', '', '2', '3', '4']);
    await page.getByTestId('undo').click();
    await numbers('ring-2').toEqual(['1', '2', '3', '4', '5']);
    await page.getByTestId('show-retired').uncheck();

    // ---- to another ring, before an event of it, and back to where it stood ----
    await move('beg-ds', 'ring-1', 'place-before-int-tjq');
    await rings(['adv-cq-m', 'adv-cq-f', 'beg-ds', 'int-tjq', 'int-ds'], ['beg-cq-y', 'beg-cq-a', 'beg-gs', 'beg-nq']);
    await expect(page.getByTestId('undo')).toHaveText('Undo: move of Beginner Broadsword');
    await page.getByTestId('undo').click();
    await rings(one, two);

    // ---- in its own ring, where the place it has is not offered, and last ----
    await (await card(page, 'beg-cq-a')).getByTestId('event-move').click();
    const dialog = page.getByTestId('move-dialog');
    await expect(dialog.getByTestId('move-ring-ring-2')).toHaveClass(/primary/);
    await expect(dialog.getByTestId('place-before-beg-cq-a')).toHaveCount(0);
    await expect(dialog.getByTestId('place-before-beg-ds')).toBeDisabled();
    await expect(dialog.getByTestId('place-before-beg-cq-y')).toBeEnabled();
    // The places have the numbers of the board, in either ring.
    await expect(dialog.getByRole('heading')).toHaveText('Move 2. Beginner Changquan Adult');
    await expect(dialog.locator('.places .btn')).toHaveText([/^Before 1\. /, /^Before 3\. /, /^Before 4\. /, /^Before 5\. /, 'Last']);
    await dialog.getByTestId('move-ring-ring-1').click();
    await expect(dialog.locator('.places .btn')).toHaveText([/^Before 1\. /, /^Before 2\. /, /^Before 3\. /, /^Before 4\. /, 'Last']);
    await dialog.getByTestId('move-ring-ring-2').click();
    await page.screenshot({ path: resolve(root, 'web', 'test-results', 'event-move.png') });
    await dialog.getByTestId('place-last').click();
    await rings(one, ['beg-cq-y', 'beg-ds', 'beg-gs', 'beg-nq', 'beg-cq-a']);

    // ---- the event on the floor asks first; the ring goes on from its place ----
    const ring = (await joinInfo(server.url)).rings.find((r) => r.name === 'Ring 1')!;
    await page.getByTestId('status-running').click();
    const head = (await device(browser, 'head', laptop, `${server.url}/head?ring=${ring.id}&seat=${ring.seats.find((x) => x.label === 'Head judge')!.id}`)).page;
    const current = head.getByTestId('order').locator('.row.current');
    await expect(current).toContainText('Aiden Calloway');
    await head.getByTestId('next').click();
    await expect(current).toContainText('Bo-Wen Tse');
    await card(page, 'adv-cq-m');
    await page.getByTestId('entry-adv-cq-m/s-102').getByTestId('entry-more').click();
    await expect(page.getByTestId('entry-actions').getByRole('heading')).toHaveText('Advanced Changquan Male · Bo-Wen Tse');
    await expect(page.getByTestId('entry-declare')).toBeVisible();
    await page.screenshot({ path: resolve(root, 'web', 'test-results', 'entry-actions.png') });
    await page.getByTestId('entry-withdraw').click();
    await page.getByTestId('guard-confirm').getByTestId('confirm-yes').click();
    await expect(current).toHaveCount(0);
    // The one withdrawn stays in the head judge's order, greyed and struck through in its place, and cannot be called (5.13).
    const left = head.getByTestId('order').locator('.row.withdrawn');
    await expect(left.locator('s')).toHaveText('Bo-Wen Tse');
    await expect(left).not.toContainText('withdrawn');
    await expect(left.getByTestId('order-n')).toHaveText('2');
    await head.getByTestId('next').click();
    await expect(current).toContainText('Mateo Ibarra');
    await expect(current.getByTestId('order-n')).toHaveText('3');
    await left.click();
    await expect(head.getByTestId('head-error')).toHaveCount(0);
    await expect(current).toContainText('Mateo Ibarra');
    await head.screenshot({ path: resolve(root, 'web', 'test-results', 'order-withdrawn.png') });
    await move('adv-cq-m', 'ring-2', 'place-last');
    await expect(page.getByTestId('guard-confirm')).toContainText('Ring');
    await page.getByTestId('guard-confirm').getByTestId('confirm-yes').click();
    await rings(['adv-cq-f', 'int-tjq', 'int-ds'], ['beg-cq-y', 'beg-ds', 'beg-gs', 'beg-nq', 'beg-cq-a', 'adv-cq-m']);
    await expect(current).toHaveCount(0);
    await head.getByTestId('next').click();
    await expect(current).toContainText('Mei-Lin Okafor');
    await head.context().close();
  } finally {
    await context.close();
    await server.dispose();
  }
});

test('organizer: a competitor withdrawn from every event still to come, in one step', async ({ browser }) => {
  test.setTimeout(120_000);
  const server = new Server(18260);
  const context = await browser.newContext({ viewport: laptop });
  try {
    const page = await context.newPage();
    await openBoard(server, page, { auto_advance: false });
    const undo = page.getByTestId('undo');
    const entered = (key: string) => page.getByTestId('competitor-' + key).locator('.entered a');
    const ask = async (key: string) => {
      await page.getByTestId('edit-' + key).click();
      await page.screenshot({ path: resolve(root, 'web', 'test-results', 'competitor-form.png') });
      await page.getByTestId('competitor-form').getByTestId('withdraw-' + key).click();
      return page.getByTestId('withdraw-dialog');
    };
    await page.getByTestId('nav-roster').click();

    // ---- one who has not competed yet ----
    const all = ['Beginner Changquan Youth', 'Beginner Broadsword', 'Beginner Staff', 'Beginner Nanquan'];
    await expect(entered('s-304')).toHaveText(all);
    const dialog = await ask('s-304');
    await expect(dialog.getByRole('listitem')).toHaveText(all);
    await dialog.getByTestId('confirm-yes').click();
    await expect(entered('s-304')).toHaveCount(0);
    await expect(undo).toHaveText('Undo: withdrawal of Ethan Kowalczyk');
    // Nothing is left to withdraw from, and the competitor stays, their card open.
    await expect(page.getByTestId('merge-s-304')).toBeVisible();
    await expect(page.getByTestId('withdraw-s-304')).toHaveCount(0);
    await page.getByTestId('competitor-form').getByRole('button', { name: 'Close' }).click();
    await expect(page.getByTestId('competitor-form')).toHaveCount(0);
    await undo.click();
    await expect(entered('s-304')).toHaveText(all);
    await expect(undo).toHaveCount(0);

    // ---- one with a result, which stays, and a routine on the floor, which the dialog names ----
    await page.getByTestId('status-running').click();
    const ring = await ringTwo(server, browser);
    await ring.call('Beginner Changquan Youth', 'Amara Nwosu');
    await ring.publish();
    await ring.call('Beginner Broadsword', 'Amara Nwosu');
    await ask('s-301');
    await expect(dialog.getByRole('listitem')).toHaveText(['Beginner Broadsword · on the floor', 'Beginner Nanquan']);
    await page.screenshot({ path: resolve(root, 'web', 'test-results', 'withdraw-all.png') });
    await dialog.getByTestId('confirm-yes').click();
    await expect(entered('s-301')).toHaveText(['Beginner Changquan Youth']);
    await expect(ring.head.getByTestId('order').locator('.row.current')).toHaveCount(0);
    await undo.click();
    await expect(entered('s-301')).toHaveText(['Beginner Changquan Youth', 'Beginner Broadsword', 'Beginner Nanquan']);
    await expect(ring.head.getByTestId('order').locator('.row.current')).toHaveText(/Amara Nwosu/);
    await expect(page.getByTestId('error')).toHaveCount(0);

    // ---- from one event at a time, the one on the floor and the one with a result ask first (13.4, 13.6) ----
    const one = (event: string) => page.getByTestId('competitor-form').getByTestId('entry-' + event + '/s-301');
    const guard = page.getByTestId('guard-confirm');
    await expect(one('beg-ds')).toContainText('on the floor');
    await one('beg-ds').getByTestId('entry-withdraw').click();
    await expect(guard).toContainText('on the floor in Ring 2');
    await guard.getByTestId('confirm-no').click();
    await expect(one('beg-ds')).not.toHaveClass(/retired/);
    await one('beg-cq-y').getByTestId('entry-withdraw').click();
    await guard.getByTestId('confirm-yes').click();
    await expect(entered('s-301')).toHaveText(['Beginner Broadsword', 'Beginner Nanquan']);
    await one('beg-cq-y').getByTestId('entry-reinstate').click();
    await expect(entered('s-301')).toHaveText(['Beginner Changquan Youth', 'Beginner Broadsword', 'Beginner Nanquan']);
    await expect(page.getByTestId('error')).toHaveCount(0);

    // ---- one of a pair on the floor: the other stays current ----
    await ring.call('Beginner Broadsword', 'Ethan Kowalczyk');
    const partner = ring.row('Beginner Broadsword', 'Jun-Ho Baek');
    await partner.hover();
    await partner.locator('.pair').click();
    await expect(ring.head.locator('[data-testid^="hj-routine-"]')).toHaveCount(2);
    await ask('s-305');
    await dialog.getByTestId('confirm-yes').click();
    await expect(entered('s-305')).toHaveCount(0);
    // The one withdrawn stays in the head judge's order, struck through (5.13).
    await expect(partner).toHaveClass(/withdrawn/);
    await expect(partner).not.toHaveClass(/current/);
    await expect(partner.locator('s')).toHaveText('Jun-Ho Baek');
    await expect(ring.row('Beginner Broadsword', 'Ethan Kowalczyk')).toHaveClass(/current/);
    await expect(page.getByTestId('error')).toHaveCount(0);
    await ring.close();
  } finally {
    await context.close();
    await server.dispose();
  }
});

test('organizer: a late competitor is entered in events while being added, undone as one', async ({ browser }) => {
  const server = new Server(18264);
  const context = await browser.newContext({ viewport: laptop });
  try {
    const page = await context.newPage();
    await openBoard(server, page);
    await page.getByTestId('nav-roster').click();
    const add = async (name: string, ...events: string[]) => {
      await page.getByTestId('competitor-add').click();
      await page.getByTestId('form-name').fill(name);
      for (const e of events) await page.getByTestId('form-enter-' + e).check();
      if (events.length > 1) await page.screenshot({ path: resolve(root, 'web', 'test-results', 'late-entry.png') });
      await page.getByTestId('form-save').click();
      await expect(page.getByTestId('competitor-form')).toHaveCount(0);
      await expect(page.getByTestId('undo')).toHaveText('Undo: adding ' + name);
    };
    const row = (name: string) => page.getByTestId('competitors').locator('tbody tr', { hasText: name });
    await add('Late Arrival', 'beg-cq-y', 'int-ds');
    await expect(row('Late Arrival').locator('.entered a')).toHaveText(['Intermediate Daoshu', 'Beginner Changquan Youth']);
    await page.getByTestId('undo').click();
    await expect(row('Late Arrival')).toHaveCount(0);
    await expect(page.getByTestId('undo')).toHaveCount(0);
    await expect(page.getByTestId('error')).toHaveCount(0);
    // The server makes the keys of a name without letters or digits, and of its entries.
    await add('???', 'beg-ds');
    await add('李小红', 'beg-ds');
    await expect(row('???').locator('.entered a')).toHaveText(['Beginner Broadsword']);
    await expect(row('李小红').locator('.entered a')).toHaveText(['Beginner Broadsword']);
    // An event is offered only while one is added: the row has the same for one already there.
    await page.getByTestId('edit-s-301').click();
    await expect(page.getByTestId('form-name')).toBeVisible();
    await expect(page.getByTestId('form-events')).toHaveCount(0);

    // ---- called to the floor since: the undo asks (13.4), and keeps what is used, withdrawn or retired (13.9) ----
    await page.getByTestId('competitor-form').getByRole('button', { name: 'Close' }).click();
    await add('Latest Arrival', 'beg-cq-y', 'beg-ds');
    await page.getByTestId('status-running').click();
    const ring = await ringTwo(server, browser);
    await ring.call('Beginner Broadsword', 'Latest Arrival');
    const undo = page.getByTestId('undo');
    await undo.click();
    const asks = page.getByTestId('undo-confirm');
    await expect(asks).toContainText('on the floor in Ring 2');
    await asks.getByTestId('confirm-no').click();
    await expect(row('Latest Arrival').locator('.entered a')).toContainText(['Beginner Broadsword']);
    await undo.click();
    await asks.getByTestId('confirm-yes').click();
    await expect(row('Latest Arrival')).toHaveCount(0);
    await expect(undo).toHaveText('Undo: adding 李小红');
    await expect(ring.row('Beginner Broadsword', 'Latest Arrival')).toHaveClass(/withdrawn/);
    await expect(ring.row('Beginner Changquan Youth', 'Latest Arrival')).toHaveCount(0);
    await page.getByRole('checkbox', { name: 'show retired' }).check();
    await expect(row('Latest Arrival')).toHaveClass(/retired/);
    await expect(page.getByTestId('error')).toHaveCount(0);
    await ring.close();
  } finally {
    await context.close();
    await server.dispose();
  }
});

test('organizer: the board shows how far each event is, when it starts and who was passed', async ({ browser }) => {
  test.setTimeout(120_000);
  const server = new Server(18268);
  const context = await browser.newContext({ viewport: laptop });
  try {
    const page = await context.newPage();
    await openBoard(server, page, { auto_advance: false });
    const progress = (event: string) => page.getByTestId('event-' + event).getByTestId('event-progress');
    const start = (event: string) => page.getByTestId('event-' + event).getByTestId('event-start');
    const finish = page.getByTestId('ring-ring-2').getByTestId('ring-finish');
    await expect(progress('beg-ds')).toHaveText(' · upcoming');

    // ---- in setup: lengths, and times once a start is planned (26.13) ----
    const length = page.getByTestId('ring-ring-2').getByTestId('ring-length');
    await expect(length).toHaveText(/^about (\d+ h )?\d+ min$/);
    await expect(finish).toHaveCount(0);
    await expect(start('beg-ds')).toHaveText(/^about \d+ min$/);
    // The rings' cards on Operations say the same (20.14), to the minute that may pass between the two.
    const sameOnOperations = async (shot: string) => {
      const minutes = (text: string) => [...text.matchAll(/(\d+) (h|min)/g)].reduce((sum, x) => sum + Number(x[1]) * (x[2] === 'h' ? 60 : 1), 0);
      const lengths = [];
      for (const n of [1, 2]) lengths.push((await page.getByTestId('ring-ring-' + n).getByTestId('ring-length').textContent())!);
      await page.getByTestId('nav-ops').click();
      for (const n of [1, 2]) {
        const there = (await page.getByTestId('ops-ring-ring-' + n).getByTestId('ring-length').textContent())!;
        expect(there.replace(/\d+/g, '#')).toBe(lengths[n - 1].replace(/\d+/g, '#'));
        expect(Math.abs(minutes(there) - minutes(lengths[n - 1]))).toBeLessThanOrEqual(1);
      }
      await page.getByTestId('ops-ring-ring-1').getByTestId('ring-schedule').locator('summary').click();
      await page.getByTestId('ops-ring-ring-1').getByTestId('ring-schedule').scrollIntoViewIfNeeded();
      await page.screenshot({ path: resolve(root, 'web', 'test-results', shot), fullPage: true });
      await page.getByTestId('nav-events').click();
      await expect(length).toBeVisible();
    };
    await sameOnOperations('ops-lengths.png');
    const plan = async (which: Locator, cardOf: string, value: string) => {
      await which.fill(value);
      await page.getByTestId(cardOf + '-save').click();
      await expect(page.getByTestId(cardOf)).toHaveAttribute('data-unsaved', 'no');
    };
    // Tomorrow, so that no hour of the day at which this runs is past it.
    const tomorrow = new Date(Date.now() + 24 * 3600e3 - new Date().getTimezoneOffset() * 60e3).toISOString().slice(0, 10);
    const ofRing = (n: number) => page.getByTestId('ring-ring-' + n).getByTestId('ring-start');
    const finishes = (n: number) => page.getByTestId('ring-ring-' + n).getByTestId('ring-finish');
    // The competition's is entered with the steps of getting ready (20.16).
    await page.getByTestId('nav-setup').click();
    await plan(page.getByTestId('competition-start'), 'getting-ready', tomorrow + 'T09:00');
    await page.getByTestId('nav-events').click();
    await expect(ofRing(2)).toHaveValue(tomorrow + 'T09:00');
    await expect(start('beg-cq-y')).toHaveText(/^starts 0?9:00.* · \d+ min$/);
    await expect(length).toHaveText(/^ · (\d+ h )?\d+ min$/);
    const [first, second] = [await finishes(1).textContent(), await finishes(2).textContent()];
    await plan(ofRing(2), 'ring-ring-2', tomorrow + 'T11:00');
    await expect(start('beg-cq-y')).toHaveText(/^starts 11:00/);
    await expect(finishes(2)).not.toHaveText(second!);
    await expect(finishes(1)).toHaveText(first!);
    await plan(ofRing(2), 'ring-ring-2', '');
    await expect(ofRing(2)).toHaveValue(tomorrow + 'T09:00');
    await expect(finishes(2)).toHaveText(second!);
    await page.getByTestId('undo').click();
    await expect(start('beg-cq-y')).toHaveText(/^starts 11:00/);
    await page.getByTestId('undo').click();
    await expect(finishes(2)).toHaveText(second!);
    await page.screenshot({ path: resolve(root, 'web', 'test-results', 'board-planned.png') });
    await sameOnOperations('ops-planned.png');
    await page.getByTestId('undo').click();
    await expect(page.getByTestId('undo')).toHaveCount(0);
    await expect(finish).toHaveCount(0);
    await page.getByTestId('nav-setup').click();
    await expect(page.getByTestId('competition-start')).toHaveValue('');

    // ---- running, with none planned: from now ----
    // The card goes at the start, but not with a planned start that is not saved (20.19).
    await page.getByTestId('competition-start').fill(tomorrow + 'T10:00');
    await page.getByTestId('status-running').click();
    await expect(page.getByTestId('comp-status')).toHaveText('running');
    await expect(page.getByTestId('getting-ready')).toHaveAttribute('data-unsaved', 'yes');
    await page.getByTestId('getting-ready-discard').click();
    await expect(page.getByTestId('getting-ready')).toHaveCount(0);
    await page.getByTestId('nav-events').click();
    await expect(finish).toHaveText(/\d/);
    await expect(length).toHaveText(/ left$/);
    await sameOnOperations('ops-running.png');
    await expect(start('beg-nq')).toHaveText(/^starts .*\d/);
    await expect(start('beg-nq')).toHaveAttribute('title', 'typical for USWU Beginner · 0 samples');

    // ---- a move shows its effect at once, not at the next half minute (26.6) ----
    const before = await start('beg-nq').textContent();
    const movedBy = async () => minutesApart((await start('beg-nq').textContent())!, before!);
    await page.getByTestId('event-beg-nq').getByTestId('event-up').click();
    await expect.poll(movedBy, { timeout: 5_000 }).toBeGreaterThan(1);
    await page.getByTestId('undo').click();
    await expect.poll(movedBy, { timeout: 5_000 }).toBeLessThanOrEqual(1);

    // ---- an event on the floor, begun, and done ----
    for (const x of ['s-304', 's-305', 's-307', 's-309', 's-310']) {
      await card(page, 'beg-ds');
      await page.getByTestId('entry-beg-ds/' + x).getByTestId('entry-more').click();
      await page.getByTestId('entry-withdraw').click();
      await expect(page.getByTestId('entry-beg-ds/' + x)).toHaveClass(/retired/);
    }
    const ring = await ringTwo(server, browser);
    await ring.call('Beginner Changquan Youth', 'Amara Nwosu');
    await expect(progress('beg-cq-y')).toHaveText(' · on the floor · 0 of 6 published');
    await expect(start('beg-cq-y')).toHaveText('');
    await ring.publish();
    await expect(progress('beg-cq-y')).toHaveText(' · on the floor · 1 of 6 published');
    await ring.call('Beginner Changquan Youth', 'Ethan Kowalczyk');
    await ring.call('Beginner Broadsword', 'Amara Nwosu');
    await expect(progress('beg-cq-y')).toHaveText(' · 1 of 6 published · 5 passed, not published');
    await ring.publish();
    await ring.call('Beginner Staff', 'Chloe Bergstrom');
    await expect(progress('beg-ds')).toHaveText(' · done');
    // Those withdrawn do not keep it in the head judge's order as an event still to finish (5.13).
    const headEvent = ring.head.getByTestId('order-event').filter({ hasText: 'Beginner Broadsword' });
    await expect(headEvent).toHaveCount(1);
    await ring.head.getByTestId('hide-completed').check();
    await expect(headEvent).toHaveCount(0);
    await ring.head.getByTestId('hide-completed').uncheck();

    // ---- one entered in an event already passed is flagged as it happens, and listed with the ring ----
    await page.getByTestId('nav-roster').click();
    await page.getByTestId('edit-s-303').click();
    await page.getByTestId('enter-s-303').selectOption({ label: 'Beginner Broadsword' });
    await expect(page.getByTestId('form-entered')).toContainText('Beginner Broadsword');
    await page.keyboard.press('Escape');
    await page.getByTestId('competitor-s-303').getByTestId('entered-beg-ds').click();
    await expect(progress('beg-ds')).toHaveText(' · 1 of 2 published · 1 passed, not published');
    await expect(page.getByTestId('entry-beg-ds/s-303')).toContainText('passed, not published');
    await expect(page.getByTestId('entry-beg-ds/s-301')).not.toContainText('passed');
    await page.screenshot({ path: resolve(root, 'web', 'test-results', 'board-progress.png') });
    await page.getByTestId('nav-ops').click();
    const behind = page.getByTestId('ops-ring-ring-2').getByTestId('ops-behind');
    await expect(behind).toContainText('Ines Carvalho (Beginner Broadsword)');
    await expect(behind.locator('a')).toHaveCount(11);
    await expect(page.getByTestId('ops-ring-ring-1').getByTestId('ops-behind')).toHaveCount(0);
    await behind.locator('a').last().click();
    await expect(page.getByTestId('event-detail-beg-ds')).toBeVisible();
    await page.getByTestId('undo').click();
    await expect(progress('beg-ds')).toHaveText(' · done');
    await expect(page.getByTestId('error')).toHaveCount(0);
    await ring.close();
  } finally {
    await context.close();
    await server.dispose();
  }
});

test('organizer: a competitor due in two rings within ten minutes is flagged on both entries', async ({ browser }) => {
  const server = new Server(18272);
  const context = await browser.newContext({ viewport: laptop });
  try {
    const page = await context.newPage();
    await openBoard(server, page);
    // Aiden Calloway opens ring 1 and is off the floor after about three minutes. Ring 2's second event
    // starts after about ten and a half and its last place comes at about nineteen, so the one clashes
    // and the other does not.
    await (await card(page, 'beg-cq-a')).getByTestId('entry-add-competitor-search').fill('calloway');
    await page.getByTestId('entry-add').click();
    const entry = page.getByTestId('entry-beg-cq-a/s-101');
    const progress = (event: string) => page.getByTestId('event-' + event).getByTestId('event-progress');
    await expect(entry).toBeVisible();
    await page.getByTestId('status-running').click();
    await expect(page.getByTestId('event-beg-cq-a').getByTestId('event-start')).toHaveText(/starts/);
    await expect(entry.getByTestId('entry-clash')).toHaveCount(0);
    await entry.getByTestId('entry-place').selectOption('0');
    await expect(entry.getByTestId('entry-clash')).toHaveText(/^Clash: Ring 1, Advanced Changquan Male, .*\d/, { timeout: 5_000 });
    await expect(progress('beg-cq-a')).toHaveText(' · upcoming · 1 due in two rings');
    await expect(progress('adv-cq-m')).toHaveText(' · upcoming · 1 due in two rings');
    await page.screenshot({ path: resolve(root, 'web', 'test-results', 'clash.png') });
    await card(page, 'adv-cq-m');
    await expect(page.getByTestId('entry-adv-cq-m/s-101').getByTestId('entry-clash')).toHaveText(/^Clash: Ring 2, Beginner Changquan Adult, /);
    await page.getByTestId('undo').click();
    await expect(progress('adv-cq-m')).toHaveText(' · upcoming', { timeout: 5_000 });
    await expect(page.getByTestId('error')).toHaveCount(0);
  } finally {
    await context.close();
    await server.dispose();
  }
});
