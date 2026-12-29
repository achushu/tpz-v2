// The competitor's card under their row of the roster (13.1, 20.22), with the
// events they are entered in, each withdrawn and reinstated there (13.5); and
// the row of an event or an entry that pulses when its place in the order has
// changed (20.23).
import { resolve } from 'node:path';
import { test, expect, type Locator } from '@playwright/test';
import { Server, openAdmin, root } from './server';

const shot = (name: string) => resolve(root, 'web', 'test-results', name);

test('organizer: a competitor is edited in a card under their row, and withdrawn from one event', async ({ browser }) => {
  test.setTimeout(120_000);
  const server = new Server(18276);
  const context = await browser.newContext({ viewport: { width: 1366, height: 768 } });
  try {
    const page = await openAdmin(server, context, '#roster');
    const row = page.getByTestId('competitor-s-301');
    const card = page.getByTestId('competitor-form');
    const undo = page.getByTestId('undo');
    const event = (key: string) => card.getByTestId('entry-' + key + '/s-301');
    const all = ['Beginner Changquan Youth', 'Beginner Broadsword', 'Beginner Nanquan'];

    // ---- a click on the row opens the card right under it, and closes it; one card is open at a time ----
    await row.locator('td').nth(1).click();
    await expect(page.locator('tr[data-testid="competitor-s-301"] + tr').getByTestId('competitor-form')).toBeVisible();
    await expect(page.locator('.modal')).toHaveCount(0);
    await row.locator('td').nth(1).click();
    await expect(card).toHaveCount(0);
    await page.getByTestId('edit-s-302').click();
    await row.locator('td').nth(1).click();
    await expect(card).toHaveCount(1);
    await expect(card.getByRole('heading', { level: 2 })).toHaveText('Amara Nwosu');

    // ---- Save is there once something differs, and the card follows the save and its undo ----
    const team = card.getByTestId('form-team');
    const before = await team.inputValue();
    await expect(card.getByTestId('competitor-form-save')).toBeDisabled();
    await team.fill('Another Team');
    await card.getByTestId('competitor-form-save').click();
    await expect(row).toContainText('Another Team');
    await expect(card.getByTestId('competitor-form-save')).toBeDisabled();
    await undo.click();
    await expect(row).not.toContainText('Another Team');
    await expect(team).toHaveValue(before);
    await expect(undo).toHaveCount(0);

    // ---- every event is listed; one is withdrawn, what was typed staying ----
    await expect(card.getByTestId('entries').getByRole('link')).toHaveText(all);
    await team.fill('Not saved yet');
    await page.screenshot({ path: shot('competitor-card.png') });
    await event('beg-ds').getByTestId('entry-withdraw').click();
    await expect(event('beg-ds')).toHaveClass(/retired/);
    await expect(row.locator('.entered a')).toHaveText(['Beginner Changquan Youth', 'Beginner Nanquan']);
    await expect(card.getByTestId('entries').getByRole('link')).toHaveText(all);
    await expect(undo).toHaveText('Undo: withdrawal of Amara Nwosu');
    await expect(team).toHaveValue('Not saved yet');
    await undo.click();
    await expect(row.locator('.entered a')).toHaveText(all);
    // Withdrawn, the event is put back from the same place.
    await event('beg-ds').getByTestId('entry-withdraw').click();
    await event('beg-ds').getByTestId('entry-reinstate').click();
    await expect(row.locator('.entered a')).toHaveText(all);
    await expect(undo).toHaveText('Undo: reinstating Amara Nwosu');
    await expect(page.getByTestId('error')).toHaveCount(0);
  } finally {
    await context.close();
    await server.dispose();
  }
});

test('organizer: the row of an event or a competitor moved in the order pulses, and no other', async ({ browser }) => {
  test.setTimeout(120_000);
  const server = new Server(18280);
  const context = await browser.newContext({ viewport: { width: 1366, height: 768 } });
  try {
    const page = await openAdmin(server, context, '#events/beg-cq-y');
    await expect(page.getByTestId('event-detail-beg-cq-y')).toBeVisible();
    // Every row that pulsed, in the order they did: a pulse is over too soon to be looked for.
    await page.evaluate(() => {
      const w = window as unknown as { pulsed: string[] };
      w.pulsed = [];
      document.addEventListener('animationstart', (e) => {
        const tr = (e.target as Element).closest('tr');
        const id = tr && tr.getAttribute('data-testid');
        if (/^moved-/.test(e.animationName) && id && w.pulsed[w.pulsed.length - 1] !== id) w.pulsed.push(id);
      });
    });
    const pulsed = () => page.evaluate(() => (window as unknown as { pulsed: string[] }).pulsed.splice(0));
    const moves = async (id: string, change: () => Promise<unknown>) => {
      await change();
      const seen: string[] = [];
      await expect.poll(async () => { seen.push(...await pulsed()); return seen; }).toEqual([id]);
      // It ends, and leaves the row as it was.
      await expect(page.locator('tr.moved-a, tr.moved-b')).toHaveCount(0);
      expect(await pulsed()).toEqual([]);
    };
    const row = (id: string): Locator => page.getByTestId(id);

    await moves('event-beg-ds', () => row('event-beg-ds').getByTestId('event-up').click());
    await moves('event-beg-ds', () => page.getByTestId('undo').click());
    await moves('event-beg-ds', async () => {
      await row('event-beg-ds').getByTestId('event-open').click();
      await page.getByTestId('event-move').click();
      await page.getByTestId('move-ring-ring-1').click();
      await page.getByTestId('place-last').click();
    });
    await row('event-beg-cq-y').getByTestId('event-open').click();
    await moves('entry-beg-cq-y/s-303', () => row('entry-beg-cq-y/s-303').getByTestId('entry-up').click());
    await moves('entry-beg-cq-y/s-303', () => row('entry-beg-cq-y/s-303').getByTestId('entry-down').click());
    await moves('entry-beg-cq-y/s-303', () => row('entry-beg-cq-y/s-303').getByTestId('entry-place').selectOption({ label: '1' }));

    // A change of anything else moves nothing.
    await row('entry-beg-cq-y/s-303').getByTestId('entry-more').click();
    await page.getByTestId('entry-withdraw').click();
    await expect(row('entry-beg-cq-y/s-303')).toHaveClass(/retired/);
    expect(await pulsed()).toEqual([]);
  } finally {
    await context.close();
    await server.dispose();
  }
});
