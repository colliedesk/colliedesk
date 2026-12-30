import { expect, test } from '@playwright/test';
import { sayNotNow } from './support/browser';
import type { Page } from '@playwright/test';
import { servers } from './support/cli';
import { createWorkspaceWithSlug } from './support/workspace';

// noSideways expects the page no wider than the screen.
async function noSideways(page: Page, label: string) {
  const { scrollWidth, clientWidth } = await page.evaluate(() => ({ scrollWidth: document.documentElement.scrollWidth, clientWidth: document.documentElement.clientWidth }));
  expect.soft(scrollWidth, `page width at ${label}`).toBeLessThanOrEqual(clientWidth);
}

test('help center article counts: an admin ticks Topics in Brand, and Home and Solutions show each topic\'s and section\'s published articles, every home card ending with View all N', async ({ browser, page }) => {
  const suffix = `${Date.now()}-${process.pid}`;
  const { url, slug } = createWorkspaceWithSlug(`e2e-article-counts ${suffix}`, `admin-${suffix}@example.com`);
  await page.goto(url);
  await page.getByRole('button', { name: 'Continue to Colliedesk' }).click();
  await expect(page).toHaveURL(`${servers.main}/`);
  await sayNotNow(page);
  const headers = { Origin: servers.main };
  expect((await page.request.put(`${servers.main}/api/v1/help-center`, { headers, data: { enabled: true, title: 'Acme help', locale: 'en' } })).status()).toBe(200);
  const collection = async (data: object) => {
    const created = await page.request.post(`${servers.main}/api/v1/kb/collections`, { headers, data });
    expect(created.status(), await created.text()).toBe(201);
    return (await created.json() as { id: string }).id;
  };
  const article = async (collectionId: string, title: string, status = 'published') => {
    const created = await page.request.post(`${servers.main}/api/v1/kb/articles`, { headers, data: { collection_id: collectionId, title, status, body_md: `${title}.` } });
    expect(created.status(), await created.text()).toBe(201);
  };
  // Billing holds 2 articles and a section, Invoices, with 1 published article and a draft: 3 published in all.
  const billing = await collection({ name: 'Billing' });
  const invoices = await collection({ name: 'Invoices', parent_id: billing });
  await article(billing, 'Change your plan');
  await article(billing, 'Update your card');
  await article(invoices, 'Download an invoice');
  await article(invoices, 'Invoice in another currency', 'draft');
  const base = `${servers.main}/help/${slug}`;

  // The admin's 3 steps: Knowledge base -> Settings, tick, Save brand.
  await page.setViewportSize({ width: 1280, height: 900 });
  await page.goto(`${servers.main}/knowledge/settings`);
  const counts = page.getByRole('group', { name: 'Topics', exact: true }).getByRole('checkbox', { name: 'Show the number of articles beside each topic' });
  await expect(counts).not.toBeChecked();
  await counts.check();
  // The preview's Home shows the numbers before anything is saved.
  await expect(page.frameLocator('iframe').getByRole('link', { name: 'View all 3' })).toBeVisible();
  await page.getByRole('button', { name: 'Save brand' }).click();
  await expect(page.getByText('Saved. Live on the next page load.')).toBeVisible();

  const reader = await (await browser.newContext({ javaScriptEnabled: false })).newPage();
  for (const width of [1280, 390]) {
    await reader.setViewportSize({ width, height: 900 });
    await reader.goto(base);
    // The number is read as words after the topic's link, and the link keeps the topic's name.
    await expect(reader.getByRole('heading', { level: 3, name: 'Billing 3 articles' }), `${width}`).toBeVisible();
    await expect(reader.getByRole('link', { name: 'Billing', exact: true }), `${width}`).toBeVisible();
    const sections = reader.getByRole('list', { name: 'Sections of Billing' });
    await expect(sections.getByRole('listitem'), `${width}`).toHaveText(/^Invoices\s*1\s*1 article$/);
    await expect(sections.getByRole('link', { name: 'Invoices', exact: true }), `${width}`).toBeVisible();
    // The card lists both of its own articles and still ends with View all 3.
    await expect(reader.getByRole('link', { name: 'View all 3' }), `${width}`).toHaveAttribute('href', /\/c\/billing$/);
    await noSideways(reader, `${width} home`);
    await reader.screenshot({ path: test.info().outputPath(`article-counts-home-${width}.png`), fullPage: true });

    // Solutions: each topic and section counts its own published articles.
    await reader.goto(`${base}/c/`);
    await expect(reader.getByRole('heading', { level: 2, name: 'Billing 2 articles' }), `${width}`).toBeVisible();
    await expect(reader.getByRole('heading', { level: 3, name: 'Invoices 1 article' }), `${width}`).toBeVisible();
    await noSideways(reader, `${width} solutions`);
    await reader.screenshot({ path: test.info().outputPath(`article-counts-solutions-${width}.png`), fullPage: true });
  }

  // The way out: unticked and saved, the pages show no number and the card ends as before.
  await counts.uncheck();
  await page.getByRole('button', { name: 'Save brand' }).click();
  await expect(page.getByText('Saved. Live on the next page load.')).toBeVisible();
  expect((await (await page.request.get(`${servers.main}/api/v1/help-center/theme`)).json() as { show_article_counts: boolean }).show_article_counts).toBe(false);
  await reader.context().close();
  // A new reader, so nothing comes from the first one's cache.
  const after = await (await browser.newContext({ javaScriptEnabled: false })).newPage();
  await after.goto(base);
  await expect(after.getByRole('heading', { level: 3, name: 'Billing', exact: true })).toBeVisible();
  await expect(after.locator('.topic-count')).toHaveCount(0);
  await expect(after.getByRole('link', { name: 'View all 3' })).toHaveCount(0);
  await after.context().close();
});
