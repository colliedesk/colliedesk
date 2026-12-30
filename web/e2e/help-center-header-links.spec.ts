import { expect, test } from '@playwright/test';
import { sayNotNow } from './support/browser';
import { servers } from './support/cli';
import { createWorkspaceWithSlug } from './support/workspace';

test('help center header: Home and Solutions stay in the header row on a phone and lead to the start and to every collection', async ({ browser, page }) => {
  const suffix = `${Date.now()}-${process.pid}`;
  const { url, slug } = createWorkspaceWithSlug(`e2e-tabs ${suffix}`, `admin-${suffix}@example.com`);
  await page.goto(url);
  await page.getByRole('button', { name: 'Continue to Colliedesk' }).click();
  await expect(page).toHaveURL(`${servers.main}/`);
  await sayNotNow(page);
  const headers = { Origin: servers.main };
  expect((await page.request.put(`${servers.main}/api/v1/help-center`, { headers, data: { enabled: true, title: 'A help center with a long name for a phone', locale: 'en' } })).status()).toBe(200);
  const created = await page.request.post(`${servers.main}/api/v1/kb/collections`, { headers, data: { name: 'Guides' } });
  const { id: collection } = await created.json() as { id: string };
  expect((await page.request.post(`${servers.main}/api/v1/kb/articles`, { headers, data: {
    collection_id: collection, title: 'Reset your password', status: 'published', body_md: 'Open **Settings**.' } })).status()).toBe(201);

  const phone = await browser.newContext({ javaScriptEnabled: false, viewport: { width: 390, height: 844 } });
  const reader = await phone.newPage();
  await reader.goto(`${servers.main}/help/${slug}/a/1-reset-your-password`);
  const menu = reader.getByRole('navigation', { name: 'Help center' });
  const solutions = menu.getByRole('link', { name: 'Solutions' });
  await expect(menu.getByRole('link', { name: 'Home' })).toBeInViewport();
  await expect(solutions).toBeInViewport();
  await expect(solutions).toHaveAttribute('aria-current', 'page');
  expect(await reader.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
  await reader.screenshot({ path: test.info().outputPath('header-links-phone.png') });

  await solutions.click();
  await expect(reader).toHaveURL(`${servers.main}/help/${slug}/c/`);
  await expect(reader.getByRole('heading', { level: 1, name: 'Solutions' })).toBeVisible();
  await expect(reader.getByRole('link', { name: 'Reset your password' })).toBeVisible();
  await menu.getByRole('link', { name: 'Home' }).click();
  await expect(reader.getByRole('heading', { level: 1, name: 'How can we help?' })).toBeVisible();
  await phone.close();
});

test('help center header: an admin renames Home and Solutions in Brand, and 40-character labels stay in the header on a phone and a tablet', async ({ browser, page }) => {
  const suffix = `${Date.now()}-${process.pid}`;
  const { url, slug } = createWorkspaceWithSlug(`e2e-tab-labels ${suffix}`, `admin-${suffix}@example.com`);
  await page.goto(url);
  await page.getByRole('button', { name: 'Continue to Colliedesk' }).click();
  await expect(page).toHaveURL(`${servers.main}/`);
  await sayNotNow(page);
  const headers = { Origin: servers.main };
  expect((await page.request.put(`${servers.main}/api/v1/help-center`, { headers, data: { enabled: true, title: 'Acme help', locale: 'en' } })).status()).toBe(200);
  const created = await page.request.post(`${servers.main}/api/v1/kb/collections`, { headers, data: { name: 'Guides' } });
  const { id: collection } = await created.json() as { id: string };
  expect((await page.request.post(`${servers.main}/api/v1/kb/articles`, { headers, data: {
    collection_id: collection, title: 'Reset your password', status: 'published', body_md: 'Open **Settings**.' } })).status()).toBe(201);

  const home = 'Everything you need to get started today';
  const solutions = 'Guides, answers and how-tos for each day';
  await page.goto(`${servers.main}/knowledge/settings`);
  const homeLabel = page.getByRole('textbox', { name: 'Home label' });
  await expect(homeLabel).toHaveAttribute('placeholder', 'Home');
  await homeLabel.fill(home);
  await page.getByRole('textbox', { name: 'Solutions label' }).fill(solutions);
  await page.getByRole('button', { name: 'Save brand' }).click();
  await expect(page.getByText('Saved. Live on the next page load.')).toBeVisible();
  expect(await (await page.request.get(`${servers.main}/api/v1/help-center/theme`)).json()).toMatchObject({ home_label: home, solutions_label: solutions });
  // The Header group of Brand fits every width people use: no page scrolls sideways.
  for (const [width, height] of [[1280, 800], [1024, 768], [768, 1024], [390, 844]] as const) {
    await page.setViewportSize({ width, height });
    await homeLabel.scrollIntoViewIfNeeded();
    await expect(homeLabel).toBeInViewport();
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
    await page.getByRole('group', { name: 'Header', exact: true }).screenshot({ path: test.info().outputPath(`brand-header-${width}.png`) });
  }
  await page.setViewportSize({ width: 1280, height: 800 });

  for (const [width, height] of [[390, 844], [768, 1024]] as const) {
    const context = await browser.newContext({ javaScriptEnabled: false, viewport: { width, height } });
    const reader = await context.newPage();
    await reader.goto(`${servers.main}/help/${slug}/a/1-reset-your-password`);
    const menu = reader.getByRole('navigation', { name: 'Help center' });
    await expect(menu.getByRole('link', { name: home })).toBeInViewport();
    await expect(menu.getByRole('link', { name: solutions })).toBeInViewport();
    await expect(menu.getByRole('link', { name: solutions })).toHaveAttribute('aria-current', 'page');
    expect(await reader.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
    await reader.screenshot({ path: test.info().outputPath(`tab-labels-${width}.png`) });
    await menu.getByRole('link', { name: solutions }).click();
    await expect(reader).toHaveURL(`${servers.main}/help/${slug}/c/`);
    await expect(reader.getByRole('heading', { level: 1, name: solutions })).toBeVisible();
    await expect(reader).toHaveTitle(new RegExp(solutions));
    expect(await reader.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
    await context.close();
  }

  // Emptying a label in Brand brings the translated word back.
  await homeLabel.fill('');
  await page.getByRole('button', { name: 'Save brand' }).click();
  await expect(page.getByText('Saved. Live on the next page load.')).toBeVisible();
  const reader = await browser.newPage();
  await reader.goto(`${servers.main}/help/${slug}/`);
  await expect(reader.getByRole('navigation', { name: 'Help center' }).getByRole('link', { name: 'Home', exact: true })).toHaveAttribute('aria-current', 'page');
  await reader.close();
});
