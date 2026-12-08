// Tablets seated at one competition and then used at another served on the
// same address (4.6): each still holds the first competition's identity,
// which the second does not know. None is locked out: a scanned seat code
// seats the tablet at once, the home page shows the join screen, and a page
// left open on its old seat falls back to the join screen by itself.
import { test, expect, type Browser, type Page } from '@playwright/test';
import { Server, joinInfo, scenario } from './server';

const tablet = { width: 1024, height: 768 };
const port = 18096;

async function open(browser: Browser, name: string, url: string): Promise<Page> {
  const context = await browser.newContext({ viewport: tablet });
  const page = await context.newPage();
  page.on('pageerror', (e) => console.log(`[${name}] page error: ${e.message}`));
  await page.goto(url);
  return page;
}

function competition(): Server {
  const server = new Server(port);
  server.setup(scenario('scenario.yaml'), [{ key: 'ring-1', judges: 3, timekeeper: true }]);
  return server;
}

test('a tablet from another competition on the same address joins as a new device', async ({ browser }) => {
  const first = competition();
  const second = competition();
  const pages: Page[] = [];
  try {
    await first.start();
    const ringA = (await joinInfo(first.url)).rings[0];
    const codeA = (label: string) => `${first.url}/join?ring=${ringA.id}&seat=${ringA.seats.find((s) => s.label === label)!.id}`;
    const scanned = await open(browser, 'scanned', codeA('Judge 1'));
    const home = await open(browser, 'home', codeA('Judge 2'));
    const left = await open(browser, 'left open', codeA('Judge 3'));
    pages.push(scanned, home, left);
    for (const [p, label] of [[scanned, 'Judge 1'], [home, 'Judge 2'], [left, 'Judge 3']] as const) {
      await expect(p.getByTestId('hdr-seat')).toHaveText(label);
      await expect(p.getByTestId('connection')).toHaveAttribute('data-state', 'connected', { timeout: 15_000 });
    }

    // The first competition ends; another is served on the same address.
    await first.stop();
    await second.start();
    const ringB = (await joinInfo(second.url)).rings[0];
    const seatB = (label: string) => ringB.seats.find((s) => s.label === label)!.id;

    // One scan of a seat code seats the tablet, with no screen in between.
    await scanned.goto(`${second.url}/join?ring=${ringB.id}&seat=${seatB('Judge 2')}`);
    await expect(scanned.getByTestId('shell')).toBeVisible();
    await expect(scanned.getByTestId('hdr-seat')).toHaveText('Judge 2');
    await expect(scanned.getByTestId('connection')).toHaveAttribute('data-state', 'connected', { timeout: 15_000 });

    // The home page shows the join screen, not a refusal, and a seat is taken from it.
    await home.goto(second.url + '/');
    await home.getByTestId('ring-' + ringB.id).click();
    await home.getByTestId('seat-' + seatB('Judge 1')).click();
    await expect(home.getByTestId('hdr-seat')).toHaveText('Judge 1');

    // The page left open on its old seat reconnects and shows the join screen by itself.
    await expect(left.getByTestId('join')).toBeVisible({ timeout: 30_000 });
    await left.getByTestId('ring-' + ringB.id).click();
    await left.getByTestId('seat-' + seatB('Judge 3')).click();
    await expect(left.getByTestId('hdr-seat')).toHaveText('Judge 3');

    for (const p of pages) {
      await expect(p.getByTestId('released')).toHaveCount(0);
      await expect(p.getByTestId('notices')).toHaveCount(0);
    }
    // Each is a device of the second competition: its three seats are held.
    const after = (await joinInfo(second.url)).rings[0];
    for (const label of ['Judge 1', 'Judge 2', 'Judge 3']) {
      expect(after.seats.find((s) => s.label === label)!.held).toBe(true);
    }
  } finally {
    for (const p of pages) await p.context().close();
    await first.dispose();
    await second.dispose();
  }
});
