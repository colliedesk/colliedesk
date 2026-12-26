import { expect, test } from '@playwright/test';
import type { Page } from '@playwright/test';
import { servers } from './support/cli';
import { createWorkspaceWithSlug } from './support/workspace';
import { redeemLink } from './support/browser';

// Issue #999: when the collections of Knowledge base > Articles fail to load, the page says so once and offers Try
// again at every width. A phone hides the collections column, so there the message stands where the picker would be.
const failed = 'The collections could not be loaded.';

test('knowledge base collections that fail to load: a phone says so in the place of the picker, and Try again brings the picker (390 px)', { tag: '@journey' }, async ({ page }) => {
  const answer = await openWithFailedCollections(page, { width: 390, height: 844 });
  const retry = await expectToldOnce(page);
  const button = (await retry.boundingBox())!;
  expect(button.height, 'a finger hits Try again').toBeGreaterThanOrEqual(44);
  expect(button.width, 'a finger hits Try again').toBeGreaterThanOrEqual(44);
  const search = (await page.getByRole('searchbox', { name: 'Search articles' }).boundingBox())!;
  expect(button.y + button.height, 'the message stands above the search, as the picker does').toBeLessThanOrEqual(search.y + 0.5);
  expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0);

  // A retry that fails too keeps the person on Try again.
  await retry.press('Enter');
  await expect(retry).toBeFocused({ timeout: 20_000 });
  await expectToldOnce(page);

  answer.fails = false;
  await retry.press('Enter');
  const picker = page.getByRole('combobox', { name: 'Collection', exact: true });
  await expect(picker).toBeVisible();
  await expect(picker).toBeFocused();
  await expect(picker.locator('option')).toHaveText(['All articles (0)', 'Billing (0)']);
  await expect(page.getByText(failed)).toHaveCount(0);
});

test('knowledge base collections that fail to load: a wide window says so once in the collections column, and Try again brings the tree (1280 px)', { tag: '@journey' }, async ({ page }) => {
  const answer = await openWithFailedCollections(page, { width: 1280, height: 800 });
  const retry = await expectToldOnce(page);
  const column = page.getByRole('navigation', { name: 'Collections', exact: true });
  await expect(column.getByRole('alert')).toBeVisible();
  await expect(column.getByRole('heading', { name: 'Collections' })).toBeVisible();
  await expect(column.getByRole('button', { name: 'New collection' })).toBeVisible();

  answer.fails = false;
  await retry.press('Enter');
  await expect(column.getByRole('link', { name: 'Billing, 0 articles' })).toBeVisible();
  await expect(column.getByRole('link', { name: 'All articles' })).toBeFocused();
  await expect(page.getByText(failed)).toHaveCount(0);
});

// openWithFailedCollections opens Articles of a workspace with one collection while the server cannot list them.
async function openWithFailedCollections(page: Page, viewport: { width: number; height: number }) {
  await page.setViewportSize(viewport);
  const suffix = `${Date.now()}-${process.pid}-${viewport.width}`;
  await redeemLink(page, createWorkspaceWithSlug(`KB Collections ${suffix}`, `admin-${suffix}@example.com`).url);
  const created = await page.request.post(`${servers.main}/api/v1/kb/collections`, { headers: { Origin: servers.main }, data: { name: 'Billing' } });
  expect(created.status()).toBe(201);
  const answer = { fails: true };
  await page.route('**/api/v1/kb/collections', (route) => answer.fails
    ? route.fulfill({ status: 500, json: { error: { code: 'internal', message: 'Something went wrong' } } }) : route.continue());
  await page.goto(`${servers.main}/knowledge`);
  await expect(page.getByText('No articles here yet.')).toBeVisible();
  return answer;
}

// expectToldOnce finds the message once, on screen and for a screen reader, and returns its Try again.
async function expectToldOnce(page: Page) {
  const told = page.getByRole('alert').filter({ hasText: failed });
  await expect(told).toBeVisible({ timeout: 20_000 });
  await expect(page.getByText(failed)).toHaveCount(1);
  const retry = page.getByRole('button', { name: 'Try again' });
  await expect(retry).toHaveCount(1);
  return retry;
}
