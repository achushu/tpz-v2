// A judge's marks and checklist after the routine (task 94;
// judge-marks-and-checklist-design.md): a mark's row reads the time into the
// routine, as its circle stands on the time graph (8.10); the first mark
// without a code is brought forward when the timer is stopped, and takes the
// cursor only from a judge who is using a keyboard (8.9); and the checklist
// counts what stands confirmed, failed and untouched before it is submitted
// (9.3).
import { test, expect, type Browser, type BrowserContext, type Page } from '@playwright/test';
import { Server, joinInfo, scenario, when, type JoinInfo } from './server';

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
    expect(t2.rows[1].text).toMatch(/^\+0:00\.\d$/);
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
    await p.getByTestId('marks-count').click();
    await restart();
    await stop.click();
    await stopped();
    await expect(p.getByTestId('mark-row').nth(1)).toHaveClass(/next-code/);
    expect(await focusedRow(p)).toBe(-1);

    // ---- a judge who marks with the space bar: the cursor is in the box as well ----
    await restart();
    await p.getByTestId('marks-count').click();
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
    await p.getByTestId('marks-count').click();
    await restart();
    await p.keyboard.press('Space');
    await expect(p.getByTestId('mark-row')).toHaveCount(4);
    await p.getByTestId('mark-code').nth(3).fill('01');
    await expect(p.locator('[data-testid="mark-row"][data-coded="false"]')).toHaveCount(0);
    await p.getByTestId('marks-count').click();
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
    await expect(line).toHaveText(`0 confirmed, 0 failed, ${elements} untouched counted as confirmed`);
    await expect(line.locator('strong')).toHaveCount(0);

    // One confirmed.
    await p.getByTestId('element-0').getByTestId('confirm').click();
    await expect(line).toHaveText(`1 confirmed, 0 failed, ${elements - 1} untouched counted as confirmed`);

    // A technique failed whose connection fails with it (9.2): both are among the failed.
    await p.getByTestId('element-5').getByTestId('fail').click();
    await expect(p.locator('[data-testid="checklist"] [data-forced="true"]')).not.toHaveCount(0);
    const failed = await count('failed');
    expect(failed).toBeGreaterThan(1);
    const text = `1 confirmed, ${failed} failed, ${elements - 1 - failed} untouched counted as confirmed`;
    await expect(line).toHaveText(text);
    await expect(line.locator('strong')).toHaveText(`${failed} failed`);

    // After Submit the submitted line has the same three numbers, and the live line is gone.
    await p.getByTestId('checklist-submit').click();
    await expect(p.getByTestId('checklist-submitted')).toHaveText('Submitted: ' + text);
    await expect(line).toHaveCount(0);
  } finally {
    for (const d of devices) await d.context.close();
    await server.dispose();
  }
});
