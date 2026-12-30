// The organizer application saved one way (20.19): card by card, whatever is
// changed in a card waiting for its Save. What an unsaved card shows, what is
// said of a save made and of one refused, what another organizer changes
// meanwhile, and the question before unsaved cards are left. And what the
// server names (a status, a rating, an alert's kind, a command's kind, a
// theme) shown in the organizer's language (20.5).
import { test, expect, type Browser, type BrowserContext, type Locator, type Page } from '@playwright/test';
import { Server, device, joinInfo, openAdmin } from './server';

const laptop = { width: 1366, height: 768 };

/** The organizer application over the sample competition, at an address of its own, for one test. */
async function admin(browser: Browser, address: string, run: (page: Page, server: Server, context: BrowserContext) => Promise<void>): Promise<void> {
  const server = new Server(18216);
  const context = await browser.newContext({ viewport: laptop });
  try {
    const page = await openAdmin(server, context, address);
    await expect(page.getByTestId('connection')).toHaveAttribute('data-state', 'connected', { timeout: 15_000 });
    await run(page, server, context);
  } finally {
    await context.close();
    await server.dispose();
  }
}

const unsaved = (card: Locator) => expect(card).toHaveAttribute('data-unsaved', 'yes');
const settled = (card: Locator) => expect(card).toHaveAttribute('data-unsaved', 'no');
const border = (card: Locator) => card.evaluate((el) => { const s = getComputedStyle(el); return [s.borderTopStyle, s.borderRightStyle, s.borderBottomStyle, s.borderLeftStyle].join(' '); });

test('organizer: a card waits for its Save, and says what became of it', async ({ browser }) => {
  await admin(browser, '#settings', async (page, server, context) => {
    const display = page.getByTestId('display-settings');
    const save = page.getByTestId('display-settings-save');
    const discard = page.getByTestId('display-settings-discard');
    const rank = page.getByTestId('setting-display-rank');
    // A second organizer's page, which shows what the server holds.
    const other = await context.newPage();
    await other.goto(server.url + '/admin#settings');
    await expect(other.getByTestId('setting-display-rank')).toBeChecked();

    // ---- unsaved: the border is dashed on every side, nothing moves, nothing is sent ----
    await settled(display);
    await expect(save).toBeDisabled();
    await expect(discard).toHaveCount(0);
    expect(await border(display)).toBe('solid solid solid solid');
    await rank.scrollIntoViewIfNeeded();
    const before = await rank.boundingBox();
    await rank.uncheck();
    await unsaved(display);
    expect(await border(display)).toBe('dashed dashed dashed dashed');
    expect(await rank.boundingBox()).toEqual(before);
    await expect(save).toBeEnabled();
    await expect(other.getByTestId('setting-display-rank')).toBeChecked();
    // Put back by hand, it is no longer unsaved; nor once discarded.
    await rank.check();
    await settled(display);
    await rank.uncheck();
    await page.getByTestId('setting-display-language').selectOption('zh');
    await discard.click();
    await settled(display);
    await expect(rank).toBeChecked();
    await expect(page.getByTestId('setting-display-language')).toHaveValue('en');

    // ---- saved: a box, a list and a number together, said for three seconds ----
    await rank.uncheck();
    await page.getByTestId('setting-display-language').selectOption('zh');
    await page.getByTestId('setting-display-seconds').fill('');
    await expect(save).toBeDisabled(); // an emptied number is not zero
    await page.getByTestId('setting-display-seconds').fill('12');
    await save.click();
    await settled(display);
    await expect(page.getByTestId('note-saved')).toHaveText(/Changes saved\./);
    await expect(other.getByTestId('setting-display-rank')).not.toBeChecked();
    await expect(other.getByTestId('setting-display-language')).toHaveValue('zh');
    await expect(other.getByTestId('setting-display-seconds')).toHaveValue('12');
    await expect(page.getByTestId('note-saved')).toHaveCount(0, { timeout: 6_000 });

    // ---- another organizer changes another field, and then the one being edited ----
    const seconds = page.getByTestId('setting-auto-advance-seconds');
    await seconds.fill('30');
    await other.getByTestId('setting-abandon').fill('90');
    await other.getByTestId('judging-settings-save').click();
    await expect(page.getByTestId('setting-abandon')).toHaveValue('90');
    await expect(seconds).toHaveValue('30');
    await expect(page.getByTestId('note-elsewhere:judging')).toHaveCount(0);
    await other.getByTestId('setting-auto-advance-seconds').fill('15');
    await other.getByTestId('judging-settings-save').click();
    await expect(page.getByTestId('note-elsewhere:judging')).toContainText('changed elsewhere to 15. Your change is kept.');
    await expect(seconds).toHaveValue('30');
    await page.getByTestId('judging-settings-discard').click();
    await expect(seconds).toHaveValue('15');
    await expect(page.getByTestId('note-elsewhere:judging')).toHaveCount(0);
    // Nothing is said when the other organizer's value is the one entered.
    await seconds.fill('20');
    await other.getByTestId('setting-auto-advance-seconds').fill('20');
    await other.getByTestId('judging-settings-save').click();
    await settled(page.getByTestId('judging-settings'));
    await expect(page.getByTestId('note-elsewhere:judging')).toHaveCount(0);

    // ---- the thresholds are saved in part, and an emptied one is not zero ----
    await page.getByTestId('threshold-unacked_failing').fill('');
    await expect(page.getByTestId('thresholds-save')).toBeDisabled();
    await page.getByTestId('threshold-unacked_failing').fill('7');
    await page.getByTestId('thresholds-save').click();
    await settled(page.getByTestId('thresholds'));
    await expect(other.getByTestId('threshold-unacked_failing')).toHaveValue('7', { timeout: 15_000 });

    // ---- the competition's name follows the server, and a theme saved here keeps it ----
    await other.getByTestId('comp-name').fill('Lakeside Open');
    await other.getByTestId('competition-save').click();
    await expect(page.getByTestId('comp-name')).toHaveValue('Lakeside Open');
    await page.getByTestId('comp-theme').selectOption('green');
    await page.getByTestId('competition-save').click();
    await expect(page.locator('html')).toHaveAttribute('data-theme', 'green');
    await expect(page.getByTestId('org-competition')).toHaveText('Lakeside Open');
  });
});

test('organizer: leaving unsaved cards is asked about, and the history keeps its order', async ({ browser }) => {
  await admin(browser, '#timing', async (page, server) => {
    const dialog = page.getByTestId('leave-dialog');
    const code = page.getByTestId('join-code');
    const at = (address: string) => expect(page).toHaveURL(new RegExp('/admin#' + address + '$'));
    await expect(page.getByTestId('timing-settings')).toBeVisible();
    await page.getByTestId('nav-settings').click();
    await expect(code).toHaveValue('');

    // An address that only scrolls does not ask.
    await code.fill('4711');
    await page.goto(server.url + '/admin#settings/backups');
    await expect(dialog).toHaveCount(0);
    await expect(code).toHaveValue('4711');
    await page.goBack();
    await at('settings');

    // Declined after a link, Back and a typed address: the page and what was typed stay, and Back leads where it did.
    for (const away of [
      () => page.getByTestId('nav-ops').click(),
      () => page.goBack(),
      () => page.goto(server.url + '/admin#audit'),
    ]) {
      await away();
      await expect(page.getByTestId('leave-cards').locator('li')).toHaveText(['Seat join code']);
      await page.getByTestId('leave-stay').click();
      await expect(dialog).toHaveCount(0);
      await at('settings');
      await expect(code).toHaveValue('4711');
      await page.getByTestId('join-code-card-discard').click();
      await page.goBack();
      await at('timing');
      await expect(page.getByTestId('timing-settings')).toBeVisible();
      await page.getByTestId('nav-settings').click();
      await code.fill('4711');
    }
    // Escape stays too, and so does Back pressed while the dialog is open after a link.
    await page.getByTestId('nav-ops').click();
    await expect(dialog).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(dialog).toHaveCount(0);
    await at('settings');
    await page.getByTestId('nav-ops').click();
    await expect(dialog).toBeVisible();
    await page.goBack();
    await expect(dialog).toHaveCount(0);
    await expect(code).toHaveValue('4711');

    // Signing out and the product's name ask as well; reloading brings up the browser's own warning.
    await page.getByTestId('sign-out').click();
    await page.getByTestId('leave-stay').click();
    await page.getByTestId('brand').click();
    await page.getByTestId('leave-stay').click();
    await expect(code).toHaveValue('4711');
    const warned = page.waitForEvent('dialog');
    await page.evaluate(() => { window.setTimeout(() => location.reload()); });
    const warning = await warned;
    expect(warning.type()).toBe('beforeunload');
    await warning.dismiss();
    await expect(code).toHaveValue('4711');

    // Left without saving: the page asked for opens and the change is gone.
    await page.getByTestId('nav-ops').click();
    await page.getByTestId('leave-go').click();
    await expect(page.getByTestId('ops')).toBeVisible();
    await page.getByTestId('nav-settings').click();
    await expect(code).toHaveValue('');
    // A tab inside a page is asked about too.
    await page.getByTestId('nav-results').click();
    await page.getByTestId('results-tab-all-around').click();
    await page.getByTestId('aa-enabled').check();
    await page.getByTestId('results-tab-standings').click();
    await page.getByTestId('leave-stay').click();
    await expect(page.getByTestId('aa-enabled')).toBeChecked();
    await page.getByTestId('brand').click();
    await page.getByTestId('leave-go').click();
    await expect(page).toHaveURL(server.url + '/');
  });
});

test('organizer: the cards of the events board', async ({ browser }) => {
  await admin(browser, '#events', async (page, server) => {
    const dialog = page.getByTestId('leave-dialog');

    // ---- a ring's name and planned start: two commands, one undo ----
    const ring2 = page.getByTestId('ring-ring-2');
    await ring2.getByTestId('ring-name').fill('East Hall');
    await ring2.getByTestId('ring-start').fill('2030-05-04T09:30');
    await page.getByTestId('ring-ring-2-save').click();
    await settled(ring2);
    await expect(page.getByTestId('note-saved')).toBeVisible();
    await page.getByTestId('undo').click();
    await expect(ring2.getByTestId('ring-name')).toHaveValue('Ring 2');
    await expect(ring2.getByTestId('ring-start')).toHaveValue('');
    await expect(page.getByTestId('undo')).toHaveCount(0);

    // ---- a planned start with a digit too many in its year cannot be saved, and the card is not stuck with it ----
    const start = ring2.getByTestId('ring-start');
    await start.click({ position: { x: 8, y: 8 } });
    await page.keyboard.type('1107');
    await page.keyboard.type('20261');
    await page.keyboard.press('ArrowRight');
    await page.keyboard.type('0900AM');
    await expect(start).toHaveValue('20261-11-07T09:00');
    await unsaved(ring2);
    await expect(page.getByTestId('ring-ring-2-save')).toBeDisabled();
    await page.getByTestId('ring-ring-2-discard').click();
    await start.fill('2030-05-04T09:30');
    await page.getByTestId('ring-ring-2-save').click();
    await settled(ring2);
    await page.getByTestId('undo').click();
    await expect(start).toHaveValue('');

    // ---- an event's card is a card of its own, its fields saved as one and undone as one ----
    await page.getByTestId('event-beg-ds').getByTestId('event-open').click();
    const card = page.getByTestId('event-detail-beg-ds');
    await card.getByTestId('detail-name').fill('Beginner Dao');
    await card.getByTestId('detail-label-gender').selectOption('Male');
    await card.getByTestId('detail-pairing').uncheck();
    await unsaved(card);
    await settled(ring2);
    await page.getByTestId('event-detail-beg-ds-save').click();
    await settled(card);
    await expect(page.getByTestId('event-beg-ds')).toContainText('Beginner Dao');
    await page.getByTestId('undo').click();
    await expect(card.getByTestId('detail-name')).toHaveValue('Beginner Broadsword');
    await expect(card.getByTestId('detail-label-gender')).toHaveValue('');
    await expect(card.getByTestId('detail-pairing')).toBeChecked();

    // ---- moved to another ring, it takes with it what is not saved ----
    await card.getByTestId('detail-name').fill('Beginner Dao');
    await card.getByTestId('event-move').click();
    await page.getByTestId('move-dialog').getByTestId('move-ring-ring-1').click();
    await page.getByTestId('place-last').click();
    await expect(page.getByTestId('ring-ring-1').getByTestId('event-detail-beg-ds')).toBeVisible();
    await unsaved(card);
    await expect(card.getByTestId('detail-name')).toHaveValue('Beginner Dao');
    // Another event opened in its place, or the card closed, is asked about.
    await page.getByTestId('event-beg-gs').getByTestId('event-open').click();
    await expect(page.getByTestId('leave-cards').locator('li')).toHaveText(['Beginner Broadsword']);
    await page.getByTestId('leave-stay').click();
    await card.getByTestId('event-close').click();
    await page.getByTestId('leave-go').click();
    await expect(card).toHaveCount(0);
    await expect(page.getByTestId('event-beg-ds')).toContainText('Beginner Broadsword');

    // ---- a save refused: said at the card and below, and the card stays unsaved ----
    await page.getByTestId('event-adv-cq-m').getByTestId('event-open').click();
    const live = page.getByTestId('event-detail-adv-cq-m');
    await live.getByTestId('detail-style').fill('no-such-style');
    await page.getByTestId('event-detail-adv-cq-m-save').click();
    await expect(page.getByTestId('event-detail-adv-cq-m-refused')).toContainText('no-such-style');
    await expect(page.locator('[data-testid^="note-refused:"]')).toContainText('Advanced Changquan Male: changes not saved.');
    await expect(page.getByTestId('error')).toHaveCount(0);
    await unsaved(live);
    await page.getByTestId('event-detail-adv-cq-m-discard').click();
    await expect(page.locator('[data-testid^="note-refused:"]')).toHaveCount(0);

    // ---- a question answered no: nothing is sent and nothing is said ----
    await page.getByTestId('status-running').click();
    // Nobody is seated, and the start says so (19.12).
    await page.getByTestId('note-readiness').getByTestId('note-dismiss').click();
    const ring = (await joinInfo(server.url)).rings.find((r) => r.name === 'Ring 1')!;
    const head = await device(browser, 'head', laptop, `${server.url}/head?ring=${ring.id}&seat=${ring.seats.find((x) => x.label === 'Head judge')!.id}`);
    try {
      await expect(head.page.getByTestId('order').locator('.row.current')).toContainText('Aiden Calloway');
      await expect(page.getByTestId('event-adv-cq-m')).toContainText('on the floor');
      await live.getByTestId('detail-style').fill('jianshu');
      await page.getByTestId('event-detail-adv-cq-m-save').click();
      await page.getByTestId('guard-confirm').getByTestId('confirm-no').click();
      await unsaved(live);
      await expect(live.getByTestId('detail-style')).toHaveValue('jianshu');
      await expect(page.getByTestId('notes').locator('.notice')).toHaveCount(0);
      await expect(dialog).toHaveCount(0);
    } finally {
      await head.context.close();
    }
  });
});

test('organizer: a record added, undone and added again under the same name', async ({ browser }) => {
  await admin(browser, '#events', async (page) => {
    const error = page.getByTestId('error');
    const undo = page.getByTestId('undo');
    const addRing = async (name: string) => {
      await page.getByTestId('ring-new-name').fill(name);
      await page.getByTestId('ring-create').click();
    };
    // What an undo removes is not among the retired either (13.9).
    await page.getByTestId('show-retired').check();

    // ---- a ring renamed and another given its name: both are taken back ----
    const ring2 = page.getByTestId('ring-ring-2');
    await ring2.getByTestId('ring-name').fill('Main');
    await page.getByTestId('ring-ring-2-save').click();
    await settled(ring2);
    await addRing('Ring 2');
    const added = page.locator('section[data-testid^="ring-tpz-"]');
    await expect(added.getByTestId('ring-name')).toHaveValue('Ring 2');
    await undo.click();
    await expect(added).toHaveCount(0);
    await undo.click();
    await expect(ring2.getByTestId('ring-name')).toHaveValue('Ring 2');
    await expect(undo).toHaveCount(0);
    await expect(error).toHaveCount(0);

    // ---- an event: its key is free again ----
    const addEvent = async () => {
      await page.getByTestId('ring-ring-1').getByTestId('event-new').click();
      await page.getByTestId('event-name').fill('Staff Final');
      await page.getByTestId('event-create').click();
    };
    const event = page.locator('tr[id^="event-"]').filter({ hasText: 'Staff Final' });
    await addEvent();
    await expect(page.getByTestId('event-staff-final')).toBeVisible();
    await undo.click();
    await expect(event).toHaveCount(0);
    await addEvent();
    await expect(page.getByTestId('event-staff-final')).toBeVisible();
    await expect(error).toHaveCount(0);

    // ---- a ring: its name is free again, and that of one retired is not: it is reinstated instead (13.2) ----
    const ring9 = page.getByTestId('ring-ring-9');
    await addRing('Ring 9');
    await expect(ring9).toBeVisible();
    await undo.click();
    await expect(ring9).toHaveCount(0);
    await addRing('Ring 9');
    await expect(ring9).toBeVisible();
    await expect(error).toHaveCount(0);
    await ring9.getByTestId('ring-retire').click();
    await expect(ring9).toHaveClass(/retired/);
    await addRing('Ring 9');
    await expect(error).toContainText('the retired ring "Ring 9" has this name; reinstate it instead');
    await ring9.getByRole('button', { name: 'Reinstate' }).click();
    await expect(ring9.getByTestId('ring-retire')).toBeVisible();
    // The name a ring has given up is free, though its key is still taken.
    await ring9.getByTestId('ring-name').fill('West Hall');
    await page.getByTestId('ring-ring-9-save').click();
    await settled(ring9);
    await addRing('Ring 9');
    await expect(added.getByTestId('ring-name')).toHaveValue('Ring 9');
    await expect(error).toHaveCount(0);

    // ---- a competitor, entered in an event as they are added ----
    await page.getByTestId('nav-roster').click();
    await page.getByRole('checkbox', { name: 'show retired' }).check();
    const rows = page.getByTestId('competitors').locator('tbody tr').filter({ hasText: 'Rowan Ashdown' });
    const addCompetitor = async (key: string) => {
      await page.getByTestId('competitor-add').click();
      await page.getByTestId('form-name').fill('Rowan Ashdown');
      await page.getByTestId('form-key').fill(key);
      await page.getByTestId('form-enter-beg-ds').check();
      await page.getByTestId('form-save').click();
    };
    await addCompetitor('');
    await expect(page.getByTestId('competitor-form')).toHaveCount(0);
    await expect(rows).toHaveCount(1);
    await undo.click();
    await expect(rows).toHaveCount(0);
    await addCompetitor('rowan-ashdown');
    await expect(page.getByTestId('competitor-form')).toHaveCount(0);
    await expect(rows).toHaveCount(1);
    await expect(error).toHaveCount(0);
    // A key that was typed is refused when it is taken; one made from the name is not sent.
    await addCompetitor('rowan-ashdown');
    await expect(error).toContainText('"rowan-ashdown" is already used');
    await page.getByTestId('form-key').fill('');
    await page.getByTestId('form-save').click();
    await expect(page.getByTestId('competitor-form')).toHaveCount(0);
    await expect(rows).toHaveCount(2);
    await expect(error).toHaveCount(0);

    // ---- an entry: taken back, they can be entered again ----
    const card = page.getByTestId('competitor-form');
    const entries = card.getByTestId('entries').locator('tr');
    await page.getByTestId('edit-rowan-ashdown').click();
    for (let n = 0; n < 2; n++) {
      await page.getByTestId('enter-rowan-ashdown').selectOption({ label: 'Intermediate Daoshu' });
      await expect(entries).toHaveCount(2);
      if (n === 0) await undo.click();
      if (n === 0) await expect(entries).toHaveCount(1);
    }
    await expect(error).toHaveCount(0);
  });
});

test('organizer: the undo of an addition retires what is used since, and asks about an unsaved card', async ({ browser }) => {
  await admin(browser, '#events', async (page) => {
    const error = page.getByTestId('error');
    const undo = page.getByTestId('undo');
    const dialog = page.getByTestId('leave-dialog');
    const addRing = async (name: string) => {
      await page.getByTestId('nav-events').click();
      await page.getByTestId('ring-new-name').fill(name);
      await page.getByTestId('ring-create').click();
      await expect(undo).toHaveText('Undo: adding ' + name);
    };

    // ---- a ring given seats is retired, and nothing is said of it ----
    await addRing('Ring 7');
    await page.getByTestId('nav-rings').click();
    const seats7 = page.getByTestId('seats-ring-7');
    await seats7.getByTestId('judge-count').fill('5');
    await page.getByTestId('seats-ring-7-save').click();
    await expect(seats7.getByTestId('seat-table').locator('tbody tr')).not.toHaveCount(0);
    await settled(seats7);
    await undo.click();
    await expect(seats7).toHaveCount(0);
    await expect(undo).toHaveCount(0);
    await expect(error).toHaveCount(0);
    await page.getByTestId('nav-events').click();
    await page.getByTestId('show-retired').check();
    await expect(page.getByTestId('ring-ring-7')).toHaveClass(/retired/);

    // ---- a ring whose card is unsaved: the card would go with it (20.19) ----
    await addRing('Ring 8');
    const ring8 = page.getByTestId('ring-ring-8');
    await ring8.getByTestId('ring-name').fill('North Hall');
    await undo.click();
    await expect(page.getByTestId('leave-cards').locator('li')).toHaveText(['Ring 8']);
    await page.getByTestId('leave-stay').click();
    await expect(ring8.getByTestId('ring-name')).toHaveValue('North Hall');
    await unsaved(ring8);
    await undo.click();
    await page.getByTestId('leave-go').click();
    await expect(ring8).toHaveCount(0);
    await expect(undo).toHaveCount(0);
    // The same of its seats, on their page.
    await addRing('Ring 8');
    await page.getByTestId('nav-rings').click();
    const seats8 = page.getByTestId('seats-ring-8');
    await seats8.getByTestId('judge-count').fill('5');
    await undo.click();
    await expect(page.getByTestId('leave-cards').locator('li')).toHaveText(['Ring 8']);
    await page.getByTestId('leave-go').click();
    await expect(seats8).toHaveCount(0);
    // Another card that is unsaved stays as it is, and is not asked about.
    await addRing('Ring 8');
    const ring1 = page.getByTestId('ring-ring-1');
    await ring1.getByTestId('ring-name').fill('South Hall');
    await undo.click();
    await expect(ring8).toHaveCount(0);
    await expect(dialog).toHaveCount(0);
    await unsaved(ring1);
    await expect(error).toHaveCount(0);
  });
});

test('organizer: a retired competitor is reinstated, and an event only in a ring that is not retired', async ({ browser }) => {
  await admin(browser, '#roster', async (page) => {
    const error = page.getByTestId('error');
    const undo = page.getByTestId('undo');
    const card = page.getByTestId('competitor-form');
    const entry = page.getByTestId('entry-beg-ds/rowan-again');

    // Two records of one competitor, both entered in an event: the entry of the one to go is withdrawn, and stays with them (13.1).
    const name = page.getByTestId('form-name');
    for (const key of ['rowan', 'rowan-again']) {
      await page.getByTestId('competitor-add').click();
      await name.fill('Rowan Ashdown');
      await page.getByTestId('form-key').fill(key);
      await page.getByTestId('form-enter-beg-ds').check();
      await page.getByTestId('form-save').click();
      await expect(card).toHaveCount(0);
    }
    await page.getByTestId('edit-rowan-again').click();
    await entry.getByTestId('entry-withdraw').click();
    await expect(entry).toHaveClass(/retired/);
    await page.getByTestId('merge-rowan-again').click();
    await page.getByTestId('merge-into-search').fill('rowan ashdown');
    await page.getByTestId('merge-dialog').getByTestId('confirm-yes').click();
    await expect(page.getByTestId('competitor-rowan-again')).toHaveCount(0);

    // ---- retired, they take no entry: the event's card does not offer it (13.5) ----
    await page.getByTestId('nav-events').click();
    await page.getByTestId('event-beg-ds').getByTestId('event-open').click();
    const rows = page.getByTestId('event-detail-beg-ds').getByTestId('entries').locator('tr').filter({ hasText: 'Rowan Ashdown' });
    await expect(rows).toHaveCount(2);
    await expect(rows.getByTestId('entry-more')).toHaveCount(1);
    await expect(rows.getByTestId('entry-reinstate')).toHaveCount(0);

    // ---- reinstated on their card, with the entry as it was; undone, they are retired again ----
    await page.getByTestId('nav-roster').click();
    await page.getByRole('checkbox', { name: 'show retired' }).check();
    await page.getByTestId('edit-rowan-again').click();
    await expect(page.getByTestId('merge-rowan-again')).toHaveCount(0);
    await expect(entry.getByTestId('entry-reinstate')).toHaveCount(0);
    await page.getByTestId('reinstate-rowan-again').click();
    await expect(page.getByTestId('competitor-rowan-again')).not.toHaveClass(/retired/);
    await expect(page.getByTestId('merge-rowan-again')).toBeVisible();
    await expect(page.getByTestId('reinstate-rowan-again')).toHaveCount(0);
    await expect(entry).toHaveClass(/retired/);
    await expect(entry.getByTestId('entry-reinstate')).toBeVisible();
    await expect(undo).toHaveText('Undo: reinstating Rowan Ashdown');
    await undo.click();
    await expect(page.getByTestId('competitor-rowan-again')).toHaveClass(/retired/);
    await page.getByTestId('reinstate-rowan-again').click();
    await entry.getByTestId('entry-reinstate').click();
    await expect(entry).not.toHaveClass(/retired/);

    // ---- an event of a retired ring waits for its ring (13.2) ----
    await page.getByTestId('nav-events').click();
    await page.getByTestId('show-retired').check();
    await page.getByTestId('ring-new-name').fill('Ring 9');
    await page.getByTestId('ring-create').click();
    const ring9 = page.getByTestId('ring-ring-9');
    await ring9.getByTestId('event-new').click();
    await page.getByTestId('event-name').fill('Staff Final');
    await page.getByTestId('event-create').click();
    await page.getByTestId('event-staff-final').getByTestId('event-open').click();
    const event = page.getByTestId('event-detail-staff-final');
    await event.getByTestId('event-retire').click();
    await expect(event.getByTestId('event-reinstate')).toBeVisible();
    await ring9.getByTestId('ring-retire').click();
    await expect(event.getByTestId('event-reinstate')).toHaveCount(0);
    await ring9.getByRole('button', { name: 'Reinstate' }).click();
    await event.getByTestId('event-reinstate').click();
    await expect(event.getByTestId('event-retire')).toBeVisible();
    await expect(error).toHaveCount(0);
  });
});

test('organizer: the cards of the competitors and the seats', async ({ browser }) => {
  await admin(browser, '#roster', async (page, server, context) => {
    // ---- a search does not hide an unsaved card ----
    const row = page.getByTestId('competitor-s-101');
    await page.getByTestId('edit-s-101').click();
    await page.getByTestId('form-team').fill('Jade Crane');
    await page.getByTestId('roster-filter').fill('Priya');
    await expect(page.getByTestId('competitor-s-106')).toBeVisible();
    await expect(page.getByTestId('competitor-s-102')).toHaveCount(0);
    await expect(row).toBeVisible();
    await unsaved(page.getByTestId('competitor-form'));
    await page.getByTestId('competitor-form-discard').click();
    await expect(row).toHaveCount(0);

    // ---- a seat removed puts back every other unsaved change of the ring ----
    await page.getByTestId('nav-rings').click();
    const ring = page.getByTestId('seats-ring-1');
    const name = ring.getByTestId('judge-name').first();
    const layout = ring.getByTestId('layout-iwuf-2024');
    const rows = ring.getByTestId('seat-table').locator('tbody tr');
    await expect(rows.first()).toBeVisible(); // count() does not wait for the page to be drawn
    const seats = await rows.count();
    await name.fill('Judge Zhang');
    await layout.getByTestId('assign-1').selectOption('');
    await unsaved(ring);
    await unsaved(layout);
    await ring.getByTestId('judge-count').fill('9');
    await page.getByTestId('seats-ring-1-save').click();
    await expect(rows).toHaveCount(seats - 1);
    await settled(ring);
    await expect(name).toHaveValue('');
    await settled(layout);
    await expect(layout.getByTestId('assign-1')).toHaveValue('A1');
    // One another organizer removes does the same.
    const other = await context.newPage();
    await other.goto(server.url + '/admin#rings');
    await name.fill('Judge Zhang');
    await other.getByTestId('seats-ring-1').getByTestId('judge-count').fill('8');
    await other.getByTestId('seats-ring-1-save').click();
    await expect(rows).toHaveCount(seats - 2);
    await expect(name).toHaveValue('');
    await expect(page.getByTestId('notes').locator('.notice')).toHaveCount(0, { timeout: 6_000 });

    // ---- a removal refused, the seat being held, puts nothing back ----
    const info = (await joinInfo(server.url)).rings.find((r) => r.name === 'Ring 1')!;
    const judge = await device(browser, 'judge 8', laptop, `${server.url}/?ring=${info.id}&seat=${info.seats.find((x) => x.label === 'Judge 8')!.id}`);
    try {
      await expect(judge.page.getByTestId('shell')).toBeVisible();
      await name.fill('Judge Zhang');
      await ring.getByTestId('judge-count').fill('7');
      await page.getByTestId('seats-ring-1-save').click();
      await expect(page.getByTestId('seats-ring-1-refused')).toContainText('release it first');
      await expect(name).toHaveValue('Judge Zhang');
      await expect(rows).toHaveCount(seats - 2);
      // The count put back by hand, the name is saved.
      await ring.getByTestId('judge-count').fill('8');
      await page.getByTestId('seats-ring-1-save').click();
      await settled(ring);
      await expect(other.getByTestId('seats-ring-1').getByTestId('judge-name').first()).toHaveValue('Judge Zhang');
    } finally {
      await judge.context.close();
    }

    // ---- the sheet of seat codes takes the page's place, and asks ----
    await name.fill('Judge Li');
    await ring.getByTestId('seat-codes').click();
    await expect(page.getByTestId('leave-cards').locator('li')).toHaveText(['Ring 1']);
    await page.getByTestId('leave-go').click();
    await expect(page.getByTestId('print-codes')).toBeVisible();
  });
});

test('organizer: the server\'s words in the language chosen', async ({ browser }) => {
  await admin(browser, '', async (page, server) => {
    const ring1 = (await joinInfo(server.url)).rings.find((r) => r.name === 'Ring 1')!;
    // ---- a command is named in words, with the kind the log holds beside it ----
    await page.goto(server.url + '/admin#audit/ring/' + ring1.id);
    const created = page.getByTestId('audit-ring.create');
    await expect(created).toContainText('Ring created');
    await expect(created).toContainText('ring.create');

    // ---- in Chinese: the status, the themes, a break's name, a command, a rating, an alert's kind ----
    await expect(page.getByTestId('comp-status')).toHaveText('setup');
    await page.getByTestId('language').selectOption('zh');
    await expect(page.getByTestId('comp-status')).toHaveText('准备中');
    await expect(created).toContainText('创建场地');
    await expect(created).toContainText('ring.create');
    await page.getByTestId('nav-settings').click();
    await expect(page.getByTestId('comp-theme').locator('option')).toHaveText(['红色', '蓝色', '绿色', '深色']);
    await page.getByTestId('nav-ops').click();
    const timed = page.getByTestId('timing-ring-' + ring1.id);
    await timed.getByTestId('break-new').click();
    await expect(timed.getByTestId('break-label')).toHaveValue('午休');
    const tablet = await device(browser, 'judge 1', { width: 1024, height: 768 }, `${server.url}/?ring=${ring1.id}&seat=${ring1.seats.find((x) => x.label === 'Judge 1')!.id}`);
    try {
      await expect(tablet.page.getByTestId('shell')).toBeVisible();
      await page.getByTestId('ops-tab-devices').click();
      await expect(page.locator('tr[data-testid^="device-"] .rating').first()).toHaveText('良好', { timeout: 30_000 });
      await page.getByTestId('status-running').click();
      await expect(page.getByTestId('comp-status')).toHaveText('进行中');
    } finally {
      await tablet.context.close();
    }
    await page.getByTestId('ops-tab-alerts').click();
    await expect(page.getByTestId('alerts').locator('.alert strong').first()).toHaveText('设备状况', { timeout: 90_000 });
  });
});
