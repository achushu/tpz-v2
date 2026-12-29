// Runs the real server binary over a fresh competition location for a
// scenario: imports the competition file through the task 11 pipeline
// (`tpz import`), sets the seats and settings, serves on a fixed port, and
// can be stopped and started again mid-scenario (17.2, 17.3).
import { spawn, spawnSync, type ChildProcess } from 'node:child_process';
import { mkdtempSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { expect, type Browser, type BrowserContext, type Page } from '@playwright/test';

const here = dirname(fileURLToPath(import.meta.url));
export const root = resolve(here, '..', '..');
export const scenario = (name: string): string => resolve(here, name);
export const binary = resolve(root, 'tools', process.platform === 'win32' ? 'tpz.exe' : 'tpz');

export class Server {
  readonly location: string;
  /** The test's own folder, which holds the location and the backups beside it (17.5). */
  private readonly folder: string;
  readonly port: number;
  readonly url: string;
  /** The feed listener (25.6) and a relay started with startRelay (25.8). */
  readonly feedURL: string;
  readonly relayURL: string;
  private proc: ChildProcess | null = null;
  private relay: ChildProcess | null = null;
  private output = '';

  constructor(port = 18090) {
    this.folder = mkdtempSync(join(tmpdir(), 'tpz-e2e-'));
    this.location = join(this.folder, 'competition');
    this.port = port;
    this.url = `http://127.0.0.1:${port}`;
    this.feedURL = `http://127.0.0.1:${port + 1}/feed`;
    this.relayURL = `http://127.0.0.1:${port + 2}`;
  }

  /** Runs a tpz subcommand against the location and fails on a non-zero exit. */
  run(...args: string[]): string {
    const r = spawnSync(binary, args, { encoding: 'utf8' });
    if (r.status !== 0) throw new Error(`tpz ${args.join(' ')} failed: ${r.stderr || r.stdout}`);
    return r.stdout;
  }

  setup(file: string, rings: { key: string; judges: number; timekeeper?: boolean }[], settings: Record<string, unknown> = {}): void {
    this.run('import', '-location', this.location, file);
    for (const r of rings) this.run('seats', '-location', this.location, '-ring', r.key, '-judges', String(r.judges), `-timekeeper=${r.timekeeper !== false}`);
    for (const k of Object.keys(settings)) this.run('setting', '-location', this.location, k, JSON.stringify(settings[k]));
  }

  async start(): Promise<void> {
    this.proc = spawn(binary, ['serve', '-no-open', '-location', this.location, '-listen', `127.0.0.1:${this.port}`, '-feed-listen', `127.0.0.1:${this.port + 1}`], { stdio: ['ignore', 'pipe', 'pipe'] });
    this.proc.stdout!.on('data', (d) => { this.output += d; });
    this.proc.stderr!.on('data', (d) => { this.output += d; });
    const deadline = Date.now() + 20_000;
    while (Date.now() < deadline) {
      try {
        const r = await fetch(this.url + '/api/time');
        if (r.ok) return;
      } catch { /* not yet */ }
      await new Promise((r) => setTimeout(r, 150));
    }
    throw new Error('server did not start: ' + this.output);
  }

  /** Stops the server abruptly, as a crash or power cut would (17.4). */
  async stop(): Promise<void> {
    const p = this.proc;
    if (!p) return;
    this.proc = null;
    const exited = new Promise<void>((r) => p.once('exit', () => r()));
    p.kill('SIGKILL');
    await exited;
    // The listening socket must be free again before a restart.
    const deadline = Date.now() + 10_000;
    while (Date.now() < deadline) {
      try { await fetch(this.url + '/api/time'); } catch { return; }
      await new Promise((r) => setTimeout(r, 100));
    }
  }

  async restart(): Promise<void> {
    await this.stop();
    await this.start();
  }

  /** Starts the same binary in relay mode against this server's feed (25.8). */
  async startRelay(key: string): Promise<void> {
    const copy = join(this.location, 'relay-feed.json');
    this.relay = spawn(binary, ['relay', '-feed', this.feedURL, '-key', key, '-listen', `127.0.0.1:${this.port + 2}`, '-interval', '500ms', '-stale', '5s', '-copy', copy, '-config', join(this.location, 'no-relay.yaml')], { stdio: ['ignore', 'pipe', 'pipe'] });
    this.relay.stdout!.on('data', (d) => { this.output += d; });
    this.relay.stderr!.on('data', (d) => { this.output += d; });
    const deadline = Date.now() + 20_000;
    while (Date.now() < deadline) {
      try {
        const r = await fetch(this.relayURL + '/relay/status');
        if (r.ok) return;
      } catch { /* not yet */ }
      await new Promise((r) => setTimeout(r, 150));
    }
    throw new Error('relay did not start: ' + this.output);
  }

  async stopRelay(): Promise<void> {
    const p = this.relay;
    if (!p) return;
    this.relay = null;
    const exited = new Promise<void>((r) => p.once('exit', () => r()));
    p.kill('SIGKILL');
    await exited;
  }

  async dispose(): Promise<void> {
    await this.stopRelay();
    await this.stop();
    try { rmSync(this.folder, { recursive: true, force: true }); } catch { /* best effort */ }
  }

  log(): string { return this.output; }
}

export interface JoinInfo { competition: string; join_code_required: boolean; rings: { id: string; name: string; seats: { id: string; kind: string; label: string; held: boolean; position?: string }[] }[] }

export async function joinInfo(url: string): Promise<JoinInfo> {
  const r = await fetch(url + '/api/join');
  return (await r.json()) as JoinInfo;
}

export interface Device { name: string; context: BrowserContext; page: Page }

/** Opens an address in a context of its own, as a device of its own (4.6); the page's errors are printed under the name. */
export async function device(browser: Browser, name: string, viewport: { width: number; height: number }, url: string): Promise<Device> {
  const context = await browser.newContext({ viewport });
  const page = await context.newPage();
  page.on('pageerror', (e) => console.log(`[${name}] page error: ${e.message}`));
  await page.goto(url);
  return { name, context, page };
}

/** Signs the organizer in, on the page the application asks it on. */
export async function signIn(page: Page, password = 'correct horse battery'): Promise<void> {
  await page.getByTestId('signin-name').fill('organizer');
  await page.getByTestId('signin-password').fill(password);
  await page.getByTestId('signin-submit').click();
}

/**
 * Serves the sample competition, its first ring with ten judges, and signs in to the organizer
 * application at an address of its own (`#setup`). What shows that the page is ready is the test's to wait for.
 */
export async function openAdmin(server: Server, context: BrowserContext, address = ''): Promise<Page> {
  server.setup(resolve(root, 'examples', 'sample-competition.yaml'), [{ key: 'ring-1', judges: 10 }], {});
  await server.start();
  const page = await context.newPage();
  page.on('pageerror', (e) => console.log(`page error: ${e.message}`));
  await page.goto(server.url + '/admin' + address);
  await signIn(page);
  return page;
}

/** Confirms in the sheet every element of a checklist still open, so that it can be submitted (9.3). */
export async function confirmRest(page: Page): Promise<void> {
  const open = await page.locator('[data-testid="checklist"] [data-testid^="element-"][data-outcome=""]').evaluateAll((els) => els.map((e) => e.getAttribute('data-testid')!));
  for (const id of open) {
    await page.getByTestId(id).getByTestId('confirm').click();
    await expect(page.getByTestId(id)).toHaveAttribute('data-outcome', 'confirmed');
  }
}

/**
 * Reads something from a page once it is what the step expects, and returns it.
 *
 * `expect(locator)` waits for what it expects; `textContent`, `getAttribute`, `count`, `evaluate`
 * and `evaluateAll` read the page as it is at that instant. A read of that kind straight after
 * something done on ANOTHER page can find the page as it was: a ring's other devices are sent
 * their views a moment after the command is answered, and the organizer's, the public and the
 * venue's pages by a pass that runs once a second (22.2). So such a read goes through here, with
 * `ok` saying what tells the new state from the old: the entry just published is listed, the
 * attribute is no longer empty. The read is made again until `ok` holds; `what` names it in the
 * failure. A read on the page the step itself acted on, after an `expect` on that page, needs
 * none of this.
 */
export async function when<T>(read: () => Promise<T>, ok: (value: T) => boolean, what = 'the page to show what the step expects'): Promise<T> {
  let value!: T;
  await expect.poll(async () => ok(value = await read()), { message: 'waiting for ' + what }).toBe(true);
  return value;
}

/**
 * How many minutes lie between the times of day two texts show ("starts 04:28 AM · 12 min"),
 * past midnight too. An estimate counts from now, so one that is back where it was may read a
 * minute later than it did: compare it with this, never as text.
 */
export function minutesApart(a: string, b: string): number {
  const [x, y] = [a, b].map((text) => {
    const [, h, m, half] = text.match(/(\d+):(\d+)(?: ([AP]M))?/)!;
    return (half ? Number(h) % 12 + (half === 'PM' ? 12 : 0) : Number(h)) * 60 + Number(m);
  });
  return Math.min(Math.abs(x - y), 24 * 60 - Math.abs(x - y));
}
