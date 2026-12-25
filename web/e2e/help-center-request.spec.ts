import { expect, test } from '@playwright/test';
import type { Browser, Page } from '@playwright/test';
import { servers, uniqueSuffix } from './support/cli';
import { IdentityProvider } from './support/identity-provider';
import { waitForMail } from './support/mailpit';
import { signUp } from './support/signup';

// Help center requests (#290, docs/user/help-center-requests.md): an admin turns on Customer requests on the help
// center's card; a customer sends Submit a request with two files, confirms it from the email, and lands in My
// requests on it. The team, on a trial, sees the conversation with its two files and the proven address, and its reply
// leaves by email; the customer sees the reply in My requests. Another browser, without the sign-in, sees none of it.
// On the cloud server: it sends by SMTP to Mailpit (the confirmation, the reply) and runs trials.

const provider = new IdentityProvider();
const baseURL = servers.cloud;
const headers = { Origin: baseURL };

// noSideScroll fails when the page scrolls sideways at the width it is shown at.
async function noSideScroll(page: Page, where: string) {
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
  expect(overflow, `${where} scrolls sideways by ${overflow}px`).toBeLessThanOrEqual(0);
}

async function journey(page: Page, browser: Browser, width: number) {
  test.setTimeout(240_000);
  const suffix = uniqueSuffix();
  const signup = await signUp(page, provider, `owner-${suffix}@shop.example`, `e2e-requests-${width}-${suffix}`);
  expect(signup.status()).toBe(201);
  await page.setViewportSize({ width, height: 900 });
  expect((await page.request.put(`${baseURL}/api/v1/help-center`, { headers, data: { enabled: true, title: 'Shop Help', locale: 'en' } })).status()).toBe(200);
  // Replies to a request leave by the workspace's email channel, as a web form's do.
  const support = `support-${suffix}@shop.example`;
  expect((await page.request.put(`${baseURL}/api/v1/channels/email`, { headers, data: { support_address: support } })).status()).toBe(200);

  // The admin: Knowledge base → Settings, the help center's card, one click.
  await page.goto(`${baseURL}/knowledge/settings`);
  const requests = page.getByRole('region', { name: 'Customer requests' });
  const box = requests.getByRole('checkbox', { name: 'Show Submit a request and My requests' });
  await expect(box).not.toBeChecked();
  await box.click();
  await expect(box).toBeChecked();
  const form = requests.getByRole('link', { name: 'Submit a request' });
  await expect(form).toBeVisible();
  await expect(requests.getByRole('link', { name: 'Help center requests' })).toBeVisible();
  await expect(requests.getByText('No request is waiting for its email to be confirmed.')).toBeVisible();
  await noSideScroll(page, 'the help center settings');
  const formURL = new URL((await form.getAttribute('href'))!);
  formURL.searchParams.delete('colliedesk_team');

  // The customer, in a browser of their own: the form with two files.
  const customer = `erin-${suffix}@customer.example`;
  const subject = `The replacement charger ${suffix} does not fit`;
  const theirs = await browser.newContext({ viewport: { width, height: 900 } });
  const site = await theirs.newPage();
  await site.goto(formURL.toString());
  await expect(site.getByRole('heading', { level: 1, name: 'Submit a request' })).toBeVisible();
  await noSideScroll(site, 'Submit a request');
  await site.getByLabel('Your email address').fill(customer);
  await site.getByLabel('Subject').fill(subject);
  await site.getByLabel('Description').fill('The plug is round.\nMy socket takes a flat one.');
  await site.getByLabel(/^Attachments/).setInputFiles([
    { name: 'socket photo.png', mimeType: 'image/png', buffer: Buffer.from('89504e470d0a1a0a', 'hex') },
    { name: 'order-4521.txt', mimeType: 'text/plain', buffer: Buffer.from(`order 4521 ${suffix}\n`) },
  ]);
  await site.getByRole('button', { name: 'Submit request' }).click();
  await expect(site.getByRole('heading', { level: 1, name: 'Check your inbox' })).toBeVisible();

  // Nothing reaches the inbox before the customer confirms: the team sees it waiting, read-only.
  await page.reload();
  await expect(page.getByRole('region', { name: 'Customer requests' }).getByRole('list', { name: 'Requests waiting for confirmation' })).toContainText(customer);

  // The email holds a link to a page with a button; opening it confirms nothing, Confirm does, and opens My requests on it.
  const mail = await waitForMail(customer, 60_000);
  expect(mail.subject).toBe('Confirm your request to Shop Help');
  expect(mail.text).not.toContain(subject);
  const link = mail.text.match(/https?:\/\/\S+\/requests\/confirm\/[A-Za-z0-9_-]{43}/)?.[0];
  expect(link, mail.text).toBeTruthy();
  await site.goto(link!);
  await expect(site.getByRole('heading', { level: 1, name: 'Confirm your request' })).toBeVisible();
  await site.getByRole('button', { name: 'Confirm request' }).click();
  await expect(site.getByRole('status')).toContainText('Request confirmed.');
  await expect(site.getByRole('heading', { level: 1, name: subject })).toBeVisible();
  await expect(site).toHaveURL(/\/requests\/\d+\?confirmed=1$/);
  const requestURL = site.url().replace(/\?.*$/, '');
  await noSideScroll(site, 'the request in My requests');

  // The team: the conversation, the proven address, both files; a trial replies to it.
  await page.goto(`${baseURL}/`);
  await page.getByRole('button', { name: new RegExp(`^Open .*${subject}`) }).first().click();
  await expect(page.getByRole('heading', { level: 2, name: subject })).toBeVisible();
  const first = page.getByRole('article').filter({ hasText: 'The plug is round.' });
  await expect(first.getByText('Email confirmed (help center)')).toBeVisible();
  await expect(first.getByText(/^Sent /)).toBeVisible();
  await expect(first.getByText('socket photo.png')).toBeVisible();
  await expect(first.getByText('order-4521.txt')).toBeVisible();
  const answer = `A flat-plug charger ${suffix} is on its way.`;
  await page.getByLabel('Message body').fill(answer);
  await page.getByRole('button', { name: 'Send reply' }).click();
  await expect(page.getByRole('article').filter({ hasText: answer })).toBeVisible();
  // The trial lets it go: the address is proven. It leaves by email from the support address.
  await expect(page.getByText('Sent', { exact: true })).toBeVisible({ timeout: 30_000 });
  await expect(page.getByRole('alert').filter({ hasText: /trial/i })).toHaveCount(0);
  const delivered = await waitForMail(customer, 60_000, 'flat-plug');
  expect(delivered.from).toBe(support);
  expect(delivered.text).toContain(answer);

  // The customer sees the reply on the request.
  await site.goto(requestURL);
  await expect(site.getByText(answer)).toBeVisible();
  await expect(site.getByText('The plug is round.')).toBeVisible();
  await theirs.close();

  // Another browser, signed in to nothing, asks for the same request: the help center has no such page for it.
  const other = await browser.newContext({ viewport: { width, height: 900 } });
  const stranger = await other.newPage();
  await stranger.goto(requestURL);
  await expect(stranger.getByText(answer)).toHaveCount(0);
  await expect(stranger.getByText(subject)).toHaveCount(0);
  await other.close();
}

test('help center requests: an admin turns them on in one click, a customer submits with two files, confirms from the email and sees the trial team\'s reply in My requests; another browser sees nothing (1280 px)', { tag: '@journey' }, async ({ page, browser }) => {
  await journey(page, browser, 1280);
});

test('help center requests on a phone: the same at 390 px, and no page scrolls sideways', { tag: '@journey' }, async ({ page, browser }) => {
  await journey(page, browser, 390);
});
