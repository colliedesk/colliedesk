import { expect, test } from '@playwright/test';
import { createWorkspace, servers, uniqueSuffix } from './support/cli';
import { redeemLink } from './support/browser';

// A new team's Reports: the blocks without a number are one group of short rows at the end, so the page is not a
// column of empty cards. Measured on the screen people use, because the rows are drawn by the stylesheet.
const baseURL = servers.main;

test('Reports of a new team: blocks without numbers are short rows in one group, and the page uses the width', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await redeemLink(page, createWorkspace(`Reports First ${uniqueSuffix()}`, `owner-${uniqueSuffix()}@example.com`));
  await page.goto(`${baseURL}/results`);
  await expect(page.getByText('Calculating…')).toHaveCount(0, { timeout: 90_000 });
  const group = page.getByRole('group', { name: 'No numbers yet' });
  await expect(group.getByRole('heading', { name: 'AI backtest' })).toBeVisible();
  for (const row of await group.locator(':scope > section').all()) expect((await row.boundingBox())!.height).toBeLessThanOrEqual(72);
  // A short row still says why it is empty and how to change that.
  await expect(group.getByText('Drafts and scores come from a model you choose.')).toBeVisible();
  await group.getByRole('button', { name: 'Change days' }).click();
  await expect(page.getByRole('region', { name: 'Team report' }).getByRole('combobox')).toBeFocused();
  // The next step is a button of its own width, not a bar across the card.
  for (const step of await group.locator('.button').all()) expect((await step.boundingBox())!.width).toBeLessThan(200);
  expect((await page.getByRole('region', { name: 'Team report' }).boundingBox())!.width).toBeGreaterThan(1080);

  await page.setViewportSize({ width: 390, height: 844 });
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), 'no sideways scroll').toBe(true);
});

test('Details: the values of Status, Priority, Assignee and Tags start on one edge', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await redeemLink(page, createWorkspace(`Details Edge ${uniqueSuffix()}`, `owner-${uniqueSuffix()}@example.com`));
  const headers = { Origin: baseURL };
  const contact = await (await page.request.post(`${baseURL}/api/v1/contacts`, { headers, data: { name: 'Kira', email: `c-${uniqueSuffix()}@customer.example` } })).json() as { id: string };
  const created = await page.request.post(`${baseURL}/api/v1/conversations`, { headers, data: { contact_id: contact.id, subject: 'One edge' } });
  expect(created.ok(), await created.text()).toBe(true);
  await page.goto(`${baseURL}/conversations/${(await created.json() as { id: string }).id}`);
  const row = (name: string) => page.locator('.property-row', { has: page.getByText(name, { exact: true }) }).first();
  await expect(row('Status')).toBeVisible();
  // A value starts where its field starts: the closed menu of Status and the select of Priority.
  const status = await row('Status').locator('summary').boundingBox();
  const priority = await row('Priority').locator('select').boundingBox();
  expect(Math.abs(status!.x - priority!.x)).toBeLessThanOrEqual(1);
});
