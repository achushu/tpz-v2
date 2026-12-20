// The short names of the codes (3.11): a deduction code's hint and its row on
// a chart read the short name where the ruleset gives one, a family's own
// where it has one, and the head judge's own codes stand under their heading.
import { test, expect, type Browser, type BrowserContext, type Page } from '@playwright/test';
import { resolve } from 'node:path';
import { Server, joinInfo, root, scenario, type JoinInfo } from './server';

const tablet = { width: 1024, height: 768 };
// Wide enough for the head judge's reference beside the cards (1480 px).
const desk = { width: 1600, height: 900 };

async function device(browser: Browser, name: string, viewport: { width: number; height: number }, url: string): Promise<{ context: BrowserContext; page: Page }> {
  const context = await browser.newContext({ viewport });
  const page = await context.newPage();
  page.on('pageerror', (e) => console.log(`[${name}] page error: ${e.message}`));
  await page.goto(url);
  return { context, page };
}

const rings = ['ring-1', 'ring-2', 'ring-3', 'ring-4', 'ring-5'].map((key) => ({ key, judges: 4, timekeeper: false })).concat([{ key: 'ring-6', judges: 10, timekeeper: false }]);
const shot = (page: Page, name: string) => page.screenshot({ path: resolve(root, 'web', 'test-results', `short-${name}.png`) });
const row = (page: Page, code: string) => page.locator(`[data-testid="ref-code"][data-code="${code}"]`);

test('short names: a code\'s row and hint, a family\'s own, and the head judge\'s codes under Choreography', async ({ browser }) => {
  test.setTimeout(180_000);
  const server = new Server(18194);
  server.setup(scenario('reference.yaml'), rings);
  await server.start();
  const contexts: BrowserContext[] = [];
  try {
    const info: JoinInfo = await joinInfo(server.url);
    const open = async (ringName: string): Promise<{ head: Page; judge: Page }> => {
      const ring = info.rings.find((r) => r.name === ringName)!;
      const url = (seat: { id: string }, path = '/') => `${server.url}${path}?ring=${ring.id}&seat=${seat.id}`;
      const head = await device(browser, ringName + ' head', desk, url(ring.seats.find((s) => s.kind === 'head')!, '/head'));
      contexts.push(head.context);
      await expect(head.page.getByTestId('head')).toBeVisible();
      const judge = await device(browser, ringName + ' A1', tablet, url(ring.seats.find((s) => s.position === 'A1')!));
      contexts.push(judge.context);
      await expect(judge.page.getByTestId('marks')).toBeVisible({ timeout: 15_000 });
      return { head: head.page, judge: judge.page };
    };

    // ---- a taiji sword event ----
    const { head: h, judge: p } = await open('Ring 1');
    // The chart's rows: the short name in place of a long technique or a long name; a code
    // with none keeps its technique.
    await expect(row(p, '59')).toHaveText('59Taiji Steps');
    await expect(row(p, '26')).toHaveText('26Raised-Knee Stance');
    await expect(row(p, '73')).toHaveText('73Weapon touches the floor / body, deforms; Loss of grip');
    await expect(row(p, '79')).toHaveText('79Movement Forgotten');
    await expect(row(p, '68')).toHaveText('68Straight Sword Enveloping');
    // The hint of a typed code is the same name, also for a code of another style.
    await p.getByTestId('mark').click();
    const box = p.getByTestId('mark-code').first();
    await box.fill('77');
    await expect(p.getByTestId('mark-desc').first()).toHaveText('Balance not completed or maintained');
    await box.fill('10');
    await expect(p.getByTestId('mark-desc').first()).toContainText('Standing Leg-Hold Balance');
    // A code with a short name for each family reads the event's: the fan's, for a taiji event.
    await box.fill('63');
    await expect(p.getByTestId('mark-desc').first()).toContainText('Fan Thrust and Chop');
    await expect(p.getByTestId('mark-desc').first()).not.toContainText('Spear');
    await shot(p, 'judge');

    // The head judge's own codes stand first, under their heading, each by its short name.
    const ref = h.getByTestId('reference');
    await expect(ref.locator('.ref-section h4').first()).toHaveText('Choreography');
    await expect(row(h, '80')).toHaveText('80Compulsory technique missing, altered, or added');
    await expect(row(h, '86')).toHaveText('86No music, or music with vocals');
    const code = h.getByTestId('deduct-code');
    await code.click();
    await code.fill('86');
    await expect(h.getByTestId('deduct-hint')).toHaveText('Code 86 — No music, or music with vocals');
    await expect(ref.getByTestId('code-card')).toContainText('No music, or music with vocals');
    await shot(h, 'head');

    // ---- a Jiti event: 90 is worded for Jiti ----
    const { judge: j } = await open('Ring 4');
    await expect(row(j, '90')).toHaveText('90Stance or leg technique incorrect');
    await expect(row(j, '96')).toHaveText('96Technique not in unison');
  } finally {
    for (const c of contexts) await c.close();
    await server.stop();
  }
});
