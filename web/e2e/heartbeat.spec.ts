// What a device does when its heartbeats go unanswered (design §6.5, §6.8),
// with the page's connection led through the scenario so that answers can be
// lost and the connection made to carry nothing. An answer that is only late
// must cost the server nothing, a device that returns must ask for its views
// once, and a connection that has gone without saying so must be given up.
import { test, expect, type BrowserContext, type Page } from '@playwright/test';
import { resolve } from 'node:path';
import { Server, joinInfo, root } from './server';

const tablet = { width: 1024, height: 768 };

/** A page's connections as the scenario stands in them. */
class Link {
  /** How many connections the page has opened. */
  connections = 0;
  /** The subscribe messages the page sent: the connection, counted from one, and the views. */
  subscribes: { on: number; views: string[] }[] = [];
  /** While set, the server's answers to heartbeats are lost on the way. */
  noAnswers = false;
  /** The connection that carries nothing either way, as one whose other end has gone. */
  dead = 0;
  /** Ends the page's connection, as a network that says so would. */
  close: () => void = () => undefined;

  on(connection: number): number { return this.subscribes.filter((s) => s.on === connection).length; }
}

const server = new Server(18140);
const contexts: BrowserContext[] = [];
let seats: { id: string; label: string }[] = [];
let ringID = '';

test.beforeAll(async () => {
  server.setup(resolve(root, 'examples', 'sample-competition.yaml'), [{ key: 'ring-1', judges: 10 }, { key: 'ring-2', judges: 5 }], { auto_advance: false });
  await server.start();
  const ring = (await joinInfo(server.url)).rings.find((r) => r.name === 'Ring 2')!;
  ringID = ring.id;
  seats = ring.seats;
});

test.afterAll(async () => {
  for (const c of contexts) await c.close().catch(() => undefined);
  await server.dispose();
});

/** Seats a device whose connection goes through a Link, and waits until it follows its ring. */
async function sit(browser: import('@playwright/test').Browser, label: string): Promise<{ page: Page; link: Link; errors: string[] }> {
  const link = new Link();
  const errors: string[] = [];
  const context = await browser.newContext({ viewport: tablet });
  contexts.push(context);
  const page = await context.newPage();
  page.on('pageerror', (e) => errors.push(e.message));
  await page.routeWebSocket(/\/ws$/, (ws) => {
    const n = ++link.connections;
    const upstream = ws.connectToServer();
    link.close = () => { ws.close(); upstream.close(); };
    ws.onMessage((m) => {
      const msg = JSON.parse(String(m)) as { type: string; views?: string[] };
      if (msg.type === 'subscribe') link.subscribes.push({ on: n, views: msg.views || [] });
      if (link.dead !== n) upstream.send(m);
    });
    upstream.onMessage((m) => {
      if (link.dead === n) return;
      if (link.noAnswers && (JSON.parse(String(m)) as { type: string }).type === 'clock') return;
      ws.send(m);
    });
  });
  await page.goto(`${server.url}/?ring=${ringID}&seat=${seats.find((s) => s.label === label)!.id}`);
  await expect(page.getByTestId('connection')).toHaveAttribute('data-state', 'connected', { timeout: 15_000 });
  // A device asks for its ring's view once it knows its seat; nothing more is due after that.
  await expect.poll(() => link.subscribes.some((s) => s.views.includes('ring'))).toBe(true);
  return { page, link, errors };
}

/**
 * Records every state the page's connection badge shows from now on; the function it gives reads them
 * back. A state that lasts less than the time between two readings of the badge is found only this way.
 */
async function watchStates(page: Page): Promise<() => Promise<string[]>> {
  await page.evaluate(() => {
    const w = window as unknown as { tpzStates: string[] };
    w.tpzStates = [];
    const read = () => {
      const badge = document.querySelector('[data-testid="connection"]');
      const s = badge ? badge.getAttribute('data-state') || '' : '';
      if (s && w.tpzStates[w.tpzStates.length - 1] !== s) w.tpzStates.push(s);
    };
    read();
    new MutationObserver(read).observe(document.body, { subtree: true, childList: true, attributes: true, attributeFilter: ['data-state'] });
  });
  return () => page.evaluate(() => (window as unknown as { tpzStates: string[] }).tpzStates);
}

test('a heartbeat answered late asks the server for nothing again', async ({ browser }) => {
  const { page, link, errors } = await sit(browser, 'Judge 1');
  const state = page.getByTestId('connection');
  const asked = link.subscribes.length;
  link.noAnswers = true;
  // The clock is in doubt, so the device is not ready to time (22.7).
  await expect(state).toHaveAttribute('data-state', 'not-ready', { timeout: 10_000 });
  link.noAnswers = false;
  await expect(state).toHaveAttribute('data-state', 'connected', { timeout: 10_000 });
  // It kept its connection and its views: a slow server is not asked for every view by every device.
  expect(link.subscribes.length).toBe(asked);
  expect(link.connections).toBe(1);
  expect(errors).toEqual([]);
});

test('a device that returns asks for its views once', async ({ browser }) => {
  const { page, link, errors } = await sit(browser, 'Judge 2');
  const state = page.getByTestId('connection');
  // The connection is lost with a heartbeat unanswered, as a network that drops loses it.
  link.noAnswers = true;
  await expect(state).toHaveAttribute('data-state', 'not-ready', { timeout: 10_000 });
  link.close();
  link.noAnswers = false;
  await expect.poll(() => link.connections).toBe(2);
  await expect(state).toHaveAttribute('data-state', 'connected', { timeout: 15_000 });
  // Two heartbeats of the new connection, the first of which once asked again.
  await page.waitForTimeout(4000);
  expect(link.on(2)).toBe(1);
  expect(errors).toEqual([]);
});

test('a connection that carries nothing is given up, and the device connects again', async ({ browser }) => {
  const { page, link, errors } = await sit(browser, 'Judge 3');
  const state = page.getByTestId('connection');
  const asked = link.on(1);
  const states = await watchStates(page);
  link.dead = 1;
  // Three heartbeats with no answer: some twelve seconds at most after the last one answered.
  await expect.poll(() => link.connections, { timeout: 20_000 }).toBe(2);
  await expect(state).toHaveAttribute('data-state', 'connected', { timeout: 15_000 });
  // The device was offline between the two connections. That is the wait before it connects
  // again, half a second or less, which readings of the badge half a second apart can fall
  // either side of: so every state the badge showed is looked at, not the badge now and then.
  const shown = await states();
  expect(shown).toContain('offline');
  expect(shown.slice(shown.indexOf('offline'))).toContain('connected');
  expect(link.connections).toBe(2);
  // Nothing but heartbeats was written to the dead connection, which a network
  // that returns would deliver all at once; and the new one is asked once.
  expect(link.on(1)).toBe(asked);
  expect(link.on(2)).toBe(1);
  expect(errors).toEqual([]);
});
