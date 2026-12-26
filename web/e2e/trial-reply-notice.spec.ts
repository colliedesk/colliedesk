import { expect, test } from '@playwright/test';
import type { Page } from '@playwright/test';
import { databaseFor, psql, servers, uniqueSuffix } from './support/cli';
import { IdentityProvider } from './support/identity-provider';
import { newClientAddress, signUp } from './support/signup';

// On a trial, a customer who typed their address in a web form cannot be answered yet (docs/user/billing.md, "Who
// you can write to"). The conversation says so before a word is written, and lets the reply go by itself once the
// sending domain is verified, which happens in another tab or by another person.
const baseURL = servers.cloud;
const provider = new IdentityProvider();

test('trial: a reply that cannot go says why before it is written, a note goes, and the reply goes once the domain is verified', { tag: '@journey' }, ({ page }) =>
  answerATypedAddress(page, { width: 1280, height: 800 }));

test('trial on a phone: the reason a reply cannot go, the box and its button share the screen, and the reply goes once the domain is verified', { tag: '@journey' }, ({ page }) =>
  answerATypedAddress(page, { width: 390, height: 844 }));

async function answerATypedAddress(page: Page, viewport: { width: number; height: number }) {
  await page.setViewportSize(viewport);
  const suffix = uniqueSuffix();
  expect((await signUp(page, provider, `owner-${suffix}@acme.example`, `Trial Reply ${suffix}`)).status()).toBe(201);
  const change = (path: string, data: object) => page.request.put(`${baseURL}/api/v1${path}`, { headers: { Origin: baseURL }, data });
  expect((await change('/channels/email', { support_address: `support@${suffix}.example` })).status()).toBe(200);
  const form = await change('/channels/web-form', { enabled: true, allowed_origins: [] });
  expect(form.status()).toBe(200);
  const { submit_path: submitPath } = await form.json() as { submit_path: string };
  const submitted = await page.request.post(`${baseURL}${submitPath}`, { headers: { 'X-Forwarded-For': newClientAddress() }, data: { email: `ana-${suffix}@customer.example`, message: 'Where is my order?' } });
  expect(submitted.status()).toBe(202);
  const { items } = await (await page.request.get(`${baseURL}/api/v1/conversations`)).json() as { items: Array<{ id: string }> };

  await page.goto(`${baseURL}/conversations/${items[0].id}`);
  const notice = page.getByRole('status').filter({ hasText: 'This customer typed their email address, so Colliedesk cannot confirm it is theirs.' });
  await expect(notice).toBeVisible();
  await expect(notice.getByRole('link', { name: 'Choose a plan' })).toHaveAttribute('href', '/settings/billing');
  const body = page.getByLabel('Message body').last();
  const send = page.getByRole('button', { name: 'Send reply' });
  await expect(send).toBeDisabled();
  // The notice, the box and its button share the screen, and nothing scrolls sideways.
  await expect(notice).toBeInViewport({ ratio: 1 });
  await expect(send).toBeInViewport({ ratio: 1 });
  expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0);
  await page.screenshot({ path: test.info().outputPath(`refused-${viewport.width}.png`) });

  // A private note goes as before, and the notice says nothing of it.
  await page.getByRole('button', { name: /^(Private note|Write a private note)/ }).filter({ visible: true }).first().click();
  await expect(notice).toBeHidden();
  await body.fill(`Called Ana (${suffix}).`);
  await page.getByRole('button', { name: 'Add private note' }).click();
  await expect(page.getByRole('region', { name: /timeline/i }).getByText(`Called Ana (${suffix}).`)).toBeVisible();

  // What was started stays in the box while the reply waits.
  await page.getByRole('button', { name: /^Reply/ }).filter({ visible: true }).first().click();
  await expect(notice).toBeVisible();
  await body.fill(`It ships today (${suffix}).`);
  await expect(send).toBeDisabled();

  // The link leads to where the domain is verified.
  const verify = await notice.getByRole('link', { name: 'Verify your sending domain in Settings' }).getAttribute('href');
  const settings = await page.context().newPage();
  await settings.goto(`${baseURL}${verify}`);
  await expect(settings.getByRole('button', { name: /^(Verify|Check)/ }).first()).toBeVisible();
  await settings.close();

  psql(`UPDATE email_domains SET verified_at=now() WHERE domain='${suffix}.example'`, databaseFor(servers.cloud));
  // The page asks again by itself on the inbox's 20-second beat, and at once when the person comes back to the tab.
  if (viewport.width < 700) await page.evaluate(() => { document.dispatchEvent(new Event('visibilitychange', { bubbles: true })); });
  await expect(notice).toHaveCount(0, { timeout: viewport.width < 700 ? 10_000 : 40_000 });
  await expect(body).toHaveValue(`It ships today (${suffix}).`);
  await send.click();
  await expect(page.getByText('Sent', { exact: true })).toBeVisible({ timeout: 30_000 });
}
