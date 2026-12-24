// A score that can be taken back, marks that lock at Done, and a judge who
// asks for a reopen (task 93; 7.10, 7.11, 8.3, 8.8): a judge's score is held
// on the device for the undo window and taken back with Undo; a marks judge's
// marks are read-only from the press of Submit, which waits for the routine's
// timer; and a judge whose input is submitted asks the head judge to reopen
// it, which marks the position and its Reopen there and raises no notice.
import { test, expect, type Browser, type BrowserContext, type Page } from '@playwright/test';
import { resolve } from 'node:path';
import { Server, confirmRest, joinInfo, root, scenario, type JoinInfo } from './server';

const tablet = { width: 1024, height: 768 };
const laptop = { width: 1366, height: 768 };

async function open(browser: Browser, contexts: BrowserContext[], name: string, viewport: { width: number; height: number }, url: string): Promise<Page> {
  const context = await browser.newContext({ viewport });
  contexts.push(context);
  const page = await context.newPage();
  page.on('pageerror', (e) => console.log(`[${name}] page error: ${e.message}`));
  await page.goto(url);
  return page;
}

/** The ring of the scenario's competition, with a page for its head judge and one for each position asked for. */
async function ring(browser: Browser, contexts: BrowserContext[], server: Server, positions: string[], timekeeper = false) {
  const info: JoinInfo = await joinInfo(server.url);
  const r = info.rings[0];
  const url = (seat: { id: string }, path = '/') => `${server.url}${path}?ring=${r.id}&seat=${seat.id}`;
  // The head judge sits down first, which calls the ring's first entry (5.10).
  const head = await open(browser, contexts, 'head', laptop, url(r.seats.find((s) => s.kind === 'head')!, '/head'));
  await expect(head.getByTestId('head')).toBeVisible();
  await expect(head.getByTestId('hdr-competitor')).toHaveText('Wei Zhang');
  const judges: Record<string, Page> = {};
  for (const p of positions) {
    judges[p] = await open(browser, contexts, p, tablet, url(r.seats.find((s) => s.position === p)!));
    await expect(judges[p].getByTestId('hdr-position')).toHaveText(p);
  }
  const tk = timekeeper ? await open(browser, contexts, 'timekeeper', tablet, url(r.seats.find((s) => s.kind === 'timekeeper')!)) : null;
  for (const page of [head, ...Object.values(judges), ...(tk ? [tk] : [])]) {
    await expect(page.getByTestId('connection')).toHaveAttribute('data-state', 'connected', { timeout: 15_000 });
  }
  return { info, head, judges, tk };
}

// Digits are all a judge touches: the keypad places the decimal point itself (7.9).
async function typeScore(scope: Page | ReturnType<Page['locator']>, digits: string, shown: string): Promise<void> {
  for (const ch of digits) await scope.locator(`[data-key="${ch}"]`).click();
  await expect(scope.getByTestId('value')).toHaveText(shown);
}

/** Takes a device's connection away, as a Wi-Fi gap does, and gives it back. */
async function offline(page: Page): Promise<void> {
  await page.evaluate(() => {
    const send = WebSocket.prototype.send;
    WebSocket.prototype.send = function (this: WebSocket, data) {
      (window as unknown as { tpzSocket: WebSocket }).tpzSocket = this;
      WebSocket.prototype.send = send;
      send.call(this, data);
    };
  });
  await page.waitForFunction(() => 'tpzSocket' in window, null, { timeout: 15_000 });
  await page.context().setOffline(true);
  await page.evaluate(() => (window as unknown as { tpzSocket: WebSocket }).tpzSocket.close());
  await expect(page.getByTestId('connection')).toHaveAttribute('data-state', 'offline');
}
async function online(page: Page): Promise<void> {
  await page.context().setOffline(false);
  await expect(page.getByTestId('connection')).toHaveAttribute('data-state', 'connected', { timeout: 30_000 });
  await page.evaluate(() => { delete (window as unknown as { tpzSocket?: WebSocket }).tpzSocket; });
}

const status = (page: Page) => page.getByTestId('status');
const shot = (page: Page, name: string) => page.screenshot({ path: resolve(root, 'web', 'test-results', `undo-${name}.png`) });

test('a score is held for the undo window: Undo takes it back, and a routine that moves on drops it', async ({ browser }) => {
  test.setTimeout(240_000);
  const server = new Server(18170);
  // A window long enough for a slow machine to act inside it; the default is two seconds.
  server.setup(scenario('scenario.yaml'), [{ key: 'ring-1', judges: 10, timekeeper: true }], { score_undo_seconds: 5, auto_advance: false });
  await server.start();
  const contexts: BrowserContext[] = [];
  try {
    const { head, judges } = await ring(browser, contexts, server, ['B1', 'B2', 'B3', 'B4']);
    const input = (position: string) => head.getByTestId('input-' + position);

    // ---- Submit holds the score on the device; Undo gives it back, and nothing was sent ----
    const b1 = judges.B1;
    await expect(b1.getByTestId('score')).toHaveAttribute('data-undo', '5000');
    await typeScore(b1, '250', '2.50');
    await expect(b1.getByTestId('undo')).toHaveCount(0);
    await b1.getByTestId('submit').click();
    await expect(status(b1)).toHaveAttribute('data-status', 'held');
    await expect(status(b1)).toHaveText(/^Sending in [1-5] s — press Undo to change it$/);
    await expect(b1.getByTestId('keypad')).toHaveAttribute('data-held', 'true');
    await expect(b1.getByTestId('submit')).toBeDisabled();
    await expect(b1.locator('[data-key="7"]')).toBeDisabled();
    await expect(b1.getByTestId('undo-drain')).toBeVisible();
    // Undo is a button of its own beside Submit, not Submit under another name.
    await expect(b1.getByTestId('undo')).toHaveText('Undo');
    await shot(b1, 'held');
    // A held score is not a submitted one (7.3): nothing says so, here or on the head judge's screen.
    await expect(b1.getByTestId('score-locked')).toHaveCount(0);
    await expect(input('B1')).toHaveAttribute('data-submitted', 'false');
    await b1.getByTestId('undo').click();
    await expect(status(b1)).toHaveCount(0);
    await expect(b1.getByTestId('keypad')).toHaveAttribute('data-held', 'false');
    await expect(b1.getByTestId('undo')).toHaveCount(0);
    await expect(b1.getByTestId('value')).toHaveText('2.50');
    await expect(b1.locator('[data-key="7"]')).toBeEnabled();
    // Past the window: the score that was taken back never reaches the server.
    await b1.waitForTimeout(6000);
    await expect(input('B1')).toHaveAttribute('data-submitted', 'false');
    await expect(b1.getByTestId('score-locked')).toHaveCount(0);

    // ---- corrected, submitted and left alone: sent when the window runs out, then as ever ----
    await b1.locator('[data-key="C"]').click();
    await typeScore(b1, '260', '2.60');
    await b1.getByTestId('submit').click();
    await expect(status(b1)).toHaveAttribute('data-status', 'held');
    await expect(b1.getByTestId('score-locked')).toBeVisible({ timeout: 15_000 });
    await expect(b1.getByTestId('submitted-value')).toHaveText('2.60');
    await expect(status(b1)).toHaveAttribute('data-status', 'received');
    await expect(input('B1')).toHaveAttribute('data-submitted', 'true');
    await expect(input('B1').getByTestId('score-value')).toHaveText('2.60');

    // ---- a double tap on Submit is no undo: the second tap finds Submit disabled ----
    const b2 = judges.B2;
    await typeScore(b2, '250', '2.50');
    await b2.getByTestId('submit').dblclick();
    await expect(status(b2)).toHaveAttribute('data-status', 'held');
    await expect(b2.getByTestId('undo')).toBeVisible();
    await expect(b2.getByTestId('score-locked')).toBeVisible({ timeout: 15_000 });
    await expect(input('B2').getByTestId('score-value')).toHaveText('2.50');

    // ---- on a keyboard: Enter submits and does not undo, Escape undoes ----
    const b3 = judges.B3;
    await b3.keyboard.type('250');
    await expect(b3.getByTestId('value')).toHaveText('2.50');
    await b3.keyboard.press('Enter');
    await expect(status(b3)).toHaveAttribute('data-status', 'held');
    await b3.keyboard.press('Enter');
    await expect(status(b3)).toHaveAttribute('data-status', 'held');
    await expect(b3.getByTestId('undo')).toBeVisible();
    await b3.keyboard.press('Escape');
    await expect(status(b3)).toHaveCount(0);
    await expect(b3.getByTestId('value')).toHaveText('2.50');
    await expect(b3.getByTestId('keypad')).toHaveAttribute('data-held', 'false');
    await b3.keyboard.press('Enter');
    await expect(status(b3)).toHaveAttribute('data-status', 'held');
    await expect(b3.getByTestId('score-locked')).toBeVisible({ timeout: 15_000 });

    // ---- the head judge moves on during the hold: the score is not sent, and the judge is told ----
    const b4 = judges.B4;
    await typeScore(b4, '270', '2.70');
    await b4.getByTestId('submit').click();
    await expect(status(b4)).toHaveAttribute('data-status', 'held');
    await head.getByTestId('next').click();
    await head.getByTestId('move-confirm').getByTestId('confirm-yes').click();
    await expect(head.getByTestId('hdr-competitor')).toHaveText('Li Na');
    await expect(b4.getByTestId('hdr-competitor')).toHaveText('Li Na');
    const dropped = b4.getByTestId('notice-score-dropped');
    await expect(dropped).toContainText('Your score 2.70 for Wei Zhang was not sent: the routine moved on');
    // It stays until read, unlike a notice that only tells of a change.
    await expect(dropped).toHaveAttribute('data-timed', 'false');
    await shot(b4, 'dropped');
    await expect(b4.getByTestId('value')).toHaveText('');
    await expect(b4.getByTestId('undo')).toHaveCount(0);
    // Back on the routine, past the window: the position never submitted.
    await head.getByTestId('previous').click();
    await head.getByTestId('move-confirm').getByTestId('confirm-yes').click();
    await expect(head.getByTestId('hdr-competitor')).toHaveText('Wei Zhang');
    await b4.waitForTimeout(6000);
    await expect(input('B4')).toHaveAttribute('data-submitted', 'false');
    await expect(input('B1')).toHaveAttribute('data-submitted', 'true');
    await dropped.getByTestId('notice-dismiss').click();
    await expect(dropped).toHaveCount(0);

    // ---- the organizer turns the undo off on the Setup page: Submit sends at once ----
    const org = await open(browser, contexts, 'organizer', laptop, server.url + '/admin');
    await expect(org.getByTestId('first-start')).toBeVisible();
    await org.getByTestId('signin-name').fill('organizer');
    await org.getByTestId('signin-password').fill('correct horse battery');
    await org.getByTestId('signin-submit').click();
    await expect(org.getByTestId('organizer')).toBeVisible();
    await expect(org.getByTestId('connection')).toHaveAttribute('data-state', 'connected', { timeout: 15_000 });
    const setting = org.getByTestId('setting-score-undo');
    await expect(setting).toHaveValue('5');
    // A whole number of seconds from 0 to 10: anything else is not saved.
    for (const bad of ['11', '2.5', '-1', '']) {
      await setting.fill(bad);
      await expect(org.getByTestId('setting-score-undo-save')).toBeDisabled();
    }
    await setting.fill('0');
    await org.getByTestId('setting-score-undo-save').click();
    await expect(b4.getByTestId('score')).toHaveAttribute('data-undo', '0');
    await typeScore(b4, '270', '2.70');
    await b4.getByTestId('submit').click();
    await expect(b4.getByTestId('score-locked')).toBeVisible();
    await expect(b4.getByTestId('undo')).toHaveCount(0);
    await expect(input('B4').getByTestId('score-value')).toHaveText('2.70');
  } finally {
    for (const c of contexts) await c.close();
    await server.dispose();
  }
});

test('a pair with a keyboard: a held score gives the keyboard to the partner, and Escape undoes only when no other pad is open', async ({ browser }) => {
  test.setTimeout(240_000);
  const server = new Server(18173);
  server.setup(scenario('scenario.yaml'), [{ key: 'ring-1', judges: 10, timekeeper: true }], { score_undo_seconds: 8, auto_advance: false });
  await server.start();
  const contexts: BrowserContext[] = [];
  try {
    // Judge 1 is A1 in the ring's first event and scores in the second, which allows pairs.
    const { head, judges } = await ring(browser, contexts, server, ['A1']);
    const judge = judges.A1;
    await head.getByTestId('order').locator('.row', { hasText: 'Kim Lee' }).click();
    await head.getByTestId('move-confirm').getByTestId('confirm-yes').click();
    await expect(head.getByTestId('hdr-competitor')).toHaveText('Kim Lee');
    const partner = head.getByTestId('order').locator('.row', { hasText: 'Sam Park' });
    await partner.hover();
    await partner.locator('.pair').click();
    await expect(head.locator('[data-testid^="hj-routine-"]')).toHaveCount(2);
    const pads = judge.getByTestId('keypad');
    await expect(pads).toHaveCount(2);

    // The first score is typed on its pad by touch and submitted: it is held.
    const first = pads.nth(0), second = pads.nth(1);
    await typeScore(first, '85', '8.5');
    await first.getByTestId('submit').click();
    await expect(first).toHaveAttribute('data-held', 'true');
    // The keyboard is the partner's pad's at once: the second score is typed while the first is held.
    await judge.keyboard.type('90');
    await expect(second.getByTestId('value')).toHaveText('9.0');
    await expect(first.getByTestId('value')).toHaveText('8.5');
    // Escape clears the pad that has the keyboard, as ever, and leaves the held score held.
    await judge.keyboard.press('Escape');
    await expect(second.getByTestId('value')).toHaveText('');
    await expect(first).toHaveAttribute('data-held', 'true');
    // The held score is undone by its own button.
    await first.getByTestId('undo').click();
    await expect(first).toHaveAttribute('data-held', 'false');
    await expect(first.getByTestId('value')).toHaveText('8.5');

    // Submitted again and left alone, the first score is sent; one pad is left.
    await first.getByTestId('submit').click();
    await expect(judge.getByTestId('score-locked')).toBeVisible({ timeout: 20_000 });
    await expect(pads).toHaveCount(1);
    // With no other pad open, Escape undoes the held score.
    const last = pads.nth(0);
    await judge.keyboard.type('90');
    await expect(last.getByTestId('value')).toHaveText('9.0');
    await judge.keyboard.press('Enter');
    await expect(last).toHaveAttribute('data-held', 'true');
    await judge.keyboard.press('Escape');
    await expect(last).toHaveAttribute('data-held', 'false');
    await expect(last.getByTestId('value')).toHaveText('9.0');
  } finally {
    for (const c of contexts) await c.close();
    await server.dispose();
  }
});

test('marks lock at Done: Submit waits for the timer, and the marks are read-only from its press until the head judge reopens', async ({ browser }) => {
  test.setTimeout(240_000);
  const server = new Server(18176);
  server.setup(scenario('scenario.yaml'), [{ key: 'ring-1', judges: 10, timekeeper: true }], { auto_advance: false });
  await server.start();
  const contexts: BrowserContext[] = [];
  try {
    const { head, judges, tk } = await ring(browser, contexts, server, ['A1', 'A2', 'A3'], true);
    const { A1: a1, A2: a2, A3: a3 } = judges;
    const mark = async (page: Page, code: string) => {
      const rows = await page.getByTestId('mark-row').count();
      await page.getByTestId('mark').click();
      await expect(page.getByTestId('mark-row')).toHaveCount(rows + 1);
      await page.getByTestId('mark-code').nth(rows).fill(code);
      await expect(page.getByTestId('mark-row').nth(rows)).toHaveAttribute('data-coded', 'true');
    };

    // ---- while the routine is timed, Submit is held back, whatever the marks ----
    await expect(a1.getByTestId('done')).toHaveText('Submit (no deductions)');
    await tk!.getByTestId('start').click();
    for (const page of [a1, a3]) {
      await expect(page.getByTestId('done')).toBeDisabled();
      await expect(page.getByTestId('done')).toHaveText('Submit after the routine');
      await mark(page, '01');
      await expect(page.getByTestId('done')).toBeDisabled();
      await expect(page.getByTestId('done')).toHaveText('Submit after the routine');
    }
    // A device that loses its connection before the stop goes on showing the timer running.
    await offline(a3);
    await tk!.locator('[data-testid^="stop-"]').click();
    await expect(a1.getByTestId('done')).toBeEnabled();
    await expect(a1.getByTestId('done')).toHaveText('Submit (1 deduction)');
    await expect(a3.getByTestId('done')).toBeDisabled();
    await expect(a3.getByTestId('done')).toHaveText('Submit after the routine');
    await online(a3);
    await expect(a3.getByTestId('done')).toBeEnabled();
    await expect(a3.getByTestId('done')).toHaveText('Submit (1 deduction)');

    // ---- Done: the marks are read-only, and the space bar marks nothing ----
    await a1.getByTestId('done').click();
    await expect(a1.getByTestId('done')).toHaveText('Done');
    await expect(a1.getByTestId('mark')).toHaveCount(0);
    await expect(a1.getByTestId('mark-code')).toHaveCount(0);
    await expect(a1.getByTestId('mark-remove')).toHaveCount(0);
    await expect(a1.getByTestId('mark-row').locator('strong')).toHaveText('01');
    await a1.keyboard.press('Space');
    await a1.waitForTimeout(600);
    await expect(a1.getByTestId('mark-row')).toHaveCount(1);
    await expect(a1.getByTestId('reopen-ask')).toBeVisible();
    await shot(a1, 'marks-locked');
    await expect(head.getByTestId('input-A1')).toHaveAttribute('data-submitted', 'true');

    // ---- the head judge reopens: the marks are the judge's again ----
    await head.getByTestId('reopen-A1').click();
    await expect(a1.getByTestId('done-reopened')).toBeVisible();
    await expect(a1.getByTestId('mark')).toBeVisible();
    await expect(a1.getByTestId('mark-code')).toHaveCount(1);
    await expect(a1.getByTestId('mark-remove')).toHaveCount(1);
    await expect(a1.getByTestId('reopen-ask')).toHaveCount(0);
    await a1.waitForTimeout(400); // past the double-tap debounce (8.1)
    await mark(a1, '10');
    await a1.getByTestId('mark-remove').nth(1).click();
    await expect(a1.getByTestId('mark-row')).toHaveCount(1);
    await a1.getByTestId('done').click();
    await expect(a1.getByTestId('done')).toHaveText('Done');
    await expect(a1.getByTestId('mark')).toHaveCount(0);

    // ---- pressed offline, Submit locks the marks at once, and Done is sent on reconnecting ----
    await mark(a2, '01');
    await offline(a2);
    await a2.getByTestId('done').click();
    await expect(a2.getByTestId('mark')).toHaveCount(0);
    await expect(a2.getByTestId('mark-code')).toHaveCount(0);
    await expect(a2.getByTestId('mark-remove')).toHaveCount(0);
    await expect(a2.getByTestId('done')).toBeDisabled();
    await expect(a2.getByTestId('done-unsent')).toBeVisible();
    await a2.keyboard.press('Space');
    await a2.waitForTimeout(600);
    await expect(a2.getByTestId('mark-row')).toHaveCount(1);
    await expect(head.getByTestId('input-A2')).toHaveAttribute('data-submitted', 'false');
    await online(a2);
    await expect(a2.getByTestId('done')).toHaveText('Done');
    await expect(a2.getByTestId('done-unsent')).toHaveCount(0);
    await expect(a2.getByTestId('mark')).toHaveCount(0);
    await expect(head.getByTestId('input-A2')).toHaveAttribute('data-submitted', 'true');
  } finally {
    for (const c of contexts) await c.close();
    await server.dispose();
  }
});

test('ask to reopen: a score, a checklist and marks; the head judge\'s Reopen pulses and the position is framed, with no notice', async ({ browser }) => {
  test.setTimeout(240_000);
  const server = new Server(18179);
  server.setup(scenario('scenario.yaml'), [{ key: 'ring-1', judges: 10, timekeeper: true }], { score_undo_seconds: 0, auto_advance: false });
  await server.start();
  const contexts: BrowserContext[] = [];
  try {
    const { head, judges } = await ring(browser, contexts, server, ['A1', 'B1', 'C1']);
    const { A1: a1, B1: b1, C1: c1 } = judges;
    const reopen = (position: string) => head.getByTestId('reopen-' + position);
    const notices = head.getByTestId('notice-reopen-ask');
    // What holds a position's input: a score's panel, a row of the checklist matrix, a line's seat on the time graph.
    const held = (position: string) => head.getByTestId('input-' + position);
    const border = (of: ReturnType<typeof held>) => of.evaluate((e) => getComputedStyle(e).borderTopColor);

    // ---- each judge submits; Ask to reopen stands where the submit control stood ----
    await typeScore(b1, '250', '2.50');
    await b1.getByTestId('submit').click();
    await expect(b1.getByTestId('score-locked')).toBeVisible();
    await confirmRest(c1);
    await c1.getByTestId('checklist-submit').click();
    await expect(c1.getByTestId('checklist')).toHaveAttribute('data-locked', 'true');
    await a1.getByTestId('mark').click();
    await a1.getByTestId('mark-code').fill('01');
    await expect(a1.getByTestId('done')).toBeEnabled();
    await a1.getByTestId('done').click();
    await expect(a1.getByTestId('done')).toHaveText('Done');
    for (const page of [a1, b1, c1]) await expect(page.getByTestId('reopen-ask')).toHaveText('Ask to reopen');
    for (const p of ['A1', 'B1', 'C1']) await expect(reopen(p)).toHaveAttribute('data-asked', 'false');
    for (const p of ['A1', 'B1', 'C1']) await expect(held(p)).not.toHaveClass(/\basked\b/);
    await expect(notices).toHaveCount(0);
    const submittedBorder = await border(held('B1'));

    // ---- one tap asks: the position's Reopen pulses and its panel takes the button's border colour; no notice ----
    await b1.getByTestId('reopen-ask').click();
    await expect(b1.getByTestId('reopen-asked')).toHaveText('Asked — waiting for the head judge');
    await expect(b1.getByTestId('reopen-ask')).toHaveCount(0);
    await expect(reopen('B1')).toHaveAttribute('data-asked', 'true');
    await expect(reopen('B1')).toHaveClass(/\basked\b/);
    await expect(reopen('B1')).toHaveAttribute('title', 'The judge asks for this to be reopened');
    await expect(reopen('B1')).toHaveCSS('animation-name', 'asked');
    await expect(held('B1')).toHaveClass(/\basked\b/);
    expect(await border(held('B1'))).toBe(await border(reopen('B1')));
    expect(await border(held('B1'))).not.toBe(submittedBorder);
    await expect(notices).toHaveCount(0);
    // Only the position that asked: the others' buttons are as they were, and Reopen panel is not marked.
    await expect(reopen('A1')).toHaveAttribute('data-asked', 'false');
    await expect(reopen('C1')).toHaveAttribute('data-asked', 'false');
    for (const p of ['A1', 'C1']) await expect(held(p)).not.toHaveClass(/\basked\b/);
    await expect(head.getByTestId('reopen-panel-B')).not.toHaveClass(/\basked\b/);
    // A judge is told nothing of another's ask.
    await expect(a1.getByTestId('reopen-ask')).toBeVisible();
    await c1.getByTestId('reopen-ask').click();
    await a1.getByTestId('reopen-ask').click();
    for (const p of ['A1', 'C1']) await expect(reopen(p)).toHaveAttribute('data-asked', 'true');
    // A checklist's row and a line of the time graph have no border of their own: a frame is drawn on them.
    for (const p of ['A1', 'C1']) await expect(held(p)).toHaveClass(/\basked\b/);
    await expect(held('C1').locator('th')).not.toHaveCSS('box-shadow', 'none');
    await expect(held('A1')).not.toHaveCSS('box-shadow', 'none');
    await expect(notices).toHaveCount(0);
    // Looked at with the pulse at its steady form, so that the picture does not depend on the instant.
    await head.emulateMedia({ reducedMotion: 'reduce' });
    await shot(head, 'head-asked');
    await head.emulateMedia({ reducedMotion: 'no-preference' });
    await shot(b1, 'score-asked');
    await shot(c1, 'checklist-asked');

    // ---- where motion is reduced the button is highlighted steadily, and the frame is as it was ----
    await head.emulateMedia({ reducedMotion: 'reduce' });
    await expect(reopen('B1')).toHaveCSS('animation-name', 'none');
    await expect(held('B1')).toHaveClass(/\basked\b/);
    await head.emulateMedia({ reducedMotion: 'no-preference' });
    // A page loaded again shows the asks that stand, from its first view.
    await head.reload();
    await expect(head.getByTestId('head')).toBeVisible();
    for (const p of ['A1', 'B1', 'C1']) await expect(held(p)).toHaveClass(/\basked\b/);
    await expect(notices).toHaveCount(0);
    await expect(reopen('B1')).toHaveAttribute('data-asked', 'true');
    // And so does the judge's: the ask is the seat's, kept by the server.
    await b1.reload();
    await expect(b1.getByTestId('reopen-asked')).toHaveText('Asked — waiting for the head judge');

    // ---- the head judge reopens: the ordinary reopen, which answers the ask ----
    await reopen('B1').click();
    await expect(b1.getByTestId('score-reopened')).toBeVisible();
    await expect(b1.getByTestId('keypad')).toBeVisible();
    await expect(held('B1')).not.toHaveClass(/\basked\b/);
    for (const p of ['A1', 'C1']) await expect(held(p)).toHaveClass(/\basked\b/);
    await reopen('C1').click();
    await expect(c1.getByTestId('checklist')).toHaveAttribute('data-locked', 'false');
    await expect(c1.getByTestId('checklist-submit')).toBeVisible();
    await reopen('A1').click();
    await expect(a1.getByTestId('done-reopened')).toBeVisible();
    await expect(a1.getByTestId('mark')).toBeVisible();
    for (const p of ['A1', 'B1', 'C1']) await expect(held(p)).not.toHaveClass(/\basked\b/);

    // ---- submitted again, nothing is asked until the judge asks again ----
    await typeScore(b1, '260', '2.60');
    await b1.getByTestId('submit').click();
    await expect(b1.getByTestId('score-locked')).toBeVisible();
    await expect(b1.getByTestId('reopen-ask')).toBeVisible();
    await expect(reopen('B1')).toHaveAttribute('data-asked', 'false');
    await expect(held('B1')).not.toHaveClass(/\basked\b/);

    // ---- asked while the connection is away, the ask is sent when it returns ----
    await offline(b1);
    await b1.getByTestId('reopen-ask').click();
    await expect(b1.getByTestId('reopen-asked')).toHaveText('Will be asked when the connection returns');
    await expect(reopen('B1')).toHaveAttribute('data-asked', 'false');
    await online(b1);
    await expect(reopen('B1')).toHaveAttribute('data-asked', 'true');
    await expect(b1.getByTestId('reopen-asked')).toHaveText('Asked — waiting for the head judge');
    await expect(held('B1')).toHaveClass(/\basked\b/);
    await expect(notices).toHaveCount(0);
  } finally {
    for (const c of contexts) await c.close();
    await server.dispose();
  }
});

test('ask to reopen for both routines of a pair: each ask stands, and neither takes the place of the other', async ({ browser }) => {
  test.setTimeout(240_000);
  const server = new Server(18182);
  server.setup(scenario('scenario.yaml'), [{ key: 'ring-1', judges: 10, timekeeper: true }], { score_undo_seconds: 0, auto_advance: false });
  await server.start();
  const contexts: BrowserContext[] = [];
  try {
    // Judge 1 is A1 in the ring's first event and scores in the second, which allows pairs.
    const { head, judges } = await ring(browser, contexts, server, ['A1']);
    const judge = judges.A1;
    await head.getByTestId('order').locator('.row', { hasText: 'Kim Lee' }).click();
    await head.getByTestId('move-confirm').getByTestId('confirm-yes').click();
    await expect(head.getByTestId('hdr-competitor')).toHaveText('Kim Lee');
    const partner = head.getByTestId('order').locator('.row', { hasText: 'Sam Park' });
    await partner.hover();
    await partner.locator('.pair').click();
    const cards = head.locator('[data-testid^="hj-routine-"]');
    await expect(cards).toHaveCount(2);

    // The judge scores both routines: each locked score has its own Ask to reopen.
    const pads = judge.getByTestId('keypad');
    await expect(pads).toHaveCount(2);
    await typeScore(pads.nth(0), '85', '8.5');
    await pads.nth(0).getByTestId('submit').click();
    await expect(pads).toHaveCount(1);
    await typeScore(pads.nth(0), '90', '9.0');
    await pads.nth(0).getByTestId('submit').click();
    await expect(judge.getByTestId('score-locked')).toHaveCount(2);
    await expect(judge.getByTestId('reopen-ask')).toHaveCount(2);
    // A position's Reopen is the one control that says whether its judge asks.
    const asked = head.locator('button[data-asked="true"]');
    const framed = head.locator('.seat-panel.asked');
    const notices = head.getByTestId('notice-reopen-ask');
    await expect(asked).toHaveCount(0);
    await expect(framed).toHaveCount(0);

    // ---- one, then the other: the first ask stays when the second is made ----
    await judge.getByTestId('reopen-ask').first().click();
    await expect(judge.getByTestId('reopen-asked')).toHaveCount(1);
    await expect(asked).toHaveCount(1);
    await judge.getByTestId('reopen-ask').click();
    await expect(judge.getByTestId('reopen-ask')).toHaveCount(0);
    await expect(judge.getByTestId('reopen-asked')).toHaveCount(2);
    for (const said of await judge.getByTestId('reopen-asked').all()) await expect(said).toHaveText('Asked — waiting for the head judge');
    // Both at once on the head judge's screen: one Reopen pulsing in each routine's card, in a framed panel, and no notice.
    await expect(asked).toHaveCount(2);
    for (const i of [0, 1]) await expect(cards.nth(i).locator('button[data-asked="true"]')).toHaveCount(1);
    for (const i of [0, 1]) await expect(cards.nth(i).locator('.seat-panel.asked')).toHaveCount(1);
    await expect(notices).toHaveCount(0);
    // And they stay: neither ask is sent again, so neither comes and goes.
    await judge.waitForTimeout(1500);
    await expect(asked).toHaveCount(2);
    await expect(framed).toHaveCount(2);
    await expect(judge.getByTestId('reopen-asked')).toHaveCount(2);

    // ---- a reopen answers the ask of its routine and leaves the other's ----
    await cards.nth(0).locator('button[data-asked="true"]').click();
    await expect(judge.getByTestId('keypad')).toHaveCount(1);
    await expect(judge.getByTestId('reopen-asked')).toHaveCount(1);
    await expect(asked).toHaveCount(1);
    await expect(cards.nth(1).locator('button[data-asked="true"]')).toHaveCount(1);
    await expect(framed).toHaveCount(1);
    await expect(cards.nth(1).locator('.seat-panel.asked')).toHaveCount(1);
    await expect(notices).toHaveCount(0);
  } finally {
    for (const c of contexts) await c.close();
    await server.dispose();
  }
});
