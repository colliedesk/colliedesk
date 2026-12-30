import { createServer, request as httpRequest } from 'node:http';
import type { AddressInfo } from 'node:net';
import { expect, test } from '@playwright/test';
import { sayNotNow } from './support/browser';
import type { Locator, Page } from '@playwright/test';
import { servers } from './support/cli';
import { setDNS } from './support/dns';
import { createWorkspaceWithSlug } from './support/workspace';

interface Answer { status: number; location?: string; type?: string; body: string }

// get asks the main server for path as a browser on host would: the server is reached by its address,
// the Host header names the custom domain (no DNS on the test machine knows it).
function get(host: string, path: string): Promise<Answer> {
  const port = Number(new URL(servers.main).port);
  return new Promise((resolve, reject) => {
    const call = httpRequest({ host: '127.0.0.1', port, path, headers: { Host: `${host}:${port}` } }, (response) => {
      let body = '';
      response.setEncoding('utf8');
      response.on('data', (chunk: string) => { body += chunk; });
      response.on('end', () => resolve({ status: response.statusCode ?? 0, location: response.headers.location, type: response.headers['content-type'], body }));
    });
    call.on('error', reject);
    call.end();
  });
}

// What Check now found is on screen without scrolling: the state is in the viewport and not under a sticky bar,
// and the focus is still on the button the person pressed.
async function checkedInView(page: Page, state: Locator) {
  await expect(state).toBeInViewport();
  expect(await state.evaluate((element) => {
    const box = element.getBoundingClientRect();
    const hit = document.elementFromPoint(box.left + box.width / 2, box.top + 2);
    return hit !== null && element.contains(hit);
  }), 'the state is not under a bar').toBe(true);
  await expect(page.getByRole('button', { name: 'Check now' })).toBeFocused();
}

test('help center custom domain: an admin sets it in Settings, the DNS check makes it active, the help center serves on it and nothing else, the old address moves there, a check that finds the old helpdesk on it says so in the state and in view at 1440 and 375 px, and Remove reverses it', { tag: '@journey' }, async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  const suffix = `${Date.now()}-${process.pid}`;
  const { url, slug } = createWorkspaceWithSlug(`e2e-custom-domain ${suffix}`, `admin-${suffix}@example.com`);
  const host = `help.e2e-${suffix}.example`;
  setDNS({});
  await page.goto(url);
  await page.getByRole('button', { name: 'Continue to Colliedesk' }).click();
  await expect(page).toHaveURL(`${servers.main}/`);
  await sayNotNow(page);
  const headers = { Origin: servers.main };
  expect((await page.request.put(`${servers.main}/api/v1/help-center`, { headers, data: { enabled: true, title: 'Domain help', locale: 'en' } })).status()).toBe(200);

  await page.goto(`${servers.main}/settings#help-center-heading`);
  await page.getByRole('textbox', { name: 'Host name' }).fill(host);
  await page.getByRole('button', { name: 'Set domain' }).click();
  await expect(page.getByText(`${host} is waiting for its DNS records.`, { exact: false })).toBeVisible();
  const txt = page.getByRole('group', { name: 'TXT record: proves the domain is yours' });
  const token = await txt.getByRole('textbox', { name: 'Value' }).inputValue();
  expect(token).toMatch(/^[0-9a-f]{32}$/);
  expect(await txt.getByRole('textbox', { name: 'Name' }).inputValue()).toBe(`_help-center-verify.${host}`);

  // Before the record exists the check says what it found; once the owner adds it, the check passes.
  await page.getByRole('button', { name: 'Check now' }).click();
  await expect(page.getByText(/Last check: The TXT record _help-center-verify\./)).toBeVisible();
  setDNS({ txt: { [`_help-center-verify.${host}`]: [token] } });
  await page.getByRole('button', { name: 'Check now' }).click();
  await expect(page.getByRole('status').filter({ hasText: `The help center is served on ${host}.` })).toBeVisible();
  // The check also opened the address and the help center answered there. This server has no TLS, so the
  // address is http and the line claims no HTTPS (and shows no false failure).
  const address = `http://${host}:${new URL(servers.main).port}`;
  const opens = page.getByText(`${address} opens this help center.`, { exact: true });
  await expect(opens).toBeVisible();
  // Opened from the app, the address marks the browser as the team's (team-link.ts); the words stay the address.
  await expect(opens.getByRole('link', { name: address })).toHaveAttribute('href', `${address}/?colliedesk_team=1`);
  await expect(page.getByText(/HTTPS works|no valid certificate|could not be reached|did not answer in time|not with this help center/)).toHaveCount(0);
  await expect(page.getByRole('link', { name: address }).first()).toBeVisible();

  // Freshdesk still answers on the address (the CNAME not changed yet): the state says what visitors see there,
  // not "served", and the warning under it says what to do; both are on screen after Check now.
  const freshdesk = createServer((_, response) => { response.writeHead(200, { 'Content-Type': 'text/html' }); response.end('<title>Old helpdesk</title>'); });
  await new Promise<void>((resolve) => freshdesk.listen(0, '127.0.0.1', resolve));
  try {
    setDNS({ txt: { [`_help-center-verify.${host}`]: [token] }, address: { [host]: String((freshdesk.address() as AddressInfo).port) } });
    await page.getByRole('button', { name: 'Check now' }).click();
    const notServed = page.getByRole('status').filter({ hasText: `${address} answers, but not with this help center.` });
    await expect(notServed).toHaveText(`${address} answers, but not with this help center.`);
    await expect(notServed).toHaveAttribute('data-on', 'false');
    await checkedInView(page, notServed);
    const warning = page.getByText(`${address} answers, but not with this help center: `, { exact: false }).and(page.locator('.warning-note'));
    await expect(warning).toContainText(`Point ${host} at this server only.`);
    await expect(warning).toBeInViewport();
  } finally {
    await new Promise((resolve) => freshdesk.close(resolve));
  }
  // On a phone, once the address answers with the help center again, the state says so in view.
  await page.setViewportSize({ width: 375, height: 812 });
  setDNS({ txt: { [`_help-center-verify.${host}`]: [token] } });
  await page.getByRole('button', { name: 'Check now' }).click();
  const served = page.getByRole('status').filter({ hasText: `The help center is served on ${host}.` });
  await checkedInView(page, served);
  await expect(page.getByText(`${address} opens this help center.`, { exact: true })).toBeInViewport();

  const home = await get(host, '/');
  expect(home.status).toBe(200);
  expect(home.body).toContain('Domain help');
  for (const path of ['/api/v1/auth/me', '/mcp', '/settings', `/help/${slug}`]) {
    const other = await get(host, path);
    expect(other.status, path).toBe(404);
    expect(other.type, path).toContain('text/html');
  }
  const moved = await page.request.get(`${servers.main}/help/${slug}/search?q=start`, { maxRedirects: 0 });
  expect(moved.status()).toBe(301);
  expect(moved.headers().location).toBe(`http://${host}:${new URL(servers.main).port}/search?q=start`);
  expect((await page.request.get(`${servers.main}/api/v1/public/help-center/tls-ask?domain=${host}`)).status()).toBe(200);

  await page.getByRole('button', { name: 'Remove domain' }).click();
  await page.getByRole('group', { name: 'Remove the custom domain?' }).getByRole('button', { name: 'Remove' }).click();
  await expect(page.getByText('No custom domain is set.')).toBeVisible();
  expect((await get(host, '/')).body).not.toContain('Domain help');
  // A removed domain is no way into the app: its name gets the help center's 404, while the app's own
  // address and the loopback health check still answer.
  for (const path of ['/', '/api/v1/config', '/api/v1/auth/me']) {
    const removed = await get(host, path);
    expect(removed.status, path).toBe(404);
    expect(removed.type, path).toContain('text/html');
  }
  expect((await get('127.0.0.1', '/api/v1/config')).status).toBe(200);
  expect((await page.request.get(`${servers.main}/help/${slug}`, { maxRedirects: 0 })).status()).toBe(200);
  expect((await page.request.get(`${servers.main}/api/v1/public/help-center/tls-ask?domain=${host}`)).status()).toBe(404);
});
