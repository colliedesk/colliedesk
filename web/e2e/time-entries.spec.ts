import { readFileSync } from 'node:fs';
import { expect, test } from '@playwright/test';
import type { Page } from '@playwright/test';
import { createWorkspace, servers, uniqueSuffix } from './support/cli';
import { redeemLink, watchAPIErrors } from './support/browser';

// Issue #119 (docs/user/inbox.md, "Log time"; docs/user/results.md, "Time by company"): an agent says which
// company a customer is from, logs time on the ticket, corrects it, deletes and brings it back, and reads the
// same hours per company in Reports and in the file they send that company.
const baseURL = servers.main;
const headers = { Origin: baseURL };
const sidewaysScroll = (page: Page) => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);

test('time on a ticket: a customer gets a company, time is logged, edited, deleted and undone, and Reports totals it by company with its CSV', { tag: '@journey' }, async ({ page }) => {
  const suffix = uniqueSuffix();
  await redeemLink(page, createWorkspace(`Time Desk ${suffix}`, `time-${suffix}@example.com`));
  // Reports' AI backtest card asks for its cost; a workspace with no AI model is told so.
  const errors = watchAPIErrors(page, [{ method: 'GET', path: /\/ai\/backtests\/estimate$/, status: 409, why: 'no AI model in this workspace' }]);
  const contact = await (await page.request.post(`${baseURL}/api/v1/contacts`, { headers, data: { name: 'Maya', email: `maya-${suffix}@example.com` } })).json() as { id: string };
  const conversation = await (await page.request.post(`${baseURL}/api/v1/conversations`, { headers, data: { contact_id: contact.id, subject: 'Printer will not connect' } })).json() as { id: string };

  await page.goto(`${baseURL}/contacts/${contact.id}`);
  await page.getByRole('button', { name: 'Add company' }).click();
  await page.getByRole('textbox', { name: 'Company' }).fill('Northwind');
  await page.getByRole('textbox', { name: 'Company' }).press('Enter');
  await expect(page.getByRole('button', { name: 'Change company' })).toBeFocused();

  // Two presses from the open ticket: type the time, Enter.
  await page.goto(`${baseURL}/conversations/${conversation.id}`);
  const log = page.getByRole('group', { name: 'Time logged' });
  const time = log.getByRole('textbox', { name: 'Time' });
  await time.fill('1h30');
  await log.getByRole('textbox', { name: 'Note (optional)' }).fill('Set up the driver');
  await time.press('Enter');
  await expect(log.locator('.time-said')).toContainText('Logged 1 h 30 min.');
  await expect(time).toHaveValue('');
  await expect(time).toBeFocused();

  await log.getByRole('button', { name: 'Logged 1 h 30 min' }).click();
  await log.getByRole('button', { name: /^Edit 1 h 30 min, / }).click();
  const form = log.getByRole('form', { name: /^Edit 1 h 30 min, / });
  await form.getByRole('textbox', { name: 'Time' }).fill('2h');
  await form.getByRole('textbox', { name: 'Time' }).press('Enter');
  await expect(log.locator('.time-said')).toContainText('Saved 2 h.');
  await expect(log.getByRole('button', { name: /^Edit 2 h, / })).toBeFocused();
  await expect(log.getByRole('list', { name: 'Time entries' })).toContainText('Edited');

  await log.getByRole('button', { name: /^Delete 2 h, / }).click();
  await expect(log.locator('.time-said')).toContainText('Deleted 2 h.');
  await expect(log.locator('.time-said').getByRole('button', { name: 'Undo' })).toBeFocused();
  await expect(log.getByRole('button', { name: 'Logged 0 min' })).toBeVisible();
  await log.locator('.time-said').getByRole('button', { name: 'Undo' }).click();
  await expect(log.locator('.time-said')).toContainText('Restored 2 h.');
  await expect(log.getByRole('button', { name: 'Logged 2 h' })).toBeVisible();

  // An answer that arrives after the person moved on to their reply leaves the cursor there.
  let release = () => {};
  const held = new Promise<void>((resolve) => { release = resolve; });
  await page.route('**/time-entries', async (route) => {
    if (route.request().method() !== 'POST') return route.continue();
    await held;
    return route.continue();
  });
  await time.fill('5');
  await time.press('Enter');
  await page.getByLabel('Message body').fill('Hello');
  release();
  await expect(log.locator('.time-said')).toContainText('Logged 5 min.');
  await expect(page.getByLabel('Message body')).toBeFocused();
  await log.getByRole('button', { name: /^Delete 5 min, / }).click();
  await expect(log.locator('.time-said')).toContainText('Deleted 5 min.');
  await page.unroute('**/time-entries');

  // The server stores it and the answer is lost: the list shows it, and the same press again adds no second entry.
  await page.route('**/time-entries', async (route) => {
    if (route.request().method() !== 'POST') return route.continue();
    await route.fetch();
    return route.abort();
  });
  await time.fill('23');
  await time.press('Enter');
  await expect(log.getByRole('alert')).toHaveText('Could not confirm this was logged. Check the list below, then try again.');
  await expect(log.getByRole('button', { name: /^Delete 23 min, / })).toBeVisible();
  await expect(time).toHaveValue('23');
  await page.unroute('**/time-entries');
  await time.press('Enter');
  await expect(log.locator('.time-said')).toContainText('Logged 23 min.');
  await expect(log.getByRole('button', { name: /^Delete 23 min, / })).toHaveCount(1);
  await log.getByRole('button', { name: /^Delete 23 min, / }).click();
  await expect(log.locator('.time-said')).toContainText('Deleted 23 min.');
  await log.getByRole('button', { name: 'Logged 2 h' }).click();

  // A reload reads what the server holds.
  await page.reload();
  await page.getByRole('button', { name: 'Logged 2 h' }).click();
  await expect(page.getByRole('list', { name: 'Time entries' })).toContainText('Set up the driver');

  await page.goto(`${baseURL}/results`);
  const card = page.getByRole('region', { name: 'Time by company' });
  await expect(card.getByRole('row', { name: /^Northwind/ })).toContainText('2 h');
  await expect(card.getByRole('row', { name: /^Total/ })).toContainText('2 h');
  await card.getByRole('button', { name: 'Change days' }).click();
  await expect(page.getByLabel('Team report days', { exact: true })).toBeFocused();
  const downloading = page.waitForEvent('download');
  await card.getByRole('link', { name: 'Download CSV for Northwind' }).click();
  const csv = readFileSync(await (await downloading).path(), 'utf8').trim().split(/\r?\n/);
  expect(csv[0]).toContain('date,company,contact,conversation,subject,agent,via_token,minutes,hours,billable,note,entry_id,timezone');
  expect(csv).toHaveLength(2);
  expect(csv[1]).toContain(',Northwind,Maya,');
  expect(csv[1]).toContain('Printer will not connect');
  expect(csv[1]).toContain(',120,2');
  expect(csv[1]).toContain('Set up the driver');

  // The same on a phone: the card as rows, the ticket's details in their drawer, no page scrolling sideways.
  await page.setViewportSize({ width: 390, height: 844 });
  await expect(card.getByRole('row', { name: /^Northwind/ })).toBeVisible();
  expect(await sidewaysScroll(page)).toBe(0);
  await page.goto(`${baseURL}/conversations/${conversation.id}`);
  await page.getByRole('button', { name: 'Details' }).click();
  const drawer = page.getByRole('group', { name: 'Time logged' });
  await drawer.getByRole('textbox', { name: 'Time' }).fill('15');
  await drawer.getByRole('textbox', { name: 'Time' }).press('Escape');
  await expect(drawer.getByRole('textbox', { name: 'Time' })).toHaveValue('');
  await expect(drawer).toBeVisible();
  expect(await sidewaysScroll(page)).toBe(0);
  errors.expectNone();
});
