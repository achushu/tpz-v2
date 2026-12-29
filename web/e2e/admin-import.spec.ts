// The competition comes from a file (2.1, 2.3, 2.4, 2.11): from an empty
// location through the basic file to an entry added by hand, and a label
// misspelt in a file, seen in the preview and put right after it was applied.
import { test, expect, type Browser, type Page } from '@playwright/test';
import { resolve } from 'node:path';
import { Server, root, signIn } from './server';

/** The organizer application over an empty location, signed in, for one test. */
async function empty(browser: Browser, port: number, run: (page: Page) => Promise<void>): Promise<void> {
  const server = new Server(port);
  const context = await browser.newContext({ viewport: { width: 1366, height: 768 } });
  try {
    await server.start();
    const page = await context.newPage();
    page.on('pageerror', (e) => console.log(`page error: ${e.message}`));
    await page.goto(server.url + '/admin');
    await signIn(page);
    await expect(page.getByTestId('connection')).toHaveAttribute('data-state', 'connected', { timeout: 15_000 });
    await run(page);
  } finally {
    await context.close();
    await server.dispose();
  }
}

test('organizer: a competition built by hand from the basic file', async ({ browser }) => {
  await empty(browser, 18244, async (page) => {
    // ---- with no competition: the import and the rulesets, and one line on the pages that need one ----
    const setup = page.getByTestId('setup');
    await expect(setup.getByTestId('import').locator('h2')).toHaveText('Import Competition');
    await expect(setup.getByTestId('rulesets')).toBeVisible();
    for (const later of ['address', 'getting-ready', 'reset', 'preview']) await expect(setup.getByTestId(later), later).toHaveCount(0);
    await page.getByTestId('nav-settings').click();
    await expect(page.getByTestId('account')).toBeVisible();
    expect(await page.getByTestId('settings').locator('> section').evaluateAll((cards) => cards.map((c) => c.getAttribute('data-testid')))).toEqual(['account']);
    // The program's version and its update are there without a competition.
    await page.getByTestId('nav-about').click();
    await expect(page.getByTestId('update')).toBeVisible();
    for (const p of ['roster', 'events', 'rings']) {
      await page.getByTestId('nav-' + p).click();
      await expect(page.getByTestId('no-competition')).toHaveText('Import a competition file first');
    }
    await page.getByTestId('no-competition').getByRole('link').click();
    await expect(page.getByTestId('import-file')).toBeInViewport();

    // ---- a file that cannot be read has its problem said once, and nothing to confirm ----
    await page.getByTestId('import-file').setInputFiles({ name: 'broken.yaml', mimeType: 'application/yaml', buffer: Buffer.from('format: tpz-competition\nversion: 1\nrings: 5\n') });
    await expect(page.getByTestId('check-result').getByRole('listitem')).toHaveText(['line 3: rings: got number, want array']);
    await expect(page.getByTestId('import-file')).toBeEnabled();
    await expect(page.getByTestId('preview')).toHaveCount(0);

    // ---- one without a competition's name cannot make one ----
    await page.getByTestId('import-file').setInputFiles({ name: 'unnamed.yaml', mimeType: 'application/yaml', buffer: Buffer.from('format: tpz-competition\nversion: 1\nrings:\n  - { key: ring-1, name: "Ring 1" }\n') });
    await expect(page.getByTestId('check-result').getByRole('listitem')).toContainText(['the file must name one']);
    await expect(page.getByTestId('import-apply')).toBeDisabled();

    // ---- the basic file makes it: chosen, it is previewed at once ----
    await page.getByTestId('import-file').setInputFiles(resolve(root, 'examples', 'basic-competition.yaml'));
    await expect(page.getByTestId('preview-created')).toContainText('New Competition');
    await page.getByTestId('import-apply').click();
    await expect(page.getByTestId('org-competition')).toHaveText('New Competition');
    await expect(setup.getByTestId('getting-ready')).toBeVisible();

    // ---- the rest is added by hand: the name, a ring, an event, a competitor and their entry ----
    await page.getByTestId('nav-settings').click();
    await page.getByTestId('comp-name').fill('Lakeside Open');
    await page.getByTestId('competition-save').click();
    await expect(page.getByTestId('org-competition')).toHaveText('Lakeside Open');
    await page.getByTestId('nav-events').click();
    await page.getByTestId('ring-new-name').fill('Ring A');
    await page.getByTestId('ring-create').click();
    await page.getByTestId('ring-ring-a').getByTestId('event-new').click();
    await page.getByTestId('event-name').fill('Beginner Changquan');
    await page.getByTestId('event-ruleset').selectOption('uswu-ten-point/2');
    await page.getByTestId('event-create').click();
    await expect(page.getByTestId('event-beginner-changquan')).toBeVisible();
    await page.getByTestId('nav-roster').click();
    await page.getByTestId('competitor-add').click();
    await page.getByTestId('form-name').fill('Late Arrival');
    await page.getByTestId('form-gender').selectOption('Female');
    await page.getByTestId('form-save').click();
    await page.getByTestId('edit-late-arrival').click();
    await page.getByTestId('enter-late-arrival').selectOption({ label: 'Beginner Changquan' });
    await expect(page.getByTestId('entered-beginner-changquan')).toBeVisible();
    await expect(page.getByTestId('error')).toHaveCount(0);
  });
});

test('organizer: a misspelt label is counted in the preview and put right in the event\'s card', async ({ browser }) => {
  await empty(browser, 18247, async (page) => {
    const file = `format: tpz-competition
version: 1
competition: { name: "Label Cup", theme: red }
rings:
  - { key: ring-1, name: "Ring 1" }
competitors:
  - { key: c1, name: "Li Na", gender: Female }
  - { key: c2, name: "Wei Zhang", gender: Male }
events:
  - { key: cq-f, name: "Changquan Female", ring: ring-1, ruleset: { id: uswu-ten-point, version: 2 }, labels: { gender: Female } }
  - { key: cq-m, name: "Changquan Male", ring: ring-1, ruleset: { id: uswu-ten-point, version: 2 }, labels: { gender: mael } }
`;
    const choose = () => page.getByTestId('import-file').setInputFiles({ name: 'label-cup.yaml', mimeType: 'application/yaml', buffer: Buffer.from(file) });
    await choose();
    await expect(page.getByTestId('check-result')).toContainText('no problems');
    const labels = page.getByTestId('new-labels');
    for (const counted of ['Female (2)', 'Male (1)', 'mael (1)']) await expect(labels).toContainText(counted);
    await page.getByTestId('import-apply').click();
    await expect(page.getByTestId('import-done')).toBeVisible();

    await page.goto(page.url().replace(/#.*|$/, '#events/cq-m'));
    const gender = page.getByTestId('detail-label-gender');
    await expect(gender).toHaveValue('mael');
    await gender.selectOption('Male');
    await page.getByTestId('event-detail-cq-m-save').click();
    await expect(page.getByTestId('event-detail-cq-m')).toHaveAttribute('data-unsaved', 'no');
    await expect(gender).toHaveValue('Male');

    // The old file would bring the mistake back, and the preview says so.
    await page.getByTestId('nav-setup').click();
    await choose();
    // The changes are folded away until they are asked for.
    const change = page.getByTestId('item-event-cq-m');
    await expect(change).toBeHidden();
    await page.getByTestId('preview-changes').locator('summary').click();
    await expect(change).toBeVisible();
    await expect(change).toContainText('mael');
    await expect(page.getByTestId('item-event-cq-m')).toHaveAttribute('data-action', 'change');
  });
});
