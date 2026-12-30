import { expect, test } from '@playwright/test';
import { sayNotNow } from './support/browser';
import type { Locator, Page } from '@playwright/test';
import { servers } from './support/cli';
import { writeInMarkdown } from './support/kb-editor';
import { createWorkspaceWithSlug } from './support/workspace';

// The smallest PNG there is: one transparent pixel, enough for the media library to show its search.
const pixel = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNkYAAAAAYAAjCB0C8AAAAASUVORK5CYII=', 'base64');

// Issue 1002: the magnifier of a knowledge base search sits inside the field, and the words never run under it.
test('knowledge base search: the icon sits inside the field on Articles, Media and the media picker (1280 px)', { tag: '@journey' }, async ({ page }) => {
  await expectSearchIconsInside(page, { width: 1280, height: 800 });
});

test('knowledge base search: the icon sits inside the field on Articles, Media and the media picker (390 px)', { tag: '@journey' }, async ({ page }) => {
  await expectSearchIconsInside(page, { width: 390, height: 844 });
});

test('knowledge base search: a typed query does not make Articles or Media scroll sideways (700 px)', { tag: '@journey' }, async ({ page }) => {
  await expectSearchDoesNotWiden(page, { width: 700, height: 900 });
});

test('knowledge base search: a typed query does not make Articles or Media scroll sideways (390 px)', { tag: '@journey' }, async ({ page }) => {
  await expectSearchDoesNotWiden(page, { width: 390, height: 844 });
});

async function expectSearchIconsInside(page: Page, viewport: { width: number; height: number }) {
  await page.setViewportSize(viewport);
  const suffix = `${Date.now()}-${process.pid}-${viewport.width}`;
  const { url } = createWorkspaceWithSlug(`KB Search ${suffix}`, `admin-${suffix}@example.com`);
  await page.goto(url);
  await page.getByRole('button', { name: 'Continue to Colliedesk' }).click();
  await expect(page).toHaveURL(`${servers.main}/`);
  await sayNotNow(page);
  const headers = { Origin: servers.main };
  const { id: collection } = await (await page.request.post(`${servers.main}/api/v1/kb/collections`, { headers, data: { name: 'Guides' } })).json() as { id: string };
  const { id: article } = await (await page.request.post(`${servers.main}/api/v1/kb/articles`, { headers,
    data: { collection_id: collection, title: 'Refunds', body_md: 'Refunds within 30 days.' } })).json() as { id: string };
  const upload = await page.request.post(`${servers.main}/api/v1/kb/images?name=${encodeURIComponent('Dot.png')}`,
    { headers: { ...headers, 'Content-Type': 'image/png' }, data: pixel });
  expect(upload.status()).toBe(201);

  await page.goto(`${servers.main}/knowledge`);
  const articles = page.getByRole('searchbox', { name: 'Search articles' });
  await expect(articles).toBeVisible();
  for (const theme of ['light', 'dark'] as const) {
    await setTheme(page, theme);
    await expectIconInsideField(page, articles, `Articles ${viewport.width} ${theme}`);
  }
  await expectSearchClearsWithAClick(page, articles, 'Search articles', page.getByRole('link', { name: /^Refunds/ }));

  await page.goto(`${servers.main}/knowledge/media`);
  const media = page.getByRole('searchbox', { name: 'Search media' });
  await expect(media).toBeVisible();
  for (const theme of ['light', 'dark'] as const) {
    await setTheme(page, theme);
    await expectIconInsideField(page, media, `Media ${viewport.width} ${theme}`);
  }
  await expectSearchClearsWithAClick(page, media, 'Search media', page.getByRole('button', { name: /^Dot\.png,/ }));

  await page.goto(`${servers.main}/knowledge/articles/${article}`);
  await writeInMarkdown(page);
  await page.getByRole('button', { name: 'Insert image, video or callout' }).click();
  await page.getByRole('menuitem', { name: /^From the media library/ }).click();
  const picker = page.getByRole('dialog', { name: 'Insert from the media library' });
  await expect(picker.getByRole('searchbox', { name: 'Search media' })).toBeVisible();
  for (const theme of ['light', 'dark'] as const) {
    await setTheme(page, theme);
    await expectIconInsideField(page, picker.getByRole('searchbox', { name: 'Search media' }), `Picker ${viewport.width} ${theme}`);
  }
}

async function setTheme(page: Page, theme: 'light' | 'dark') {
  await page.evaluate((value) => {
    document.documentElement.dataset.theme = value;
    localStorage.setItem('colliedesk.theme', value);
  }, theme);
  await expect(page.locator('html')).toHaveAttribute('data-theme', theme);
}

async function expectSearchClearsWithAClick(page: Page, input: Locator, name: string, row: Locator) {
  await expect(input).toHaveAccessibleName(name);
  await expect(row).toBeVisible();
  await input.fill('zzzz');
  await expect(row).toHaveCount(0);
  await expectNoSidewaysScroll(page);
  await page.getByRole('button', { name: 'Clear search' }).click();
  await expect(input).toHaveValue('');
  await expect(input).toHaveAccessibleName(name);
  await expect(row).toBeVisible();
  await input.fill('zzzz');
  await expect(row).toHaveCount(0);
  await page.getByRole('button', { name: 'Clear search' }).focus();
  await page.keyboard.press('Enter');
  await expect(input).toHaveValue('');
  await expect(input).toBeFocused();
  await expect(row).toBeVisible();
}

async function expectSearchDoesNotWiden(page: Page, viewport: { width: number; height: number }) {
  await page.setViewportSize(viewport);
  const suffix = `${Date.now()}-${process.pid}-wide-${viewport.width}`;
  const { url } = createWorkspaceWithSlug(`KB Search ${suffix}`, `admin-${suffix}@example.com`);
  await page.goto(url);
  await page.getByRole('button', { name: 'Continue to Colliedesk' }).click();
  await expect(page).toHaveURL(`${servers.main}/`);
  await sayNotNow(page);
  const headers = { Origin: servers.main };
  const { id: collection } = await (await page.request.post(`${servers.main}/api/v1/kb/collections`, { headers, data: { name: 'Guides' } })).json() as { id: string };
  expect((await page.request.post(`${servers.main}/api/v1/kb/articles`, { headers,
    data: { collection_id: collection, title: 'Refunds', body_md: 'Refunds within 30 days.' } })).status()).toBe(201);
  const upload = await page.request.post(`${servers.main}/api/v1/kb/images?name=${encodeURIComponent('Dot.png')}`,
    { headers: { ...headers, 'Content-Type': 'image/png' }, data: pixel });
  expect(upload.status()).toBe(201);

  await page.goto(`${servers.main}/knowledge`);
  const articles = page.getByRole('searchbox', { name: 'Search articles' });
  await articles.fill('zzzz');
  await expect(page.getByRole('button', { name: 'Clear search' })).toBeVisible();
  await expectNoSidewaysScroll(page);

  await page.goto(`${servers.main}/knowledge/media`);
  const media = page.getByRole('searchbox', { name: 'Search media' });
  await media.fill('zzzz');
  await expect(page.getByRole('button', { name: 'Clear search' })).toBeVisible();
  await expectNoSidewaysScroll(page);
}

async function expectNoSidewaysScroll(page: Page) {
  const size = await page.evaluate(() => ({ scroll: document.documentElement.scrollWidth, client: document.documentElement.clientWidth }));
  expect(size.scroll, `page scrollWidth ${size.scroll} > clientWidth ${size.client}`).toBeLessThanOrEqual(size.client);
}

async function expectIconInsideField(page: Page, input: Locator, label: string) {
  const field = input.locator('xpath=ancestor::label[1]');
  const icon = field.locator('svg').first();
  await expect(icon).toBeVisible();
  await input.fill('refund policy for annual plans');
  const [fieldBox, iconBox, inputBox] = await Promise.all([field, icon, input].map(async (item) => (await item.boundingBox())!));
  // The icon sits in the field, not above it, and stays inside the field's edges.
  expect.soft(iconBox.y, `${label}: icon top`).toBeGreaterThanOrEqual(fieldBox.y - 0.5);
  expect.soft(iconBox.y + iconBox.height, `${label}: icon bottom`).toBeLessThanOrEqual(fieldBox.y + fieldBox.height + 0.5);
  expect.soft(iconBox.x, `${label}: icon left`).toBeGreaterThanOrEqual(fieldBox.x - 0.5);
  expect.soft(iconBox.x + iconBox.width, `${label}: icon right`).toBeLessThanOrEqual(fieldBox.x + fieldBox.width + 0.5);
  // The field is one control: a stacked icon makes the label taller than the typing area.
  expect.soft(fieldBox.height, `${label}: field is one row`).toBeLessThanOrEqual(inputBox.height + 2);
  const fieldMid = fieldBox.y + fieldBox.height / 2;
  const iconMid = iconBox.y + iconBox.height / 2;
  expect.soft(Math.abs(iconMid - fieldMid), `${label}: icon centred in the field`).toBeLessThan(4);
  // Same row as the typing area: an icon stacked above the input fails here.
  expect.soft(iconBox.y, `${label}: icon sits in the input row`).toBeGreaterThanOrEqual(inputBox.y - 1);
  expect.soft(iconBox.y + iconBox.height, `${label}: icon sits in the input row`).toBeLessThanOrEqual(inputBox.y + inputBox.height + 1);
  // The words start after the icon, so they never run under it.
  expect.soft(inputBox.x, `${label}: text starts after the icon`).toBeGreaterThanOrEqual(iconBox.x + iconBox.width - 0.5);
  await input.fill('');
}
