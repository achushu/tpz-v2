// The guides of docs/ on the organizer application's Guides page (20.13):
// what the build makes of their Markdown, without a browser, and then the page
// itself.
import { expect, test, type Browser, type Page, type Route } from '@playwright/test';
import { mkdtempSync, readdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { guides, render } from '../guides.mjs';
import { Server, openAdmin, root } from './server';

const docs = join(root, 'docs');
/** The guides of the page: the protocol is for whoever writes another client, not for a host. */
const files = readdirSync(docs).filter((f) => f.endsWith('.md') && f !== 'protocol.md');

test('the Markdown the guides use becomes HTML', () => {
  const html = (body: string): string => render('one', '# One\n\n' + body).html;

  expect(render('one', '# The `one` guide\n\ntext').title).toBe('The one guide');
  expect(html('Two lines\nof **bold**, *italic* and `a < b`.')).toContain('<p>Two lines\nof <strong id="guide-bold-1">bold</strong>, <em>italic</em> and <code>a &lt; b</code>.</p>');
  expect(html('**Bold with `code` in it**')).toContain('<strong id="guide-bold-1">Bold with <code>code</code> in it</strong>');
  expect(html('`**not bold**`')).toContain('<code>**not bold**</code>');

  // A list item holds what is indented under it: more text, a list, a block of code.
  const list = html('1. first\n   goes on\n\n   ```yaml\n   a:\n     b: 1\n   ```\n2. second\n   - inner\n\nafter');
  expect(list.match(/<ol>/g)).toHaveLength(1);
  expect(list.match(/<li>/g)).toHaveLength(3);
  expect(list).toMatch(/<pre><code[^>]*>a:\n {2}b: 1\n<\/code><\/pre>/);
  expect(list).toMatch(/second[^]*<ul>[^]*inner[^]*<\/ul>[^]*<\/ol>\s*<p>after<\/p>/);

  // Code by its fence or by its indent, as it was written.
  expect(html('```bash\n# a comment\n\n<x> | **y**\n```')).toMatch(/<pre><code[^>]*># a comment\n\n&lt;x&gt; \| \*\*y\*\*\n<\/code><\/pre>/);
  expect(html('Run:\n\n    tpz check a.yaml\n    tpz check b.yaml')).toContain('<pre><code>tpz check a.yaml\ntpz check b.yaml\n</code></pre>');

  const table = html('| A | B |\n|---|---|\n| `x\\|y` | **z** |');
  expect(table).toMatch(/<div class="guide-wide"><table>[^]*<\/table>\s*<\/div>/);
  expect(table).toMatch(/<th>A<\/th>\s*<th>B<\/th>/);
  expect(table).toMatch(/<td><code>x\|y<\/code><\/td>\s*<td><strong id="guide-bold-1">z<\/strong><\/td>/);
});

test('a heading keeps its words, and the anchor a link in docs/ names', () => {
  const g = render('one', "# One's guide\n\n## Entering a `score`\n\n### Swapping\n\n## Minimal example (any language)\n\n#### Deep\n\n## Codes: 80 to 86");
  // The sections listed are those of the second level.
  expect(g.sections).toEqual([
    { id: 'entering-a-score', title: 'Entering a score' },
    { id: 'minimal-example-any-language', title: 'Minimal example (any language)' },
    { id: 'codes-80-to-86', title: 'Codes: 80 to 86' },
  ]);
  expect(g.html).toContain('<h1 id="guide-ones-guide">One\'s guide</h1>'.replace("'", '&#39;'));
  expect(g.html).toContain('<h2 id="guide-entering-a-score">Entering a <code>score</code></h2>');
  expect(g.html).toContain('<h3 id="guide-swapping">Swapping</h3>');
  expect(g.html).toContain('<h4 id="guide-deep">Deep</h4>');
});

test('the terms for the search are the headings of three levels and the words in bold', () => {
  const g = render('one', '# One\n\n**Before** any section, plain.\n\n## First\n\n**Mark** it, then **Mark** again.\n\n### Under\n\n**Mark** and **two\nlines**\n\n#### Deep\n\n## Second\n\n**Mark** & **a < b**');
  expect(g.terms).toEqual([
    { id: 'one', text: 'One', heading: true, section: '' },
    { id: 'bold-1', text: 'Before', heading: false, section: '' },
    { id: 'first', text: 'First', heading: true, section: '' },
    { id: 'bold-2', text: 'Mark', heading: false, section: 'First' },
    { id: 'under', text: 'Under', heading: true, section: 'First' },
    { id: 'bold-5', text: 'two lines', heading: false, section: 'First' },
    { id: 'second', text: 'Second', heading: true, section: '' },
    { id: 'bold-6', text: 'Mark', heading: false, section: 'Second' },
    { id: 'bold-7', text: 'a < b', heading: false, section: 'Second' },
  ]);
});

test('a link leads to the guide on the page, and one to a file of the package is its words', () => {
  const html = render('one', '# One\n\n[a](two.md) [b](two.md#part) [c](#here) [`d.yaml`](../examples/d.yaml) [e](../tools/e.go)\n\n## Here').html;
  expect(html).toContain('<a href="#guides/two">a</a>');
  expect(html).toContain('<a href="#guides/two/part">b</a>');
  expect(html).toContain('<a href="#guides/one/here">c</a>');
  expect(html).toContain('<code>d.yaml</code> e</p>');
  expect(html).not.toContain('examples/');
});

test('what the page cannot show stops the build, which names the guide', () => {
  const refused = (body: string, why: RegExp) => expect(() => render('one', '# One\n\n' + body), body).toThrow(why);
  refused('## Twice\n\n## Twice', /one.*twice/i);
  // A venue has no internet, whichever way the address is written.
  refused('[site](https://example.org)', /one.*example\.org/);
  refused('See https://example.org for more', /one.*example\.org/);
  refused('<https://example.org>', /one.*example\.org/);
  refused('[source](../internal/store/store.go)', /one.*store\.go/);
  refused('[nowhere]()', /one.*a link/);
  // The browser would swallow it.
  refused('Open <address> on the tablet.', /one.*<address>/);
  refused('<div>\nblock\n</div>', /one.*<div>/);

  // A link to a guide or a section that is not there is found once all are read.
  const folder = mkdtempSync(join(tmpdir(), 'tpz-guides-'));
  try {
    const judge = (link: string) => {
      for (const f of files) writeFileSync(join(folder, f), '# ' + f + '\n\n## Part\n');
      writeFileSync(join(folder, 'judge-guide.md'), '# Judge\n\n' + link);
      return () => guides(folder);
    };
    expect(judge('[x](rehearsal.md#part)')).not.toThrow();
    expect(judge('[x](nowhere.md)')).toThrow(/judge-guide.*nowhere/);
    expect(judge('[x](protocol.md)')).toThrow(/judge-guide.*protocol/);
    expect(judge('[x](rehearsal.md#gone)')).toThrow(/judge-guide.*rehearsal.*gone/);
    expect(judge('[x](#gone)')).toThrow(/judge-guide.*gone/);
  } finally {
    rmSync(folder, { recursive: true, force: true });
  }
});

test('every guide in docs/ is on the page, and none refers to the specification', () => {
  const groups = guides(docs);
  expect(groups.map((g) => g.id)).toEqual(['day', 'prepare', 'data', 'formats']);
  const all = groups.flatMap((g) => g.guides);
  expect(all.map((g) => g.id + '.md').sort()).toEqual([...files].sort());

  const anchors = new Set(all.flatMap((g) => ['#guides/' + g.id, ...[...g.html.matchAll(/ id="guide-([^"]+)"/g)].map((m) => `#guides/${g.id}/${m[1]}`)]));
  for (const g of all) {
    expect(g.title, g.id).not.toBe('');
    for (const [, href] of g.html.matchAll(/<a href="([^"]*)"/g)) expect(anchors.has(href), `${g.id} links to ${href}`).toBe(true);
    for (const x of [...g.sections, ...g.terms]) expect(anchors.has(`#guides/${g.id}/${x.id}`), `${g.id} has ${x.id}`).toBe(true);
  }

  // (7.5), (23), (D2, D5), (20.1–20.4), one last in other brackets, task 52, Requirement 6, design §8.5. A rulebook's articles stay.
  const reference = /\([CD]?\d+(?:\.\d+)?(?:(?:,\s+|–|\s+to\s+)[CD]?\d+(?:\.\d+)?)*\)|[,;]\s\d+\.\d+\)|\btasks? \d|\bRequirements? \d|\bdesign(?:\.md)? §|\bstack\.md\b/g;
  for (const f of files) {
    // A score, the choreography codes and the counts of labels, in the guides' examples, are none.
    const others: Record<string, string[]> = { 'judge-guide.md': ['(8.60)'], 'head-judge-guide.md': ['(80 to 86)'], 'competition-setup.md': ['(120)', '(131)', '(1)'] };
    const found = (readFileSync(join(docs, f), 'utf8').match(reference) || []).filter((r) => !(others[f] || []).includes(r));
    expect(found, f).toEqual([]);
  }
});

const laptop = { width: 1366, height: 768 };

/** The admin panel over the sample competition, connected and with the guides fetched. */
async function withAdmin(browser: Browser, port: number, address: string, run: (page: Page, server: Server) => Promise<void>): Promise<void> {
  test.setTimeout(120_000);
  const server = new Server(port);
  const context = await browser.newContext({ viewport: laptop });
  try {
    const fetched = context.waitForEvent('response', { predicate: (r) => r.url().endsWith('/guides.json'), timeout: 30_000 });
    const page = await openAdmin(server, context, address);
    await (await fetched).finished();
    await expect(page.getByTestId('connection')).toHaveAttribute('data-state', 'connected', { timeout: 15_000 });
    await run(page, server);
  } finally {
    await context.close();
    await server.dispose();
  }
}

/** Whether what is found stands just under the header. */
async function underHeader(page: Page, what: ReturnType<Page['locator']>): Promise<boolean> {
  const [head, at] = [await page.locator('.org-head').boundingBox(), await what.boundingBox()];
  return !!head && !!at && at.y >= head.y + head.height && at.y < 400;
}

const scrolled = (page: Page) => page.evaluate(() => Math.round(window.scrollY));

test('organizer: the guides, read beside their list', async ({ browser }) => {
  await withAdmin(browser, 18290, '', async (page, server) => {
    // ---- the page opens on the organizer's own guide, the others in their groups beside it ----
    await page.getByTestId('nav-guides').click();
    await expect(page.getByTestId('organizer')).toHaveAttribute('data-page', 'guides');
    const list = page.getByTestId('guide-list');
    const text = page.getByTestId('guide-text');
    const title = text.getByRole('heading', { level: 1 });
    const top = page.getByTestId('guides-top');
    await expect(title).toHaveText("Organizer's guide");
    await expect(list.getByRole('heading')).toHaveText(['Running the day', 'Getting ready', 'Backups and relay', 'File formats']);
    await expect(list.locator('[aria-current="page"]')).toHaveText("Organizer's guide");
    await expect(top).toBeInViewport({ ratio: 1 });

    // ---- another guide starts at its top, with its sections under its name in the list ----
    await page.mouse.move(900, 500);
    await page.mouse.wheel(0, 3000);
    await expect.poll(() => scrolled(page)).toBeGreaterThan(500);
    await list.getByRole('link', { name: "Judge's guide", exact: true }).click();
    await expect(page).toHaveURL(/#guides\/judge-guide$/);
    await expect(title).toHaveText("Judge's guide");
    await expect(title).toBeInViewport();

    // ---- a section comes into view clear of the header, and again when it is asked for again ----
    const section = list.getByRole('link', { name: 'Marking deductions', exact: true });
    const heading = text.getByRole('heading', { name: 'Marking deductions', exact: true });
    await section.click();
    await expect(page).toHaveURL(/#guides\/judge-guide\/marking-deductions$/);
    await expect.poll(() => underHeader(page, heading)).toBe(true);
    await expect(section).toBeInViewport(); // the list keeps its place

    // ---- Scroll to top stays in view, and leaves the address as it is ----
    await expect(top).toBeInViewport({ ratio: 1 });
    await top.click();
    await expect.poll(() => scrolled(page)).toBe(0);
    await expect(page).toHaveURL(/#guides\/judge-guide\/marking-deductions$/);
    await section.click();
    await expect.poll(() => underHeader(page, heading)).toBe(true);

    // ---- a link in the text comes to its section again too ----
    const ask = text.getByRole('link', { name: 'Asking the head judge to reopen' });
    const asking = text.getByRole('heading', { name: 'Asking the head judge to reopen' });
    await ask.click();
    await expect.poll(() => underHeader(page, asking)).toBe(true);
    await ask.click();
    await expect.poll(() => underHeader(page, asking)).toBe(true);

    // ---- a link in the text leads to the other guide, and Back returns to the place it was read at ----
    await page.goto(server.url + '/admin#guides/operator-guide');
    await expect(title).toHaveText("Organizer's guide");
    const update = text.locator('a[href="#guides/competition-setup/updating-the-program"]');
    await update.scrollIntoViewIfNeeded();
    const place = await scrolled(page);
    expect(place).toBeGreaterThan(500);
    await update.click();
    await expect(title).toHaveText('Competition setup guide');
    await expect.poll(() => underHeader(page, text.getByRole('heading', { name: 'Updating the program' }))).toBe(true);
    const further = await scrolled(page);
    await page.goBack();
    await expect(title).toHaveText("Organizer's guide");
    await expect.poll(() => scrolled(page)).toBe(place);
    await page.goForward();
    await expect.poll(() => scrolled(page)).toBe(further);
    // Back from another page as well.
    await page.getByTestId('nav-about').click();
    await expect(page.getByTestId('about')).toBeVisible();
    await page.goBack();
    await expect(title).toHaveText('Competition setup guide');
    await expect.poll(() => scrolled(page)).toBe(further);
    // And from outside the application, which has been loaded anew since.
    await page.evaluate((y) => window.scrollTo(0, y), further - 300);
    await page.getByTestId('brand').click();
    await expect(page).toHaveURL(server.url + '/');
    await page.goBack();
    await expect(title).toHaveText('Competition setup guide');
    await expect.poll(() => scrolled(page)).toBe(further - 300);
    // The entries before it have kept theirs.
    await page.goBack();
    await expect(title).toHaveText("Organizer's guide");
    await expect.poll(() => scrolled(page)).toBe(place);
    await page.goForward();
    await expect(title).toHaveText('Competition setup guide');
    // A new entry that takes the number of one gone back from has no place yet.
    await page.goBack();
    await expect(title).toHaveText("Organizer's guide");
    await list.getByRole('link', { name: 'Competition setup guide', exact: true }).click();
    await expect(title).toHaveText('Competition setup guide');
    await expect.poll(() => scrolled(page)).toBe(0);

    // ---- nothing is wider than the page, whatever the guide's tables and commands hold ----
    for (const guide of ['relay-host', 'ruleset-format', 'rehearsal']) {
      await page.goto(server.url + '/admin#guides/' + guide);
      await expect(list.locator('[aria-current="page"]')).toHaveAttribute('href', '#guides/' + guide);
      expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth), guide).toBeLessThanOrEqual(0);
    }

    // ---- in Chinese the page says that the guides are in English ----
    await expect(page.getByTestId('guides-english')).toHaveCount(0);
    await page.getByTestId('language').selectOption('zh');
    await expect(page.getByTestId('guides-english')).toBeVisible();
  });
});

test('organizer: the guides searched', async ({ browser }) => {
  await withAdmin(browser, 18293, '#guides', async (page) => {
    const search = page.getByTestId('guide-search');
    const list = page.getByTestId('guide-list');
    const results = page.getByTestId('guide-results');
    const text = page.getByTestId('guide-text');
    const title = text.getByRole('heading', { level: 1 });

    // ---- a third-level heading of a guide that is not open, whatever the case ----
    await page.goto(page.url().replace(/#.*/, '#guides/judge-guide'));
    await expect(title).toHaveText("Judge's guide");
    await search.fill('SWAPPING a dev');
    await expect(list).toHaveCount(0);
    await expect(results.getByRole('heading')).toHaveText(["Organizer's guide"]);
    const found = results.getByRole('link');
    await expect(found).toHaveCount(1);
    await expect(found).toContainText('Swapping a device');
    await expect(found).toContainText('During the day');
    await found.click();
    await expect(page).toHaveURL(/#guides\/operator-guide\/swapping-a-device$/);
    await expect(title).toHaveText("Organizer's guide");
    await expect.poll(() => underHeader(page, text.getByRole('heading', { name: 'Swapping a device' }))).toBe(true);
    await expect(found).toBeVisible(); // the results stay, for the next to be tried

    // ---- words in bold, after the headings; again after scrolling away ----
    await search.fill('backup');
    await expect(results.getByRole('heading').first()).toHaveText("Organizer's guide");
    const kinds = await results.getByRole('link').evaluateAll((els) => els.map((e) => [e.closest('section')!.querySelector('h3')!.textContent, /\/bold-\d+$/.test(e.getAttribute('href')!)] as const));
    for (let i = 1; i < kinds.length; i++) if (kinds[i][0] === kinds[i - 1][0]) expect(Number(kinds[i][1])).toBeGreaterThanOrEqual(Number(kinds[i - 1][1]));
    await search.fill('merged');
    await expect(page.getByTestId('guide-nothing')).toBeVisible(); // it stands in the text alone
    await search.fill('relay keys');
    await expect(results.getByRole('link').first()).toHaveAttribute('href', /\/bold-\d+$/);
    const bold = results.getByRole('link').first();
    const id = 'guide-' + (await bold.getAttribute('href'))!.split('/').pop();
    await bold.click();
    await expect.poll(() => underHeader(page, page.locator('#' + id))).toBe(true);
    await page.getByTestId('guides-top').click();
    await expect.poll(() => scrolled(page)).toBe(0);
    await bold.click();
    await expect.poll(() => underHeader(page, page.locator('#' + id))).toBe(true);

    // ---- nothing found is said, and an emptied box brings the list back ----
    await search.fill('zzz');
    await expect(page.getByTestId('guide-nothing')).toBeVisible();
    await search.fill('');
    await expect(list).toBeVisible();
    await expect(results).toHaveCount(0);
  });
});

test('organizer: the guides beside an unsaved card, in a tab of their own', async ({ browser }) => {
  await withAdmin(browser, 18296, '#settings', async (page, server) => {
    const guide = page.getByTestId('nav-guides');
    const code = page.getByTestId('join-code');
    const dialog = page.getByTestId('leave-dialog');
    await expect(guide.getByTestId('nav-guides-tab')).toHaveCount(0);
    await code.fill('4711');
    await expect(guide.getByTestId('nav-guides-tab')).toBeVisible();

    // ---- a new tab, signed in, and the card as it was ----
    const opened = page.context().waitForEvent('page');
    await guide.click();
    const tab = await opened;
    await expect(tab.getByTestId('guide-text').getByRole('heading', { level: 1 })).toHaveText("Organizer's guide");
    await expect(dialog).toHaveCount(0);
    await expect(page).toHaveURL(/#settings$/);
    await expect(code).toHaveValue('4711');

    // ---- the same tab when it is pressed again ----
    await tab.getByTestId('guide-list').getByRole('link', { name: "Judge's guide", exact: true }).click();
    await expect(tab).toHaveURL(/#guides\/judge-guide$/);
    await guide.click();
    await expect(tab).toHaveURL(/#guides$/);
    expect(page.context().pages()).toHaveLength(2);
    await expect(code).toHaveValue('4711');
    await tab.close();

    // ---- a typed address asks, and so does the link while a new tab could not load ----
    await page.goto(server.url + '/admin#guides');
    await expect(dialog).toBeVisible();
    await page.getByTestId('leave-stay').click();
    await server.stop();
    await expect(page.getByTestId('offline-banner')).toBeVisible({ timeout: 20_000 });
    await expect(guide.getByTestId('nav-guides-tab')).toHaveCount(0);
    await guide.click();
    await expect(dialog).toBeVisible();
    await page.getByTestId('leave-go').click();
    await expect(page.getByTestId('guide-text')).toBeVisible();
    expect(page.context().pages()).toHaveLength(1);
  });
});

test('organizer: a page opens at its top, whatever page was scrolled before it', async ({ browser }) => {
  await withAdmin(browser, 18305, '#guides', async (page) => {
    const down = async () => {
      await page.mouse.move(900, 500);
      await page.mouse.wheel(0, 700);
      await expect.poll(() => scrolled(page)).toBeGreaterThan(300);
      return scrolled(page);
    };
    const organizer = page.getByTestId('organizer');
    await down();
    await page.getByTestId('nav-roster').click();
    await expect(organizer).toHaveAttribute('data-page', 'roster');
    await expect.poll(() => scrolled(page)).toBe(0);
    const place = await down();
    await page.getByTestId('nav-settings').click();
    await expect(organizer).toHaveAttribute('data-page', 'settings');
    await expect.poll(() => scrolled(page)).toBe(0);

    // ---- Back still leads to the place the page was left at ----
    await page.goBack();
    await expect(organizer).toHaveAttribute('data-page', 'roster');
    await expect.poll(() => scrolled(page)).toBe(place);

    // ---- an address that names a part of the page still brings it into view ----
    await page.evaluate(() => { location.hash = '#rulesets'; });
    await expect(organizer).toHaveAttribute('data-page', 'setup');
    await expect.poll(() => underHeader(page, page.locator('#rulesets'))).toBe(true);

    // ---- and a page left by the question about an unsaved card opens at its top too ----
    await page.getByTestId('nav-settings').click();
    await page.getByTestId('join-code').fill('4711');
    await down();
    await page.getByTestId('nav-roster').click();
    await page.getByTestId('leave-go').click();
    await expect(organizer).toHaveAttribute('data-page', 'roster');
    await expect.poll(() => scrolled(page)).toBe(0);
  });
});

test('organizer: the guides first opened while the server is away', async ({ browser }) => {
  await withAdmin(browser, 18299, '', async (page, server) => {
    await server.stop();
    await expect(page.getByTestId('offline-banner')).toBeVisible({ timeout: 20_000 });
    await page.getByTestId('nav-guides').click();
    const title = page.getByTestId('guide-text').getByRole('heading', { level: 1 });
    await expect(title).toHaveText("Organizer's guide");
    await expect(page.locator('.org-main')).toHaveCSS('opacity', '1');
    await page.getByTestId('guide-list').getByRole('link', { name: 'Backups, restore and the machine swap', exact: true }).click();
    await expect(title).toHaveText('Backups, restore and the machine swap');
  });
});

test('organizer: guides that could not be loaded are, once the server is back', async ({ browser }) => {
  test.setTimeout(120_000);
  const server = new Server(18302);
  const context = await browser.newContext({ viewport: laptop });
  try {
    await context.route('**/guides.json', (r) => r.abort());
    const page = await openAdmin(server, context, '#guides');
    await expect(page.getByTestId('guides-missing')).toBeVisible({ timeout: 15_000 });
    await context.unroute('**/guides.json');
    await server.restart();
    await expect(page.getByTestId('guide-text')).toBeVisible({ timeout: 30_000 });
    await expect(page.getByTestId('guides-missing')).toHaveCount(0);

    // A fetch given up late takes nothing away from what a later one brought.
    let late: Route | null = null;
    await context.route('**/guides.json', (r) => { if (late) return r.continue(); late = r; });
    await page.reload();
    await expect.poll(() => !!late).toBe(true);
    await server.restart();
    await expect(page.getByTestId('guide-text')).toBeVisible({ timeout: 30_000 });
    const failed = page.waitForEvent('requestfailed', (r) => r.url().endsWith('/guides.json'));
    await late!.abort();
    await failed;
    await page.waitForTimeout(300);
    await expect(page.getByTestId('guide-text')).toBeVisible();
  } finally {
    await context.close();
    await server.dispose();
  }
});
