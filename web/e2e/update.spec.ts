// Updating the program from the organizer application (task 54; 1.8–1.10,
// 21.7): the server runs from an installation, the organizer chooses an
// update package on the System page, a damaged one is refused with the
// reason, a good one is previewed, and on confirmation the server installs
// it, restarts by itself and the page comes back with the outcome.
//
// The package's program is the same binary the scenario runs: what is under
// test here is the page and the round trip, and the Go tests exchange real
// versions (cmd/tpz/update_test.go).
import { test, expect } from '@playwright/test';
import { spawn, type ChildProcess } from 'node:child_process';
import { createHash } from 'node:crypto';
import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, join } from 'node:path';
import { binary } from './server';

const program = process.platform === 'win32' ? 'tpz.exe' : 'tpz';
const goos = process.platform === 'win32' ? 'windows' : process.platform;
const goarch = process.arch === 'x64' ? 'amd64' : process.arch;

type Files = Record<string, Buffer>;

/** A package's manifest as the packager writes it: every file with its SHA-256. */
function manifest(version: string, built: string, files: Files): Buffer {
  const sums: Record<string, string> = {};
  for (const rel of Object.keys(files)) sums[rel] = createHash('sha256').update(files[rel]).digest('hex');
  return Buffer.from(JSON.stringify({ name: 'Ten Point Zero', version, os: goos, arch: goarch, built, toolchain: false, node: false, files: sums }, null, 2));
}

const crcTable = (() => {
  const t = new Uint32Array(256);
  for (let n = 0; n < 256; n++) {
    let c = n;
    for (let k = 0; k < 8; k++) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
    t[n] = c >>> 0;
  }
  return t;
})();
function crc32(b: Buffer): number {
  let c = 0xffffffff;
  for (let i = 0; i < b.length; i++) c = crcTable[(c ^ b[i]) & 0xff] ^ (c >>> 8);
  return (c ^ 0xffffffff) >>> 0;
}

/** A zip with its files stored uncompressed under one folder, as the packager's zip has them. */
function zip(folder: string, files: Files): Buffer {
  const parts: Buffer[] = [];
  const central: Buffer[] = [];
  let offset = 0;
  let count = 0;
  for (const rel of Object.keys(files)) {
    const data = files[rel];
    const name = Buffer.from(folder + '/' + rel, 'utf8');
    const crc = crc32(data);
    const local = Buffer.alloc(30);
    local.writeUInt32LE(0x04034b50, 0); local.writeUInt16LE(20, 4); local.writeUInt16LE(0x0800, 6);
    local.writeUInt16LE(0x21, 12); // 1 January 1980
    local.writeUInt32LE(crc, 14); local.writeUInt32LE(data.length, 18); local.writeUInt32LE(data.length, 22);
    local.writeUInt16LE(name.length, 26);
    parts.push(local, name, data);
    const entry = Buffer.alloc(46);
    entry.writeUInt32LE(0x02014b50, 0); entry.writeUInt16LE(20, 4); entry.writeUInt16LE(20, 6); entry.writeUInt16LE(0x0800, 8);
    entry.writeUInt16LE(0x21, 14);
    entry.writeUInt32LE(crc, 16); entry.writeUInt32LE(data.length, 20); entry.writeUInt32LE(data.length, 24);
    entry.writeUInt16LE(name.length, 28); entry.writeUInt32LE(offset, 42);
    central.push(entry, name);
    offset += local.length + name.length + data.length;
    count++;
  }
  const directory = Buffer.concat(central);
  const end = Buffer.alloc(22);
  end.writeUInt32LE(0x06054b50, 0); end.writeUInt16LE(count, 8); end.writeUInt16LE(count, 10);
  end.writeUInt32LE(directory.length, 12); end.writeUInt32LE(offset, 16);
  return Buffer.concat([...parts, directory, end]);
}

function writeTree(dir: string, files: Files): void {
  for (const rel of Object.keys(files)) {
    const p = join(dir, ...rel.split('/'));
    mkdirSync(dirname(p), { recursive: true });
    writeFileSync(p, files[rel], { mode: 0o755 });
  }
}

test('organizer: update the program from the System page', async ({ browser }) => {
  test.setTimeout(240_000);
  const dir = mkdtempSync(join(tmpdir(), 'tpz-e2e-update-'));
  const install = join(dir, 'install');
  const exe = readFileSync(binary);

  // An installation of version one, and an update package of version two
  // that changes a guide, adds one and drops one.
  const one: Files = { [program]: exe, 'docs/guide.md': Buffer.from('guide one'), 'docs/dropped.md': Buffer.from('dropped') };
  writeTree(install, { ...one, 'manifest.json': manifest('v-e2e-1', '2026-12-01T09:00:00Z', one) });
  const two: Files = { [program]: exe, 'docs/guide.md': Buffer.from('guide two'), 'docs/added.md': Buffer.from('added') };
  const good = join(dir, 'tpz-v-e2e-2-update.zip');
  writeFileSync(good, zip('tpz-v-e2e-2-update', { ...two, 'manifest.json': manifest('v-e2e-2', '2026-12-08T09:00:00Z', two) }));
  // The same package with a guide changed after the manifest was written.
  const damaged = join(dir, 'damaged.zip');
  writeFileSync(damaged, zip('tpz-v-e2e-2-update', { ...two, 'docs/guide.md': Buffer.from('changed on the way'), 'manifest.json': manifest('v-e2e-2', '2026-12-08T09:00:00Z', two) }));

  const port = 18096;
  const url = `http://127.0.0.1:${port}`;
  let output = '';
  const proc: ChildProcess = spawn(join(install, program), ['serve', '-no-open', '-no-qr', '-location', 'competition', '-listen', `127.0.0.1:${port}`, '-feed-listen', 'off'], { cwd: install, stdio: ['ignore', 'pipe', 'pipe'] });
  proc.stdout!.on('data', (d) => { output += d; });
  proc.stderr!.on('data', (d) => { output += d; });
  const exited = new Promise<void>((r) => proc.once('exit', () => r()));
  const context = await browser.newContext({ viewport: { width: 1366, height: 768 } });
  try {
    const deadline = Date.now() + 20_000;
    for (;;) {
      try { if ((await fetch(url + '/api/time')).ok) break; } catch { /* not yet */ }
      if (Date.now() > deadline) throw new Error('server did not start: ' + output);
      await new Promise((r) => setTimeout(r, 150));
    }
    const page = await context.newPage();
    page.on('pageerror', (e) => console.log(`page error: ${e.message}`));
    await page.goto(url + '/admin#system');
    await expect(page.getByTestId('first-start')).toBeVisible();
    await page.getByTestId('signin-name').fill('organizer');
    await page.getByTestId('signin-password').fill('correct horse battery');
    await page.getByTestId('signin-submit').click();
    await expect(page.getByTestId('organizer')).toBeVisible();
    await expect(page.getByTestId('connection')).toHaveAttribute('data-state', 'connected', { timeout: 15_000 });

    // ---- the card: nothing updated yet, and this browser is the server machine's ----
    const card = page.getByTestId('update');
    await expect(card).toBeVisible();
    await expect(card.getByTestId('update-last')).toHaveCount(0);
    await expect(card.getByTestId('update-check')).toBeDisabled();

    // ---- a damaged package is refused with the reason (1.8) ----
    await card.getByTestId('update-file').setInputFiles(damaged);
    await card.getByTestId('update-check').click();
    await expect(card.getByTestId('update-message')).toContainText('does not match its checksum');
    await expect(card.getByTestId('update-preview')).toHaveCount(0);

    // ---- the good package: what it is and what it changes (1.9) ----
    await card.getByTestId('update-file').setInputFiles(good);
    await card.getByTestId('update-check').click();
    await expect(card.getByTestId('update-version')).toContainText('v-e2e-2');
    await expect(card.getByTestId('update-version')).toContainText('v-e2e-1');
    await expect(card.getByTestId('update-changes')).toContainText('Files replaced: 1, added: 1, removed: 1');
    // The package says nothing of its store format: a copy of the database is promised (1.10).
    await expect(card.getByTestId('update-unknown-format')).toBeVisible();
    await expect(card.getByTestId('update-older')).toHaveCount(0);
    expect(readFileSync(join(install, 'docs', 'guide.md'), 'utf8')).toBe('guide one');

    // ---- confirm: the server installs it and restarts by itself ----
    await card.getByTestId('update-apply').click();
    await expect(page.getByTestId('update-confirm')).toContainText('v-e2e-2');
    await page.getByTestId('confirm-yes').click();
    await expect(card.getByTestId('update-restarting')).toBeVisible();
    // The page asks until the server is back, shows the outcome and loads
    // the applications again; the session and the connection come through.
    await expect(page.getByTestId('update-last')).toHaveAttribute('data-outcome', 'updated', { timeout: 120_000 });
    await expect(page.getByTestId('update-last')).toContainText('from version v-e2e-1 to v-e2e-2');
    await expect(page.getByTestId('update-previous')).toContainText('v-e2e-1');
    await expect(page.getByTestId('connection')).toHaveAttribute('data-state', 'connected', { timeout: 30_000 });
    await expect(page.getByTestId('organizer')).toBeVisible();

    // The installation is the second version's, the first is kept, and the
    // competition location is where it was.
    expect(readFileSync(join(install, 'docs', 'guide.md'), 'utf8')).toBe('guide two');
    expect(readFileSync(join(install, 'docs', 'added.md'), 'utf8')).toBe('added');
    expect(() => readFileSync(join(install, 'docs', 'dropped.md'))).toThrow();
    expect(readFileSync(join(install, '.update', 'previous', 'docs', 'guide.md'), 'utf8')).toBe('guide one');
    expect(JSON.parse(readFileSync(join(install, 'manifest.json'), 'utf8')).version).toBe('v-e2e-2');
    expect(readFileSync(join(install, 'competition', 'competition.sqlite')).length).toBeGreaterThan(0);
    // A copy of the database from before, since the package did not say its format.
    expect(readFileSync(join(install, '.update', 'previous', 'database', 'competition.sqlite')).length).toBeGreaterThan(0);
  } catch (e) {
    console.log('server output:\n' + output);
    throw e;
  } finally {
    await context.close();
    // After the hand-over the process serving is a child of the one started
    // here, which ends when that child does.
    try {
      const status = JSON.parse(readFileSync(join(install, '.update', 'status.json'), 'utf8')) as { pid?: number };
      if (status.pid) process.kill(status.pid);
    } catch { /* no hand-over happened */ }
    const gone = await Promise.race([exited.then(() => true), new Promise<boolean>((r) => setTimeout(() => r(false), 5_000))]);
    if (!gone) { proc.kill('SIGKILL'); await exited; }
    await new Promise((r) => setTimeout(r, 500));
    try { rmSync(dir, { recursive: true, force: true }); } catch { /* best effort */ }
  }
});
