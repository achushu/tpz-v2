// The first end-to-end scenario (task 35): one ring with ten seated judges,
// a timekeeper, a head judge and a display; an IWUF event followed by a
// USWU event with a pair; a judge's tablet replaced mid-routine by a standby
// device; a server restart mid-routine. Every device is its own browser
// context at its own size: tablets for judges and the timekeeper, a laptop
// for the head judge, a TV for the display.
import { test, expect, type Browser, type BrowserContext, type Page } from '@playwright/test';
import { Server, joinInfo, scenario } from './server';

const tablet = { width: 1024, height: 768 };
const laptop = { width: 1366, height: 768 };
const tv = { width: 1920, height: 1080 };

interface Device { name: string; context: BrowserContext; page: Page }

async function device(browser: Browser, name: string, viewport: { width: number; height: number }, url: string): Promise<Device> {
  const context = await browser.newContext({ viewport });
  const page = await context.newPage();
  page.on('pageerror', (e) => console.log(`[${name}] page error: ${e.message}`));
  await page.goto(url);
  return { name, context, page };
}

async function enterScore(scope: Page | ReturnType<Page['locator']>, value: string): Promise<void> {
  for (const ch of value) {
    await scope.locator(`[data-key="${ch === '.' ? '.' : ch}"]`).first().click();
  }
  await scope.getByTestId('submit').first().click();
}

test('one ring: IWUF then USWU with a pair, a replaced tablet and a server restart', async ({ browser }) => {
  test.setTimeout(600_000);
  const server = new Server(18090);
  server.setup(scenario('scenario.yaml'), [{ key: 'ring-1', judges: 10, timekeeper: true }], {
    display_result_seconds: 4, auto_advance: false,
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

    // The join screen names each judge seat's panel position for the ring's first event (4.7).
    const chooser = await device(browser, 'chooser', tablet, `${server.url}/?ring=${ring.id}`);
    await expect(chooser.page.getByTestId('seat-position-' + seatOf('Judge 1').id)).toHaveText(/^[ABC]\d+$/);
    await expect(chooser.page.getByTestId('seat-' + seatOf('Head judge').id).locator('.seat-position')).toHaveCount(0);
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
    await timekeeper.page.getByTestId('start').click();
    await expect(timekeeper.page.getByTestId('timer-state')).toContainText('Running');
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
    await expect(graph.getByTestId('mark-origin')).toHaveText("Time from the timer's start");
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
      await expect(j.page.getByTestId('done')).toBeEnabled();
      await expect(j.page.getByTestId('done')).toHaveText('Submit');
      await j.page.getByTestId('done').click();
      await expect(j.page.getByTestId('done')).toHaveText('Done');
    }
    // A later change makes the seat not submitted until Done is given again (8.8). The space bar
    // marks (8.1, one key), here with the focus on the button just pressed, which it does not press.
    const a0 = byPanel.A[0];
    await head.page.waitForTimeout(500);
    await a0.page.keyboard.press('Space');
    await expect(a0.page.getByTestId('mark-row')).toHaveCount(3);
    await expect(a0.page.getByTestId('done-again')).toBeVisible();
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

    // Panel B has no score yet: no result, and B reads 0 among the components (11.12).
    await expect(head.page.getByTestId('result')).toHaveText('--');
    // The timer's and the result's panels are titled (11.12).
    await expect(head.page.getByTestId('timer-title')).toHaveText('Timer');
    await expect(head.page.getByTestId('result-title')).toHaveText('Result');
    await expect(head.page.getByTestId('components').locator('[data-missing]')).toHaveText(['B: 0']);

    // B judges: a score each, with the keypad; received only when the server accepts (7.3).
    const bScores = ['2.50', '2.60', '2.70', '2.80'];
    for (let i = 0; i < byPanel.B.length; i++) {
      const j = byPanel.B[i];
      await enterScore(j.page, bScores[i]);
      await expect(j.page.getByTestId('status')).toHaveAttribute('data-status', 'received');
      await expect(j.page.getByTestId('submitted-value')).toHaveText(bScores[i]);
      await expect(j.page.getByTestId('score-locked').locator('.status')).toHaveText('Submitted');
    }
    // C judges: confirm, fail one, leave the rest untouched; the summary says how they counted (9.3, D6).
    // The head judge's matrix of the panel (11.15): a column an element, a row a position, standing in
    // for the panel's rows of the inputs; a position that has not submitted has empty cells.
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
      // The head judge sees each mark as it is made (11.15), before the judge
      // submits: the row still waits, and an element not set yet is empty.
      await expect(row.getByTestId('matrix-cell-0')).toHaveText('✓');
      await expect(row.getByTestId('matrix-cell-5')).toHaveText(i < 2 ? '✗' : '');
      await expect(row.getByTestId('matrix-cell-1')).toHaveAttribute('data-outcome', 'none');
      await expect(row).toHaveAttribute('data-live', 'true');
      await expect(row).toHaveAttribute('data-submitted', 'false');
      await expect(row.getByTestId('waiting')).toBeVisible();
      if (i === 0) {
        // A second touch takes a mark off again, for the head judge too; and
        // the checklist in progress stays with the seat through a reload (4.9).
        await j.page.getByTestId('element-2').getByTestId('fail').click();
        await expect(row.getByTestId('matrix-cell-2')).toHaveText('✗');
        await j.page.getByTestId('element-2').getByTestId('fail').click();
        await expect(row.getByTestId('matrix-cell-2')).toHaveText('');
        await j.page.reload();
        await expect(j.page.getByTestId('element-0')).toHaveAttribute('data-outcome', 'confirmed');
        await expect(j.page.getByTestId('element-5')).toHaveAttribute('data-outcome', 'failed');
        await expect(j.page.getByTestId('element-2')).toHaveAttribute('data-outcome', '');
      }
      await j.page.getByTestId('checklist-submit').click();
      await expect(j.page.getByTestId('checklist-submitted')).toHaveText(/^Submitted: .*untouched counted as confirmed$/);
      // The judge's row of the matrix: a check mark for confirmed, and the same for untouched (D6), a cross for failed.
      await expect(row).toHaveAttribute('data-submitted', 'true');
      await expect(row).toHaveAttribute('data-live', 'false');
      await expect(row.getByTestId('matrix-cell-0')).toHaveText('✓');
      await expect(row.getByTestId('matrix-cell-0')).toHaveAttribute('data-outcome', 'confirmed');
      await expect(row.getByTestId('matrix-cell-1')).toHaveText('✓');
      await expect(row.getByTestId('matrix-cell-1')).toHaveAttribute('data-outcome', 'confirmed');
      await expect(row.getByTestId('matrix-cell-5')).toHaveText(i < 2 ? '✗' : '✓');
    }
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

    // The timekeeper stops; the routine is under the limit. No deduction is offered or applied (6.7):
    // the head judge adds one as an adjustment, by an amount and a reason.
    await timekeeper.page.getByTestId('stop-' + weiEntry).click();
    await expect(timekeeper.page.getByTestId('time-assessment')).toContainText('Under');
    await expect(head.page.getByTestId('time-offer')).toHaveCount(0);
    const before = (await head.page.getByTestId('result').textContent()) || '';
    await head.page.getByTestId('adjust-amount').fill('0.20');
    await head.page.getByTestId('adjust-reason').fill('under time');
    await head.page.getByTestId('adjust-add').click();
    await expect(head.page.getByTestId('adjustment')).toHaveCount(1);
    await expect(head.page.getByTestId('result')).not.toHaveText(before);

    // ---- publish: one confirmation with competitor and result (11.5) ----
    await head.page.getByTestId('publish').click();
    await expect(head.page.getByTestId('publish-competitor')).toHaveText('Wei Zhang');
    const published = (await head.page.getByTestId('publish-result').textContent())!;
    await expect(head.page.getByTestId('publish-problems')).toHaveCount(0);
    await head.page.getByTestId('publish-confirm').click();
    await expect(head.page.locator('.order .row.current')).toHaveAttribute('data-state', 'published');
    await expect(display.page.getByTestId('result-value')).toHaveText(published);
    // Components read "A: 4.9", and the deductions that counted are listed below them (14.3).
    await expect(display.page.getByTestId('result')).toContainText('A: ');
    await expect(display.page.getByTestId('result-deductions')).toBeVisible();
    await expect(display.page.getByTestId('result-deductions')).not.toContainText('0.1');
    // The head judge's adjustments stand apart from the judges' deductions: here the time deduction added above.
    await expect(display.page.getByTestId('result-adjustments')).toContainText('under time');
    // Judges see their own input against the panel result, then a collapsed indicator (7.8).
    await expect(byPanel.B[0].page.getByTestId('comparison')).toHaveAttribute('data-open', 'true');
    await expect(byPanel.B[0].page.getByTestId('comparison-own')).toHaveText('2.50');
    await expect(byPanel.B[0].page.getByTestId('comparison-panel')).toBeVisible();
    await expect(byPanel.B[0].page.getByTestId('comparison')).toHaveAttribute('data-open', 'false', { timeout: 8000 });
    // The display returns to the floor once the result time has run (14.3).
    await expect(display.page.getByTestId('floor-' + weiEntry)).toBeVisible({ timeout: 10_000 });

    // ---- second routine: a tablet replaced mid-routine by a standby device (4.9, 4.10) ----
    // The run of show jumps to the current competitor when its row is out of the list's view: on a
    // screen too short for the list, scrolled to its end, calling the next entry brings its row back.
    await head.page.setViewportSize({ width: laptop.width, height: 220 });
    const order = head.page.getByTestId('order');
    await order.evaluate((box) => { box.scrollTop = box.scrollHeight; });
    expect(await order.evaluate((box) => box.scrollTop)).toBeGreaterThan(40);
    await head.page.getByTestId('next').click();
    await expect(head.page.getByTestId('hdr-competitor')).toHaveText('Li Na');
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
    for (const j of byPanel.A) {
      await j.page.getByTestId('mark').click();
      await j.page.getByTestId('mark-code').first().fill('01');
      await j.page.getByTestId('done').click();
    }
    for (let i = 1; i < byPanel.B.length; i++) await enterScore(byPanel.B[i].page, bScores[i]);
    for (const j of byPanel.C) await j.page.getByTestId('checklist-submit').click();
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
    await enterScore(head.page.getByTestId('behalf-dialog'), '2.75');
    await expect(head.page.getByTestId('input-' + b2)).toContainText('From head judge');    await expect(head.page.getByTestId('behalf-' + b2)).toHaveCount(0);
    await expect(head.page.getByTestId('reopen-' + b2)).toBeVisible();
    await expect(byPanel.B[1].page.getByTestId('submitted-value')).toHaveText('2.75');
    // The head judge may add an own score (11.11), changed like any other: after a reopen.
    await head.page.getByTestId('own-score').click();
    await enterScore(head.page.getByTestId('behalf-dialog'), '2.70');
    await expect(head.page.getByTestId('head-row')).toContainText('2.70');
    await expect(head.page.getByTestId('own-score')).toHaveCount(0);
    await expect(head.page.getByTestId('reopen-head')).toBeVisible();    // Adjustments: amount and reason, removable before publishing (11.3).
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
    await expect(head.page.getByTestId('adjustment')).toHaveCount(1);
    await expect(head.page.getByTestId('adjustment')).toContainText('70A Torso sways');
    await expect(head.page.getByTestId('adjust-reason')).toHaveValue('');
    // A code of the A panel's table counts as a deduction of the A score (11.3): the component
    // changes, and the panel names it as the head judge's.
    await expect(head.page.getByTestId('components')).not.toHaveText(componentsBefore);
    await expect(head.page.getByTestId('mark-graph-A').getByTestId('mark-head-judge')).toHaveText("Head judge's deductions: 70A");
    await head.page.getByTestId('adjustment-remove').click();
    await expect(head.page.getByTestId('adjustment')).toHaveCount(0);
    await expect(head.page.getByTestId('components')).toHaveText(componentsBefore);
    await expect(head.page.getByTestId('mark-head-judge')).toHaveCount(0);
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
    await a3.getByTestId('seat-' + a3Seat).click();
    await expect(a3.getByTestId('shell')).toContainText('赛场');
    await a3.getByTestId('leave').click();
    await a3.getByTestId('leave-confirm').getByTestId('confirm-yes').click();
    await a3.getByTestId('language').selectOption('en');
    await a3.getByTestId('seat-' + a3Seat).click();
    await expect(a3.getByTestId('shell')).toContainText('Ring');
    // The seat's inputs stayed with the seat.
    await expect(head.page.getByTestId('waiting')).toHaveCount(0);
    await timekeeper.page.getByTestId('stop-' + liEntry).click();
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
    await expect(head.page.getByTestId('next-event')).toContainText('Beginner Changquan');
    await head.page.getByTestId('next').click();
    await expect(head.page.getByTestId('hdr-competitor')).toHaveText('Kim Lee');
    await expect(head.page.getByTestId('notices')).toContainText('Panel positions changed');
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
    const first = (await display.page.getByTestId('display').getAttribute('data-showing'))!;
    expect(entries).toContain(first);
    await expect(display.page.getByTestId('result')).toBeVisible();
    await expect(display.page.getByTestId('display')).toHaveAttribute('data-showing', entries.find((e) => e !== first)!, { timeout: 8000 });
    await expect(display.page.getByTestId('display')).toHaveAttribute('data-showing', '', { timeout: 8000 });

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
    const org = await device(browser, 'organizer', laptop, `${server.url}/organizer`);
    devices.push(org);
    await expect(org.page.getByTestId('first-start')).toBeVisible();
    await org.page.getByTestId('signin-name').fill('organizer');
    await org.page.getByTestId('signin-password').fill('correct horse battery');
    await org.page.getByTestId('signin-submit').click();
    await expect(org.page.getByTestId('organizer')).toBeVisible();
    await org.page.goto(`${server.url}/organizer#results`);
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
