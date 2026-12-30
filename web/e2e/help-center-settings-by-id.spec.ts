import { expect, test } from '@playwright/test';
import { sayNotNow } from './support/browser';
import { servers } from './support/cli';
import { createWorkspaceWithSlug } from './support/workspace';

test('settings of a second help center: an admin opens it from the list, saves its brand colour, and only its public pages wear it', async ({ page }) => {
  const suffix = `${Date.now()}-${process.pid}`;
  const { url, slug } = createWorkspaceWithSlug(`e2e-help-center-settings-by-id ${suffix}`, `admin-${suffix}@example.com`);
  await page.goto(url);
  await page.getByRole('button', { name: 'Continue to Colliedesk' }).click();
  await expect(page).toHaveURL(`${servers.main}/`);
  await sayNotNow(page);
  const headers = { Origin: servers.main };
  expect((await page.request.put(`${servers.main}/api/v1/help-center`, { headers, data: { enabled: true, title: 'Acme help', locale: 'en' } })).status()).toBe(200);
  expect((await page.request.post(`${servers.main}/api/v1/help-centers`, { headers, data: { name: 'Hardware', handle: 'hardware', locale: 'en', enabled: true } })).status()).toBe(201);
  const base = `${servers.main}/help/${slug}`;

  // From the list of help centers to the settings of Hardware, and its brand saved there.
  await page.goto(`${servers.main}/knowledge/settings`);
  const list = page.getByRole('list', { name: 'Help centers' });
  await list.getByRole('link', { name: 'Settings of Hardware' }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Hardware' })).toBeVisible();
  const brand = page.getByRole('region', { name: 'Brand' });
  await brand.getByRole('textbox', { name: 'Primary color', exact: true }).fill('#7a1f5c');
  await brand.getByRole('button', { name: 'Save brand' }).click();
  // A page links its brand from a sheet of its own; this reads the sheet the page links now.
  const brandSheet = async (address: string) => {
    const html = await (await page.request.get(address)).text();
    const href = /href="([^"]*\/_\/brand-[^"]+\.css)"/.exec(html)?.[1];
    return href ? (await page.request.get(`${servers.main}${href}`)).text() : '';
  };
  await expect.poll(() => brandSheet(`${base}/hardware`)).toMatch(/#7a1f5c/i);

  // Hardware's pages wear the colour; the primary's keep their own.
  await page.goto(`${base}/hardware`);
  await expect(page.getByRole('button', { name: 'Search', exact: true })).toHaveCSS('background-color', 'rgb(122, 31, 92)');
  expect(await brandSheet(base)).not.toMatch(/#7a1f5c/i);
  await page.goto(base);
  await expect(page.getByRole('button', { name: 'Search', exact: true })).not.toHaveCSS('background-color', 'rgb(122, 31, 92)');

  // The primary's own Brand still reads its own colour, not the one saved on Hardware.
  await page.goto(`${servers.main}/knowledge/settings`);
  await expect(page.getByRole('region', { name: 'Brand' }).getByRole('textbox', { name: 'Primary color', exact: true })).not.toHaveValue('#7a1f5c');
});

test('home order of a second help center: an admin moves a collection on its settings page, its home follows and the primary keeps its own', async ({ page }) => {
  const suffix = `${Date.now()}-${process.pid}`;
  const { url, slug } = createWorkspaceWithSlug(`e2e-help-center-home-order ${suffix}`, `admin-${suffix}@example.com`);
  await page.goto(url);
  await page.getByRole('button', { name: 'Continue to Colliedesk' }).click();
  await expect(page).toHaveURL(`${servers.main}/`);
  await sayNotNow(page);
  const headers = { Origin: servers.main };
  const post = async (path: string, data: unknown) => {
    const response = await page.request.post(`${servers.main}${path}`, { headers: { ...headers, 'Idempotency-Key': `${path}-${JSON.stringify(data).length}-${Math.random()}` }, data });
    expect(response.status(), `post ${path}: ${await response.text()}`).toBe(201);
    return response.json() as Promise<{ id: string }>;
  };
  expect((await page.request.put(`${servers.main}/api/v1/help-center`, { headers, data: { enabled: true, title: 'Acme help', locale: 'en' } })).status()).toBe(200);
  const centers = await (await page.request.get(`${servers.main}/api/v1/help-centers`)).json() as { help_centers: Array<{ id: string; primary: boolean }> };
  const primary = centers.help_centers.find((center) => center.primary)!;
  const hardware = await post('/api/v1/help-centers', { name: 'Hardware', handle: 'hardware', locale: 'en', enabled: true });
  // Two collections on both help centers, each with an article so the homes list them; a third, with a long
  // name and nothing published, is on Hardware's order only.
  for (const name of ['Printers', 'Scanners']) {
    const shown = await post('/api/v1/kb/collections', { name, help_center_ids: [primary.id, hardware.id] });
    await post('/api/v1/kb/articles', { collection_id: shown.id, title: `${name} basics`, status: 'published', body_md: `About ${name}.` });
  }
  await post('/api/v1/kb/collections', { name: 'W'.repeat(200), help_center_ids: [hardware.id] });
  const base = `${servers.main}/help/${slug}`;
  const homeCards = async (address: string) => {
    await page.goto(address);
    return page.locator('.cards .card h3 a').allTextContents();
  };
  expect(await homeCards(`${base}/hardware`)).toEqual(['Printers', 'Scanners']);

  // Knowledge base → Settings → Hardware: Home order lists them by name until it is ordered.
  await page.goto(`${servers.main}/knowledge/settings`);
  await page.getByRole('list', { name: 'Help centers' }).getByRole('link', { name: 'Settings of Hardware' }).click();
  const section = page.getByRole('region', { name: 'Home order', exact: true });
  await expect(section.getByRole('heading', { name: 'Home order', exact: true })).toBeVisible();
  const order = section.getByRole('list', { name: 'Home order', exact: true });
  await expect(order.getByRole('listitem').locator('strong')).toHaveText(['Printers', 'Scanners', 'W'.repeat(200)]);
  await order.getByRole('button', { name: 'Move Printers down', exact: true }).click();
  await expect(order.getByRole('listitem').locator('strong')).toHaveText(['Scanners', 'Printers', 'W'.repeat(200)]);
  await expect(section.getByRole('status')).toHaveText('Moved Printers to place 2 of 3.');
  await expect(order.getByRole('button', { name: 'Move Printers down', exact: true })).toBeFocused();

  // Hardware's home follows; the primary's keeps its own order.
  await expect.poll(() => homeCards(`${base}/hardware`)).toEqual(['Scanners', 'Printers']);
  expect(await homeCards(base)).toEqual(['Printers', 'Scanners']);

  // The long name wraps: nothing scrolls sideways on a phone or a tablet.
  await page.goto(`${servers.main}/knowledge/settings/help-centers/${hardware.id}`);
  for (const width of [390, 768]) {
    await page.setViewportSize({ width, height: 900 });
    await expect(page.getByRole('list', { name: 'Home order', exact: true }).getByRole('listitem')).toHaveCount(3);
    const sideways = await page.evaluate(() => [document.documentElement, document.querySelector('.app-content')]
      .map((element) => (element ? element.scrollWidth - element.clientWidth : 0)));
    expect(sideways, `no sideways scroll at ${width} px`).toEqual([0, 0]);
  }
});
