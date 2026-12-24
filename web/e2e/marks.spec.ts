// A judge's marks and checklist after the routine (task 94;
// judge-marks-and-checklist-design.md): a mark's row reads the time into the
// routine, as its circle stands on the time graph (8.10); the first mark
// without a code is brought forward when the timer is stopped, and takes the
// cursor only from a judge who is using a keyboard (8.9); and the checklist
// counts what stands confirmed and failed before it is submitted, once every
// element is marked (9.3).
import { test, expect, type Browser, type BrowserContext, type Page } from '@playwright/test';
import { Server, confirmRest, joinInfo, scenario, when, type JoinInfo } from './server';

const tablet = { width: 1024, height: 768 };
const laptop = { width: 1366, height: 768 };

interface Device { context: BrowserContext; page: Page }

async function device(browser: Browser, name: string, viewport: { width: number; height: number }, url: string): Promise<Device> {
  const context = await browser.newContext({ viewport });
  const page = await context.newPage();
  page.on('pageerror', (e) => console.log(`[${name}] page error: ${e.message}`));
  await page.goto(url);
  return { context, page };
}

const rings = ['ring-1', 'ring-2', 'ring-3', 'ring-4', 'ring-5'].map((key) => ({ key, judges: 4, timekeeper: false })).concat([{ key: 'ring-6', judges: 10, timekeeper: false }]);

/** m:ss.t of an offset in milliseconds, as a mark's row writes it. */
function reading(ms: number, relative: boolean): string {
  const tenths = Math.floor(Math.abs(ms) / 100);
  const m = Math.floor(tenths / 600);
  const s = (tenths - m * 600) / 10;
  return `${ms < 0 ? '−' : relative ? '+' : ''}${m}:${s < 10 ? '0' : ''}${s.toFixed(1)}`;
}

/** The rows' times and offsets, and the offsets of the circles on the graph, in time order. */
async function times(page: Page): Promise<{ rows: { text: string; ms: number }[]; points: number[] }> {
  const rows = await page.getByTestId('mark-row').evaluateAll((els) => els.map((e) => ({
    text: (e.querySelector('[data-testid="mark-time"]')!.textContent || '').trim(), ms: Number(e.getAttribute('data-offset-ms')),
  })));
  const points = await page.getByTestId('mark-point').evaluateAll((els) => els.map((e) => Number(e.getAttribute('data-offset-ms'))).sort((a, b) => a - b));
  return { rows, points };
}

/** What has the cursor: the place of its row among the marks, or -1 when no code box has it. */
const focusedRow = (page: Page) => page.evaluate(() => {
  const a = document.activeElement;
  if (!a || a.getAttribute('data-testid') !== 'mark-code') return -1;
  return Array.from(document.querySelectorAll('[data-testid="mark-row"]')).indexOf(a.closest('[data-testid="mark-row"]')!);
});

async function seats(browser: Browser, server: Server, info: JoinInfo, ringName: string, position: string, shows: string): Promise<{ head: Device; judge: Device; judgeURL: string }> {
  const ring = info.rings.find((r) => r.name === ringName)!;
  const seat = ring.seats.find((s) => s.position === position)!;
  const headSeat = ring.seats.find((s) => s.kind === 'head')!;
  const head = await device(browser, ringName + ' head', laptop, `${server.url}/head?ring=${ring.id}&seat=${headSeat.id}`);
  await expect(head.page.getByTestId('head')).toBeVisible();
  const judgeURL = `${server.url}/?ring=${ring.id}&seat=${seat.id}`;
  const judge = await device(browser, `${ringName} ${position}`, tablet, judgeURL);
  await expect(judge.page.getByTestId(shows)).toBeVisible({ timeout: 15_000 });
  return { head, judge, judgeURL };
}

test('a mark\'s row reads the time into the routine, as the graph places it', async ({ browser }) => {
  test.setTimeout(180_000);
  const server = new Server(18185);
  server.setup(scenario('reference.yaml'), rings);
  await server.start();
  const devices: Device[] = [];
  try {
    const info = await joinInfo(server.url);

    // ---- a timed routine: from the timer's start, to a tenth ----
    const timed = await seats(browser, server, info, 'Ring 2', 'A1', 'marks');
    devices.push(timed.head, timed.judge);
    const p = timed.judge.page;
    await timed.head.page.getByTestId('start').click();
    await expect(p.getByTestId('done')).toHaveText('Submit after the routine');
    await p.waitForTimeout(1200);
    await p.getByTestId('mark').click();
    await p.waitForTimeout(700);
    await p.getByTestId('mark').click();
    await expect(p.getByTestId('mark-row')).toHaveCount(2);
    await expect(p.getByTestId('mark-point')).toHaveCount(2);
    // Once the server has placed both, each row reads what its circle stands at.
    const t1 = await when(() => times(p), (v) => v.rows.length === 2 && v.points.length === 2 && v.rows.every((r, i) => r.ms === v.points[i]), 'the rows to agree with the graph');
    expect(t1.rows[0].ms).toBeGreaterThan(1000);
    expect(t1.rows[1].ms).toBeGreaterThan(t1.rows[0].ms);
    for (const r of t1.rows) {
      expect(r.text).toBe(reading(r.ms, false));
      expect(r.text).toMatch(/^\d+:\d\d\.\d$/);
    }
    // No time of day on the row.
    await expect(p.getByTestId('mark-row').first()).not.toContainText(/\d\d:\d\d:\d\d/);

    // ---- a routine not timed: from the judge's first mark, with a plus; then the timer starts ----
    const untimed = await seats(browser, server, info, 'Ring 1', 'A1', 'marks');
    devices.push(untimed.head, untimed.judge);
    const q = untimed.judge.page;
    await q.getByTestId('mark').click();
    await q.waitForTimeout(900);
    await q.getByTestId('mark').click();
    await expect(q.getByTestId('mark-row')).toHaveCount(2);
    const t2 = await when(() => times(q), (v) => v.rows.length === 2 && v.points.length === 2 && v.rows.every((r, i) => r.ms === v.points[i]), 'the untimed rows to agree with the graph');
    expect(t2.rows[0].text).toBe('+0:00.0');
    expect(t2.rows[1].text).toBe(reading(t2.rows[1].ms, true));
    expect(t2.rows[1].text).toMatch(/^\+0:\d\d\.\d$/);
    // The timer is started after the marks: they stand before the start, and read negative.
    await untimed.head.page.getByTestId('start').click();
    const t3 = await when(() => times(q), (v) => v.rows.length === 2 && v.rows.every((r) => r.ms < 0), 'the rows to read from the timer\'s start');
    for (const r of t3.rows) {
      expect(r.text).toBe(reading(r.ms, false));
      expect(r.text).toMatch(/^−\d+:\d\d\.\d$/);
    }
  } finally {
    for (const d of devices) await d.context.close();
    await server.dispose();
  }
});

test('the first mark without a code is brought forward when the timer is stopped', async ({ browser }) => {
  test.setTimeout(180_000);
  const server = new Server(18188);
  server.setup(scenario('reference.yaml'), rings);
  await server.start();
  const devices: Device[] = [];
  try {
    const info = await joinInfo(server.url);
    const { head, judge, judgeURL } = await seats(browser, server, info, 'Ring 2', 'A1', 'marks');
    devices.push(head, judge);
    const h = head.page;
    const p = judge.page;
    const stop = h.locator('[data-testid^="stop-"]');
    const restart = async () => {
      await h.locator('[data-testid^="reset-"]').click();
      await h.getByTestId('confirm-yes').click();
      await h.getByTestId('start').click();
      await expect(p.getByTestId('done')).toHaveText('Submit after the routine');
      // A Stop within 400 ms of the last one is taken for the same press (timer.tsx).
      await h.waitForTimeout(500);
    };
    const stopped = () => expect(p.getByTestId('done')).not.toHaveText('Submit after the routine');
    const forward = p.locator('[data-testid="mark-row"].next-code');

    // ---- a judge who marks by touch: the row is marked out, and nothing takes the cursor ----
    await h.getByTestId('start').click();
    await expect(p.getByTestId('done')).toHaveText('Submit after the routine');
    await p.getByTestId('mark').click();
    await p.waitForTimeout(500);
    await p.getByTestId('mark').click();
    await expect(p.getByTestId('mark-row')).toHaveCount(2);
    await expect(forward).toHaveCount(0);
    await stop.click();
    await stopped();
    await expect(forward).toHaveCount(1);
    await expect(p.getByTestId('mark-row').first()).toHaveClass(/next-code/);
    expect(await focusedRow(p)).toBe(-1);
    // It is marked out for a moment only.
    await expect(forward).toHaveCount(0, { timeout: 5_000 });

    // ---- a stop taken again moves nothing (6.4) ----
    await stop.click();
    await p.waitForTimeout(800);
    await expect(forward).toHaveCount(0);
    expect(await focusedRow(p)).toBe(-1);

    // ---- the first mark has its code: the second is the one brought forward ----
    await p.getByTestId('mark-code').first().fill('01');
    await expect(p.getByTestId('mark-row').first()).toHaveAttribute('data-coded', 'true');
    await p.getByTestId('mark-graph-A').click({ position: { x: 5, y: 5 } }); // takes the cursor out of the code box
    await restart();
    await stop.click();
    await stopped();
    await expect(p.getByTestId('mark-row').nth(1)).toHaveClass(/next-code/);
    expect(await focusedRow(p)).toBe(-1);

    // ---- a judge who marks with the space bar: the cursor is in the box as well ----
    await restart();
    await p.getByTestId('mark-graph-A').click({ position: { x: 5, y: 5 } }); // takes the cursor out of the code box
    await p.keyboard.press('Space');
    await expect(p.getByTestId('mark-row')).toHaveCount(3);
    expect(await focusedRow(p)).toBe(-1);
    await stop.click();
    await stopped();
    await expect.poll(() => focusedRow(p)).toBe(1);
    await expect(p.getByTestId('mark-row').nth(1)).toHaveClass(/next-code/);

    // ---- the cursor is in a code box already: it stays where the judge put it ----
    await restart();
    await p.getByTestId('mark-code').nth(2).click();
    expect(await focusedRow(p)).toBe(2);
    await stop.click();
    await stopped();
    await p.waitForTimeout(500);
    expect(await focusedRow(p)).toBe(2);
    await expect(forward).toHaveCount(0);

    // ---- a page that opens on a stopped timer moves nothing ----
    await p.goto(judgeURL);
    await expect(p.getByTestId('mark-row')).toHaveCount(3);
    await p.waitForTimeout(800);
    await expect(forward).toHaveCount(0);
    expect(await focusedRow(p)).toBe(-1);

    // ---- every mark has a code: nothing to bring forward ----
    await p.getByTestId('mark-code').nth(1).fill('01');
    await p.getByTestId('mark-code').nth(2).fill('01');
    await expect(p.locator('[data-testid="mark-row"][data-coded="false"]')).toHaveCount(0);
    await p.getByTestId('mark-graph-A').click({ position: { x: 5, y: 5 } }); // takes the cursor out of the code box
    await restart();
    await p.keyboard.press('Space');
    await expect(p.getByTestId('mark-row')).toHaveCount(4);
    await p.getByTestId('mark-code').nth(3).fill('01');
    await expect(p.locator('[data-testid="mark-row"][data-coded="false"]')).toHaveCount(0);
    await p.getByTestId('mark-graph-A').click({ position: { x: 5, y: 5 } }); // takes the cursor out of the code box
    await stop.click();
    await stopped();
    await p.waitForTimeout(500);
    await expect(forward).toHaveCount(0);
    expect(await focusedRow(p)).toBe(-1);
  } finally {
    for (const d of devices) await d.context.close();
    await server.dispose();
  }
});

test('the checklist counts what stands before it is submitted', async ({ browser }) => {
  test.setTimeout(120_000);
  const server = new Server(18191);
  server.setup(scenario('reference.yaml'), rings);
  await server.start();
  const devices: Device[] = [];
  try {
    const info = await joinInfo(server.url);
    const { head, judge } = await seats(browser, server, info, 'Ring 6', 'C1', 'checklist');
    devices.push(head, judge);
    const p = judge.page;
    const line = p.getByTestId('checklist-summary');
    const count = (outcome: string) => p.locator(`[data-testid="checklist"] [data-testid^="element-"][data-outcome="${outcome}"]`).count();
    const elements = await p.locator('[data-testid="checklist"] [data-testid^="element-"][data-outcome]').count();
    expect(elements).toBeGreaterThan(3);

    // Before anything is touched.
    await expect(line).toHaveText('0 confirmed, 0 failed');
    await expect(line.locator('strong')).toHaveCount(0);

    // One confirmed.
    await p.getByTestId('element-0').getByTestId('confirm').click();
    await expect(line).toHaveText('1 confirmed, 0 failed');

    // A technique failed whose connection fails with it (9.2): both are among the failed.
    await p.getByTestId('element-5').getByTestId('fail').click();
    await expect(p.locator('[data-testid="checklist"] [data-forced="true"]')).not.toHaveCount(0);
    const failed = await count('failed');
    expect(failed).toBeGreaterThan(1);
    await expect(line).toHaveText(`1 confirmed, ${failed} failed`);
    await expect(line.locator('strong')).toHaveText(`${failed} failed`);

    // After Submit, which waits for every mark, the submitted line has the same two numbers, and the live line is gone.
    await expect(p.getByTestId('checklist-submit')).toBeDisabled();
    await confirmRest(p);
    const text = `${elements - failed} confirmed, ${failed} failed`;
    await expect(line).toHaveText(text);
    await p.getByTestId('checklist-submit').click();
    await expect(p.getByTestId('checklist-submitted')).toHaveText('Submitted: ' + text);
    await expect(line).toHaveCount(0);
  } finally {
    for (const d of devices) await d.context.close();
    await server.dispose();
  }
});

// Task 103 (8.12): Mark stays in view under the header while the marks are
// scrolled, and flashes once for each mark taken; a row brought into view
// stops under it; Tab goes from one code box to the next; a removed mark is
// removed on the server and put back by Undo with its instant and its code,
// and has no Undo once Done is given.
test('Mark stays in view and shows each mark, and a removed mark is put back', async ({ browser }) => {
  test.setTimeout(180_000);
  const server = new Server(18225);
  server.setup(scenario('reference.yaml'), rings);
  await server.start();
  const devices: Device[] = [];
  try {
    const info = await joinInfo(server.url);
    const { head, judge, judgeURL } = await seats(browser, server, info, 'Ring 2', 'A1', 'marks');
    devices.push(head, judge);
    const h = head.page;
    const p = judge.page;
    const bar = p.getByTestId('mark-bar');
    const agreed = (n: number) => when(() => times(p), (v) => v.rows.length === n && v.points.length === n && v.rows.every((r, i) => r.ms === v.points[i]), `${n} rows to agree with the graph`);
    await h.getByTestId('start').click();
    await expect(p.getByTestId('done')).toHaveText('Submit after the routine');

    // ---- each mark taken shows on the button; a double tap is one mark and one flash ----
    await expect(bar).toHaveAttribute('data-taken', '0');
    await expect(p.getByTestId('mark')).not.toHaveClass(/took-/);
    await p.getByTestId('mark').dblclick();
    await expect(p.getByTestId('mark-row')).toHaveCount(1);
    await expect(bar).toHaveAttribute('data-taken', '1');
    await expect(p.getByTestId('mark')).toHaveClass(/took-a/);
    for (let n = 2; n <= 8; n++) {
      await p.waitForTimeout(400); // past the double-tap debounce (8.1)
      await p.getByTestId('mark').click();
      await expect(p.getByTestId('mark-row')).toHaveCount(n);
    }
    await expect(bar).toHaveAttribute('data-taken', '8');
    await expect(p.getByTestId('mark')).toHaveClass(/took-b/);

    // ---- scrolled to the last mark, Mark is still in view, directly under the header ----
    await p.setViewportSize({ width: 1024, height: 520 });
    const place = () => p.evaluate(() => {
      const rect = (id: string) => document.querySelector(`[data-testid="${id}"]`)!.getBoundingClientRect();
      const header = document.querySelector('.shell > header')!.getBoundingClientRect();
      const row = rect('mark-row');
      return { scrolled: window.scrollY, header: header.bottom, top: rect('mark').top, bottom: rect('mark').bottom, height: window.innerHeight, row: row.top };
    });
    await p.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight));
    const low = await when(place, (v) => v.scrolled > 100, 'the page to be scrolled');
    expect(low.top).toBeGreaterThanOrEqual(low.header - 1);
    expect(low.top).toBeLessThan(low.header + 12);
    expect(low.bottom).toBeLessThan(low.height);
    // The first row has passed under it.
    expect(low.row).toBeLessThan(low.bottom);

    // ---- the row brought forward at the stop comes to rest under Mark, not behind it ----
    await h.locator('[data-testid^="stop-"]').click();
    await expect(p.getByTestId('mark-row').first()).toHaveClass(/next-code/);
    const shown = await when(place, (v) => v.row >= v.bottom, 'the first row to stand under Mark');
    expect(shown.row).toBeLessThan(shown.height);
    await p.setViewportSize(tablet);
    await p.evaluate(() => window.scrollTo(0, 0));

    // ---- Tab goes from one code box to the next, and Enter there removes nothing ----
    await p.getByTestId('mark-code').nth(0).fill('01');
    await p.getByTestId('mark-code').nth(1).fill('10');
    await expect(p.getByTestId('mark-row').nth(1)).toHaveAttribute('data-coded', 'true');
    await p.getByTestId('mark-code').nth(0).click();
    expect(await focusedRow(p)).toBe(0);
    await p.keyboard.press('Tab');
    expect(await focusedRow(p)).toBe(1);
    await p.keyboard.press('Enter');
    await p.waitForTimeout(300);
    await expect(p.getByTestId('mark-row')).toHaveCount(8);
    await expect(p.getByTestId('mark-removed')).toHaveCount(0);

    // ---- a removed mark stays as a row with Undo, in its place, with the time and the code it had ----
    const before = await agreed(8);
    await p.getByTestId('mark-remove').nth(1).click();
    await expect(p.getByTestId('mark-row')).toHaveCount(7);
    await expect(p.getByTestId('mark-point')).toHaveCount(7);
    const removed = p.getByTestId('mark-removed');
    await expect(removed).toHaveCount(1);
    await expect(removed).toHaveAttribute('data-code', '10');
    await expect(removed).toContainText('Removed');
    await expect(p.getByTestId('mark-removed-time')).toHaveText(before.rows[1].text);
    expect(await p.locator('.mark-list > *').evaluateAll((els) => els.slice(0, 3).map((e) => e.getAttribute('data-testid')))).toEqual(['mark-row', 'mark-removed', 'mark-row']);
    await expect(p.getByTestId('done')).toHaveText('Submit (6 without a code)');

    // ---- Undo puts it back where it was; the server has it, as a page loaded again shows ----
    await p.getByTestId('mark-undo').click();
    await expect(removed).toHaveCount(0);
    const after = await agreed(8);
    expect(after.rows[1].ms).toBe(before.rows[1].ms);
    await expect(p.getByTestId('mark-code').nth(1)).toHaveValue('10');
    await p.goto(judgeURL);
    await expect(p.getByTestId('mark-row')).toHaveCount(8);
    await expect(p.getByTestId('mark-code').nth(1)).toHaveValue('10');
    expect((await agreed(8)).rows[1].ms).toBe(before.rows[1].ms);

    // ---- removed again and the page loaded again: the server had removed it, and Undo was this page's ----
    await p.getByTestId('mark-remove').nth(7).click();
    await expect(p.getByTestId('mark-row')).toHaveCount(7);
    await expect(removed).toHaveCount(1);
    await p.goto(judgeURL);
    await expect(p.getByTestId('mark-row')).toHaveCount(7);
    await expect(removed).toHaveCount(0);

    // ---- Done: what is submitted is what stands, and nothing is left to put back ----
    for (let n = 7; n > 2; n--) {
      await p.getByTestId('mark-remove').nth(n - 1).click();
      await expect(p.getByTestId('mark-row')).toHaveCount(n - 1);
    }
    await expect(removed).toHaveCount(5);
    await expect(p.getByTestId('done')).toHaveText('Submit (2 deductions)');
    await p.getByTestId('done').click();
    await expect(p.getByTestId('done')).toHaveText('Done');
    await expect(removed).toHaveCount(0);
    await expect(p.getByTestId('mark-row')).toHaveCount(2);
  } finally {
    for (const d of devices) await d.context.close();
    await server.dispose();
  }
});

// Task 104 (8.13): the code pad opens for a finger on a mark's row and not for
// a mouse; its keys are the table's, dimmed where no code goes on with them;
// a complete code moves it on; with the last code in it stays up, dimmed, until
// its ×; and it stands under the rows, beside them or under the chart as the
// screen allows, with Mark the same size throughout.
test('the code pad codes the marks a judge touches', async ({ browser }) => {
  test.setTimeout(180_000);
  const server = new Server(18241);
  server.setup(scenario('reference.yaml'), rings);
  await server.start();
  const contexts: BrowserContext[] = [];
  try {
    const info = await joinInfo(server.url);
    const ring = info.rings.find((r) => r.name === 'Ring 2')!;
    const headDevice = await device(browser, 'head', laptop, `${server.url}/head?ring=${ring.id}&seat=${ring.seats.find((s) => s.kind === 'head')!.id}`);
    contexts.push(headDevice.context);
    const h = headDevice.page;
    const context = await browser.newContext({ viewport: tablet, hasTouch: true });
    contexts.push(context);
    const p = await context.newPage();
    const errors: string[] = [];
    p.on('pageerror', (e) => errors.push(e.message));
    const url = `${server.url}/?ring=${ring.id}&seat=${ring.seats.find((s) => s.position === 'A1')!.id}`;
    await p.goto(url);
    await expect(p.getByTestId('marks')).toBeVisible({ timeout: 15_000 });

    const pad = p.getByTestId('code-pad');
    const which = p.getByTestId('pad-which');
    const done = p.getByTestId('done');
    const rows = p.getByTestId('mark-row');
    const boxes = p.getByTestId('mark-code');
    const lit = () => pad.locator('[data-testid^="pad-key-"]').evaluateAll((els) => els.filter((e) => !(e as HTMLButtonElement).disabled).map((e) => e.textContent).sort().join(''));
    const key = (k: string) => p.getByTestId('pad-key-' + k).tap();
    const mark = async (n: number) => {
      await p.waitForTimeout(400); // past the double-tap debounce (8.1)
      await p.getByTestId('mark').tap();
      await expect(rows).toHaveCount(n);
    };
    const markHeight = async () => (await p.getByTestId('mark').boundingBox())!.height;

    await expect(done).toHaveText('Submit (no deductions)');
    for (let n = 1; n <= 4; n++) await mark(n);
    await expect(boxes.first()).toHaveAttribute('inputmode', 'none');
    const height = await markHeight();

    // ---- a mouse opens no pad; a finger opens it on the mark touched, on the row or on its box ----
    await rows.nth(0).locator('.at').click();
    await expect(boxes.nth(0)).toBeFocused();
    await expect(pad).toHaveCount(0);
    await boxes.nth(1).tap();
    await expect(which).toContainText('Mark 2');
    await p.getByTestId('pad-close').tap();
    await expect(pad).toHaveCount(0);
    await rows.nth(0).locator('.at').tap();
    await expect(which).toContainText('Mark 1');
    await expect(rows.nth(0)).toHaveClass(/on-pad/);

    // ---- the keys are the table's: no code begins with 8, A or B; 7 goes on with a digit, 70 with a letter ----
    expect(await lit()).toBe('012345679');
    await expect(p.getByTestId('pad-delete')).toBeDisabled();
    await key('7');
    await expect(p.getByTestId('pad-value')).toHaveText('7');
    expect(await lit()).toBe('0123456789');
    await key('0');
    expect(await lit()).toBe('AB');
    await key('A');
    await expect(boxes.nth(0)).toHaveValue('70A');
    await expect(which).toContainText('Mark 2');

    // ---- the chart follows the pad with the cursor out of the box, and a keyboard types beside it ----
    await p.getByTestId('mark').tap();
    await expect(rows).toHaveCount(5);
    await expect(which).toContainText('Mark 2');
    expect(await focusedRow(p)).toBe(-1);
    await key('1');
    await expect(p.locator('[data-testid="ref-code"][data-match="true"]')).not.toHaveCount(0);
    await p.getByTestId('pad-delete').tap();
    await expect(boxes.nth(1)).toHaveValue('');
    await boxes.nth(1).focus();
    await p.keyboard.type('1');
    await expect(p.getByTestId('pad-value')).toHaveText('1');
    await p.keyboard.type('0');
    await expect(which).toContainText('Mark 3');

    // ---- Delete clears a code on the server; Next passes a mark and comes round ----
    await rows.nth(1).locator('.at').tap();
    await expect(p.locator('[data-testid="mark-point"][data-code="10"]')).toHaveCount(1);
    await p.getByTestId('pad-delete').tap();
    await expect(p.locator('[data-testid="mark-point"][data-code="10"]')).toHaveCount(0);
    for (const n of [3, 4, 5, 2]) {
      await p.getByTestId('pad-next').tap();
      await expect(which).toContainText('Mark ' + n);
    }
    // The box still holds 1, and the pad goes on from it.
    await key('0');
    await expect(boxes.nth(1)).toHaveValue('10');

    // ---- the pad's mark removed: it stays up on none, and Next goes on ----
    await rows.nth(4).locator('.at').tap();
    await rows.nth(4).getByTestId('mark-remove').tap();
    await expect(rows).toHaveCount(4);
    await expect(pad).toBeVisible();
    await expect(p.getByTestId('pad-value')).toHaveCount(0);
    expect(await lit()).toBe('');
    await p.getByTestId('pad-next').tap();
    await expect(which).toContainText('Mark 3');

    // ---- offline the pad goes on from mark to mark ----
    await context.setOffline(true);
    await key('0');
    await key('1');
    await expect(which).toContainText('Mark 4');
    await context.setOffline(false);

    // ---- the last code: the pad stays, dimmed, and a second tap there submits nothing ----
    await key('0');
    const last = (await p.getByTestId('pad-key-1').boundingBox())!;
    await key('1');
    await expect(which).toHaveText('Every mark has a code');
    expect(await lit()).toBe('');
    await expect(p.getByTestId('pad-next')).toBeDisabled();
    await expect(done).toHaveText('Submit (4 deductions)', { timeout: 30_000 });
    await expect(done).toBeEnabled();
    await p.touchscreen.tap(last.x + last.width / 2, last.y + last.height / 2);
    await expect(done).toHaveText('Submit (4 deductions)');
    // A mark made now lights Next.
    await mark(5);
    await expect(p.getByTestId('pad-next')).toBeEnabled();
    await p.getByTestId('pad-next').tap();
    await expect(which).toContainText('Mark 5');

    // ---- the stop: nothing moves with the pad on a mark ----
    const forward = p.locator('[data-testid="mark-row"].next-code');
    await h.getByTestId('start').click();
    await expect(done).toHaveText('Submit after the routine');
    await mark(6);
    await h.locator('[data-testid^="stop-"]').click();
    await expect(done).toHaveText('Submit (2 without a code)');
    await p.waitForTimeout(400);
    await expect(forward).toHaveCount(0);
    await expect(which).toContainText('Mark 5');
    // With it closed, a judge who coded a mark and marked again has the first without a code brought forward.
    await key('0');
    await key('1');
    await p.getByTestId('pad-close').tap();
    await h.locator('[data-testid^="reset-"]').click();
    await h.getByTestId('confirm-yes').click();
    await h.getByTestId('start').click();
    await expect(done).toHaveText('Submit after the routine');
    await mark(7);
    await h.waitForTimeout(500);
    await h.locator('[data-testid^="stop-"]').click();
    await expect(rows.nth(5)).toHaveClass(/next-code/);
    await expect(pad).toHaveCount(0);

    // ---- where it stands: under the chart, beside the rows with the chart hidden, under the rows on a tall screen ----
    await rows.nth(5).locator('.at').tap();
    const inView = async (place: string) => {
      await expect(pad).toHaveAttribute('data-place', place);
      const size = p.viewportSize()!;
      await expect.poll(async () => {
        const b = (await pad.boundingBox())!;
        const m = (await p.getByTestId('mark').boundingBox())!;
        const r = (await p.locator('.mark.on-pad').boundingBox())!;
        const clear = r.y >= m.y + m.height - 1 && r.y + r.height <= size.height && (place !== 'under' || r.y + r.height <= b.y + 1);
        return b.y >= m.y - 1 && b.y + b.height <= size.height && clear;
      }).toBe(true);
      expect(await markHeight()).toBe(height);
    };
    await inView('chart');
    await expect(p.getByTestId('code-chart')).toBeVisible();
    const chart = (await p.getByTestId('sidebar-body').boundingBox())!;
    expect(chart.height).toBeGreaterThan(150);
    expect(chart.y + chart.height).toBeLessThanOrEqual((await pad.boundingBox())!.y);
    if (process.env.TPZ_SHOTS) await p.screenshot({ path: process.env.TPZ_SHOTS + '/pad-chart.png' });
    await p.setViewportSize({ width: 1366, height: 640 });
    await inView('chart');
    if (process.env.TPZ_SHOTS) await p.screenshot({ path: process.env.TPZ_SHOTS + '/pad-640.png' });
    await p.setViewportSize(tablet);
    await p.getByTestId('sidebar-toggle').tap();
    await inView('beside');
    if (process.env.TPZ_SHOTS) await p.screenshot({ path: process.env.TPZ_SHOTS + '/pad-beside.png' });
    await p.setViewportSize({ width: 800, height: 1280 });
    await inView('under');
    if (process.env.TPZ_SHOTS) await p.screenshot({ path: process.env.TPZ_SHOTS + '/pad-under.png' });

    // ---- × twice, on the tall screen where Submit can come up under it, submits nothing; Submit then does ----
    await key('0');
    await key('1');
    await expect(which).toContainText('Mark 7');
    await key('0');
    await key('1');
    await expect(which).toHaveText('Every mark has a code');
    await expect(done).toHaveText('Submit (7 deductions)');
    await expect(done).toBeEnabled();
    await p.getByTestId('pad-close').tap();
    await done.tap();
    await expect(pad).toHaveCount(0);
    await expect(done).toHaveText('Submit (7 deductions)');
    await p.waitForTimeout(600);
    // The pad open again closes when Submit is pressed.
    await rows.nth(0).locator('.at').tap();
    await expect(pad).toBeVisible();
    await done.tap();
    await expect(done).toHaveText('Done');
    await expect(pad).toHaveCount(0);
    await rows.nth(0).locator('.at').tap();
    await expect(pad).toHaveCount(0);
    expect(errors).toEqual([]);
  } finally {
    for (const c of contexts) await c.close();
    await server.dispose();
  }
});
