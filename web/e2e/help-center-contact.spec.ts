import { expect, test } from '@playwright/test';
import { sayNotNow } from './support/browser';
import type { Page } from '@playwright/test';
import { servers } from './support/cli';
import { createWorkspaceWithSlug } from './support/workspace';

// A desktop browser's user agent: Playwright's own says HeadlessChrome, which is counted as a bot.
const browserUA = 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36';

// noSideways expects the page no wider than the screen.
async function noSideways(page: Page, label: string) {
  const { scrollWidth, clientWidth } = await page.evaluate(() => ({ scrollWidth: document.documentElement.scrollWidth, clientWidth: document.documentElement.clientWidth }));
  expect.soft(scrollWidth, `page width at ${label}`).toBeLessThanOrEqual(clientWidth);
}

test('help center contact: with no contact link set the pages link the support address, a reader\'s click from a search that found nothing is counted once, and Brand turns the link off everywhere', async ({ browser, page }) => {
  const suffix = `${Date.now()}-${process.pid}`;
  const support = `help-${suffix}@acme.example`;
  const { url, slug } = createWorkspaceWithSlug(`e2e-contact ${suffix}`, `admin-${suffix}@example.com`);
  await page.goto(url);
  await page.getByRole('button', { name: 'Continue to Colliedesk' }).click();
  await expect(page).toHaveURL(`${servers.main}/`);
  await sayNotNow(page);
  const headers = { Origin: servers.main };
  expect((await page.request.put(`${servers.main}/api/v1/help-center`, { headers, data: { enabled: true, title: 'Acme help', locale: 'en' } })).status()).toBe(200);
  expect((await page.request.put(`${servers.main}/api/v1/channels/email`, { headers, data: { support_address: support } })).status()).toBe(200);
  const base = `${servers.main}/help/${slug}`;

  // A reader, not a signed-in teammate: only a reader's search and click are counted.
  const reader = await browser.newContext({ userAgent: browserUA });
  const site = await reader.newPage();
  await site.goto(`${base}/search?q=refund%20policy`);
  await expect(site.getByRole('contentinfo').getByRole('link', { name: support })).toHaveAttribute('href', `mailto:${support}`);
  const contact = site.locator('.search-contact-link');
  await expect(contact).toHaveAttribute('href', /\/search\/contact\?s=[^&]+&q=refund/);
  await expect(contact).toHaveAttribute('rel', 'nofollow');
  const href = (await contact.getAttribute('href'))!;
  // The click goes through the help center, which counts it and sends the reader on to the address with
  // the words as the subject. Twice is still one.
  for (let i = 0; i < 2; i++) {
    const answer = await site.request.get(new URL(href, base).toString(), { maxRedirects: 0, headers: { 'User-Agent': browserUA } });
    expect(answer.status()).toBe(303);
    expect(answer.headers().location).toMatch(new RegExp(`^mailto:${support.replace(/[.+]/g, '\\$&')}\\?subject=.*refund`));
  }

  await page.goto(`${servers.main}/knowledge/searches`);
  const nothing = page.getByRole('list', { name: 'Searches that found no article' });
  await expect(nothing.getByText('refund policy')).toBeVisible();
  await expect(nothing.getByText('1 search · 1 contacted you')).toBeVisible();

  // Brand says which address the pages use, and one checkbox turns the link off on every page.
  await page.goto(`${servers.main}/knowledge/settings`);
  const brand = page.getByRole('region', { name: 'Brand' });
  const link = brand.getByRole('textbox', { name: 'Contact link' });
  await expect(link).toHaveAccessibleDescription(`Empty uses ${support}.`);
  for (const [width, height] of [[1280, 800], [1024, 768], [768, 1024], [390, 844]] as const) {
    await page.setViewportSize({ width, height });
    await noSideways(page, `${width} px`);
  }
  await page.setViewportSize({ width: 1280, height: 800 });
  await brand.getByRole('checkbox', { name: 'Show a contact link' }).uncheck();
  await expect(link).toHaveAccessibleDescription('Hidden on every page. The phone number still shows.');
  await brand.getByRole('button', { name: 'Save brand' }).click();
  await expect(brand.getByText('Saved. Live on the next page load.')).toBeVisible();
  expect((await (await page.request.get(`${servers.main}/api/v1/help-center/theme`)).json() as { contact_off: boolean }).contact_off).toBe(true);

  // Other words: the reader's own browser keeps a counted search page for 5 minutes (Back shows the same page).
  await site.goto(`${base}/search?q=shipping%20times`);
  await expect(site.locator('#results')).toBeVisible();
  await expect(site.locator('.search-contact-link')).toHaveCount(0);
  await expect(site.getByRole('contentinfo').getByRole('link', { name: support })).toHaveCount(0);
  expect((await site.request.get(new URL(href, base).toString(), { maxRedirects: 0, headers: { 'User-Agent': browserUA } })).status()).toBe(404);
  await reader.close();

  // The way back: ticking it again shows the support address once more.
  await brand.getByRole('checkbox', { name: 'Show a contact link' }).check();
  await brand.getByRole('button', { name: 'Save brand' }).click();
  await expect(brand.getByText('Saved. Live on the next page load.')).toBeVisible();
  expect((await (await page.request.get(`${servers.main}/api/v1/help-center/theme`)).json() as { contact_off: boolean; contact_default: string }))
    .toMatchObject({ contact_off: false, contact_default: `mailto:${support}` });
});
