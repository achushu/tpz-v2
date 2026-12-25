// The first end-to-end scenario (task 35): one ring with ten seated judges,
// a timekeeper, a head judge and a display; an IWUF event followed by a
// USWU event with a pair; a judge's tablet replaced mid-routine by a standby
// device; a server restart mid-routine. Every device is its own browser
// context at its own size: tablets for judges and the timekeeper, a laptop
// for the head judge, a TV for the display.
import { test, expect, type Page } from '@playwright/test';
import { Server, confirmRest, device, joinInfo, scenario, signIn, when, type Device } from './server';

const tablet = { width: 1024, height: 768 };
const laptop = { width: 1366, height: 768 };
const tv = { width: 1920, height: 1080 };

// Digits are all a judge touches: the keypad places the decimal point itself (7.9).
async function enterScore(scope: Page | ReturnType<Page['locator']>, value: string): Promise<void> {
  for (const ch of value.replace('.', '')) {
    await scope.locator(`[data-key="${ch}"]`).first().click();
  }
  await expect(scope.getByTestId('value').first()).toHaveText(value);
  await scope.getByTestId('submit').first().click();
}

/**
 * How long the display shows a result here (14.3). The scenario reads a dozen things of a result
 * while it shows, so the time is twice what those reads were once given: on a machine that stops
 * for a few seconds the result was gone before the last of them. What waits for the display to
 * move on waits resultSlack: the result's time and six seconds more.
 */
const resultSeconds = 8;
const resultSlack = (resultSeconds + 6) * 1000;

test('one ring: IWUF then USWU with a pair, a replaced tablet and a server restart', async ({ browser }) => {
  test.setTimeout(600_000);
  const server = new Server(18090);
  server.setup(scenario('scenario.yaml'), [{ key: 'ring-1', judges: 10, timekeeper: true }], {
    // Auto-advance is on with a delay longer than the scenario, so that the ring never moves by
    // itself here and the head judge's count down to it can be read (5.12).
    display_result_seconds: resultSeconds, auto_advance: true, auto_advance_seconds: 900,
    // The display shows what the panels have decided so far, which it does only when set to (14.11).
    display_live_deductions: true, display_live_difficulty: true,
    // Results are public and the all-around is on, grouped by experience (15.7, 24.1).
    public_results: true, all_around: true, all_around_count: 2, all_around_minimum: 1, all_around_group_by: ['experience'],
  });
  await server.start();
  const devices: Device[] = [];
  try {
    const info = await joinInfo(server.url);
    const ring = info.rings[0];
    const seatOf = (label: string) => ring.seats.find((s) => s.label === label)!;
    const joinURL = (label: string, path = '/') => `${server.url}${path}?ring=${ring.id}&seat=${seatOf(label).id}`;

    // The home page (20.12): the product, the competition and the connection in the header, and a
    // ring to judge at (with the language), a ring's display or the venue board, the results page
    // (between the displays and the admin panel) or the admin panel.
    const chooser = await device(browser, 'chooser', tablet, `${server.url}/`);
    await expect(chooser.page.getByTestId('home-brand')).toHaveText('Ten Point Zero');
    await expect(chooser.page.getByTestId('home-competition')).toHaveText('Scenario Cup');
    await expect(chooser.page.getByTestId('home-head').getByTestId('connection')).toHaveAttribute('data-state', 'connected', { timeout: 15_000 });
    await expect(chooser.page.getByTestId('home-judging').getByTestId('language')).toBeVisible();
    await expect(chooser.page.getByTestId('home-display-venue')).toHaveAttribute('href', '/display/venue');
    await expect(chooser.page.locator('.home-section')).toHaveCount(4);
    await expect(chooser.page.locator('.home-section').nth(1)).toHaveAttribute('data-testid', 'home-display');
    await expect(chooser.page.locator('.home-section').nth(2)).toHaveAttribute('data-testid', 'home-results');
    await expect(chooser.page.locator('.home-section').nth(3)).toHaveAttribute('data-testid', 'home-admin');
    await chooser.page.getByTestId('home-admin-open').click();
    await expect(chooser.page).toHaveURL(`${server.url}/admin`);
    await chooser.page.goBack();
    await chooser.page.getByTestId('home-results-open').click();
    await expect(chooser.page).toHaveURL(`${server.url}/results`);
    await expect(chooser.page.getByTestId('results')).toBeVisible({ timeout: 15_000 });
    await chooser.page.goBack();
    await chooser.page.getByTestId('home-display-' + ring.id).click();
    await expect(chooser.page).toHaveURL(`${server.url}/display/${ring.id}`);
    await expect(chooser.page.getByTestId('display')).toBeVisible({ timeout: 15_000 });
    await chooser.page.goBack();
    // A ring to judge at leads to its seats, and Back to the home page again.
    await chooser.page.getByTestId('ring-' + ring.id).click();
    // The seats name each judge seat's panel position for the ring's first event (4.7).
    await expect(chooser.page.getByTestId('seat-position-' + seatOf('Judge 1').id)).toHaveText(/^[ABC]\d+$/);
    await expect(chooser.page.getByTestId('seat-' + seatOf('Head judge').id).locator('.seat-position')).toHaveCount(0);
    await expect(chooser.page.getByTestId('join-seats').getByTestId('language')).toBeVisible();
    await chooser.page.getByTestId('join-back').click();
    await expect(chooser.page.getByTestId('home-judging')).toBeVisible();
    await chooser.context.close();

    // ---- every device takes its seat by its seat code's URL: one scan (4.7) ----
    // The judges, the timekeeper and the display come first: a ring has no current entry until its
    // head judge sits down, and taking any other seat calls nothing (5.10).
    const timekeeper = await device(browser, 'timekeeper', tablet, joinURL('Timekeeper'));
    devices.push(timekeeper);
    const judges: Device[] = [];
    for (let i = 1; i <= 10; i++) {
      judges.push(await device(browser, `judge ${i}`, tablet, joinURL(`Judge ${i}`)));
      devices.push(judges[judges.length - 1]);
    }
    const display = await device(browser, 'display', tv, `${server.url}/display/${ring.id}`);
    devices.push(display);

    for (const j of judges) {
      await expect(j.page.getByTestId('shell')).toBeVisible();
      await expect(j.page.getByTestId('hdr-ring')).toHaveText('Ring 1');
      await expect(j.page.getByTestId('hdr-seat')).toHaveText(j.name.replace('judge', 'Judge'));
      await expect(j.page.getByTestId('no-event')).toBeVisible();
    }
    await expect(timekeeper.page.getByTestId('hdr-seat')).toHaveText('Timekeeper');
    await expect(display.page.getByTestId('display')).toBeVisible();
    await expect(display.page.getByTestId('waiting')).toBeVisible();

    // ---- the head judge sits down and the ring's first entry is called (5.10); every device follows ----
    const head = await device(browser, 'head', laptop, joinURL('Head judge', '/head'));
    devices.push(head);
    await expect(head.page.getByTestId('head')).toBeVisible();
    await expect(head.page.getByTestId('hdr-competitor')).toHaveText('Wei Zhang');
    await expect(head.page.getByTestId('not-current')).toHaveCount(0);
    await expect(head.page.locator('.order .row.current')).toHaveCount(1);
    for (const d of devices) await expect(d.page.getByTestId('connection')).toHaveAttribute('data-state', 'connected', { timeout: 15_000 });
    // Hovering the connection status shows the device's id and the last ping.
    await judges[0].page.getByTestId('connection').hover();
    await expect(judges[0].page.getByTestId('tip-device')).toHaveText(/^Device \S+/);
    await expect(judges[0].page.getByTestId('tip-ping')).toHaveText(/Last ping: \d+ ms at /);
    await head.page.getByTestId('connection').hover();
    await expect(head.page.getByTestId('tip-ping')).toHaveText(/Last ping: \d+ ms at /);
    // Seated devices have Leave and no language choice; the head judge has no seat list.
    for (const d of [head, timekeeper, judges[0]]) {
      await expect(d.page.getByTestId('leave')).toBeVisible();
      await expect(d.page.getByTestId('language')).toHaveCount(0);
    }
    await expect(head.page.getByTestId('seats')).toHaveCount(0);
    // The run of show numbers its competitors down the whole list, across events.
    await expect(head.page.getByTestId('order').getByTestId('order-n')).toHaveText(['1', '2', '3', '4', '5']);
    // Each event is headed by its name, whether or not it is current or next.
    await expect(head.page.getByTestId('order-event')).toHaveText(['Advanced Changquan', 'Beginner Changquan'], { ignoreCase: true });

    const weiEntry = (await head.page.locator('[data-testid^="hj-routine-"]').first().getAttribute('data-testid'))!.replace('hj-routine-', '');
    for (const j of judges) {
      await expect(j.page.getByTestId('hdr-competitor')).toHaveText('Wei Zhang');
      await expect(j.page.getByTestId('hdr-event')).toHaveText('Advanced Changquan');
      // Alone on the floor, the competitor is named in the header and not again on the card (11.13).
      await expect(j.page.getByTestId('who')).toHaveCount(0);
    }
    await expect(head.page.getByTestId('who')).toHaveCount(0);
    // Neither the header nor the card states the routine's state (11.13).
    await expect(head.page.getByTestId('state')).toHaveCount(0);
    // The Ready? request is the organizer's; the head judge has no button for it (19.13).
    await expect(head.page.getByTestId('ready-request')).toHaveCount(0);
    await expect(display.page.getByTestId('floor-' + weiEntry)).toContainText('Wei Zhang');
    // IWUF does not pair (23.13): no row of the run of show offers it.
    await expect(head.page.locator('[data-testid^="order-pair-"]')).toHaveCount(0);

    // The judge app renders the input type of each seat's panel position (3.7, 4.4).
    const byPanel: Record<string, Device[]> = { A: [], B: [], C: [] };
    for (const j of judges) {
      const pos = await j.page.getByTestId('hdr-position').textContent();
      const panel = (pos || '').replace(/\d+$/, '');
      expect(['A', 'B', 'C']).toContain(panel);
      byPanel[panel].push(j);
    }
    expect(byPanel.A).toHaveLength(3);
    expect(byPanel.C).toHaveLength(3);
    expect(byPanel.B).toHaveLength(4);
    for (const j of byPanel.A) await expect(j.page.getByTestId('marks')).toBeVisible();
    for (const j of byPanel.B) await expect(j.page.getByTestId('score')).toBeVisible();
    for (const j of byPanel.C) await expect(j.page.getByTestId('checklist')).toBeVisible();

    // ---- the timekeeper starts the routine (6.1); marks do not depend on it (8.1) ----
    await expect(timekeeper.page.getByTestId('timekeeper')).toBeVisible();
    // The timekeeper's timer (6.8): who started or stopped it, then Reset, then the time; no
    // limits; and Start as wide as the Stop that takes its place.
    await expect(timekeeper.page.getByTestId('timer').locator('[data-testid="timer-state"] + [data-testid^="reset-"] + [data-testid="clock"]')).toHaveText('0:00.0');
    await expect(timekeeper.page.getByTestId('timer-state')).toHaveText('Not started');
    await expect(timekeeper.page.getByTestId('limits')).toHaveCount(0);
    const startWidth = (await timekeeper.page.getByTestId('start').boundingBox())!.width;
    await timekeeper.page.getByTestId('start').click();
    await expect(timekeeper.page.getByTestId('timer-state')).toHaveText('Running · by Timekeeper');
    expect(Math.abs((await timekeeper.page.locator('[data-testid^="stop-"]').boundingBox())!.width - startWidth)).toBeLessThan(1);
    // The head judge's timer sits in the routine's card, beside the result.
    await expect(head.page.getByTestId('hj-routine-' + weiEntry).getByTestId('timer')).toContainText('0:0');
    // The display shows the running time only when the organizer configures it to (6.1).
    await expect(display.page.getByTestId('floor-' + weiEntry)).toBeVisible();
    await expect(display.page.getByTestId('disp-timer')).toHaveCount(0);

    // A judges: two marks each, coded afterwards; Done only once every mark has a code (8.8).
    for (const j of byPanel.A) await j.page.getByTestId('mark').click();
    await head.page.waitForTimeout(500); // past the double-tap debounce (8.1)
    for (const j of byPanel.A) await j.page.getByTestId('mark').click();
    // The head judge's time graph (11.14): a line a position, an empty circle a mark without a code,
    // placed from the timer's start while the routine is timed.
    const graph = head.page.getByTestId('mark-graph-A');
    await expect(graph).toHaveAttribute('data-timed', 'true');
    await expect(graph.locator('[data-testid^="mark-lane-"]')).toHaveCount(byPanel.A.length);
    await expect(graph.locator('[data-testid="mark-point"][data-code=""]')).toHaveCount(2 * byPanel.A.length);
    await expect(graph.getByTestId('mark-deduction')).toHaveCount(0);
    await expect(graph.getByTestId('mark-readout')).toHaveText('No deductions matched');
    // The graph's lines stand in for the panel's rows of the inputs: seat, connection, waiting or Done.
    await expect(head.page.locator('.inputs table [data-testid^="input-A"]')).toHaveCount(0);
    await expect(graph.getByTestId('input-A1')).toContainText(/A1\s*Waiting\s*Judge 1/);
    // While the routine is timed Submit waits for its end (8.8); the timekeeper stops, and it waits
    // for the codes.
    for (const j of byPanel.A) {
      await expect(j.page.getByTestId('done')).toBeDisabled();
      await expect(j.page.getByTestId('done')).toHaveText('Submit after the routine');
    }
    await expect(head.page.getByTestId('timer').getByTestId('time-assessment')).toHaveCount(0);
    await timekeeper.page.getByTestId('stop-' + weiEntry).click();
    for (const j of byPanel.A) {
      await expect(j.page.getByTestId('mark-row')).toHaveCount(2);
      await expect(j.page.getByTestId('done')).toBeDisabled();
      await expect(j.page.getByTestId('done')).toContainText('2');
      const codes = j.page.getByTestId('mark-code');
      await expect(codes.nth(0)).toHaveAttribute('placeholder', 'Code');
      // A touch anywhere on a mark's row puts the cursor in its code box.
      await j.page.getByTestId('mark-row').nth(0).locator('.at').click();
      await expect(codes.nth(0)).toBeFocused();
      // A valid code moves the cursor to the next mark without one.
      await j.page.keyboard.type('01');
      await expect(codes.nth(0)).toHaveValue('01');
      await expect(codes.nth(1)).toBeFocused();
      // The hint, on the mark's own line, is the technique the code belongs to (8.2).
      await expect(j.page.getByTestId('mark-desc').first()).toHaveText('Fist');
      // Codes are taken in either case and kept as the ruleset writes them.
      await codes.nth(1).fill('70a');
      await expect(codes.nth(1)).toHaveValue('70A');
      await expect(j.page.getByTestId('mark-desc').nth(1)).toHaveText('Torso sways');
      await codes.nth(1).fill('10');
      // A code deleted, or cut short of a valid one, counts no more: Submit waits for a code (8.8).
      await expect(j.page.getByTestId('done')).toBeEnabled();
      for (const gone of ['', '7']) {
        await codes.nth(1).fill(gone);
        await expect(j.page.getByTestId('done')).toBeDisabled();
        await expect(j.page.getByTestId('done')).toHaveText('Submit (1 without a code)');
      }
      await codes.nth(1).fill('10');
      await expect(j.page.getByTestId('done')).toBeEnabled();
      await expect(j.page.getByTestId('done')).toHaveText('Submit (2 deductions)');
      await j.page.getByTestId('done').click();
      await expect(j.page.getByTestId('done')).toHaveText('Done');
    }
    // Each A judge has the time graph of their own marks alone (8.10): one line, the two marks with
    // their codes, and nothing of the panel's agreement.
    for (const j of byPanel.A) {
      const own = j.page.getByTestId('mark-graph-A');
      await expect(own.locator('[data-testid^="mark-lane-"]')).toHaveCount(1);
      await expect(own.getByTestId('mark-point')).toHaveCount(2);
      await expect(own.locator('.mg-mark.coded b')).toHaveText(['01', '10']);
      await expect(own.getByTestId('mark-deduction')).toHaveCount(0);
      await expect(own.getByTestId('mark-readout')).toHaveCount(0);
    }
    // The head judge reopens a position that gave Done (8.8): Done is withdrawn, the marks stay,
    // the judge is told, and submits again. The panel has its Reopen panel too.
    const reopenedJudge = byPanel.A[1].page;
    const reopenedPosition = await reopenedJudge.getByTestId('hdr-position').textContent();
    await expect(head.page.getByTestId('reopen-panel-A')).toBeVisible();
    await head.page.getByTestId('reopen-' + reopenedPosition).click();
    await expect(graph.getByTestId('input-' + reopenedPosition)).toHaveAttribute('data-submitted', 'false');
    await expect(head.page.getByTestId('reopen-' + reopenedPosition)).toHaveCount(0);
    await expect(reopenedJudge.getByTestId('done-reopened')).toBeVisible();
    await expect(reopenedJudge.getByTestId('mark-row')).toHaveCount(2);
    await expect(reopenedJudge.getByTestId('mark-code').nth(1)).toHaveValue('10');
    await reopenedJudge.getByTestId('done').click();
    await expect(reopenedJudge.getByTestId('done')).toHaveText('Done');
    await expect(graph.getByTestId('input-' + reopenedPosition)).toHaveAttribute('data-submitted', 'true');
    // After Done the marks are read-only (8.3): the space bar marks nothing until the head judge has
    // reopened the position. Then it marks (8.1, one key), wherever the cursor is.
    const a0 = byPanel.A[0];
    await head.page.waitForTimeout(500);
    await expect(a0.page.getByTestId('mark')).toHaveCount(0);
    await a0.page.keyboard.press('Space');
    await head.page.getByTestId('reopen-A1').click();
    await expect(a0.page.getByTestId('done-reopened')).toBeVisible();
    await expect(a0.page.getByTestId('mark-row')).toHaveCount(2);
    await a0.page.keyboard.press('Space');
    await expect(a0.page.getByTestId('mark-row')).toHaveCount(3);
    await a0.page.getByTestId('mark-code').nth(2).fill('02');
    // A network gap does not stop marking: the mark is kept, shown as unsent, and sent when the
    // connection returns. The space bar marks from a code box too.
    await a0.page.evaluate(() => {
      const send = WebSocket.prototype.send;
      WebSocket.prototype.send = function (this: WebSocket, data) {
        (window as unknown as { tpzSocket: WebSocket }).tpzSocket = this;
        WebSocket.prototype.send = send;
        send.call(this, data);
      };
    });
    await a0.page.waitForFunction(() => 'tpzSocket' in window, null, { timeout: 15_000 });
    await a0.context.setOffline(true);
    await a0.page.evaluate(() => (window as unknown as { tpzSocket: WebSocket }).tpzSocket.close());
    await expect(a0.page.getByTestId('connection')).toHaveAttribute('data-state', 'offline');
    // Offline, the connection status says how long ago the last reply came.
    await a0.page.getByTestId('connection').hover();
    await expect(a0.page.getByTestId('tip-ping')).toHaveText(/no reply \(last reply \d+ ms, \d+s ago\)/);
    await a0.page.getByTestId('mark').hover();
    await expect(a0.page.getByTestId('mark')).toBeEnabled();
    await a0.page.getByTestId('mark-code').nth(2).focus();
    await a0.page.keyboard.press('Space');
    await expect(a0.page.getByTestId('mark-row')).toHaveCount(4);
    // The unsent mark is on the judge's own graph at once, beside the three the server placed (8.10).
    await expect(a0.page.getByTestId('mark-graph-A').getByTestId('mark-point')).toHaveCount(4);
    await expect(a0.page.getByTestId('mark-code').nth(2)).toHaveValue('02');
    await expect(a0.page.getByTestId('mark-row').nth(3)).toContainText('unsent');
    await a0.page.getByTestId('mark-code').nth(3).fill('01');
    await a0.context.setOffline(false);
    await expect(a0.page.getByTestId('connection')).toHaveAttribute('data-state', 'connected', { timeout: 30_000 });
    await expect(a0.page.getByTestId('mark-row').nth(3)).not.toContainText('unsent');
    await expect(a0.page.getByTestId('mark-row').nth(3)).toHaveAttribute('data-coded', 'true');
    await a0.page.getByTestId('done').click();
    await expect(a0.page.getByTestId('done')).toHaveText('Done');
    // Every mark now has its code as a label on a filled circle, and each deduction the panel agreed
    // on (01 and 10, by every position) has its bars; the first judge's later marks stand alone.
    await expect(graph.locator('[data-testid="mark-point"][data-code=""]')).toHaveCount(0);
    await expect(graph.locator('.mg-mark.coded b')).toHaveCount(2 * byPanel.A.length + 2);
    await expect(graph.getByTestId('mark-lane-A1').getByTestId('mark-point')).toHaveCount(4);
    await expect(graph.getByTestId('mark-deduction')).toHaveCount(2);
    // The read-out below lists their codes in order.
    await expect(graph.getByTestId('mark-readout')).toHaveText('Matched deductions: 01, 10');
    await expect(graph.getByTestId('input-A1')).toHaveAttribute('data-submitted', 'true');
    await expect(graph.getByTestId('marks-done')).toHaveText(byPanel.A.map(() => 'Done'));
    await expect(graph.locator('[data-testid="mark-deduction"][data-code="10"] .mg-bar')).not.toHaveCount(0);
    // The display lists the deductions that stand so far, by code, as the organizer set it to (14.11).
    await expect(display.page.getByTestId('live-deductions').locator('.deduction')).toHaveText(['01', '10']);
    // And the declared difficulty, of which nothing is decided yet.
    await expect(display.page.getByTestId('live-elements').locator('.live-element').first()).toHaveText('312A');
    await expect(display.page.getByTestId('live-elements').locator('.live-element[data-outcome="open"]')).not.toHaveCount(0);
    await expect(display.page.getByTestId('live-elements').locator('.live-element:not([data-outcome="open"])')).toHaveCount(0);

    // Panel B has no score yet: no result, and B reads 0 among the components (11.12).
    await expect(head.page.getByTestId('result')).toHaveText('--');
    // The timer's and the result's panels are titled (11.12).
    await expect(head.page.getByTestId('timer-title')).toHaveText('Timer');
    await expect(head.page.getByTestId('result-title')).toHaveText('Result');
    await expect(head.page.getByTestId('components').locator('[data-missing]')).toHaveText(['B: 0']);

    // B judges: a score each, with the keypad; received only when the server accepts (7.3).
    const bScores = ['2.50', '2.60', '2.70', '2.80'];
    // The keypad takes digits only and places the decimal point (7.9); the backspace stands in the
    // value's display, and the score entry is no wider than 500px, in the middle of its card.
    const pad = byPanel.B[0].page.getByTestId('keypad');
    await expect(pad.locator('[data-key="."]')).toHaveCount(0);
    for (const [key, shown] of [['2', '2'], ['5', '2.5'], ['7', '2.57']]) {
      await pad.locator(`[data-key="${key}"]`).click();
      await expect(pad.getByTestId('value')).toHaveText(shown);
    }
    await pad.locator('[data-key="9"]').click(); // more digits than the range has places for
    await expect(pad.getByTestId('value')).toHaveText('2.57');
    await pad.locator('.value [data-key="back"]').click();
    await expect(pad.getByTestId('value')).toHaveText('2.5');
    await pad.locator('[data-key="C"]').click();
    await expect(pad.getByTestId('value')).not.toContainText(/\d/);
    const placed = await pad.evaluate((el) => {
      const own = el.getBoundingClientRect(), card = el.closest('.routine')!.getBoundingClientRect();
      return { width: own.width, off: Math.abs((own.left + own.right) / 2 - (card.left + card.right) / 2) };
    });
    expect(placed.width).toBeLessThanOrEqual(500);
    expect(placed.off).toBeLessThan(2);
    for (let i = 0; i < byPanel.B.length; i++) {
      const j = byPanel.B[i];
      await enterScore(j.page, bScores[i]);
      await expect(j.page.getByTestId('status')).toHaveAttribute('data-status', 'received');
      await expect(j.page.getByTestId('submitted-value')).toHaveText(bScores[i]);
      await expect(j.page.getByTestId('score-locked').locator('.status')).toHaveText('Submitted');
    }
    // C judges: confirm, fail one, then mark the rest, without which there is no Submit (9.3, D6).
    // The head judge's matrix of the panel (11.15): a column an element, a row a position, standing in
    // for the panel's rows of the inputs; an element not marked yet is an empty cell.
    const matrix = head.page.getByTestId('check-matrix-C');
    await expect(head.page.locator('.inputs > table [data-testid^="input-C"]')).toHaveCount(0);
    await expect(matrix.locator('[data-testid^="input-C"]')).toHaveCount(byPanel.C.length);
    await expect(matrix.getByTestId('waiting')).toHaveCount(byPanel.C.length);
    // Above it the declared difficulty as declared: connections not taken apart, an empty section left out.
    await expect(matrix.getByTestId('declaration')).toHaveText('Nandu: 312A+324B 323B+1 | 323A+3 | 143B');
    await expect(head.page.getByTestId('declaration')).toHaveCount(1);
    await expect(matrix.getByTestId('matrix-element-0')).toHaveText('312A');
    await expect(matrix.getByTestId('matrix-element-1')).toHaveAttribute('data-class', 'connection');
    await expect(matrix.getByTestId('input-C1').getByTestId('matrix-cell-0')).toHaveAttribute('data-outcome', 'none');
    // 312A+324B 323B+1 | ...: a thin line before the section's second combination, none inside the first (11.15).
    await expect(matrix.getByTestId('matrix-element-3')).toHaveClass(/combo-start/);
    await expect(matrix.getByTestId('matrix-element-1')).not.toHaveClass(/combo-start|section-start/);
    await expect(matrix.getByTestId('input-C1').getByTestId('matrix-cell-3')).toHaveClass(/combo-start/);
    await expect(matrix.getByTestId('input-C1').getByTestId('matrix-cell-0')).toHaveText('');
    for (const [i, j] of byPanel.C.entries()) {
      await expect(j.page.locator('[data-testid^="element-"]').first()).toBeVisible();
      // 312A+324B 323B+1: a technique by its name, a connection between two
      // techniques as such, one ending in a landing by the landing (9.1).
      await expect(j.page.getByTestId('element-0').getByTestId('element-name')).toHaveText('Jumping Front Slap Kick');
      await expect(j.page.getByTestId('element-1').getByTestId('element-title')).toHaveText('(Connection)');
      await expect(j.page.getByTestId('element-4').getByTestId('element-title')).toHaveText('323B+1');
      await expect(j.page.getByTestId('element-4').getByTestId('element-name')).toHaveText('Horse Stance');
      await expect(j.page.getByTestId('combination-code')).toHaveText(['312A+324B', '323B+1', '323A+3', '143B']);
      await expect(j.page.getByTestId('mismatch')).toHaveCount(0);
      await expect(j.page.getByTestId('checklist-submit')).toHaveText('Submit');
      const row = matrix.getByTestId('input-' + await j.page.getByTestId('hdr-position').textContent());
      await j.page.getByTestId('element-0').getByTestId('confirm').click();
      if (i < 2) await j.page.getByTestId('element-5').getByTestId('fail').click();
      // 323A+3: the landing is failed with the technique the judge failed (9.2, D3); it can be set, and need not be.
      await expect(j.page.getByTestId('element-6')).toHaveAttribute('data-forced', i < 2 ? 'true' : 'false');
      if (i < 2) {
        await expect(j.page.getByTestId('element-6')).toHaveAttribute('data-outcome', 'failed');
        await expect(j.page.getByTestId('element-6').getByTestId('element-forced')).toHaveText('Failed with 323A');
        await expect(j.page.getByTestId('element-6').getByTestId('confirm')).toBeEnabled();
        await expect(row.getByTestId('matrix-cell-6')).toHaveText('✗');
      }
      // The head judge sees each mark as it is made (11.15), like any other: the row
      // waits only for the elements not set yet, which are empty.
      await expect(row.getByTestId('matrix-cell-0')).toHaveText('✓');
      await expect(row.getByTestId('matrix-cell-5')).toHaveText(i < 2 ? '✗' : '');
      await expect(row.getByTestId('matrix-cell-1')).toHaveAttribute('data-outcome', 'none');
      await expect(row.getByTestId('matrix-cell-0')).toHaveCSS('opacity', '1');
      await expect(row).toHaveAttribute('data-submitted', 'false');
      await expect(row.getByTestId('waiting')).toBeVisible();
      // And each counts at once (9.2): 312A, once two judges have confirmed it, before the second submits.
      if (i < 2) await expect(head.page.getByTestId('components')).toContainText(i === 0 ? /C: 0(?!\.)/ : 'C: 0.2');
      if (i === 0) {
        // A second touch takes a mark off again, for the head judge too; and
        // the checklist in progress stays with the seat through a reload (4.9).
        await j.page.getByTestId('element-2').getByTestId('fail').click();
        await expect(row.getByTestId('matrix-cell-2')).toHaveText('✗');
        // 312A+324B: failing 324B fails the connection before it, and nothing else — 312A stays as set.
        await expect(j.page.getByTestId('element-1')).toHaveAttribute('data-outcome', 'failed');
        await expect(j.page.getByTestId('element-1').getByTestId('element-forced')).toHaveText('Failed with 324B');
        await expect(j.page.getByTestId('element-0')).toHaveAttribute('data-outcome', 'confirmed');
        await expect(j.page.getByTestId('element-3')).toHaveAttribute('data-outcome', '');
        await expect(row.getByTestId('matrix-cell-1')).toHaveText('✗');
        await j.page.getByTestId('element-2').getByTestId('fail').click();
        await expect(row.getByTestId('matrix-cell-2')).toHaveText('');
        // With the technique set otherwise, the connection is the judge's to set again.
        await expect(j.page.getByTestId('element-1')).toHaveAttribute('data-forced', 'false');
        await expect(j.page.getByTestId('element-1')).toHaveAttribute('data-outcome', '');
        await expect(row.getByTestId('matrix-cell-1')).toHaveText('');
        await j.page.reload();
        await expect(j.page.getByTestId('element-0')).toHaveAttribute('data-outcome', 'confirmed');
        await expect(j.page.getByTestId('element-5')).toHaveAttribute('data-outcome', 'failed');
        await expect(j.page.getByTestId('element-2')).toHaveAttribute('data-outcome', '');
      }
      await expect(j.page.getByTestId('checklist-submit')).toBeDisabled();
      await confirmRest(j.page);
      // With every element marked the position is in, before Submit is pressed (9.2, 11.2); Submit locks it.
      await expect(row).toHaveAttribute('data-submitted', 'true');
      await expect(row.getByTestId('waiting')).toHaveCount(0);
      await expect(row.getByRole('button')).toHaveCount(0);
      await j.page.getByTestId('checklist-submit').click();
      await expect(row.getByRole('button')).toHaveText('Reopen');
      await expect(j.page.getByTestId('checklist-submitted')).toHaveText(i < 2 ? 'Submitted: 6 confirmed, 2 failed' : 'Submitted: 8 confirmed, 0 failed');
      // The judge's row of the matrix: a check mark for confirmed, a cross for failed.
      await expect(row.getByTestId('matrix-cell-0')).toHaveText('✓');
      await expect(row.getByTestId('matrix-cell-0')).toHaveAttribute('data-outcome', 'confirmed');
      await expect(row.getByTestId('matrix-cell-1')).toHaveText('✓');
      await expect(row.getByTestId('matrix-cell-1')).toHaveAttribute('data-outcome', 'confirmed');
      await expect(row.getByTestId('matrix-cell-5')).toHaveText(i < 2 ? '✗' : '✓');
      // Submitted as failed with its technique.
      await expect(row.getByTestId('matrix-cell-6')).toHaveText(i < 2 ? '✗' : '✓');
    }
    // Nothing in the legend sets one mark apart from another.
    await expect(matrix.locator('.cm-legend > span')).toHaveText(['✓ Confirmed', '✗ Failed']);
    // The head judge sees every seat submitted and a result (11.1, 11.2, 10.6).
    await expect(head.page.getByTestId('waiting')).toHaveCount(0);
    await expect(head.page.getByTestId('result')).not.toContainText('--');
    await expect(head.page.getByTestId('components').locator('[data-missing]')).toHaveCount(0);
    // The spread of a score panel is in its heading, between the title and Reopen panel (11.1).
    await expect(head.page.locator('.score-side').getByTestId('spread-B')).toHaveCount(0);
    await expect(head.page.locator('.panel-head', { has: head.page.getByTestId('spread-B') }).locator('h3, [data-testid="spread-B"], button'))
      .toHaveText(['Panel B', 'Spread 0.30', 'Reopen panel B'], { ignoreCase: true });
    await expect(head.page.getByTestId('explain')).toHaveText('Explain score');
    await expect(head.page.getByTestId('explanation')).toHaveCount(0);
    // Explain score opens the explanation in a dialog over the page; Close and Escape close it (11.12).
    await head.page.getByTestId('explain').click();
    await expect(head.page.getByTestId('explain-dialog').getByTestId('explanation')).toBeVisible();
    await expect(head.page.locator('.score-row').getByTestId('explanation')).toHaveCount(0);
    await head.page.getByTestId('explain-close').click();
    await expect(head.page.getByTestId('explain-dialog')).toHaveCount(0);
    await head.page.getByTestId('explain').click();
    await expect(head.page.getByTestId('explanation')).toBeVisible();
    await head.page.keyboard.press('Escape');
    await expect(head.page.getByTestId('explain-dialog')).toHaveCount(0);

    // The timekeeper stops; the routine is under the limit. No deduction is applied (6.7): Add time
    // deduction, under the timer in the head judge's timer panel, opens the time deduction's
    // dialog, with over or under and the seconds filled from the timer and the amount left to
    // enter. The timekeeper is offered none. On the head judge's screen the limits stand beside
    // the panel's title and the under directly above the button, and what is unsent is not
    // counted in the timer's panel.
    // The timekeeper's screen says neither the limits nor the under: the time alone, coloured.
    await expect(timekeeper.page.getByTestId('timer-state')).toContainText('Stopped at');
    await expect(timekeeper.page.getByTestId('clock')).toHaveClass(/under/);
    await expect(timekeeper.page.getByTestId('time-assessment')).toHaveCount(0);
    await expect(timekeeper.page.getByTestId('time-open')).toHaveCount(0);
    await expect(head.page.getByTestId('timer').locator('[data-testid="time-assessment"]:has(+ [data-testid="time-open"])')).toContainText('Under');
    await expect(head.page.getByTestId('timer').getByTestId('limits')).toHaveCount(0);
    await expect(head.page.getByTestId('timer-unsent')).toHaveCount(0);
    const before = (await head.page.getByTestId('result').textContent()) || '';
    await expect(head.page.getByTestId('time-deduction')).toHaveCount(0);
    await expect(head.page.locator('[data-testid="timer-title"] + [data-testid="limits"]')).toContainText('Limits:');
    await expect(head.page.getByTestId('time-open')).toHaveText('Add time deduction');
    // The timer's buttons stand at the two sides of the time, Reset at the left and Stop (still
    // Stop, now that it is stopped) at the right, each as tall as the time, the under and Add
    // time deduction together and as wide as the other (11.12).
    const clockBox = (await head.page.getByTestId('timer').getByTestId('clock').boundingBox())!;
    const openBox = (await head.page.getByTestId('time-open').boundingBox())!;
    const stopBox = (await head.page.getByTestId('stop-' + weiEntry).boundingBox())!;
    const resetBox = (await head.page.getByTestId('reset-' + weiEntry).boundingBox())!;
    await expect(head.page.getByTestId('stop-' + weiEntry)).toHaveText('Stop');
    await expect(head.page.getByTestId('reset-' + weiEntry)).toHaveText('Reset');
    await expect(head.page.getByTestId('restart-' + weiEntry)).toHaveCount(0);
    expect(stopBox.x).toBeGreaterThanOrEqual(Math.max(clockBox.x + clockBox.width, openBox.x + openBox.width));
    expect(resetBox.x + resetBox.width).toBeLessThanOrEqual(Math.min(clockBox.x, openBox.x));
    for (const box of [stopBox, resetBox]) {
      expect(Math.abs(box.y - clockBox.y)).toBeLessThan(1);
      expect(Math.abs(box.y + box.height - (openBox.y + openBox.height))).toBeLessThan(1);
    }
    expect(Math.abs(stopBox.width - resetBox.width)).toBeLessThan(1);
    // The three panels are as wide as each other where the row has room for them (11.12), and
    // Add time deduction is on one line.
    const panelWidths = await head.page.locator('.score-row .score-panel').evaluateAll((els) => els.map((el) => el.getBoundingClientRect().width));
    expect(panelWidths).toHaveLength(3);
    expect(Math.max(...panelWidths) - Math.min(...panelWidths)).toBeLessThan(1);
    expect(openBox.height).toBeLessThan(40);
    await head.page.getByTestId('time-open').click();
    await expect(head.page.getByTestId('time-deduction')).toBeVisible();
    await expect(head.page.getByTestId('time-which')).toHaveValue('under');
    // The seconds are the clock's distance from the limit, and the line under the timer says the same.
    const [minutes, rest] = (await head.page.getByTestId('timer').getByTestId('clock').textContent())!.split(':');
    const underBy = String(Math.round((80 - Number(minutes) * 60 - Number(rest)) * 10) / 10);
    await expect(head.page.getByTestId('time-seconds')).toHaveValue(underBy);
    await expect(head.page.getByTestId('timer').getByTestId('time-assessment')).toHaveText(`Under by ${underBy}s`);
    await expect(head.page.getByTestId('time-amount')).toHaveValue('');
    await expect(head.page.getByTestId('time-add')).toBeDisabled();
    await expect(head.page.getByTestId('result')).toHaveText(before);
    // The form that adds any other adjustment is closed until asked for (11.3).
    await expect(head.page.getByTestId('adjust-form')).toHaveCount(0);
    // Cancel closes the dialog with nothing added; adding closes it too.
    await head.page.getByTestId('time-amount').fill('0.20');
    await head.page.getByTestId('time-cancel').click();
    await expect(head.page.getByTestId('time-deduction')).toHaveCount(0);
    await expect(head.page.getByTestId('adjustment')).toHaveCount(0);
    await head.page.getByTestId('time-open').click();
    await expect(head.page.getByTestId('time-amount')).toHaveValue('');
    await expect(head.page.getByTestId('time-which')).toHaveValue('under');
    // The amount is taken without the 0 before its point, and stated in full.
    await head.page.getByTestId('time-amount').fill('.');
    await expect(head.page.getByTestId('time-add')).toBeDisabled();
    await head.page.getByTestId('time-amount').fill('.2');
    await expect(head.page.getByTestId('time-add')).toBeEnabled();
    await head.page.getByTestId('time-add').click();
    await expect(head.page.getByTestId('time-deduction')).toHaveCount(0);
    // The deduction stands as a badge in the button's place, stating it, and is not a row among
    // the adjustments; the panels stay as wide as each other. The badge's x removes the
    // deduction: the result is what it was and the button is back. Added again, it stays.
    const timeBadge = head.page.getByTestId('timer').locator('[data-testid="time-assessment"] + [data-testid="time-deduction-badge"]');
    await expect(timeBadge).toHaveText(/^0\.2\s·\sunder\s[\d.]+\ss×$/);
    // The badge is as tall as the button it stands for, so nothing moves when it comes or goes.
    expect(Math.abs((await timeBadge.boundingBox())!.height - openBox.height)).toBeLessThan(1);
    await expect(head.page.getByTestId('time-open')).toHaveCount(0);
    await expect(head.page.getByTestId('adjustment')).toHaveCount(0);
    await expect(head.page.getByTestId('result')).not.toHaveText(before);
    const withBadge = await head.page.locator('.score-row .score-panel').evaluateAll((els) => els.map((el) => el.getBoundingClientRect().width));
    expect(Math.max(...withBadge) - Math.min(...withBadge)).toBeLessThan(1);
    await timeBadge.getByTestId('time-deduction-remove').click();
    await expect(timeBadge).toHaveCount(0);
    await expect(head.page.getByTestId('time-open')).toBeVisible();
    await expect(head.page.getByTestId('result')).toHaveText(before);
    await head.page.getByTestId('time-open').click();
    await head.page.getByTestId('time-amount').fill('0.20');
    await head.page.getByTestId('time-add').click();
    await expect(timeBadge).toBeVisible();
    await expect(head.page.getByTestId('adjustment')).toHaveCount(0);
    await expect(head.page.getByTestId('result')).not.toHaveText(before);

    // ---- publish: one confirmation with competitor and result (11.5) ----
    // Its problems stay current while it is open (11.2): a mark made and left without a code is
    // listed, and leaves the list as its judge codes it, before Done (8.5). One judge's code is
    // matched by no other, so the result does not change.
    await head.page.getByTestId('reopen-A1').click();
    await a0.page.getByTestId('mark').click();
    await expect(graph.getByTestId('input-A1')).toHaveAttribute('data-submitted', 'false');
    await head.page.getByTestId('publish').click();
    await expect(head.page.getByTestId('publish-problems')).toContainText(/A1.*has not given Done; 1 mark\(s\) without a code/);
    await a0.page.getByTestId('mark-code').nth(4).fill('02');
    await expect(head.page.getByTestId('publish-problems')).toHaveCount(0);
    await a0.page.getByTestId('done').click();
    await expect(head.page.getByTestId('publish-competitor')).toHaveText('Wei Zhang');
    const published = (await head.page.getByTestId('publish-result').textContent())!;
    await expect(head.page.getByTestId('publish-problems')).toHaveCount(0);
    await head.page.getByTestId('publish-confirm').click();
    await expect(head.page.locator('.order .row.current')).toHaveAttribute('data-state', 'published');
    // Judges see their own input against the panel result (7.8).
    await expect(byPanel.B[0].page.getByTestId('comparison-own')).toHaveText('2.50');
    await expect(byPanel.B[0].page.getByTestId('comparison-panel')).toBeVisible();
    await expect(display.page.getByTestId('result-value')).toHaveText(published);
    // The ring is about to advance by itself to the next competitor of the same event: the line
    // under the event order's Previous and Next counts down to it, and names a competitor, not an event (5.12).
    await expect(head.page.getByTestId('advance')).toHaveAttribute('data-shown', 'true');
    await expect(head.page.getByTestId('advance')).toHaveText(/^Next competitor in \d+ seconds\.$/);
    // The whole sentence is on its one line, not cut short.
    expect(await head.page.getByTestId('advance').evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true);
    // Components read "A: 4.9", and the deductions that counted are listed below them (14.3).
    await expect(display.page.getByTestId('result')).toContainText('A: ');
    await expect(display.page.getByTestId('result-deductions')).toBeVisible();
    await expect(display.page.getByTestId('result-deductions')).not.toContainText('0.1');
    // The rank shows unless the organizer turns it off, at the foot of the screen, below everything
    // listed under the result; the B panel's scores are listed under its name (14.3, 14.10).
    await expect(display.page.getByTestId('result-rank')).toHaveText('Rank 1');
    const rankTop = (await display.page.getByTestId('result-rank').boundingBox())!.y;
    const resultBox = (await display.page.getByTestId('result').boundingBox())!;
    expect(rankTop).toBeGreaterThanOrEqual(resultBox.y + resultBox.height);
    await expect(display.page.getByTestId('result-scores')).toHaveAttribute('data-panel', 'B');
    await expect(display.page.getByTestId('result-scores')).toContainText('B:');
    await expect(display.page.getByTestId('result-scores').locator('.result-score')).not.toHaveCount(0);
    // All of it is on the screen (14.8).
    expect(await display.page.evaluate(() => document.documentElement.scrollHeight <= window.innerHeight)).toBe(true);
    // The head judge's adjustments stand apart from the judges' deductions: here the time deduction added above.
    await expect(display.page.getByTestId('result-adjustments')).toContainText('Time: under by');
    // The display returns to the floor once the result time has run (14.3).
    await expect(display.page.getByTestId('floor-' + weiEntry)).toBeVisible({ timeout: resultSlack });

    // ---- second routine: a tablet replaced mid-routine by a standby device (4.9, 4.10) ----
    // The run of show jumps to the current competitor when its row is out of the list's view: on a
    // screen too short for the list, scrolled to its end, calling the next entry brings its row back.
    await head.page.setViewportSize({ width: laptop.width, height: 220 });
    const order = head.page.getByTestId('order');
    await order.evaluate((box) => { box.scrollTop = box.scrollHeight; });
    expect(await order.evaluate((box) => box.scrollTop)).toBeGreaterThan(40);
    // A new competitor on the floor starts at the top of the page (20.11).
    await head.page.evaluate(() => window.scrollTo(0, 60));
    expect(await head.page.evaluate(() => window.scrollY)).toBeGreaterThan(0);
    await head.page.getByTestId('next').click();
    await expect(head.page.getByTestId('hdr-competitor')).toHaveText('Li Na');
    await expect.poll(() => head.page.evaluate(() => window.scrollY)).toBe(0);
    await expect.poll(() => order.evaluate((box) => {
      const row = box.querySelector('.row.current');
      if (!row) return false;
      const view = box.getBoundingClientRect(), at = row.getBoundingClientRect();
      return at.top >= view.top - 1 && at.bottom <= view.bottom + 1;
    })).toBe(true);
    await head.page.setViewportSize(laptop);
    const liEntry = (await head.page.locator('[data-testid^="hj-routine-"]').first().getAttribute('data-testid'))!.replace('hj-routine-', '');
    await timekeeper.page.getByTestId('start').click();
    const b1 = byPanel.B[0];
    const b1Label = await b1.page.getByTestId('hdr-seat').textContent();
    await enterScore(b1.page, '2.65');
    await expect(b1.page.getByTestId('submitted-value')).toHaveText('2.65');

    const standby = await device(browser, 'standby', tablet, `${server.url}/?ring=${ring.id}`);
    devices.push(standby);
    await standby.page.getByTestId('standby').click();
    await expect(standby.page.getByTestId('standby-note')).toBeVisible();
    // The backup device takes the held seat after one confirmation (4.9).
    await standby.page.goto(joinURL(b1Label!));
    await standby.page.getByTestId('takeover').getByTestId('confirm-yes').click();
    await expect(standby.page.getByTestId('shell')).toBeVisible();
    await expect(standby.page.getByTestId('hdr-seat')).toHaveText(b1Label!);
    await expect(standby.page.getByTestId('submitted-value')).toHaveText('2.65');
    await expect(b1.page.getByTestId('replaced')).toBeVisible();
    byPanel.B[0] = standby;

    // ---- the server restarts mid-routine (17.2, 17.3): everything comes back ----
    await server.restart();
    for (const d of devices) {
      if (d === b1) continue;
      await expect(d.page.getByTestId('connection')).toHaveAttribute('data-state', 'connected', { timeout: 30_000 });
    }
    await expect(head.page.getByTestId('hdr-competitor')).toHaveText('Li Na');
    await expect(standby.page.getByTestId('submitted-value')).toHaveText('2.65');
    await expect(timekeeper.page.getByTestId('timer-state')).toContainText('Running');
    await timekeeper.page.getByTestId('stop-' + liEntry).click();
    for (const j of byPanel.A) {
      await j.page.getByTestId('mark').click();
      await j.page.getByTestId('mark-code').first().fill('01');
      await j.page.getByTestId('done').click();
    }
    for (let i = 1; i < byPanel.B.length; i++) await enterScore(byPanel.B[i].page, bScores[i]);
    for (const j of byPanel.C) {
      await confirmRest(j.page);
      await j.page.getByTestId('checklist-submit').click();
    }
    await expect(head.page.getByTestId('waiting')).toHaveCount(0);

    // The head judge sees the declared difficulty and cannot change it (the
    // organizer corrects it); a panel is reopened, not cleared.
    await expect(head.page.getByTestId('check-matrix-C').getByTestId('declaration')).toBeVisible();
    await expect(head.page.getByTestId('edit-declaration')).toHaveCount(0);
    await expect(head.page.locator('[data-testid^="clear-"]')).toHaveCount(0);
    await expect(head.page.getByTestId('reopen-panel-C')).toBeVisible();
    // A position has one button (11.9): Reopen while it holds a score, Enter on behalf once it is
    // reopened, and Reopen again when the score is in. The score is marked as the head judge's entry.
    const b2 = await byPanel.B[1].page.getByTestId('hdr-position').textContent();
    // A score panel's positions are panels of their own in a row, not rows of the table.
    await expect(head.page.getByTestId('seat-panels-B').locator('[data-testid^="input-B"]')).toHaveCount(byPanel.B.length);
    await expect(head.page.locator('.inputs > table [data-testid^="input-B"]')).toHaveCount(0);
    await expect(head.page.getByTestId('behalf-' + b2)).toHaveCount(0);
    await expect(head.page.getByTestId('reopen-' + b2)).toHaveText('Reopen');
    await head.page.getByTestId('reopen-' + b2).click();
    await expect(head.page.getByTestId('reopen-' + b2)).toHaveCount(0);
    await expect(head.page.getByTestId('input-' + b2)).toContainText('reopened');
    await head.page.getByTestId('behalf-' + b2).click();
    // The dialog has a cross at its top right and no Cancel; a click outside it closes it too (20.4).
    await expect(head.page.getByTestId('behalf-dialog').getByRole('button', { name: 'Cancel' })).toHaveCount(0);
    await head.page.getByTestId('behalf-cancel').click();
    await expect(head.page.getByTestId('behalf-dialog')).toHaveCount(0);
    await head.page.getByTestId('behalf-' + b2).click();
    await head.page.getByTestId('behalf-dialog').click({ position: { x: 5, y: 5 } });
    await expect(head.page.getByTestId('behalf-dialog')).toHaveCount(0);
    await head.page.getByTestId('behalf-' + b2).click();
    await enterScore(head.page.getByTestId('behalf-dialog'), '2.75');
    await expect(head.page.getByTestId('input-' + b2)).toContainText('From head judge');    await expect(head.page.getByTestId('behalf-' + b2)).toHaveCount(0);
    await expect(head.page.getByTestId('reopen-' + b2)).toBeVisible();
    await expect(byPanel.B[1].page.getByTestId('submitted-value')).toHaveText('2.75');
    // The head judge may add an own score (11.11), changed like any other: after a reopen.
    await head.page.getByTestId('own-score').click();
    await enterScore(head.page.getByTestId('behalf-dialog'), '2.70');
    await expect(head.page.getByTestId('head-row')).toContainText('2.70');
    await expect(head.page.getByTestId('own-score')).toHaveCount(0);
    await expect(head.page.getByTestId('reopen-head')).toBeVisible();
    // Adjustments: amount and reason, removable before publishing (11.3). The form opens on request.
    await expect(head.page.getByTestId('adjust-form')).toHaveCount(0);
    await head.page.getByTestId('adjust-open').click();
    await head.page.getByTestId('adjust-amount').fill('0.10');
    await expect(head.page.getByTestId('adjust-typed')).toBeVisible();
    await head.page.getByTestId('adjust-reason').fill('late start');
    await head.page.getByTestId('adjust-add').click();
    await expect(head.page.getByTestId('adjustment')).toHaveCount(1);
    await expect(head.page.getByTestId('adjustment')).toContainText('late start');
    await head.page.getByTestId('adjustment-remove').click();
    await expect(head.page.getByTestId('adjustment')).toHaveCount(0);
    // A deduction code typed as the reason, in either case, fills its value and is added by code.
    const componentsBefore = (await head.page.getByTestId('components').textContent()) || '';
    await head.page.getByTestId('adjust-reason').fill('70a');
    await expect(head.page.getByTestId('adjust-amount')).toHaveValue('0.05');
    await expect(head.page.getByTestId('adjust-code')).toContainText('70A');
    await expect(head.page.getByTestId('adjust-code')).toHaveAttribute('data-by-code', 'true');
    await head.page.getByTestId('adjust-add').click();
    await expect(head.page.getByTestId('adjust-reason')).toHaveValue('');
    // A code of the A panel's table counts as a deduction of the A score (11.3): the component
    // changes, and the panel names it as the head judge's.
    await expect(head.page.getByTestId('components')).not.toHaveText(componentsBefore);
    await expect(head.page.getByTestId('mark-graph-A').getByTestId('mark-head-judge')).toHaveAttribute('data-codes', '70A');
    // It is a badge on the panel's graph and not a row among the adjustments (11.14); the badge's
    // tooltip gives its code, value and short description.
    await expect(head.page.getByTestId('adjustment')).toHaveCount(0);
    await expect(head.page.getByTestId('head-deduction')).toHaveAttribute('title', '70A · 0.05 · Torso sways');
    await head.page.getByTestId('head-deduction-remove').click();
    await expect(head.page.getByTestId('components')).toHaveText(componentsBefore);
    await expect(head.page.getByTestId('mark-head-judge')).toHaveCount(0);
    // Add deduction, above the time graph, takes a code alone and adds it the same way (11.3).
    const deduct = head.page.getByTestId('mark-graph-A').getByTestId('add-deduction');
    // It stands under the panel's title, above the list of matched deductions (11.14).
    await expect(head.page.locator('[data-testid="mark-graph-A"] .panel-head + [data-testid="add-deduction"] + [data-testid="mark-readout"]')).toHaveCount(1);
    await deduct.getByTestId('deduct-code').fill('nothing');
    await expect(deduct.getByTestId('deduct-hint')).toHaveAttribute('data-found', 'false');
    await expect(deduct.getByTestId('deduct-add')).toBeDisabled();
    await deduct.getByTestId('deduct-code').fill('70a');
    await expect(deduct.getByTestId('deduct-hint')).toContainText('70A');
    await expect(deduct.getByTestId('deduct-typed')).toBeVisible();
    await deduct.getByTestId('deduct-code').press('Enter');
    await expect(head.page.getByTestId('head-deduction')).toHaveAttribute('title', '70A · 0.05 · Torso sways');
    await expect(deduct.getByTestId('deduct-code')).toHaveValue('');
    await expect(head.page.getByTestId('components')).not.toHaveText(componentsBefore);
    // Each of the head judge's deductions is a badge of its own; its x deletes that deduction
    // alone (11.3). None of them is listed among the adjustments.
    await deduct.getByTestId('deduct-code').fill('70b');
    await deduct.getByTestId('deduct-code').press('Enter');
    const badges = head.page.getByTestId('mark-graph-A').getByTestId('head-deduction');
    // The head judge's deductions stand above the matched ones, under the input that adds them.
    await expect(head.page.locator('[data-testid="mark-graph-A"] [data-testid="add-deduction"] + [data-testid="mark-head-judge"] + [data-testid="mark-readout"]')).toHaveCount(1);
    await expect(badges).toHaveText(['70A×', '70B×']);
    await expect(head.page.getByTestId('adjustment')).toHaveCount(0);
    await badges.nth(1).getByTestId('head-deduction-remove').click();
    await expect(badges).toHaveText(['70A×']);
    await badges.getByTestId('head-deduction-remove').click();
    await expect(head.page.getByTestId('mark-head-judge')).toHaveCount(0);
    await expect(head.page.getByTestId('adjustment')).toHaveCount(0);
    await expect(head.page.getByTestId('components')).toHaveText(componentsBefore);
    // A judge leaves the seat from the top bar and the join screen follows, on
    // the ring just left. The language is chosen there, per device, and the
    // header follows it once seated (20.5).
    const a3 = byPanel.A[2].page;
    const a3Seat = seatOf((await a3.getByTestId('hdr-seat').textContent())!).id;
    await a3.getByTestId('leave').click();
    await a3.getByTestId('leave-confirm').getByTestId('confirm-yes').click();
    await expect(a3.getByTestId('join')).toBeVisible();
    await expect(a3.getByTestId('released')).toHaveCount(0);
    await a3.getByTestId('language').selectOption('zh');
    // The product's name is the same in every language (20.5).
    await expect(a3.getByTestId('home-brand')).toHaveText('Ten Point Zero');
    await a3.getByTestId('seat-' + a3Seat).click();
    await expect(a3.getByTestId('shell')).toContainText('赛场');
    // The seat's own name is text like any other, and reads in the device's language.
    await expect(a3.getByTestId('hdr-seat')).toHaveText(/^裁判 \d+$/);
    await a3.getByTestId('leave').click();
    await a3.getByTestId('leave-confirm').getByTestId('confirm-yes').click();
    await a3.getByTestId('language').selectOption('en');
    await a3.getByTestId('seat-' + a3Seat).click();
    await expect(a3.getByTestId('shell')).toContainText('Ring');
    // The seat's inputs stayed with the seat.
    await expect(head.page.getByTestId('waiting')).toHaveCount(0);
    // Publish is also above Explain score, in the result's row, and opens the same confirmation (11.12).
    const explainSide = head.page.locator('.explain-side');
    await expect(explainSide.locator('button')).toHaveText(['Publish', 'Explain score']);
    await head.page.getByTestId('publish-top').click();
    await expect(head.page.getByTestId('publish-competitor')).toHaveText('Li Na');
    await head.page.getByTestId('publish-confirm').click();
    await expect(head.page.locator('.order .row.current')).toHaveAttribute('data-state', 'published');
    // Once published, Reopen stands where Publish did.
    await expect(head.page.getByTestId('publish-top')).toHaveCount(0);
    await expect(head.page.locator('.explain-side button')).toHaveText(['Reopen', 'Explain score']);

    // ---- the event boundary: a USWU layout; positions change with no action on the device (4.4, 5.7) ----
    // The next event is not named apart: Next calls its first entry, and the order below lists it.
    await expect(head.page.getByTestId('next-event')).toHaveCount(0);
    await expect(head.page.locator('aside .nav + .order-advance + .order-hide').getByTestId('hide-completed')).toBeVisible();
    // The ring is about to advance into the next event by itself: the event order says so under
    // Previous and Next, counting down (5.12). Once the head judge has moved the line is hidden, and keeps
    // its place so that nothing below it shifts.
    const advance = head.page.locator('aside .nav + [data-testid="advance"]');
    await expect(advance).toHaveAttribute('data-shown', 'true');
    await expect(advance).toBeVisible();
    await expect(advance).toHaveText(/^Next event in \d+ seconds\.$/);
    const counted = Number((await advance.textContent())!.replace(/\D/g, ''));
    expect(counted).toBeGreaterThan(800);
    expect(counted).toBeLessThanOrEqual(900);
    await expect.poll(async () => Number((await advance.textContent())!.replace(/\D/g, ''))).toBeLessThan(counted);
    const advanceBox = (await advance.boundingBox())!;
    // The whole sentence is on its one line, not cut short.
    expect(await advance.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true);
    // Measured on the page, not in the window: the page returns to its top with the next competitor (20.11).
    const pageY = async () => (await head.page.getByTestId('hide-completed').boundingBox())!.y + await head.page.evaluate(() => window.scrollY);
    const nextY = await pageY();
    await head.page.getByTestId('next').click();
    await expect(head.page.getByTestId('hdr-competitor')).toHaveText('Kim Lee');
    await expect(advance).toHaveAttribute('data-shown', 'false');
    await expect(advance).toBeHidden();
    expect((await advance.boundingBox())!.height).toBe(advanceBox.height);
    expect(await pageY()).toBe(nextY);
    await expect(head.page.getByTestId('notices')).toContainText('Panel positions changed');
    // The judges' screens are checked here, straight after the change: the notice of it stays for ten
    // seconds (20.8), and the timers below take about as long on a slow machine.
    const scoreJudges: Device[] = [];
    for (const j of judges) {
      if (j === b1) continue;
      await expect(j.page.getByTestId('hdr-event')).toHaveText('Beginner Changquan');
      const pos = await j.page.getByTestId('hdr-position').textContent();
      if (pos && pos.startsWith('score')) {
        scoreJudges.push(j);
        await expect(j.page.getByTestId('score')).toBeVisible();
        await expect(j.page.getByTestId('hint')).toContainText('6.00 to 7.00');
      } else {
        await expect(j.page.getByTestId('standby')).toBeVisible();
      }
    }
    await expect(standby.page.getByTestId('hdr-event')).toHaveText('Beginner Changquan');
    if ((await standby.page.getByTestId('hdr-position').textContent())!.startsWith('score')) scoreJudges.push(standby);
    expect(scoreJudges).toHaveLength(5);
    await expect(scoreJudges[0].page.getByTestId('notice-position-change')).toBeVisible();
    // A notice that only tells of a change goes by itself after ten seconds (20.8).
    await expect(scoreJudges[0].page.getByTestId('notice-position-change')).toHaveCount(0, { timeout: 15_000 });
    // Hide completed events (5.11): the IWUF event, both its routines published, leaves the event
    // order with its competitors; the rows that stay keep their places in the ring's order.
    const orderEvents = head.page.getByTestId('order-event');
    const eventsShown = await orderEvents.count();
    const kimNumber = await head.page.locator('.order .row.current').getByTestId('order-n').textContent();
    await head.page.getByTestId('hide-completed').check();
    await expect(orderEvents).toHaveCount(eventsShown - 1);
    await expect(head.page.getByTestId('order').locator('.row', { hasText: 'Wei Zhang' })).toHaveCount(0);
    await expect(head.page.getByTestId('order-hidden')).toHaveText('1 completed events hidden');
    await expect(head.page.locator('.order .row.current').getByTestId('order-n')).toHaveText(kimNumber!);
    await head.page.getByTestId('hide-completed').uncheck();
    await expect(orderEvents).toHaveCount(eventsShown);
    // The head judge's timer (6.4, 11.12). Reset waits for something to reset. Start becomes Stop
    // and stays Stop: pressed again it takes the time again from the same start, which the
    // timekeeper sees too. Reset alone, after its one confirmation, discards the timing and
    // brings Start back.
    const hjTimer = head.page.getByTestId('timer');
    const hjReset = hjTimer.locator('[data-testid^="reset-"]');
    const hjStop = hjTimer.locator('[data-testid^="stop-"]');
    await expect(hjReset).toBeDisabled();
    await hjTimer.getByTestId('start').click();
    await expect(hjTimer.getByTestId('clock')).toHaveClass(/running/);
    await expect(hjReset).toBeEnabled();
    await hjStop.click();
    await expect(hjTimer.getByTestId('clock')).not.toHaveClass(/running/);
    await expect(hjStop).toHaveText('Stop');
    await expect(hjTimer.getByTestId('start')).toHaveCount(0);
    const firstTime = (await hjTimer.getByTestId('clock').textContent())!;
    await expect(timekeeper.page.getByTestId('timer-state')).toHaveText(new RegExp('Stopped at ' + firstTime.replace('.', '\\.')));
    await head.page.waitForTimeout(700);
    await hjStop.click();
    await expect(hjTimer.getByTestId('clock')).not.toHaveText(firstTime);
    await expect(hjTimer.getByTestId('clock')).not.toHaveClass(/running/);
    const secondTime = (await hjTimer.getByTestId('clock').textContent())!;
    await expect(timekeeper.page.getByTestId('timer-state')).toHaveText(new RegExp('Stopped at ' + secondTime.replace('.', '\\.')));
    await expect(hjTimer.getByTestId('timer-late')).toHaveCount(0);
    await hjReset.click();
    await expect(head.page.getByTestId('reset-confirm')).toContainText('Reset the timer? The recorded ' + secondTime + ' is discarded.');
    await head.page.getByTestId('reset-confirm').getByTestId('confirm-yes').click();
    await expect(hjTimer.getByTestId('start')).toBeVisible();
    await expect(hjTimer.getByTestId('clock')).toHaveText('0:00.0');
    await expect(hjReset).toBeDisabled();
    await expect(timekeeper.page.getByTestId('timer-state')).toContainText('Not started');
    // The timekeeper's buttons do the same: Stop stays and takes the time again, Reset discards.
    const tkTimer = timekeeper.page.getByTestId('timer');
    const tkReset = tkTimer.locator('[data-testid^="reset-"]');
    const tkStop = tkTimer.locator('[data-testid^="stop-"]');
    await expect(tkReset).toBeDisabled();
    await tkTimer.getByTestId('start').click();
    await expect(tkTimer.getByTestId('timer-state')).toContainText('Running');
    await expect(tkReset).toBeEnabled();
    await tkStop.click();
    await expect(tkTimer.getByTestId('timer-state')).toContainText('Stopped at');
    await expect(tkStop).toHaveText('Stop');
    await expect(tkTimer.getByTestId('start')).toHaveCount(0);
    const tkFirst = (await tkTimer.getByTestId('clock').textContent())!;
    await timekeeper.page.waitForTimeout(700);
    await tkStop.click();
    await expect(tkTimer.getByTestId('clock')).not.toHaveText(tkFirst);
    const tkSecond = (await tkTimer.getByTestId('clock').textContent())!;
    await expect(hjTimer.getByTestId('clock')).toHaveText(tkSecond);
    await expect(tkTimer.getByTestId('timer-late')).toHaveCount(0);
    // The line names whoever stopped it, by seat (6.1): the head judge takes the time again, and
    // the timekeeper's screen names the head judge in place of the timekeeper.
    await expect(tkTimer.getByTestId('timer-state')).toHaveText('Stopped at ' + tkSecond + ' · by Timekeeper');
    await head.page.waitForTimeout(300);
    await hjStop.click();
    await expect(tkTimer.getByTestId('clock')).not.toHaveText(tkSecond);
    const tkThird = (await tkTimer.getByTestId('clock').textContent())!;
    await expect(tkTimer.getByTestId('timer-state')).toHaveText('Stopped at ' + tkThird + ' · by Head judge');
    await tkReset.click();
    await expect(timekeeper.page.getByTestId('reset-confirm')).toContainText('Reset the timer? The recorded ' + tkThird + ' is discarded.');
    await timekeeper.page.getByTestId('reset-confirm').getByTestId('confirm-yes').click();
    await expect(tkTimer.getByTestId('timer-state')).toHaveText('Not started');
    await expect(tkTimer.getByTestId('start')).toBeVisible();
    await expect(hjTimer.getByTestId('start')).toBeVisible();

    // ---- a pair (23): formed by the head judge, scored separately, published together ----
    // Pair is on the run-of-show rows that are valid partners of Kim Lee: the two other
    // unpublished Beginner entries, not Kim Lee's own row and not the published IWUF ones.
    // It shows when its row is pointed at; there is no partner list on the routine.
    await expect(head.page.getByTestId('pairing')).toHaveCount(0);
    await expect(head.page.getByTestId('pair-partner')).toHaveCount(0);
    const partners = head.page.locator('[data-testid^="order-pair-"]');
    await expect(partners).toHaveCount(2);
    const partnerRow = head.page.getByTestId('order').locator('.row', { hasText: 'Sam Park' });
    await expect(partnerRow.locator('.pair')).toBeHidden();
    await partnerRow.hover();
    await expect(partnerRow.locator('.pair')).toBeVisible();
    await partnerRow.locator('.pair').click();
    await expect(head.page.locator('[data-testid^="hj-routine-"]')).toHaveCount(2);
    // The header names both (11.13).
    await expect(head.page.getByTestId('hdr-competitor')).toHaveText(['Kim Lee', 'Sam Park']);
    await expect(partners).toHaveCount(0);
    const entries = await head.page.locator('[data-testid^="hj-routine-"]').evaluateAll((els) => els.map((e) => e.getAttribute('data-testid')!.replace('hj-routine-', '')));
    // In a pair each card names its competitor, which tells the two apart (11.13).
    await expect(head.page.getByTestId('who')).toHaveCount(2);
    for (const j of scoreJudges) {
      await expect(j.page.locator('[data-testid^="routine-"]')).toHaveCount(2);
      await expect(j.page.getByTestId('who')).toHaveCount(2);
      await expect(j.page.locator('[data-floor="front"]')).toHaveCount(1);
      await expect(j.page.locator('[data-floor="back"]')).toHaveCount(1);
    }
    await expect(display.page.locator('[data-testid^="floor-"]')).toHaveCount(2);
    await expect(display.page.getByTestId('floor')).toContainText('Front');
    await timekeeper.page.getByTestId('start').click();
    const pairScores = ['6.50', '6.60', '6.70', '6.80', '6.90'];
    // A hardware keyboard edits one keypad of the two: the one last touched, and
    // once that score is in, the one that is left (7.9, 23.5).
    const typist = scoreJudges[0].page;
    const [typed, untyped] = entries.map((e) => typist.getByTestId('routine-' + e));
    await expect(typist.locator('[data-testid="keypad"][data-keyboard="true"]')).toHaveCount(1);
    await typed.getByTestId('value').click();
    await expect(typed.getByTestId('keypad')).toHaveAttribute('data-keyboard', 'true');
    await expect(untyped.getByTestId('keypad')).toHaveAttribute('data-keyboard', 'false');
    await typist.keyboard.type(pairScores[0]);
    await expect(typed.getByTestId('value')).toHaveText(pairScores[0]);
    await expect(untyped.getByTestId('value')).not.toContainText(/\d/);    await typist.keyboard.press('Enter');
    await expect(typed.getByTestId('submitted-value')).toHaveText(pairScores[0]);
    await expect(untyped.getByTestId('submitted-value')).toHaveCount(0);
    await expect(untyped.getByTestId('keypad')).toHaveAttribute('data-keyboard', 'true');
    await typist.keyboard.type('6.00');
    await typist.keyboard.press('Enter');
    await expect(untyped.getByTestId('submitted-value')).toHaveText('6.00');
    for (const [i, j] of scoreJudges.entries()) {
      if (i === 0) continue;
      for (const [k, entry] of entries.entries()) {
        const scope = j.page.getByTestId('routine-' + entry);
        await enterScore(scope, k === 0 ? pairScores[i] : '6.00');
        await expect(scope.getByTestId('submitted-value')).toBeVisible();
      }
    }
    for (const entry of entries) await timekeeper.page.getByTestId('stop-' + entry).click();
    await head.page.getByTestId('publish-both').first().click();
    await expect(head.page.getByTestId('publish-one')).toHaveCount(2);
    await head.page.getByTestId('publish-confirm').click();
    for (const e of entries) await expect(head.page.getByTestId('order-' + e)).toHaveAttribute('data-state', 'published');
    // Each result of the pair gets its full time on the display, in turn (23.11).
    // The display follows the head judge's page by a moment, and names no entry until then.
    const first = (await when(() => display.page.getByTestId('display').getAttribute('data-showing'), (shown) => !!shown, 'the display to show a result'))!;
    expect(entries).toContain(first);
    await expect(display.page.getByTestId('result')).toBeVisible();
    // The judges' scores are listed, none of them named; of the five, the highest and the lowest are
    // dropped (D1) and struck out (14.3).
    await expect(display.page.getByTestId('result-scores').locator('.result-score')).toHaveCount(5);
    await expect(display.page.getByTestId('result-scores').locator('.result-score[data-dropped="true"]')).toHaveCount(2);
    expect(await display.page.getByTestId('result-scores').locator('.result-score[data-dropped="true"]').first()
      .evaluate((el) => getComputedStyle(el).textDecorationLine)).toBe('line-through');
    await expect(display.page.getByTestId('display')).toHaveAttribute('data-showing', entries.find((e) => e !== first)!, { timeout: resultSlack });
    await expect(display.page.getByTestId('display')).toHaveAttribute('data-showing', '', { timeout: resultSlack });

    // ---- reopen a published routine with a reason and publish again (12.1, 12.4) ----
    await head.page.getByTestId('hj-routine-' + entries[0]).getByTestId('reopen').click();
    await head.page.getByTestId('reopen-reason').fill('score entered for the wrong competitor');
    await head.page.getByTestId('reopen-confirm').getByTestId('confirm-yes').click();
    await expect(head.page.getByTestId('order-' + entries[0])).not.toHaveAttribute('data-state', 'published');
    await head.page.getByTestId('hj-routine-' + entries[0]).getByTestId('publish').click();
    await head.page.getByTestId('publish-confirm').click();
    await expect(head.page.getByTestId('order-' + entries[0])).toHaveAttribute('data-state', 'published');
    await expect(head.page.getByTestId('state')).toHaveCount(0);

    // ---- the organizer's standings list the deduction codes that counted (15.8) ----
    // This location has no account yet, so the organizer's first visit sets it (21.3).
    const org = await device(browser, 'organizer', laptop, `${server.url}/admin`);
    devices.push(org);
    await expect(org.page.getByTestId('first-start')).toBeVisible();
    await signIn(org.page);
    await expect(org.page.getByTestId('organizer')).toBeVisible();
    await org.page.goto(`${server.url}/admin#results`);
    // Wei Zhang's A panel agreed on code 10; the ten-point event has no codes and so no column.
    const weiCodes = org.page.getByTestId('standing-' + weiEntry).getByTestId('deduction-codes');
    await expect(weiCodes.locator('.code').filter({ hasText: /^10$/ })).not.toHaveCount(0);
    await expect(org.page.getByTestId('standings-adv-cq').getByTestId('deduction-codes')).toHaveCount(2);
    await expect(org.page.getByTestId('standings-beg-cq').getByTestId('deduction-codes')).toHaveCount(0);

    // ---- results (15, 24): public page with ranks, the all-around, exports; the venue board (14.7) ----
    const results = await device(browser, 'results', laptop, `${server.url}/results`);
    devices.push(results);
    await expect(results.page.getByTestId('results')).toHaveAttribute('data-available', 'true', { timeout: 15_000 });
    await expect(results.page.getByTestId('results-title')).toHaveText('Scenario Cup');
    const beg = results.page.getByTestId('standings-beg-cq');
    await expect(beg.locator('[data-rank="1"]').getByTestId('value')).toContainText('6.70');
    await expect(beg.locator('[data-rank="2"]').getByTestId('value')).toContainText('6.00');
    await expect(beg.getByTestId('unranked')).toContainText('Ana Souza');
    await expect(results.page.getByTestId('standings-adv-cq').locator('tbody tr[data-rank]')).toHaveCount(2);
    await expect(results.page.getByTestId('standings-adv-cq')).toContainText('Li Na');
    // The all-around groups by experience; two beginners have a score each (24.2).
    await expect(results.page.getByTestId('aa-group-Beginner').locator('tbody tr')).toHaveCount(2);
    await expect(results.page.getByTestId('aa-group-Advanced')).toContainText('Li Na');
    // The public copy carries no on-behalf marks or tie-break diagnostics (25.3),
    // and none of the deduction codes the organizer's standings list (15.8).
    await expect(results.page.getByTestId('on-behalf')).toHaveCount(0);
    await expect(results.page.getByTestId('deduction-codes')).toHaveCount(0);
    const csv = await (await fetch(`${server.url}/api/results.csv`)).text();
    expect(csv).toContain('Li Na');
    expect(csv.split('\n')[0]).toContain('rank');
    // /display lists the rings and the venue board to go to.
    const venue = await device(browser, 'venue', tv, `${server.url}/display`);
    devices.push(venue);
    await expect(venue.page.getByTestId('display-ring-' + ring.id)).toHaveText('Ring 1');
    await expect(venue.page.getByTestId('connection')).toHaveAttribute('data-state', 'connected');
    await venue.page.getByTestId('display-ring-' + ring.id).click();
    await expect(venue.page.getByTestId('display')).toBeVisible({ timeout: 15_000 });
    // The heading names the competition and the ring.
    await expect(venue.page.getByTestId('disp-competition')).toHaveText('Scenario Cup');
    await expect(venue.page.getByTestId('disp-ring')).toHaveText('Ring 1');
    await venue.page.goto(`${server.url}/display`);
    await venue.page.getByTestId('display-ring-venue').click();
    await expect(venue.page.getByTestId('venue')).toBeVisible({ timeout: 15_000 });
    await expect(venue.page.getByTestId('venue-ring-ring-1')).toContainText('Ring 1');
    await expect(venue.page.getByTestId('venue-ring-ring-1')).not.toContainText('published');

    // The store replays cleanly after all of it (design §2.1).
    await server.stop();
    server.run('verify', server.location);
  } finally {
    for (const d of devices) await d.context.close().catch(() => undefined);
    await server.dispose();
  }
});
