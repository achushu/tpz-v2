// Where a score judge's last result and previous results stand (7.8, 7.12): under the pad, the last
// result at the left of the list, where the screen has room for the pad and a row of cards; and on a
// wide screen that has not, beside the pad, the last result on top. And the two buttons that order the results: low, and as wide as each other.
import { test, expect, type BrowserContext, type Page } from '@playwright/test';
import { resolve } from 'node:path';
import { Server, joinInfo, root, scenario } from './server';

test('a score judge\'s earlier results stand under the pad unless the screen is too short', async ({ browser }) => {
  const server = new Server(18256);
  server.setup(scenario('previous.yaml'), [{ key: 'ring-1', judges: 4 }], { score_undo_seconds: 0, auto_advance: false });
  await server.start();
  const contexts: BrowserContext[] = [];
  try {
    const ring = (await joinInfo(server.url)).rings[0];
    const open = async (kind: string, path: string): Promise<Page[]> => {
      const pages: Page[] = [];
      for (const seat of ring.seats.filter((s) => s.kind === kind)) {
        const context = await browser.newContext({ viewport: { width: 1280, height: 900 } });
        contexts.push(context);
        const page = await context.newPage();
        await page.goto(`${server.url}${path}?ring=${ring.id}&seat=${seat.id}`);
        await expect(page.getByTestId('connection')).toHaveAttribute('data-state', 'connected', { timeout: 15_000 });
        pages.push(page);
      }
      return pages;
    };
    const [head] = await open('head', '/head');
    await expect(head.getByTestId('hdr-competitor')).toHaveText('Wei Zhang');
    const judges = await open('judge', '/');
    const one = judges[0];
    for (const next of ['Li Na', 'Kim Lee']) {
      for (const j of judges) {
        await j.keyboard.type('870');
        await expect(j.getByTestId('value')).toHaveText('8.70');
        await j.keyboard.press('Enter');
        await expect(j.getByTestId('submitted-value')).toHaveText('8.70');
      }
      await head.getByTestId('publish').click();
      await head.getByTestId('publish-confirm').click();
      await expect(head.getByTestId('published-value')).toBeVisible();
      await head.getByTestId('next').click();
      await expect(one.getByTestId('hdr-competitor')).toHaveText(next);
    }
    await expect(one.getByTestId('comparison-card')).toHaveCount(1);
    await expect(one.getByTestId('comparison-card').locator('.name')).toHaveText('Li Na');
    await expect(one.getByTestId('previous-card')).toHaveCount(2);

    const box = async (id: string) => (await one.getByTestId(id).first().boundingBox())!;
    const under = async (width: number, height: number): Promise<boolean> => {
      await one.setViewportSize({ width, height });
      await one.waitForTimeout(200);
      await one.screenshot({ path: resolve(root, 'web', 'test-results', `previous-layout-${width}x${height}.png`) });
      const pad = await box('keypad'), last = await box('comparison-card'), card = await box('previous-card');
      expect(await one.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
      const below = last.y > pad.y + pad.height;
      // The list is at the right of the last result under the pad, and below it beside the pad, with a line between them.
      const line = await one.getByTestId('previous').evaluate((el) => { const s = getComputedStyle(el); return [s.borderLeftWidth, s.borderTopWidth]; });
      if (below) {
        expect(card.x).toBeGreaterThan(last.x + last.width);
        expect(line).toEqual(['2px', '0px']);
      } else {
        expect(last.x).toBeGreaterThan(pad.x + pad.width);
        expect(card.x).toBe(last.x);
        expect(card.width).toBeCloseTo(last.width, 0);
        expect(card.y).toBeGreaterThan(last.y + last.height);
        expect(line).toEqual(['0px', '2px']);
      }
      return below;
    };
    // Room for both: under the pad, and the first row is on the screen without scrolling.
    for (const [width, height] of [[1280, 820], [1366, 1024], [1920, 1080], [1024, 1366], [768, 1024]]) {
      expect(await under(width, height), `${width}x${height}`).toBe(true);
      const card = await box('previous-card');
      expect(card.y + card.height, `${width}x${height}`).toBeLessThanOrEqual(height);
    }
    // Too short for that: beside it where there is the width, under it where there is not.
    for (const [width, height] of [[1024, 768], [1280, 800], [1366, 768], [1280, 819]]) expect(await under(width, height), `${width}x${height}`).toBe(false);
    expect(await under(800, 600)).toBe(true);

    // ---- the two buttons keep one width whatever they say ----
    await one.setViewportSize({ width: 1024, height: 768 });
    const time = one.getByTestId('previous-sort-time'), result = one.getByTestId('previous-sort-result');
    const width = (await box('previous-sort-time')).width;
    const same = async () => {
      for (const id of ['previous-sort-time', 'previous-sort-result']) {
        const b = await box(id);
        expect(b.width).toBe(width);
        expect(b.height).toBe(40);
        expect(await one.getByTestId(id).evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true);
      }
    };
    await expect(time).toHaveText('Most recent ↓');
    await expect(result).toHaveText('Ranking');
    await same();
    await time.click();
    await expect(time).toHaveText('Oldest ↑');
    await same();
    await result.click();
    await expect(result).toHaveText('Ranking ↓');
    await expect(result).toHaveAttribute('data-order', 'highest');
    await same();
    await result.click();
    await expect(result).toHaveText('Ranking ↑');
    await expect(result).toHaveAttribute('data-order', 'lowest');
    await same();
  } finally {
    for (const c of contexts) await c.close();
    await server.dispose();
  }
});
