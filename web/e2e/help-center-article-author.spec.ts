import { expect, test } from '@playwright/test';
import { sayNotNow } from './support/browser';
import type { Page } from '@playwright/test';
import { servers } from './support/cli';
import { createWorkspaceWithSlug } from './support/workspace';

// helpCenter signs in to a new workspace as its admin and publishes its help center with one article the admin
// wrote; it returns the article's public address and the admin's email address.
async function helpCenter(page: Page) {
  const suffix = `${Date.now()}-${process.pid}`;
  const email = `author-${suffix}@private.example`;
  const { url, slug } = createWorkspaceWithSlug(`e2e-article-author ${suffix}`, email);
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
  return { article: `${servers.main}/help/${slug}/a/1-reset-your-password`, email };
}

// jsonLDAuthor is the author of the page's Article JSON-LD, or undefined when it names none.
const jsonLDAuthor = (reader: Page) => reader.evaluate(() => {
  for (const script of Array.from(document.querySelectorAll('script[type="application/ld+json"]'))) {
    const data = JSON.parse(script.textContent ?? '{}') as { '@type'?: string; author?: { '@type': string; name: string } };
    if (data['@type'] === 'Article') return data.author;
  }
  return undefined;
});

test('article author: a member sets a public name in Profile, an admin shows authors, and the article page names them, never by email', async ({ page, browser }) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  const { article, email } = await helpCenter(page);

  // Settings → Account: the public name sits under the display name and is saved with the page's Save.
  await page.goto(`${servers.main}/settings/account`);
  const publicName = page.getByRole('textbox', { name: 'Public name' });
  await expect(publicName).toHaveAccessibleDescription('No name shows on your articles until you set one.');
  await publicName.fill('Ada from Acme Support');
  await page.getByRole('region', { name: 'Unsaved changes' }).getByRole('button', { name: 'Save' }).click();
  await expect(page.getByRole('region', { name: 'Unsaved changes' })).toBeHidden();
  await page.reload();
  await expect(page.getByRole('textbox', { name: 'Public name' })).toHaveValue('Ada from Acme Support');

  // Knowledge base → Settings: one click shows authors.
  await page.goto(`${servers.main}/knowledge/settings`);
  const showAuthor = page.getByRole('checkbox', { name: 'Show the author on articles' });
  await expect(showAuthor).not.toBeChecked();
  const saved = page.waitForResponse((response) => response.url().endsWith('/api/v1/help-center') && response.request().method() === 'PUT');
  await showAuthor.click();
  expect((await saved).status()).toBe(200);
  await expect(showAuthor).toBeChecked();

  const reader = await (await browser.newContext({ javaScriptEnabled: false })).newPage();
  for (const width of [1280, 390]) {
    await reader.setViewportSize({ width, height: 900 });
    await reader.goto(article);
    await expect(reader.getByText('By Ada from Acme Support', { exact: true }), `${width}`).toBeVisible();
    expect(await reader.content(), `${width}`).not.toContain(email);
    expect(await jsonLDAuthor(reader), `${width}`).toEqual({ '@type': 'Person', name: 'Ada from Acme Support' });
    expect(await reader.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth), `${width}`).toBeLessThanOrEqual(0);
  }

  // Turned off again, the page and its JSON-LD name no one.
  const off = page.waitForResponse((response) => response.url().endsWith('/api/v1/help-center') && response.request().method() === 'PUT');
  await showAuthor.click();
  expect((await off).status()).toBe(200);
  await reader.goto(article);
  await expect(reader.getByRole('heading', { name: 'Reset your password' })).toBeVisible();
  await expect(reader.getByText(/^By /)).toHaveCount(0);
  expect(await jsonLDAuthor(reader)).toBeUndefined();
  await reader.context().close();
});

test('article author: an admin gives a member a public name from Team, in the same Rename as their display name', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  const { email } = await helpCenter(page);
  await page.goto(`${servers.main}/settings/members`);
  await page.getByRole('button', { name: `Actions for ${email}` }).click();
  await page.getByRole('menuitem', { name: `Rename ${email}` }).click();
  const form = page.getByRole('group', { name: `Rename ${email}` });
  await form.getByRole('textbox', { name: `Display name of ${email}` }).fill('Ada');
  await expect(form.getByRole('textbox', { name: `Public name of ${email}` })).toHaveAttribute('placeholder', 'Ada');
  await form.getByRole('textbox', { name: `Public name of ${email}` }).fill('Ada L.');
  expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0);
  await page.getByRole('region', { name: 'Unsaved changes' }).getByRole('button', { name: 'Save' }).click();
  await expect(form).toBeHidden();
  const me = await (await page.request.get(`${servers.main}/api/v1/auth/me`, { headers: { Origin: servers.main } })).json() as { agent: { display_name: string; public_name: string | null } };
  expect(me.agent).toMatchObject({ display_name: 'Ada', public_name: 'Ada L.' });
});
