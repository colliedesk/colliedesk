import { expect, request as apiRequest, test } from '@playwright/test';
import type { APIRequestContext, Page } from '@playwright/test';
import { servers, uniqueSuffix } from './support/cli';
import { redeemLink } from './support/browser';
import { IdentityProvider } from './support/identity-provider';
import { signUp } from './support/signup';
import { createWorkspaceWithSlug } from './support/workspace';

// Requests avoided (#344, docs/user/results.md): a customer writing a request sees up to 3 articles that may answer it
// first ("Before you send" on the help center, the Embed code of a web form). "This answered my question" sends
// nothing and counts one request avoided for that article; Results shows it per week and per article, and the
// article editor's Last 30 days box too. Off everywhere, the Results tile says how to turn suggestions back on.

const provider = new IdentityProvider();
// A browser's agent: the counts leave bots out, and the API client of the tests names itself as one.
const browserAgent = 'Mozilla/5.0 (Macintosh; Intel Mac OS X 14_0) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0 Safari/537.36';

async function noSideScroll(page: Page, where: string) {
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
  expect(overflow, `${where} scrolls sideways by ${overflow}px`).toBeLessThanOrEqual(0);
}

async function call(request: APIRequestContext, base: string, method: 'post' | 'put' | 'patch', path: string, data: unknown, status: number) {
  const response = await request[method](`${base}${path}`, { headers: { Origin: base }, data });
  expect(response.status(), `${method} ${path}: ${await response.text()}`).toBe(status);
  return response.json() as Promise<Record<string, unknown>>;
}

// avoidedIn reads the Results tile and the article's row once the count has landed.
async function expectAvoided(page: Page, base: string, title: string, count: number) {
  await expect(async () => {
    await page.goto(`${base}/results`);
    const help = page.getByRole('region', { name: 'Help center' });
    const tile = help.locator('.results-helpcenter-grid > div').filter({ has: page.getByText('Requests avoided', { exact: true }) });
    await expect(tile.locator('.results-number')).toHaveText(String(count), { timeout: 2_000 });
  }).toPass({ timeout: 30_000 });
  const help = page.getByRole('region', { name: 'Help center' });
  const articles = help.getByRole('table', { name: 'Articles' });
  await expect(articles.getByRole('columnheader', { name: 'Requests avoided', exact: true })).toBeVisible();
  const row = articles.getByRole('row').filter({ has: page.getByRole('link', { name: title, exact: true }) });
  await expect(row.getByRole('cell').last()).toHaveText(new RegExp(`${count}$`));
}

test('requests avoided: a customer writing a request sees an article first, says it answered them, and Results and the article count one request avoided', { tag: '@journey' }, async ({ page, browser }) => {
  test.setTimeout(240_000);
  const base = servers.cloud;
  const suffix = uniqueSuffix();
  const signup = await signUp(page, provider, `owner-${suffix}@pallets.example`, `e2e-avoided-${suffix}`);
  expect(signup.status()).toBe(201);
  await page.setViewportSize({ width: 1280, height: 900 });
  await call(page.request, base, 'put', '/api/v1/help-center', { enabled: true, title: 'Pallet Help', locale: 'en' }, 200);
  await call(page.request, base, 'put', '/api/v1/channels/email', { support_address: `support-${suffix}@pallets.example` }, 200);
  const collection = await call(page.request, base, 'post', '/api/v1/kb/collections', { name: 'Returns' }, 201);
  const title = 'Return a damaged pallet';
  await call(page.request, base, 'post', '/api/v1/kb/articles', { collection_id: collection.id, title, status: 'published',
    body_md: 'A damaged pallet goes back within 30 days. Photograph the damage, then book the carrier pickup for the damaged pallet.' }, 201);

  // The admin turns requests on; suggestions come on with them, under the switch.
  await page.goto(`${base}/knowledge/settings`);
  const requests = page.getByRole('region', { name: 'Customer requests' });
  await requests.getByRole('checkbox', { name: 'Show Submit a request and My requests' }).click();
  const suggest = requests.getByRole('checkbox', { name: 'Suggest articles before a request is sent' });
  await expect(suggest).toBeChecked();
  const formURL = new URL((await requests.getByRole('link', { name: 'Submit a request' }).getAttribute('href'))!);
  formURL.searchParams.delete('colliedesk_team');

  // The customer, in a browser of their own: the request first shows the article, which answers it.
  const theirs = await browser.newContext({ viewport: { width: 1280, height: 900 }, userAgent: browserAgent });
  const site = await theirs.newPage();
  await site.goto(formURL.toString());
  await site.getByLabel('Your email address').fill(`dana-${suffix}@customer.example`);
  await site.getByLabel('Subject').fill('My pallet arrived damaged');
  await site.getByLabel('Description').fill('How do I return a damaged pallet to you?');
  await site.getByRole('button', { name: 'Submit request' }).click();
  await expect(site.getByRole('heading', { level: 1, name: 'Before you send' })).toBeVisible();
  const suggested = site.getByRole('list', { name: 'Suggested articles' });
  await expect(suggested.getByRole('link', { name: new RegExp(title) })).toBeVisible();
  await suggested.getByRole('button', { name: 'This answered my question' }).first().click();
  await expect(site.getByRole('heading', { level: 1, name: 'Glad it helped' })).toBeVisible();
  await expect(site.getByText('Your request was not sent.')).toBeVisible();
  await theirs.close();

  // The team: Results counts it for the article, and so does the article's Last 30 days box.
  await expectAvoided(page, base, title, 1);
  await noSideScroll(page, 'Results');
  await page.goto(`${base}/knowledge`);
  await page.getByRole('link', { name: title }).first().click();
  await expect(page.getByRole('region', { name: 'Last 30 days' }).getByText('Avoided 1 request', { exact: true })).toBeVisible();
});

test('web form suggestions: the Embed tab shows the code; its calls suggest the article and count it avoided; off everywhere, Results says how to turn them on (1280 and 390 px)', async ({ page }) => {
  test.setTimeout(180_000);
  const base = servers.main;
  const suffix = uniqueSuffix();
  const workspace = createWorkspaceWithSlug(`E2E Avoided Form ${suffix}`, `admin-${suffix}@avoided.example`);
  await redeemLink(page, workspace.url);
  await page.setViewportSize({ width: 1280, height: 900 });
  await call(page.request, base, 'put', '/api/v1/help-center', { enabled: true, title: 'Form Help', locale: 'en' }, 200);
  const collection = await call(page.request, base, 'post', '/api/v1/kb/collections', { name: 'Shipping' }, 201);
  const title = 'Track a late delivery';
  await call(page.request, base, 'post', '/api/v1/kb/articles', { collection_id: collection.id, title, status: 'published',
    body_md: 'A late delivery shows its tracking number in the order email. Track the late delivery with that number.' }, 201);
  const site = 'https://shop.avoided.example';
  const form = await call(page.request, base, 'post', '/api/v1/channels', { type: 'web_form', name: 'Contact form', config: { allowed_origins: [site] } }, 201);
  const id = form.id as string;

  // The Embed tab: on by default, the code names the form's own address.
  await page.goto(`${base}/settings/channels/${id}?tab=embed`);
  const section = page.getByRole('region', { name: 'Article suggestions' });
  const box = section.getByRole('checkbox', { name: 'Suggest articles before a message is sent' });
  await expect(box).toBeChecked();
  const address = `${base}/api/v1/public/web-forms/${id}`;
  await expect(section.locator('pre')).toContainText(`${address}/suggestions`);
  await expect(section.getByText('Counted in Results as requests avoided.')).toBeVisible();
  await noSideScroll(page, 'the Embed tab');

  // What the code does on the team's page, from a visitor's browser (no sign-in to the app: the team's own tries are
  // not counted): ask for articles, then count the one that answered.
  const headers = { Origin: site, 'Content-Type': 'application/json', 'User-Agent': browserAgent };
  const visitor = await apiRequest.newContext();
  const asked = await visitor.post(`${address}/suggestions`, { headers, data: { subject: 'Late delivery', message: 'Where is my late delivery? I want to track it.' } });
  expect(asked.status(), await asked.text()).toBe(200);
  const answer = await asked.json() as { articles: Array<{ number: number; title: string }>; token: string };
  expect(answer.articles.map((article) => article.title)).toContain(title);
  const article = answer.articles.find((each) => each.title === title)!;
  const avoided = await visitor.post(`${address}/avoided`, { headers, data: { token: answer.token, article: article.number } });
  expect(avoided.status(), await avoided.text()).toBe(204);
  await expectAvoided(page, base, title, 1);

  // Off on the form and with no help center request form, the tile says where to turn them on.
  await page.goto(`${base}/settings/channels/${id}?tab=embed`);
  await box.click();
  await expect(box).not.toBeChecked();
  // It saves on the click: the box is pressable again once the save has landed.
  await expect(box).toBeEnabled();
  await expect(section.locator('pre')).toHaveCount(0);
  await page.reload();
  await expect(page.getByRole('region', { name: 'Article suggestions' }).getByRole('checkbox', { name: 'Suggest articles before a message is sent' })).not.toBeChecked();
  const off = await visitor.post(`${address}/suggestions`, { headers, data: { subject: 'Late delivery', message: 'Where is my late delivery? I want to track it.' } });
  expect((await off.json() as { articles: unknown[] }).articles).toEqual([]);
  await visitor.dispose();

  for (const width of [1280, 390]) {
    await page.setViewportSize({ width, height: 900 });
    await page.goto(`${base}/results`);
    const tile = page.getByRole('region', { name: 'Help center' }).locator('.results-helpcenter-grid > div').filter({ has: page.getByText('Requests avoided', { exact: true }) });
    await expect(tile).toContainText('Article suggestions are off.');
    await expect(tile.getByRole('link', { name: 'Turn them on' })).toHaveAttribute('href', '/knowledge/settings#help-center-requests-heading');
    await noSideScroll(page, `Results at ${width}`);
  }
});
