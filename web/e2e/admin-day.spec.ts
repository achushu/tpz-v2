// Day-of changes on the boards (Requirement 13): every change to the roster,
// the events and the rings is taken back by Undo, which puts what was moved
// where it stood (13.9); an event goes to a place in any ring in one step
// (13.2, 20.17); and a ring whose current entry is withdrawn goes on from
// where it stood (5.3).
import { resolve } from 'node:path';
import { test, expect, type Page } from '@playwright/test';
import { Server, device, joinInfo, root, signIn } from './server';

const laptop = { width: 1366, height: 768 };

/** The sample competition with seats in both rings, and the organizer signed in on the events board. */
async function openBoard(server: Server, page: Page): Promise<void> {
  server.setup(resolve(root, 'examples', 'sample-competition.yaml'), [{ key: 'ring-1', judges: 10 }, { key: 'ring-2', judges: 5 }]);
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
    await thereAndBack('an event given another ring in its card', 'move of Beginner Changquan Adult', ['beg-cq-a'], () => page.getByTestId('detail-ring').selectOption({ label: 'Ring 1' }));
    await thereAndBack('an entry moved up', 'move of Ines Carvalho', ['beg-cq-y'], () => entry('beg-cq-y/s-303').getByTestId('entry-up').click());
    await thereAndBack('an entry moved down', 'move of Ines Carvalho', ['beg-cq-y'], () => entry('beg-cq-y/s-303').getByTestId('entry-down').click());
    await thereAndBack('an entry moved to another event', 'move of Ines Carvalho', ['beg-cq-y'], () => entry('beg-cq-y/s-303').getByTestId('entry-move').selectOption({ label: 'Beginner Changquan Adult' }));

    // An entry added is withdrawn again: nothing with history is removed (13.5).
    await test.step('an entry added', async () => {
      const detail = await card(page, 'int-ds');
      await detail.getByTestId('entry-add-competitor-search').fill('calloway');
      await detail.getByTestId('entry-add').click();
      await expect(entry('int-ds/s-101')).not.toHaveClass(/retired/);
      await expect(undo).toHaveText('Undo: entry of Aiden Calloway');
      await undo.click();
      await expect(entry('int-ds/s-101')).toHaveClass(/retired/);
      await expect(undo).toHaveCount(0);
    });

    await thereAndBack('an event split', 'split of Beginner Changquan Youth', ['beg-cq-y'], async () => {
      await page.getByTestId('event-split').click();
      for (const x of ['s-302', 's-303', 's-306']) await page.getByTestId('split-beg-cq-y/' + x).check();
      await page.getByTestId('split-go').click();
      await expect.poll(async () => (await keys(page, 'ring-2')).length).toBe(6);
    });
    // The entries go back among one that was withdrawn, and stays so.
    await entry('beg-cq-y/s-302').getByTestId('entry-withdraw').click();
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
      await page.getByTestId('event-' + event).getByTestId('event-move').click();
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
    await page.getByTestId('event-beg-cq-a').getByTestId('event-move').click();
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
    await page.getByTestId('entry-adv-cq-m/s-102').getByTestId('entry-withdraw').click();
    await page.getByTestId('guard-confirm').getByTestId('confirm-yes').click();
    await expect(current).toHaveCount(0);
    await head.getByTestId('next').click();
    await expect(current).toContainText('Mateo Ibarra');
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
