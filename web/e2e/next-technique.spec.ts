// The next technique card on the difficulty judge's screen (9.6, task 111;
// next-technique-card-design.md): a whole routine judged from the card, with
// the sheet and the head judge's matrix following; the Submits, which wait for
// every element but a connection failed with its technique (9.3); the judge's
// own marks through a submission and a reopen; nothing that moves or changes
// size on the way; and double taps and a corrected declaration.
import { test, expect, type Browser, type BrowserContext, type Page } from '@playwright/test';
import { resolve } from 'node:path';
import { Server, joinInfo, root, scenario } from './server';

const laptop = { width: 1366, height: 768 };
const shot = (page: Page, name: string) => page.screenshot({ path: resolve(root, 'web', 'test-results', `next-technique-${name}.png`) });

async function open(browser: Browser, contexts: BrowserContext[], errors: string[], viewport: { width: number; height: number }, url: string, language = 'en'): Promise<Page> {
  const context = await browser.newContext({ viewport });
  contexts.push(context);
  await context.addInitScript((l) => localStorage.setItem('tpz-language', l), language);
  const page = await context.newPage();
  page.on('pageerror', (e) => errors.push(e.message));
  await page.goto(url);
  await expect(page.getByTestId('connection')).toHaveAttribute('data-state', 'connected', { timeout: 15_000 });
  return page;
}

/** A served competition whose first routine declares 312A+324B 323B+1 | 323A+3 | 143B, and the addresses of its seats. */
async function serve(port: number) {
  const server = new Server(port);
  server.setup(scenario('scenario.yaml'), [{ key: 'ring-1', judges: 10 }], { auto_advance: false });
  await server.start();
  const ring = (await joinInfo(server.url)).rings[0];
  const seat = (position: string) => `${server.url}/?ring=${ring.id}&seat=${ring.seats.find((s) => s.position === position)!.id}`;
  return { server, seat, head: `${server.url}/head?ring=${ring.id}&seat=${ring.seats.find((s) => s.kind === 'head')!.id}` };
}

const card = (p: Page) => p.getByTestId('next-card');
/** Waits until the element is on the card, past the time in which a second press is ignored. */
async function at(p: Page, element: number) {
  await expect(card(p)).toHaveAttribute('data-element', String(element));
  await p.waitForTimeout(350);
}
async function press(p: Page, element: number, button: 'next-confirm' | 'next-fail') {
  await at(p, element);
  await p.getByTestId(button).click();
}
/** Longer than the card's Ask to reopen takes no press after it has taken Submit's place. */
const settled = 600;
const outcome = (p: Page, element: number, value: string) => expect(p.getByTestId('element-' + element)).toHaveAttribute('data-outcome', value);

test('a routine is judged, submitted, reopened and corrected from the card', async ({ browser }) => {
  const { server, seat, head: headURL } = await serve(18260);
  const contexts: BrowserContext[] = [];
  const errors: string[] = [];
  try {
    const head = await open(browser, contexts, errors, laptop, headURL);
    const p = await open(browser, contexts, errors, laptop, seat('C1'));
    const row = head.getByTestId('input-C1');
    const submits = [p.getByTestId('next-submit'), p.getByTestId('checklist-submit')];
    const enabled = async (yes: boolean) => { for (const s of submits) await (yes ? expect(s).toBeEnabled() : expect(s).toBeDisabled()); };
    const lit = card(p).locator('.now');

    // ---- the first element: the whole combination, the part judged set out, and no previous one ----
    await at(p, 0);
    await expect(card(p).getByTestId('next-combo')).toHaveText('312A+324B');
    await expect(lit).toHaveText('312A');
    await expect(p.getByTestId('next-name')).toHaveText('Jumping Front Slap Kick');
    await expect(p.getByTestId('next-count')).toHaveText('1 / 8');
    await expect(p.getByTestId('next-previous')).toHaveCount(0);
    await expect(p.getByTestId('next-following')).toContainText('312A+324B');
    await expect(p.getByTestId('element-0')).toHaveClass(/\bnow\b/);
    await enabled(false);
    await shot(p, 'start');

    // ---- a press marks the sheet and the head judge's matrix, and a double tap marks one ----
    await p.getByTestId('next-confirm').dblclick();
    await outcome(p, 0, 'confirmed');
    await at(p, 1);
    await outcome(p, 1, '');
    await expect(row.getByTestId('matrix-cell-0')).toHaveText('✓');
    await expect(lit).toHaveText('+');
    await expect(p.getByTestId('next-name')).toContainText('(Connection)');
    await expect(p.getByTestId('next-previous')).toContainText('Confirmed');

    // ---- the previous card brings its element back; either button sets it, and the card returns ----
    await p.getByTestId('next-previous').click();
    await expect(card(p)).toHaveAttribute('data-element', '0');
    await expect(p.getByTestId('next-confirm')).toHaveClass(/\bon\b/);
    await press(p, 0, 'next-fail');
    await outcome(p, 0, 'failed');
    // The connection is failed with 312A, and is asked for all the same.
    await at(p, 1);
    await expect(p.getByTestId('next-note')).toHaveText('Failed with 312A');
    await outcome(p, 1, 'failed');
    await p.getByTestId('next-previous').click();
    await press(p, 0, 'next-confirm');
    await at(p, 1);
    await expect(p.getByTestId('next-note')).toHaveText('');

    // ---- a reload comes to the same place, and an element marked in the sheet is passed over ----
    await p.reload();
    await at(p, 1);
    await p.getByTestId('element-2').getByTestId('confirm').click();
    await press(p, 1, 'next-confirm');
    await at(p, 3);
    await expect(lit).toHaveText('323B');
    await press(p, 3, 'next-confirm');
    await at(p, 4);
    await expect(lit).toHaveText('+1');
    await expect(p.getByTestId('next-name')).toHaveText('Horse Stance');
    await press(p, 4, 'next-confirm');
    await press(p, 5, 'next-fail');

    // ---- 323A+3: the landing failed with 323A is asked for; both Submits wait for 143B alone ----
    await at(p, 6);
    await expect(p.getByTestId('next-note')).toHaveText('Failed with 323A');
    await shot(p, 'forced');
    await enabled(false);
    await p.getByTestId('element-7').getByTestId('confirm').click();
    await enabled(true);
    await expect(card(p)).toHaveAttribute('data-element', '6');
    // The technique set otherwise: the landing needs a mark, and both are disabled again.
    await p.getByTestId('element-5').getByTestId('confirm').click();
    await enabled(false);
    await p.getByTestId('element-5').getByTestId('fail').click();
    await enabled(true);

    // ---- the judge's own mark on it, outlined under the failure ----
    await press(p, 6, 'next-confirm');
    await outcome(p, 6, 'failed');
    await expect(p.getByTestId('element-6').getByTestId('confirm')).toHaveClass(/\bown\b/);
    await expect(p.getByTestId('element-6').getByTestId('confirm')).toHaveAttribute('aria-label', 'Confirmed, your mark');
    await expect(row.getByTestId('matrix-cell-6')).toHaveText('✗');
    await expect(p.getByTestId('next-state')).toHaveText('Complete');
    await expect(card(p)).toContainText('6 confirmed, 2 failed');
    await expect(p.getByTestId('next-confirm')).toHaveCount(0);
    await shot(p, 'complete');

    // ---- submitted from the card; Ask to reopen stands where each Submit stood (7.11) ----
    await p.getByTestId('next-submit').click();
    await expect(p.getByTestId('next-state')).toHaveText('Submitted');
    await expect(p.getByTestId('checklist-submitted')).toHaveText('Submitted: 6 confirmed, 2 failed');
    await expect(p.getByTestId('element-6').getByTestId('confirm')).not.toHaveClass(/\bown\b/);
    await expect(row).toHaveAttribute('data-submitted', 'true');
    await expect(row).toHaveAttribute('data-live', 'false');
    await expect(p.getByTestId('reopen-ask')).toBeVisible();
    await p.waitForTimeout(settled);
    await p.getByTestId('next-reopen-ask').click();
    await expect(p.getByTestId('next-reopen-asked')).toBeVisible();
    await expect(p.getByTestId('reopen-asked')).toBeVisible();

    // ---- reopened: the judge's own mark is there again, and stands once the technique is confirmed ----
    await head.getByTestId('reopen-C1').click();
    await expect(p.getByTestId('next-state')).toHaveText('Complete');
    await expect(p.getByTestId('next-reopened')).toHaveText('The head judge reopened your marks; check them and submit again');
    await expect(p.getByTestId('element-6').getByTestId('confirm')).toHaveClass(/\bown\b/);
    await expect(row).toHaveAttribute('data-live', 'true');
    await p.getByTestId('element-5').getByTestId('confirm').click();
    await outcome(p, 6, 'confirmed');
    await enabled(true);
    await p.getByTestId('checklist-submit').click();
    await expect(p.getByTestId('checklist-submitted')).toHaveText('Submitted: 8 confirmed, 0 failed');
    expect(errors).toEqual([]);
  } finally {
    for (const c of contexts) await c.close();
    await server.dispose();
  }
});

test('the card\'s buttons keep their places and the sheet\'s elements their sizes', async ({ browser }) => {
  const { server, seat, head: headURL } = await serve(18263);
  const contexts: BrowserContext[] = [];
  const errors: string[] = [];
  try {
    await open(browser, contexts, errors, laptop, headURL); // calls the ring's first entry (5.10)
    const place = async (p: Page, testid: string) => {
      const b = (await p.getByTestId(testid).boundingBox())!;
      return [b.x, b.y, b.width, b.height].map(Math.round).join(' ');
    };
    for (const [position, width, height, language] of [['C1', 1366, 768, 'en'], ['C2', 1024, 768, 'zh'], ['C3', 768, 1024, 'en']] as const) {
      const what = `${position} at ${width} in ${language}`;
      const p = await open(browser, contexts, errors, { width, height }, seat(position), language);
      await at(p, 0);
      const boxes = () => p.locator('[data-testid="checklist"] [data-testid^="element-"][data-outcome]').evaluateAll((els) => els.map((e) => {
        const r = e.getBoundingClientRect();
        return [r.width, r.height].map(Math.round).join('x');
      }));
      const widths = await p.locator('.element .outcomes').evaluateAll((els) => els.map((e) => {
        const [a, b] = Array.from(e.children).map((c) => c.getBoundingClientRect().width);
        return Math.abs(a - b);
      }));
      expect(Math.max(...widths), `Confirmed and Failed are one width, ${what}`).toBeLessThan(1);

      const sizes = await boxes();
      const places: Record<string, string> = {};
      const controls = ['next-confirm', 'next-fail', 'next-submit'];
      for (const c of controls) places[c] = await place(p, c);
      // Every other element failed, so that connections fail with their techniques on the way.
      for (let i = 0; i < 8; i++) {
        await at(p, i);
        for (const c of controls) expect(await place(p, c), `${c} at element ${i}, ${what}`).toBe(places[c]);
        await p.getByTestId(i % 2 ? 'next-confirm' : 'next-fail').click();
      }
      await expect(p.getByTestId('next-state')).toBeVisible();
      expect(await place(p, 'next-submit'), `Submit when complete, ${what}`).toBe(places['next-submit']);
      expect(await boxes(), `the sheet's elements, ${what}`).toEqual(sizes);
      await shot(p, position);
      expect(await p.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), `nothing wider than the screen, ${what}`).toBe(true);
    }
    expect(errors).toEqual([]);
  } finally {
    for (const c of contexts) await c.close();
    await server.dispose();
  }
});

test('a double tap on the card is one press, and a corrected declaration starts it anew', async ({ browser }) => {
  const { server, seat, head: headURL } = await serve(18266);
  const contexts: BrowserContext[] = [];
  const errors: string[] = [];
  try {
    const head = await open(browser, contexts, errors, laptop, headURL);
    const p = await open(browser, contexts, errors, laptop, seat('C1'));
    const twice = async (testid: string) => {
      const b = (await p.getByTestId(testid).boundingBox())!;
      const x = b.x + b.width / 2, y = b.y + b.height / 2;
      await p.mouse.click(x, y);
      await p.waitForTimeout(150);
      await p.mouse.click(x, y);
      await p.waitForTimeout(settled);
    };

    // ---- the previous card goes back one element, though the one before it comes up under the finger ----
    for (let i = 0; i < 3; i++) await press(p, i, 'next-confirm');
    await at(p, 3);
    await twice('next-previous');
    await expect(card(p)).toHaveAttribute('data-element', '2');
    await press(p, 2, 'next-confirm');

    // ---- the declaration corrected while an element is gone back to: the card begins the new sheet (9.5) ----
    for (let i = 3; i < 8; i++) await press(p, i, 'next-confirm');
    const context = await browser.newContext({ viewport: laptop });
    contexts.push(context);
    const org = await context.newPage();
    await org.goto(server.url + '/admin#events');
    await org.getByTestId('signin-name').fill('organizer');
    await org.getByTestId('signin-password').fill('correct horse battery');
    await org.getByTestId('signin-submit').click();
    await org.getByTestId('event-adv-cq').getByTestId('event-open').click();
    const correct = async (sections: string[]) => {
      await org.getByTestId('entry-adv-cq/c1').getByTestId('entry-declare').click();
      for (let i = 0; i < sections.length; i++) await org.getByTestId('decl-' + i).fill(sections[i]);
      await org.getByTestId('decl-save').click();
      await org.getByTestId('guard-confirm').getByTestId('confirm-yes').click();
      await expect(org.getByTestId('guard-confirm')).toHaveCount(0);
    };
    // A sheet with no element at that place.
    await p.getByTestId('next-previous').click();
    await expect(card(p)).toHaveAttribute('data-element', '7');
    await correct(['312A+324B', '', '', '']);
    await expect(p.getByTestId('element-3')).toHaveCount(0);
    await expect(card(p)).toHaveAttribute('data-element', '0');
    await expect(p.getByTestId('next-count')).toHaveText('1 / 3');
    // And one that has it.
    await press(p, 0, 'next-confirm');
    await press(p, 1, 'next-confirm');
    await at(p, 2);
    await p.getByTestId('next-previous').click();
    await expect(card(p)).toHaveAttribute('data-element', '1');
    await correct(['312A+324B 323B+1', '', '', '']);
    await expect(p.getByTestId('element-4')).toHaveCount(1);
    await expect(card(p)).toHaveAttribute('data-element', '0');

    // ---- Submit: Ask to reopen comes up where it stood, and the second tap does not ask (7.11) ----
    for (let i = 0; i < 5; i++) await press(p, i, 'next-confirm');
    await expect(p.getByTestId('next-state')).toHaveText('Complete');
    await twice('next-submit');
    await expect(p.getByTestId('next-state')).toHaveText('Submitted');
    await expect(p.getByTestId('next-reopen-ask')).toBeVisible();
    await expect(p.getByTestId('next-reopen-asked')).toHaveCount(0);
    await expect(head.getByTestId('input-C1')).toHaveAttribute('data-submitted', 'true');
    await p.getByTestId('next-reopen-ask').click();
    await expect(p.getByTestId('next-reopen-asked')).toBeVisible();
    expect(errors).toEqual([]);
  } finally {
    for (const c of contexts) await c.close();
    await server.dispose();
  }
});
