// The reference charts (tasks 91 and 92; reference-charts-design.md): the A
// judge's chart of the codes that apply to the routine's event style (8.11),
// in a sidebar the judge shows and hides, on a tablet in landscape and on one
// in portrait, where it takes the whole screen.
import { test, expect, type Locator, type Page } from '@playwright/test';
import { resolve } from 'node:path';
import { Server, device, joinInfo, root, scenario, type Device, type JoinInfo } from './server';

const tablet = { width: 1024, height: 768 };
const portrait = { width: 768, height: 1024 };
const laptop = { width: 1366, height: 768 };
// Wide enough for the head judge's reference beside the cards (1480 px).
const desk = { width: 1600, height: 900 };

const rings = ['ring-1', 'ring-2', 'ring-3', 'ring-4', 'ring-5'].map((key) => ({ key, judges: 4, timekeeper: false })).concat([{ key: 'ring-6', judges: 10, timekeeper: false }]);

/**
 * A code that is not among the event's: its name is in the warning colour, and the sign stands at
 * the name's right, in the same colour, with the words it replaces as its label.
 */
async function outsideSign(page: Page, within: Locator, testid: string): Promise<void> {
  const name = within.locator('.outside');
  const sign = name.getByTestId(testid);
  await expect(sign).toBeVisible();
  await expect(sign).toHaveAttribute('aria-label', '64 is not among this event\'s codes');
  const warn = await page.evaluate(() => {
    const probe = document.createElement('span');
    probe.style.color = 'var(--warn)';
    document.body.appendChild(probe);
    const c = getComputedStyle(probe).color;
    probe.remove();
    return c;
  });
  await expect(name).toHaveCSS('color', warn);
  await expect(sign).toHaveCSS('color', warn);
  // At the right of the name's last line: after the text that comes before it.
  const at = await name.evaluate((el, id) => {
    const range = document.createRange();
    range.selectNodeContents(el.firstChild!);
    const rects = range.getClientRects();
    const text = rects[rects.length - 1];
    const s = el.querySelector(`[data-testid="${id}"]`)!.getBoundingClientRect();
    return { textRight: text.right, signLeft: s.left, sameLine: s.top < text.bottom && s.bottom > text.top };
  }, testid);
  expect(at.signLeft).toBeGreaterThanOrEqual(at.textRight);
  expect(at.sameLine).toBe(true);
}

const shot = (page: Page, name: string) => page.screenshot({ path: resolve(root, 'web', 'test-results', `reference-${name}.png`) });
const row = (page: Page, code: string) => page.locator(`[data-testid="ref-code"][data-code="${code}"]`);
const matched = (page: Page) => page.locator('[data-testid="ref-code"][data-match="true"]').evaluateAll((els) => els.map((e) => e.getAttribute('data-code')).join(' '));

test('the A judge\'s chart: the codes of the event\'s style, following what is typed, in a sidebar the judge shows and hides', async ({ browser }) => {
  test.setTimeout(240_000);
  const server = new Server(18160);
  server.setup(scenario('reference.yaml'), rings);
  await server.start();
  const devices: Device[] = [];
  try {
    const info: JoinInfo = await joinInfo(server.url);
    // A ring's head judge sits down, which calls its first entry (5.10), and then its judge A1.
    const seat = async (ringName: string, viewport = tablet): Promise<{ head: Device; judge: Device }> => {
      const ring = info.rings.find((r) => r.name === ringName)!;
      const a1 = ring.seats.find((s) => s.position === 'A1')!;
      const headSeat = ring.seats.find((s) => s.kind === 'head')!;
      const head = await device(browser, ringName + ' head', laptop, `${server.url}/head?ring=${ring.id}&seat=${headSeat.id}`);
      await expect(head.page.getByTestId('head')).toBeVisible();
      const judge = await device(browser, ringName + ' A1', viewport, `${server.url}/?ring=${ring.id}&seat=${a1.id}`);
      await expect(judge.page.getByTestId('marks')).toBeVisible({ timeout: 15_000 });
      devices.push(head, judge);
      return { head, judge };
    };

    // ---- a taiji sword event, on a tablet in landscape ----
    const { judge: tjj } = await seat('Ring 1');
    const p = tjj.page;
    // The chart is shown at first on a wide screen, beside the marks.
    await expect(p.getByTestId('sidebar')).toHaveAttribute('data-shown', 'true');
    await expect(p.getByTestId('code-chart')).toBeVisible();
    await expect(p.getByTestId('mark')).toBeVisible();
    // The sword's codes and not the staff's, the spear's or the fan's; the other errors; no Jiti code.
    for (const code of ['01', '17', '59', '60', '61', '68', '70A', '73', '79']) await expect(row(p, code)).toHaveCount(1);
    for (const code of ['03', '10', '62', '63', '64', '66', '69', '90']) await expect(row(p, code)).toHaveCount(0);
    // Under the table's headings, each code with its name, and no value.
    await expect(p.locator('.ref-section h4').first()).toHaveText('Hand forms and body');
    await expect(p.locator('.ref-section h4').filter({ hasText: 'Weapon methods' })).toHaveCount(1);
    await expect(row(p, '68')).toContainText('Straight Sword Enveloping');
    await expect(row(p, '68')).toHaveText('68Straight Sword Enveloping');
    await expect(row(p, '72')).toHaveText('72Fall');
    await shot(p, 'taijijian');

    // A mark, and a code typed into its box: the rows that begin with it are marked.
    await p.getByTestId('mark').click();
    await expect(p.getByTestId('mark-row')).toHaveCount(1);
    const box = p.getByTestId('mark-code').first();
    await box.click();
    expect(await matched(p)).toBe('');
    await box.fill('6');
    await expect.poll(() => matched(p)).toBe('60 61 68');
    await shot(p, 'typing-6');
    // A complete code is marked alone.
    await box.fill('68');
    await expect.poll(() => matched(p)).toBe('68');
    await expect(p.getByTestId('ref-outside')).toHaveCount(0);
    // A code of the table that is not among the event's is accepted all the same (8.2). The chart
    // has it above the list with no words about it: its name in the warning colour, and a warning
    // sign at the name's right.
    await box.fill('64');
    await expect(p.getByTestId('ref-outside')).toHaveText('64Horizontal Cudgel Windmill Waving with One Hand');
    await outsideSign(p, p.getByTestId('ref-outside'), 'ref-outside-sign');
    // The mark's own row marks the code's name the same way, and has no sign for a code of the event.
    await expect(p.getByTestId('mark-desc').first()).toHaveText('Horizontal Cudgel Windmill Waving with One Hand');
    await outsideSign(p, p.getByTestId('mark-row').first(), 'mark-outside');
    await shot(p, 'mark-outside');
    await box.fill('68');
    await expect(p.getByTestId('mark-desc').first()).toHaveText('Straight Sword Enveloping');
    await expect(p.getByTestId('mark-outside')).toHaveCount(0);
    await box.fill('64');
    await expect(p.getByTestId('mark-row').first()).toHaveAttribute('data-coded', 'true');
    // A touch on a row fills nothing (8.9): the box keeps what was typed.
    await row(p, '68').click();
    await expect(box).toHaveValue('64');
    // "Show all codes" lists the whole table, the codes of other styles greyed.
    await p.getByTestId('ref-show-all').click();
    await expect(row(p, '64')).toHaveAttribute('data-applies', 'false');
    await expect(row(p, '68')).toHaveAttribute('data-applies', 'true');
    await expect(row(p, '97')).toHaveCount(1);
    await p.getByTestId('ref-show-all').click();
    await expect(row(p, '64')).toHaveCount(0);

    // The space bar marks with the focus on the chart's button, and presses nothing (8.1).
    await p.getByTestId('sidebar-toggle').focus();
    await p.keyboard.press('Space');
    await expect(p.getByTestId('mark-row')).toHaveCount(2);
    await expect(p.getByTestId('sidebar')).toHaveAttribute('data-shown', 'true');

    // The button hides the chart and the marks take the width; a reload keeps it as it was left.
    const widthShown = (await p.locator('.marks-view').boundingBox())!.width;
    await p.getByTestId('sidebar-toggle').click();
    await expect(p.getByTestId('sidebar')).toHaveAttribute('data-shown', 'false');
    await expect(p.getByTestId('code-chart')).toHaveCount(0);
    expect((await p.locator('.marks-view').boundingBox())!.width).toBeGreaterThan(widthShown + 200);
    await p.reload();
    await expect(p.getByTestId('marks')).toBeVisible({ timeout: 15_000 });
    await expect(p.getByTestId('sidebar')).toHaveAttribute('data-shown', 'false');
    await expect(p.getByTestId('mark-row')).toHaveCount(2);
    await p.getByTestId('sidebar-toggle').click();
    await expect(p.getByTestId('sidebar')).toHaveAttribute('data-shown', 'true');

    // ---- the same seat on a tablet in portrait: hidden at first, the whole screen when shown ----
    await p.setViewportSize(portrait);
    await p.reload();
    await expect(p.getByTestId('marks')).toBeVisible({ timeout: 15_000 });
    await expect(p.getByTestId('sidebar')).toHaveAttribute('data-shown', 'false');
    await expect(p.getByTestId('mark')).toBeVisible();
    await p.getByTestId('sidebar-toggle').click();
    await expect(p.getByTestId('sidebar')).toHaveAttribute('data-shown', 'true');
    const whole = (await p.getByTestId('sidebar').boundingBox())!;
    expect(whole.width).toBe(portrait.width);
    expect(whole.height).toBe(portrait.height);
    // It opens at the code of the box that last had the focus.
    await expect(row(p, '68')).toHaveCount(1);
    await shot(p, 'portrait');
    // A touch on the chart and a mark by the space bar leave it shown.
    await row(p, '68').click();
    await p.keyboard.press('Space');
    await expect(p.getByTestId('sidebar')).toHaveAttribute('data-shown', 'true');
    await p.getByTestId('sidebar-toggle').click();
    await expect(p.getByTestId('sidebar')).toHaveAttribute('data-shown', 'false');
    await expect(p.getByTestId('mark-row')).toHaveCount(3);
    // On a narrow screen what was chosen is not kept: a reload finds it hidden.
    await p.getByTestId('sidebar-toggle').click();
    await p.reload();
    await expect(p.getByTestId('marks')).toBeVisible({ timeout: 15_000 });
    await expect(p.getByTestId('sidebar')).toHaveAttribute('data-shown', 'false');

    // ---- barehand changquan: no weapon method and no weapon error ----
    const { judge: cq } = await seat('Ring 2');
    for (const code of ['01', '10', '58', '70B', '79']) await expect(row(cq.page, code)).toHaveCount(1);
    for (const code of ['05', '60', '64', '66', '73', '74', '75', '97']) await expect(row(cq.page, code)).toHaveCount(0);

    // ---- an event with no style: every code, and nothing more to show ----
    const { judge: open } = await seat('Ring 3');
    for (const code of ['01', '05', '64', '68', '73', '97']) await expect(row(open.page, code)).toHaveCount(1);
    await expect(open.page.getByTestId('ref-show-all')).toHaveCount(0);

    // ---- Jiti: its own codes in its own wording, the other errors, and no technique code ----
    const { judge: jiti } = await seat('Ring 4');
    for (const code of ['90', '91', '92', '93', '94', '95', '96', '97', '70A', '72', '75']) await expect(row(jiti.page, code)).toHaveCount(1);
    for (const code of ['01', '23', '64', '69']) await expect(row(jiti.page, code)).toHaveCount(0);
    await expect(row(jiti.page, '90')).toHaveText('90Stance or leg technique incorrect');
    await expect(row(jiti.page, '90')).not.toContainText('Attack off target');
    await expect(jiti.page.locator('.ref-section h4').filter({ hasText: 'Duilian and Jiti' })).toHaveCount(1);
    await shot(jiti.page, 'jiti');

    // ---- a group routine: every code, 90 in both wordings ----
    const { judge: group } = await seat('Ring 5');
    for (const code of ['01', '64', '73', '97']) await expect(row(group.page, code)).toHaveCount(1);
    await expect(row(group.page, '90')).toHaveText('90Attack off target; Stance or leg technique incorrect');
  } finally {
    for (const d of devices) await d.context.close().catch(() => undefined);
    await server.stop();
  }
});

test('the head judge\'s reference: what was last clicked, and the codes beside an Add deduction being typed', async ({ browser }) => {
  test.setTimeout(240_000);
  const server = new Server(18163);
  server.setup(scenario('reference.yaml'), rings);
  await server.start();
  const devices: Device[] = [];
  try {
    const info: JoinInfo = await joinInfo(server.url);
    const ring = info.rings.find((r) => r.name === 'Ring 1')!;
    const url = (seat: { id: string }, path = '/') => `${server.url}${path}?ring=${ring.id}&seat=${seat.id}`;
    const head = await device(browser, 'head', desk, url(ring.seats.find((s) => s.kind === 'head')!, '/head'));
    devices.push(head);
    const h = head.page;
    await expect(h.getByTestId('head')).toBeVisible();
    const judges: Page[] = [];
    for (const position of ['A1', 'A2', 'A3']) {
      const d = await device(browser, position, tablet, url(ring.seats.find((s) => s.position === position)!));
      devices.push(d);
      await expect(d.page.getByTestId('marks')).toBeVisible({ timeout: 15_000 });
      judges.push(d.page);
    }
    const ref = h.getByTestId('reference');
    const kind = () => ref.getByTestId('ref-focus').getAttribute('data-kind');

    // Shown at first on a wide screen. With nothing clicked yet: the head judge's own codes, and under
    // them the event's A codes. Nothing says what a code counts on.
    await expect(h.getByTestId('sidebar')).toHaveAttribute('data-shown', 'true');
    // No line of words stands over them.
    await expect(ref.getByTestId('ref-empty')).toHaveCount(0);
    await expect(ref).not.toContainText('Click a mark');
    await expect(ref).not.toContainText('Comes off the result');
    await expect(ref).not.toContainText('Counts on the');
    for (const code of ['80', '86', '01', '68', '72']) await expect(row(h, code)).toHaveCount(1);
    await expect(row(h, '64')).toHaveCount(0);
    await expect(ref.getByTestId('ref-clear')).toHaveCount(0);

    // Three marks within the window: A1 and A2 give 23, A3 gives 25. 23 stands.
    for (const j of judges) await j.getByTestId('mark').click();
    for (const [i, code] of ['23', '23', '25'].entries()) await judges[i].getByTestId('mark-code').first().fill(code);
    const graph = h.getByTestId('mark-graph-A');
    await expect(graph.getByTestId('mark-readout')).toHaveText('Matched deductions: 23');
    // The judges marking and coding has changed nothing of the reference.
    expect(await kind()).toBe('none');
    await shot(h, 'head-empty');

    // A click on A3's mark: one card, its own code's, and under it the other positions' marks near
    // it, where the code the others used is read.
    // (The mark is its circle and its label: the element that holds them has no size of its own.)
    await h.getByTestId('mark-lane-A3').getByTestId('mark-point').locator('i').click();
    await expect.poll(kind).toBe('mark');
    await expect(ref.getByTestId('code-card')).toHaveCount(1);
    await expect(ref.getByTestId('code-card')).toHaveAttribute('data-code', '25');
    await expect(ref.getByTestId('ref-clear')).toHaveText('Back');
    await expect(ref).not.toContainText('Counts on the');
    // The marks listed are the other judges': A3's own is the one clicked, and has its card.
    await expect(ref.getByTestId('ref-mark')).toHaveCount(2);
    expect(await ref.getByTestId('ref-mark').evaluateAll((els) => els.map((e) => e.getAttribute('data-position') + ':' + e.getAttribute('data-code')).sort().join(' '))).toBe('A1:23 A2:23');
    await expect(h.getByTestId('mark-lane-A3').getByTestId('mark-point')).toHaveClass(/focused/);
    await shot(h, 'head-mark');

    // A click on the matched code: its card and the marks the server named for it, A3's not among them.
    await graph.getByTestId('matched-code').click();
    await expect.poll(kind).toBe('deduction');
    await expect(ref.getByTestId('code-card')).toHaveCount(1);
    await expect(ref.getByTestId('code-card')).toContainText('Parting Kick; Heel Kick');
    expect(await ref.getByTestId('ref-mark').evaluateAll((els) => els.map((e) => e.getAttribute('data-position')).sort().join(' '))).toBe('A1 A2');

    // Another judge's mark arriving does not move it; Escape clears it.
    await judges[2].getByTestId('mark').click();
    await expect(graph.getByTestId('mark-point')).toHaveCount(4);
    expect(await kind()).toBe('deduction');
    await h.keyboard.press('Escape');
    await expect.poll(kind).toBe('none');
    // A3 now has two marks. A click on the first lists A1's and A2's and not A3's other one, near
    // or not: a mark cannot agree with a mark of its own judge.
    await h.getByTestId('mark-lane-A3').getByTestId('mark-point').first().locator('i').click();
    await expect.poll(kind).toBe('mark');
    expect(await ref.getByTestId('ref-mark').evaluateAll((els) => els.map((e) => e.getAttribute('data-position')).sort().join(' '))).toBe('A1 A2');
    await h.keyboard.press('Escape');
    await expect.poll(kind).toBe('none');

    // A dialog takes Escape for itself: the time deduction closes and the focus stays.
    await graph.getByTestId('matched-code').click();
    await h.getByTestId('time-open').click();
    await expect(h.getByTestId('time-deduction')).toBeVisible();
    await h.keyboard.press('Escape');
    await expect(h.getByTestId('time-deduction')).toHaveCount(0);
    expect(await kind()).toBe('deduction');

    // Add deduction: the reference follows what is typed, in both tables, and a complete code has
    // its card above them with what it counts on.
    const code = h.getByTestId('deduct-code');
    await code.click();
    await expect.poll(kind).toBe('typing');
    await expect(ref.getByTestId('code-card')).toHaveCount(0);
    await code.fill('6');
    await expect.poll(() => matched(h)).toBe('60 61 68');
    await code.fill('8');
    await expect.poll(() => matched(h)).toBe('80 81 82 83 84 85 86');
    await code.fill('86');
    // The hint beside the box names the code, without its value, and under it the code is said
    // not to be added yet.
    await expect(h.getByTestId('deduct-typed')).toHaveText('Not yet added');
    await expect(h.getByTestId('deduct-hint')).toHaveText(/^Code 86 — /);
    await expect(ref.getByTestId('code-card')).toHaveAttribute('data-code', '86');
    await expect(ref).not.toContainText('Comes off the result');
    await code.fill('68');
    await expect(ref.getByTestId('code-card')).toHaveAttribute('data-code', '68');
    await expect(ref.getByTestId('code-card-outside')).toHaveCount(0);
    await shot(h, 'head-typing');
    // A code of another style is said to be one.
    await code.fill('64');
    await expect(ref.getByTestId('code-card')).toHaveAttribute('data-code', '64');
    await expect(ref.getByTestId('code-card')).not.toContainText('not among');
    await outsideSign(h, ref.getByTestId('code-card'), 'code-card-outside');
    await shot(h, 'head-outside');
    // A row is read, not chosen: a click on one leaves the box as it was typed.
    await row(h, '68').click();
    await expect(code).toHaveValue('64');
    await code.fill('');
    await ref.getByTestId('ref-clear').click();
    await expect.poll(kind).toBe('none');

    // The button hides the reference and a reload keeps it hidden; a click still sets the focus,
    // which the reference has when it is shown again.
    await h.getByTestId('sidebar-toggle').click();
    await expect(h.getByTestId('sidebar')).toHaveAttribute('data-shown', 'false');
    await h.reload();
    await expect(h.getByTestId('head')).toBeVisible();
    await expect(h.getByTestId('sidebar')).toHaveAttribute('data-shown', 'false');
    await h.getByTestId('mark-graph-A').getByTestId('matched-code').click();
    await expect(h.getByTestId('sidebar')).toHaveAttribute('data-shown', 'false');
    await h.getByTestId('sidebar-toggle').click();
    await expect(ref.getByTestId('code-card')).toHaveAttribute('data-code', '23');
    await h.waitForTimeout(300);
    expect(await kind()).toBe('deduction');

    // ---- a routine with declared difficulty: a matrix heading and a declared combination ----
    const ring6 = info.rings.find((r) => r.name === 'Ring 6')!;
    const head6 = await device(browser, 'head 6', desk, `${server.url}/head?ring=${ring6.id}&seat=${ring6.seats.find((s) => s.kind === 'head')!.id}`);
    devices.push(head6);
    const g = head6.page;
    await expect(g.getByTestId('check-matrix-C')).toBeVisible({ timeout: 15_000 });
    const ref6 = g.getByTestId('reference');
    // A column's heading: the element's card, with its grade and without its value.
    await g.getByTestId('check-matrix-C').locator('th[data-class="technique"]').first().click();
    await expect(ref6.getByTestId('element-card')).toHaveCount(1);
    await expect(ref6.getByTestId('element-card')).toHaveAttribute('data-code', '312A');
    await expect(ref6.getByTestId('element-card-grade')).toHaveText('A');
    await expect(ref6.getByTestId('element-card')).not.toContainText('0.2');
    // A connection: its code and grade, and nothing of its value or of the techniques it joins.
    await g.getByTestId('check-matrix-C').locator('th[data-class="connection"]').first().click();
    await expect(ref6.getByTestId('element-card')).toHaveCount(1);
    await expect(ref6.getByTestId('element-card')).toHaveAttribute('data-code', '312A+324B');
    await expect(ref6.getByTestId('element-card-grade')).toHaveText('B');
    await expect(ref6.getByTestId('element-card')).not.toContainText('0.15');
    await expect(ref6.getByTestId('element-card')).not.toContainText('Joins');
    // A combination of the declared difficulty above the matrix: the cards of its elements.
    await expect(g.getByTestId('declaration')).toHaveText(/312A\+324B 323B\+1 \| 323A\+3 \| 143B/);
    await g.getByTestId('declared-combination').first().click();
    expect(await ref6.getByTestId('element-card').evaluateAll((els) => els.map((e) => e.getAttribute('data-code')).join(' '))).toMatch(/^312A .*324B/);
    await shot(g, 'head-elements');

    // ---- a laptop of 1366 px, where the cards and the reference do not fit side by side: hidden at
    // first, and the whole screen when shown ----
    await g.setViewportSize(laptop);
    await g.reload();
    await expect(g.getByTestId('check-matrix-C')).toBeVisible({ timeout: 15_000 });
    await expect(g.getByTestId('sidebar')).toHaveAttribute('data-shown', 'false');
    await g.getByTestId('check-matrix-C').locator('th[data-class="technique"]').first().click();
    await expect(g.getByTestId('sidebar')).toHaveAttribute('data-shown', 'false');
    await g.getByTestId('sidebar-toggle').click();
    const whole = (await g.getByTestId('sidebar').boundingBox())!;
    expect(whole.width).toBe(laptop.width);
    await expect(g.getByTestId('reference').getByTestId('element-card')).toHaveAttribute('data-code', '312A');
    await g.getByTestId('sidebar-toggle').click();
    await expect(g.getByTestId('sidebar')).toHaveAttribute('data-shown', 'false');
  } finally {
    for (const d of devices) await d.context.close().catch(() => undefined);
    await server.stop();
  }
});

test('the card of a mark on the head judge\'s time graph: what is near it, and a deduction added from it', async ({ browser }) => {
  test.setTimeout(240_000);
  const server = new Server(18166);
  server.setup(scenario('reference.yaml'), rings);
  await server.start();
  const devices: Device[] = [];
  try {
    const info: JoinInfo = await joinInfo(server.url);
    const ring = info.rings.find((r) => r.name === 'Ring 1')!;
    const url = (seat: { id: string }, path = '/') => `${server.url}${path}?ring=${ring.id}&seat=${seat.id}`;
    const head = await device(browser, 'head', laptop, url(ring.seats.find((s) => s.kind === 'head')!, '/head'));
    devices.push(head);
    const h = head.page;
    await expect(h.getByTestId('head')).toBeVisible();
    const judges: Page[] = [];
    for (const position of ['A1', 'A2', 'A3']) {
      const d = await device(browser, position, tablet, url(ring.seats.find((s) => s.position === position)!));
      devices.push(d);
      await expect(d.page.getByTestId('marks')).toBeVisible({ timeout: 15_000 });
      judges.push(d.page);
    }
    const [a1, a2, a3] = judges;
    const mark = async (j: Page, code?: string) => {
      await j.getByTestId('mark').click();
      if (code) await j.locator('[data-testid="mark-row"][data-coded="false"]').getByTestId('mark-code').fill(code);
    };
    // A3's mark has no code and nothing near it; A1's 72 and A2's 70A are within the window of each
    // other; A1's 68 is the last.
    await mark(a3);
    await h.waitForTimeout(3_500);
    await mark(a1, '72');
    await mark(a2, '70A');
    await h.waitForTimeout(3_500);
    await mark(a1, '68');

    const graph = h.getByTestId('mark-graph-A');
    const card = h.getByTestId('mark-card');
    const add = card.getByTestId('mark-card-add');
    const remove = card.getByTestId('mark-card-remove');
    const badges = graph.getByTestId('head-deduction');
    const point = (position: string, code: string) => h.getByTestId('mark-lane-' + position).locator(`[data-testid="mark-point"][data-code="${code}"]`);
    const open = async (position: string, code: string) => { await point(position, code).locator('i').click(); await expect(card).toBeVisible(); };
    // The card is inside the graph and clear of its mark's circle.
    const placed = async (position: string, code: string) => {
      const box = (await graph.locator('.mg-body').boundingBox())!;
      const c = (await card.boundingBox())!;
      const m = (await point(position, code).locator('i').boundingBox())!;
      expect(c.x).toBeGreaterThanOrEqual(box.x - 1);
      expect(c.x + c.width).toBeLessThanOrEqual(box.x + box.width + 1);
      expect(c.x + c.width <= m.x || c.x >= m.x + m.width).toBe(true);
    };
    await expect(graph.getByTestId('mark-point')).toHaveCount(4);
    await expect(point('A1', '68')).toHaveCount(1);
    await expect(h.getByTestId('components')).toContainText('A: 7B');
    await expect(graph.locator('.mg-legend')).toContainText('Added by you');
    await expect(graph.locator('.mg-legend')).not.toContainText('timer');
    // The judge's own graph has nothing of the head judge's.
    await expect(a1.locator('.mg-legend')).toBeVisible();
    await expect(a1.locator('.mg-legend')).not.toContainText('Added by you');
    await expect(a1.locator('.mg-mark.clickable')).toHaveCount(0);

    // ---- opened, and closed in each way ----
    await expect(card).toHaveCount(0);
    await open('A1', '72');
    await expect(card.getByTestId('mark-card-code')).toHaveText('72');
    await expect(card).toContainText('Fall');
    await expect(card).toContainText('Marks within 3 s');
    expect(await card.getByTestId('ref-mark').evaluateAll((els) => els.map((e) => e.getAttribute('data-position') + ':' + e.getAttribute('data-code')).join(' '))).toBe('A2:70A');
    await expect(card.getByTestId('mark-card-waiting')).toHaveText('Not done yet: A1, A2, A3');
    await expect(card.getByTestId('mark-card-already')).toHaveCount(0);
    await expect(add).toHaveText('Add deduction');
    await expect(point('A1', '72')).toHaveClass(/focused/);
    await placed('A1', '72');
    await shot(h, 'card');
    await h.keyboard.press('Escape');
    await expect(card).toHaveCount(0);
    await expect(point('A1', '72')).not.toHaveClass(/focused/);
    await open('A1', '72');
    await point('A1', '72').locator('i').click();
    await expect(card).toHaveCount(0);
    // The reference is hidden, so nothing is left on the mark.
    await expect(point('A1', '72')).not.toHaveClass(/focused/);
    await open('A1', '72');
    await card.getByTestId('mark-card-close').click();
    await expect(card).toHaveCount(0);
    await open('A1', '72');
    await h.getByTestId('result-title').click();
    await expect(card).toHaveCount(0);
    // From one mark to another it moves. It is inside the graph beside the first mark and the last.
    await open('A1', '72');
    await open('A2', '70A');
    await expect(card.getByTestId('mark-card-code')).toHaveText('70A');
    await h.keyboard.press('Escape');
    await open('A1', '68');
    await expect(card.getByTestId('mark-card-code')).toHaveText('68');
    await expect(card).toContainText('None');
    await placed('A1', '68');
    await h.keyboard.press('Escape');
    await open('A3', '');
    await expect(card).toContainText('This mark has no code yet');
    await expect(add).toHaveCount(0);
    await placed('A3', '');
    // A mark is taken beside its circle too, and its code is part of it.
    await h.keyboard.press('Escape');
    const circle = (await point('A1', '72').locator('i').boundingBox())!;
    await h.mouse.click(circle.x - 5, circle.y + 8);
    await expect(card.getByTestId('mark-card-code')).toHaveText('72');

    // ---- added: the badge, the ring and the score; kept over a reload; taken off either way ----
    await add.click();
    await expect(card).toHaveCount(0);
    await expect(badges).toHaveCount(1);
    await expect(badges).toHaveAttribute('data-code', '72');
    await expect(point('A1', '72')).toHaveClass(/added/);
    await expect(point('A1', '72')).not.toHaveClass(/twice/);
    await expect(h.getByTestId('components')).toContainText(/A: 6\.\d/);
    await h.reload();
    await expect(point('A1', '72')).toHaveClass(/added/);
    await shot(h, 'card-added');
    await open('A1', '72');
    await expect(card.getByTestId('mark-card-state')).toHaveText('Added by you');
    await expect(add).toHaveCount(0);
    await remove.click();
    await expect(badges).toHaveCount(0);
    await expect(point('A1', '72')).not.toHaveClass(/added/);
    await expect(h.getByTestId('components')).toContainText('A: 7B');
    await open('A1', '72');
    await add.click();
    await expect(point('A1', '72')).toHaveClass(/added/);
    await graph.getByTestId('head-deduction-remove').click();
    await expect(point('A1', '72')).not.toHaveClass(/added/);

    // A typed code rings no mark; the mark's card says that the code was added, and does not refuse it.
    await h.getByTestId('deduct-code').fill('72');
    await h.getByTestId('deduct-add').click();
    await expect(badges).toHaveCount(1);
    await expect(graph.locator('.mg-mark.added')).toHaveCount(0);
    await open('A1', '72');
    await expect(card.getByTestId('mark-card-already')).toHaveText('You have already added 72');
    await expect(add).toBeEnabled();
    await graph.getByTestId('head-deduction-remove').click();
    await expect(badges).toHaveCount(0);
    await expect(card).toHaveCount(0);

    // ---- the card follows the view ----
    // A2 gives the same code while the card is open: it has matched, and there is nothing to add.
    const near = a2.getByTestId('mark-code').first();
    await open('A1', '72');
    await near.fill('72');
    await expect(card.getByTestId('mark-card-state')).toHaveText('Matched');
    await expect(add).toHaveCount(0);
    await expect(remove).toHaveCount(0);
    await near.fill('70A');
    await expect(add).toBeVisible();
    // The code of the mark itself changed: the card closes. So it does when the mark is removed.
    await open('A2', '70A');
    await near.fill('68');
    await expect(point('A2', '68')).toHaveCount(1);
    await expect(card).toHaveCount(0);
    await near.fill('70A');
    await expect(point('A2', '70A')).toHaveCount(1);
    await expect(card).toHaveCount(0);
    await open('A3', '');
    await a3.getByTestId('mark-remove').click();
    await expect(point('A3', '')).toHaveCount(0);
    await expect(card).toHaveCount(0);
    await a3.getByTestId('done').click();
    await open('A1', '72');
    await expect(card.getByTestId('mark-card-waiting')).toHaveText('Not done yet: A1, A2');

    // ---- deducted twice: added, and then matched ----
    await add.click();
    await expect(point('A1', '72')).toHaveClass(/added/);
    await near.fill('72');
    await expect(point('A1', '72')).toHaveClass(/added twice/);
    await expect(point('A2', '72')).not.toHaveClass(/twice/);
    await expect(graph.getByTestId('mark-deduction')).toHaveClass(/twice/);
    await open('A1', '72');
    await expect(card.getByTestId('mark-card-state')).toHaveText('Matched, and added by you: deducted twice');
    await placed('A1', '72');
    await shot(h, 'card-twice');
    // The publish confirmation lists it with the problems (11.5), while it is so.
    await h.keyboard.press('Escape');
    await h.getByTestId('behalf-B1').click();
    for (const key of ['2', '5', '0']) await h.getByTestId('behalf-dialog').locator(`[data-key="${key}"]`).click();
    await h.getByTestId('behalf-dialog').getByTestId('submit').click();
    await expect(h.getByTestId('behalf-dialog')).toHaveCount(0);
    await h.getByTestId('publish').click();
    await expect(h.getByTestId('publish-problems')).toContainText('A: 72 is deducted twice, by the panel and by the head judge');
    await shot(h, 'card-publish');
    await h.getByTestId('publish-cancel').click();
    await open('A1', '72');
    await remove.click();
    await expect(graph.locator('.twice')).toHaveCount(0);
    await expect(graph.getByTestId('mark-deduction')).toHaveCount(1);

    // ---- beside the reference on a wide screen: a click fills both ----
    await near.fill('70A');
    await expect(graph.getByTestId('mark-deduction')).toHaveCount(0);
    await h.setViewportSize({ width: 1480, height: 900 });
    const ref = h.getByTestId('reference');
    const kind = () => ref.getByTestId('ref-focus').getAttribute('data-kind');
    await expect(h.getByTestId('sidebar')).toHaveAttribute('data-shown', 'true');
    await open('A1', '72');
    await expect.poll(kind).toBe('mark');
    await placed('A1', '72');
    await shot(h, 'card-reference');
    // The column hidden and shown again, with the card open: it keeps its place by its mark.
    for (const shown of ['false', 'true']) {
      await h.getByTestId('sidebar-toggle').click();
      await expect(h.getByTestId('sidebar')).toHaveAttribute('data-shown', shown);
      await expect(card).toBeVisible();
      await expect(async () => placed('A1', '72')).toPass({ timeout: 5_000 });
    }
    // × and Add deduction leave the reference on the mark, and the mark its halo; Escape clears both.
    await card.getByTestId('mark-card-close').click();
    await expect(card).toHaveCount(0);
    expect(await kind()).toBe('mark');
    await expect(point('A1', '72')).toHaveClass(/focused/);
    await open('A1', '72');
    await add.click();
    await expect(point('A1', '72')).toHaveClass(/added/);
    expect(await kind()).toBe('mark');
    await open('A1', '72');
    await h.keyboard.press('Escape');
    await expect(card).toHaveCount(0);
    await expect.poll(kind).toBe('none');
    await expect(point('A1', '72')).not.toHaveClass(/focused/);

    // ---- published: the card is read, and has no button ----
    await open('A1', '72');
    await h.keyboard.press('Escape');
    await h.getByTestId('publish').click();
    await h.getByTestId('publish-confirm').click();
    await expect(h.getByTestId('published-value')).toBeVisible();
    await expect(card).toHaveCount(0);
    await open('A1', '72');
    await expect(card.getByTestId('mark-card-state')).toHaveText('Added by you');
    await expect(card.getByRole('button')).toHaveCount(1);
    await h.keyboard.press('Escape');
    await open('A1', '68');
    await expect(add).toHaveCount(0);
    await expect(card.getByTestId('mark-card-waiting')).toHaveCount(0);
  } finally {
    for (const d of devices) await d.context.close().catch(() => undefined);
    await server.stop();
  }
});
