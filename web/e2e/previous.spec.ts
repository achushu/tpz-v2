// What a judge sees beside the pad and at Submit (tasks 105 to 109): the event's previous results
// as cards, sorted and counted (7.12); the last result of a routine and of a pair (7.8); the
// guide and the triangle of a score outside it (7.7); what a reopen says (7.14); and the pulsing
// Submit of the last judge of a panel (7.13).
import { test, expect, type Browser, type BrowserContext, type Page } from '@playwright/test';
import { resolve } from 'node:path';
import { Server, confirmRest, joinInfo, root, scenario } from './server';

const tablet = { width: 1024, height: 768 };
const laptop = { width: 1366, height: 768 };
const shot = (page: Page, name: string) => page.screenshot({ path: resolve(root, 'web', 'test-results', `previous-${name}.png`) });

async function open(browser: Browser, contexts: BrowserContext[], errors: string[], viewport: { width: number; height: number }, url: string): Promise<Page> {
  const context = await browser.newContext({ viewport });
  contexts.push(context);
  const page = await context.newPage();
  page.on('pageerror', (e) => errors.push(e.message));
  await page.goto(url);
  await expect(page.getByTestId('connection')).toHaveAttribute('data-state', 'connected', { timeout: 15_000 });
  return page;
}

/** The ring's head judge, timekeeper and judges by position. */
async function sit(browser: Browser, contexts: BrowserContext[], errors: string[], server: Server) {
  const ring = (await joinInfo(server.url)).rings[0];
  const url = (seat: { id: string }, path = '/') => `${server.url}${path}?ring=${ring.id}&seat=${seat.id}`;
  // The head judge sits down first, which calls the ring's first entry (5.10).
  const head = await open(browser, contexts, errors, laptop, url(ring.seats.find((s) => s.kind === 'head')!, '/head'));
  await expect(head.getByTestId('hdr-competitor')).toHaveText('Wei Zhang');
  const timekeeper = await open(browser, contexts, errors, tablet, url(ring.seats.find((s) => s.kind === 'timekeeper')!));
  const judges: Record<string, Page> = {};
  await Promise.all((await joinInfo(server.url)).rings[0].seats.filter((s) => s.kind === 'judge').map(async (s) => {
    judges[s.position!] = await open(browser, contexts, errors, tablet, url(s));
  }));
  return { head, timekeeper, judges };
}

test('previous results, the last result, the guide and what a reopen says on a score judge\'s device', async ({ browser }) => {
  test.setTimeout(240_000);
  const server = new Server(18250);
  server.setup(scenario('previous.yaml'), [{ key: 'ring-1', judges: 4 }], { score_undo_seconds: 2, auto_advance: false });
  await server.start();
  const contexts: BrowserContext[] = [];
  const errors: string[] = [];
  try {
    const { head, judges } = await sit(browser, contexts, errors, server);
    const all = Object.keys(judges).sort().map((p) => judges[p]);
    const one = all[0];
    const sign = one.getByTestId('outside-guide');
    // Judge 1 gives the first score and the others the second; the panel's result is their mean.
    const enter = async (page: Page, value: string) => {
      await page.keyboard.press('Escape');
      await page.keyboard.type(value.replace('.', ''));
      await expect(page.getByTestId('value')).toHaveText(value);
      await page.keyboard.press('Enter');
      await expect(page.getByTestId('submitted-value')).toHaveText(value);
    };
    const scoreAll = (own: string, rest: string) => Promise.all(all.map((j, i) => enter(j, i ? rest : own)));
    const publish = async () => {
      await head.getByTestId('publish').click();
      await head.getByTestId('publish-confirm').click();
      await expect(head.getByTestId('published-value')).toBeVisible();
    };
    const next = async (name: string) => {
      await head.getByTestId('next').click();
      // On every judge's screen: what is typed while one still shows the routine before is lost.
      for (const j of all) await expect(j.getByTestId('hdr-competitor')).toHaveText(name);
    };

    // ---- the guide says its range and the highest score, and nothing stands under the pad (7.7) ----
    await expect(one.getByTestId('hint')).toHaveText('Guide: 8.00 to 10.00, max 10.00');
    await expect(one.getByTestId('previous')).toHaveCount(0);
    await expect(one.getByTestId('comparison')).toHaveCount(0);

    // ---- a triangle beside a score outside it, once it has stood for a moment; it blocks nothing ----
    await one.locator('[data-key="6"]').click();
    await expect(sign).toBeVisible();
    await expect(sign).toHaveAttribute('aria-label', 'Outside the guide: 8.00 to 10.00');
    await expect(one.getByTestId('submit')).toBeEnabled();
    await one.locator('[data-key="C"]').click();
    await expect(sign).toHaveCount(0);
    // The 1 of 10 is no error, and both ends of the range are inside it. Every sign that ever
    // stands in the page is noted, so that a flash of one is seen too.
    await one.evaluate(() => {
      const w = window as unknown as { signs: number };
      w.signs = 0;
      new MutationObserver(() => { if (document.querySelector('[data-testid="outside-guide"]')) w.signs++; }).observe(document.body, { childList: true, subtree: true });
    });
    await one.keyboard.type('10');
    await expect(one.getByTestId('value')).toHaveText('10');
    await one.waitForTimeout(900);
    await one.locator('[data-key="C"]').click();
    await one.keyboard.type('8');
    await one.waitForTimeout(900);
    expect(await one.evaluate(() => (window as unknown as { signs: number }).signs)).toBe(0);
    await one.locator('[data-key="C"]').click();
    // At Submit it is there at once, during the undo window, and stays beside the submitted score.
    await one.keyboard.type('680');
    await one.keyboard.press('Enter');
    await expect(one.getByTestId('status')).toHaveAttribute('data-status', 'held');
    await expect(sign).toBeVisible();
    await shot(one, 'outside-held');
    await expect(one.getByTestId('score-locked')).toBeVisible();
    await expect(one.getByTestId('submitted-value')).toHaveText('6.80');
    await expect(sign).toBeVisible();

    // ---- the words of a reopen: the position, then the whole panel (7.14) ----
    await head.getByTestId('reopen-score1').click();
    await expect(one.getByTestId('score-reopened')).toHaveText('The head judge reopened your score; submit another score. (6.80)');
    await scoreAll('8.50', '8.70');
    await head.getByTestId('reopen-panel-score').click();
    for (const j of all) await expect(j.getByTestId('score-reopened')).toHaveText('The head judge has requested the panel resubmit their score.');
    await shot(one, 'panel-reopened');
    await scoreAll('8.50', '8.70');
    await expect(one.getByTestId('score-reopened')).toHaveCount(0);

    // ---- published: the last result is a card (7.8) ----
    await publish();
    await expect(one.getByTestId('comparison-card')).toHaveCount(1);
    await expect(one.getByTestId('comparison-own')).toHaveText('8.50');
    await expect(one.getByTestId('comparison-panel')).toHaveText('8.65');
    await expect(one.getByTestId('comparison-diff')).toHaveText('−0.15');
    await expect(all[1].getByTestId('comparison-diff')).toHaveText('+0.05');
    await expect(sign).toHaveCount(0);

    // ---- the event's results so far, in the order they were published ----
    const given: [string, string, string][] = [['Li Na', '9.10', '9.10'], ['Kim Lee', '8.20', '8.20'], ['Sam Park', '9.50', '9.30'],
      ['Ana Souza', '8.80', '8.60'], ['Ivy Sutton', '9.00', '9.00'], ['Hassan Noor', '9.10', '9.10']];
    for (const [name, own, rest] of given) {
      await next(name);
      await scoreAll(own, rest);
      await publish();
    }
    await next('Maximiliana Featherstonehaugh-Ollerenshaw');
    const names = one.getByTestId('previous-card').locator('.name');
    const title = one.getByTestId('previous-title');
    const time = one.getByTestId('previous-sort-time');
    const result = one.getByTestId('previous-sort-result');
    // Beside the pad, two rows of two, the rest counted.
    await expect(names).toHaveText(['Hassan Noor', 'Ivy Sutton', 'Ana Souza', 'Sam Park']);
    await expect(title).toHaveText('Previous results in this event (3 hidden)');
    const pad = (await one.getByTestId('keypad').boundingBox())!, list = (await one.getByTestId('previous').boundingBox())!;
    expect(list.x).toBeGreaterThan(pad.x + pad.width);
    const park = one.getByTestId('previous-card').filter({ hasText: 'Sam Park' });
    await expect(park.getByTestId('previous-own')).toHaveText('9.50');
    await expect(park.getByTestId('previous-panel')).toHaveText('9.35');
    await expect(park.getByTestId('previous-diff')).toHaveText('+0.15');
    await expect(one.getByTestId('previous-card').first().getByTestId('previous-diff')).toHaveText('0.00');
    // Another judge's card has that judge's own score.
    await expect(all[1].getByTestId('previous-card').filter({ hasText: 'Sam Park' }).getByTestId('previous-own')).toHaveText('9.30');
    await expect(time).toHaveAttribute('aria-pressed', 'true');
    await expect(time).toHaveText('Most recent ↓');
    await expect(result).toHaveText('Ranking');
    await shot(one, 'wide');

    // ---- sorting: a touch on the order in force turns it round, one on the other changes to it ----
    await time.click();
    await expect(time).toHaveText('Oldest ↑');
    await expect(names).toHaveText(['Wei Zhang', 'Li Na', 'Kim Lee', 'Sam Park']);
    // The highest of the whole event, hidden ones among them; equal results stand most recent first.
    await result.click();
    await expect(result).toHaveText('Ranking ↓');
    await expect(time).toHaveText('Most recent');
    await expect(names).toHaveText(['Sam Park', 'Hassan Noor', 'Li Na', 'Ivy Sutton']);
    await result.click();
    await expect(result).toHaveText('Ranking ↑');
    await expect(names).toHaveText(['Kim Lee', 'Ana Souza', 'Wei Zhang', 'Ivy Sutton']);
    // The device keeps the choice.
    await one.reload();
    await expect(names).toHaveText(['Kim Lee', 'Ana Souza', 'Wei Zhang', 'Ivy Sutton']);
    await expect(result).toHaveAttribute('aria-pressed', 'true');
    // On a narrow screen the list is under the pad, in three rows of as many as fit.
    await one.setViewportSize({ width: 480, height: 900 });
    await expect(names).toHaveCount(6);
    await expect(title).toHaveText('Previous results in this event (1 hidden)');
    const under = (await one.getByTestId('previous').boundingBox())!, above = (await one.getByTestId('keypad').boundingBox())!;
    expect(under.y).toBeGreaterThan(above.y + above.height);
    expect(await one.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
    await one.screenshot({ path: resolve(root, 'web', 'test-results', 'previous-narrow.png'), fullPage: true });
    await one.setViewportSize(tablet);

    // ---- a pair published together: two cards, once on the screen, Front first (7.8, 23.5) ----
    const partner = head.getByTestId('order').locator('.row', { hasText: 'Tom Reed' });
    await partner.hover();
    await partner.locator('.pair').click();
    await expect(one.getByTestId('who')).toHaveCount(2);
    // The two pads take the width: what is over stands under them.
    await expect(one.getByTestId('comparison')).toHaveCount(1);
    const pads = (await one.getByTestId('keypad').first().boundingBox())!, below = (await one.getByTestId('previous').boundingBox())!;
    expect(below.y).toBeGreaterThan(pads.y + pads.height);
    await one.screenshot({ path: resolve(root, 'web', 'test-results', 'previous-pair.png'), fullPage: true });
    const entries = await head.locator('[data-testid^="hj-routine-"]').evaluateAll((els) => els.map((e) => e.getAttribute('data-testid')!.replace('hj-routine-', '')));
    await Promise.all(all.map(async (j) => {
      for (const e of entries) {
        const scope = j.getByTestId('routine-' + e);
        for (const ch of '910') await scope.locator(`[data-key="${ch}"]`).click();
        await scope.getByTestId('submit').click();
        await expect(scope.getByTestId('submitted-value')).toBeVisible();
      }
    }));
    await head.getByTestId('publish-both').first().click();
    await head.getByTestId('publish-confirm').click();
    await expect(one.getByTestId('comparison')).toHaveCount(1);
    await expect(one.getByTestId('comparison-card')).toHaveCount(2);
    await expect(one.getByTestId('comparison-card').locator('.name')).toHaveText(['FrontMaximiliana Featherstonehaugh-Ollerenshaw', 'BackTom Reed']);
    await one.screenshot({ path: resolve(root, 'web', 'test-results', 'previous-pair-published.png'), fullPage: true });

    // ---- another event: no guide of its own, none of its results yet, and the last result stays ----
    await next('Una Vale');
    await expect(one.getByTestId('hint')).toHaveText('Guide: max 10.00');
    await expect(one.getByTestId('previous')).toHaveCount(0);
    await expect(one.getByTestId('comparison-card')).toHaveCount(2);
    // Without a range there is nothing to be outside of.
    await one.keyboard.type('1');
    await one.waitForTimeout(900);
    await expect(sign).toHaveCount(0);
    expect(errors).toEqual([]);
  } finally {
    for (const c of contexts) await c.close();
    await server.dispose();
  }
});

test('the last judge of a panel: Submit pulses for a score, a checklist and marks; and a reopened panel says so', async ({ browser }) => {
  test.setTimeout(240_000);
  const server = new Server(18253);
  server.setup(scenario('scenario.yaml'), [{ key: 'ring-1', judges: 10 }], { score_undo_seconds: 3, auto_advance: false });
  await server.start();
  const contexts: BrowserContext[] = [];
  const errors: string[] = [];
  const nudge = /\bnudge\b/;
  try {
    const { head, timekeeper, judges: j } = await sit(browser, contexts, errors, server);
    const submitted = (position: string) => expect(head.getByTestId('input-' + position)).toHaveAttribute('data-submitted', 'true');
    const score = async (position: string, digits: string) => {
      await j[position].keyboard.type(digits);
      await j[position].getByTestId('submit').click();
    };
    const last = { score: j.B4.getByTestId('submit'), checklist: j.C3.getByTestId('checklist-submit'), marks: j.A3.getByTestId('done') };
    await expect(j.B4.getByTestId('hint')).toHaveText('Guide: max 3.00');

    // ---- the others of B and C are early: nobody is hurried while the timer runs ----
    await timekeeper.getByTestId('start').click();
    await expect(j.A3.getByTestId('done')).toHaveText('Submit after the routine');
    await Promise.all(['B1', 'B2', 'B3'].map((p) => score(p, '250')));
    for (const p of ['C1', 'C2']) {
      await confirmRest(j[p]);
      await j[p].getByTestId('checklist-submit').click();
    }
    for (const p of ['B1', 'B2', 'B3', 'C1', 'C2']) await submitted(p);
    await j.B4.waitForTimeout(6000);
    await expect(last.score).not.toHaveClass(nudge);
    await expect(last.checklist).not.toHaveClass(nudge);

    // ---- at its stop they have been the last for five seconds already ----
    await timekeeper.locator('[data-testid^="stop-"]').click();
    await expect(last.score).toHaveClass(nudge, { timeout: 3000 });
    await expect(last.checklist).toHaveClass(nudge, { timeout: 3000 });
    // The pad is empty, and Submit pulses at full strength though it cannot be pressed.
    await expect(last.score).toBeDisabled();
    await expect(last.score).toHaveCSS('opacity', '1');
    await expect(last.score).toHaveCSS('animation-name', 'asked');
    await expect(last.score).toHaveAttribute('title', 'Every other judge of your panel has submitted');
    await j.B4.emulateMedia({ reducedMotion: 'reduce' });
    await expect(last.score).toHaveCSS('animation-name', 'none');
    await shot(j.B4, 'last-judge');
    await j.B4.emulateMedia({ reducedMotion: 'no-preference' });

    // ---- it stops in the undo window, goes on after Undo, and ends with the score ----
    await score('B4', '260');
    await expect(j.B4.getByTestId('undo')).toBeVisible();
    await expect(last.score).not.toHaveClass(nudge);
    await j.B4.getByTestId('undo').click();
    await expect(last.score).toHaveClass(nudge, { timeout: 2000 });
    await last.score.click();
    await expect(j.B4.getByTestId('score-locked')).toBeVisible();
    await expect(last.score).toHaveCount(0);
    // A checklist is in once every element is marked, and Submit pulses no more (9.2).
    await confirmRest(j.C3);
    await expect(last.checklist).not.toHaveClass(nudge);
    await last.checklist.click();
    await expect(j.C3.getByTestId('checklist')).toHaveAttribute('data-locked', 'true');

    // ---- a marks judge is reminded only of a Submit that can be pressed (8.8) ----
    await j.A3.getByTestId('mark').click();
    await expect(j.A3.getByTestId('mark-row')).toHaveCount(1);
    for (const p of ['A1', 'A2']) await j[p].getByTestId('done').click();
    for (const p of ['A1', 'A2']) await submitted(p);
    await expect(last.marks).not.toHaveClass(nudge);
    await j.A3.waitForTimeout(6000);
    await expect(last.marks).not.toHaveClass(nudge);
    await j.A3.getByTestId('mark-code').fill('01');
    await expect(last.marks).toHaveClass(nudge, { timeout: 3000 });
    await last.marks.click();
    await expect(last.marks).toHaveText('Done');
    await expect(last.marks).not.toHaveClass(nudge);

    // ---- five seconds, not at once: one of B is reopened and is its panel's last ----
    await head.getByTestId('reopen-B2').click();
    await expect(j.B2.getByTestId('score-reopened')).toHaveText('The head judge reopened your score; submit another score. (2.50)');
    await j.B2.waitForTimeout(2500);
    await expect(j.B2.getByTestId('submit')).not.toHaveClass(nudge);
    await expect(j.B2.getByTestId('submit')).toHaveClass(nudge, { timeout: 5000 });
    // Another position reopened: the panel waits for two, and nobody pulses.
    await head.getByTestId('reopen-B3').click();
    await expect(j.B2.getByTestId('submit')).not.toHaveClass(nudge);

    // ---- what a reopen says to the marks and the difficulty judges (7.14) ----
    const own = 'The head judge reopened your marks; check them and submit again';
    const whole = 'The head judge has requested the panel resubmit their marks.';
    await head.getByTestId('reopen-A1').click();
    await expect(j.A1.getByTestId('done-reopened')).toHaveText(own);
    await head.getByTestId('reopen-C1').click();
    await expect(j.C1.getByTestId('checklist-reopened')).toHaveText(own);
    await shot(j.C1, 'checklist-reopened');
    await j.C1.getByTestId('checklist-submit').click();
    await expect(j.C1.getByTestId('checklist')).toHaveAttribute('data-locked', 'true');
    await expect(j.C1.getByTestId('checklist-reopened')).toHaveCount(0);
    await head.getByTestId('reopen-panel-C').click();
    for (const p of ['C1', 'C2', 'C3']) await expect(j[p].getByTestId('checklist-reopened')).toHaveText(whole);
    await head.getByTestId('reopen-panel-A').click();
    for (const p of ['A2', 'A3']) await expect(j[p].getByTestId('done-reopened')).toHaveText(whole);
    expect(errors).toEqual([]);
  } finally {
    for (const c of contexts) await c.close();
    await server.dispose();
  }
});
