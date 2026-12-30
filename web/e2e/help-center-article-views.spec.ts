import { expect, test } from '@playwright/test';
import { sayNotNow } from './support/browser';
import { servers } from './support/cli';
import { setDNS } from './support/dns';
import { createWorkspaceWithSlug } from './support/workspace';

// The custom domain of the team-preview test: Chromium reaches it on this machine, as DNS would send it to the server.
const customHost = `help.views-${process.pid}.example`;
test.use({ launchOptions: { args: [`--host-resolver-rules=MAP ${customHost} 127.0.0.1`] } });

// A desktop browser's user agent: Playwright's own says HeadlessChrome, which is counted as a bot.
const browserUA = 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36';
// Another reader's browser: a view is one reader (address and browser) per 30 minutes, so the team and this reader differ.
const otherUA = 'Mozilla/5.0 (Macintosh; Intel Mac OS X 14_5) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.5 Safari/605.1.15';

test('article views: a reader opens an article twice, Results shows one view, and the article editor shows it too', async ({ browser, page }) => {
  const suffix = `${Date.now()}-${process.pid}`;
  const { url, slug } = createWorkspaceWithSlug(`e2e-views ${suffix}`, `admin-${suffix}@example.com`);
  await page.goto(url);
  await page.getByRole('button', { name: 'Continue to Colliedesk' }).click();
  await expect(page).toHaveURL(`${servers.main}/`);
  await sayNotNow(page);
  const headers = { Origin: servers.main };
  expect((await page.request.put(`${servers.main}/api/v1/help-center`, { headers, data: { enabled: true, title: 'Acme help', locale: 'en' } })).status()).toBe(200);
  const created = await page.request.post(`${servers.main}/api/v1/kb/collections`, { headers, data: { name: 'Guides', description: 'How to use Acme' } });
  const { id: collection } = await created.json() as { id: string };
  const posted = await page.request.post(`${servers.main}/api/v1/kb/articles`, { headers, data: {
    collection_id: collection, title: 'Reset your password', status: 'published', body_md: 'Open **Settings**.' } });
  expect(posted.status()).toBe(201);
  const { id } = await posted.json() as { id: string };

  // The same reader twice within 30 minutes is one view.
  const reader = await browser.newContext({ userAgent: browserUA });
  const article = await reader.newPage();
  for (let i = 0; i < 2; i++) {
    await article.goto(`${servers.main}/help/${slug}/a/1-reset-your-password`);
    await expect(article.getByRole('heading', { name: 'Reset your password' })).toBeVisible();
  }
  await reader.close();

  // Views are written in the background: reload Results until the write has landed.
  const help = page.getByRole('region', { name: 'Help center' });
  await expect(async () => {
    await page.goto(`${servers.main}/results`);
    await expect(help.getByRole('table', { name: 'Articles' }).getByRole('row', { name: /Reset your password/ })).toHaveText(/^Reset your passwordArticle views1HelpfulNo votesUsed in replies0Led to requests0Requests avoided0$/, { timeout: 1_000 });
  }).toPass({ timeout: 15_000 });
  await expect(help.getByRole('button', { name: '1', exact: true })).toBeVisible();

  await page.goto(`${servers.main}/knowledge/articles/${id}`);
  await expect(page.getByRole('region', { name: 'Last 30 days' }).getByText('1 view on the help center')).toBeVisible();
});

test('article views: a team member opening an article on the custom domain from the app is not counted, a reader opening the same link is', async ({ browser }) => {
  test.setTimeout(90_000);
  const suffix = `${Date.now()}-${process.pid}`;
  const { url } = createWorkspaceWithSlug(`e2e-team-preview ${suffix}`, `admin-${suffix}@example.com`);
  const team = await browser.newContext({ userAgent: browserUA });
  const page = await team.newPage();
  await page.goto(url);
  await page.getByRole('button', { name: 'Continue to Colliedesk' }).click();
  await expect(page).toHaveURL(`${servers.main}/`);
  await sayNotNow(page);
  const headers = { Origin: servers.main };
  expect((await page.request.put(`${servers.main}/api/v1/help-center`, { headers, data: { enabled: true, title: 'Acme help', locale: 'en' } })).status()).toBe(200);
  const created = await page.request.post(`${servers.main}/api/v1/kb/collections`, { headers, data: { name: 'Guides' } });
  const { id: collection } = await created.json() as { id: string };
  const posted = await page.request.post(`${servers.main}/api/v1/kb/articles`, { headers, data: {
    collection_id: collection, title: 'Reset your password', status: 'published', body_md: 'Open **Settings**.' } });
  const { id } = await posted.json() as { id: string };
  // The help center moves to its custom domain (help-center-custom-domain.spec.ts walks the screens).
  const domain = await page.request.put(`${servers.main}/api/v1/help-center/domain`, { headers, data: { hostname: customHost } });
  expect(domain.status(), await domain.text()).toBe(200);
  const { records } = await domain.json() as { records: Array<{ type: string; name: string; value: string }> };
  const txt = records.find((record) => record.type === 'TXT')!;
  setDNS({ txt: { [txt.name]: [txt.value] } });
  const checked = await page.request.post(`${servers.main}/api/v1/help-center/domain/check`, { headers });
  expect(checked.status(), await checked.text()).toBe(200);
  const address = `http://${customHost}:${new URL(servers.main).port}/a/1-reset-your-password`;

  // The team member opens the article from the editor: the help center sees the app as Referer, keeps its mark on the
  // custom domain and drops it from the address. Opening it again later, from anywhere, is still the team's.
  await page.goto(`${servers.main}/knowledge/articles/${id}`);
  await page.getByRole('button', { name: 'More article actions' }).click();
  const opened = page.waitForEvent('popup');
  await page.getByRole('menuitem', { name: /^View on help center/ }).click();
  const preview = await opened;
  await expect(preview.getByRole('heading', { name: 'Reset your password' })).toBeVisible();
  expect(preview.url()).toBe(address);
  await preview.goto(address);
  await expect(preview.getByRole('heading', { name: 'Reset your password' })).toBeVisible();
  await preview.close();

  // A reader given the marked link (copied from the team's address bar) is counted: it does not come from the app.
  const reader = await browser.newContext({ userAgent: otherUA });
  const article = await reader.newPage();
  await article.goto(`${address}?colliedesk_team=1`);
  await expect(article.getByRole('heading', { name: 'Reset your password' })).toBeVisible();
  await reader.close();

  // Views are written in the background: the editor's box shows the reader's one view, and never three.
  await expect(async () => {
    await page.goto(`${servers.main}/knowledge/articles/${id}`);
    await expect(page.getByRole('region', { name: 'Last 30 days' }).getByText('1 view on the help center')).toBeVisible({ timeout: 1_000 });
  }).toPass({ timeout: 15_000 });
  await page.waitForTimeout(2_000);
  await page.reload();
  await expect(page.getByRole('region', { name: 'Last 30 days' }).getByText('1 view on the help center')).toBeVisible();
  await team.close();
});
