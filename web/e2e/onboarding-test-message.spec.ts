import { expect, test } from '@playwright/test';
import type { Page } from '@playwright/test';
import { openQuickStart } from './support/browser';
import { servers, uniqueSuffix } from './support/cli';
import { IdentityProvider } from './support/identity-provider';
import { mailpit, waitForMail } from './support/mailpit';
import { signUp } from './support/signup';

// A new team's first success without a forwarder or a terminal (docs/user/email-channel.md, "Send
// yourself a test message"): on the hosted cloud, a fresh trial connects its support address, sends
// itself a test message from the empty inbox, answers it on the trial and gets the reply by SMTP.
const baseURL = servers.cloud;
const provider = new IdentityProvider();

test('test message: a new cloud workspace sends itself a test message from the empty inbox, answers it on the trial, and the reply is delivered', { tag: '@onboarding' }, async ({ page }) => {
  const suffix = uniqueSuffix();
  const adminEmail = `owner-${suffix}@acme.example`;
  const support = `support-${suffix}@acme.example`;
  expect((await signUp(page, provider, adminEmail, `Test Message Desk ${suffix}`)).status()).toBe(201);
  await page.goto(baseURL);
  await expect(page.getByRole('region', { name: 'Plan notices' })).toContainText(/Trial ends [A-Z][a-z]{2} \d{1,2}/);

  await (await openQuickStart(page)).getByRole('link', { name: /Receive customer email/ }).click();
  await page.getByRole('textbox', { name: 'Support address' }).fill(support);
  await page.getByRole('button', { name: 'Save support address' }).click();
  await expect(page.getByRole('group', { name: 'Forward its mail to Colliedesk' })).toContainText('Step 2 of 4');

  // Back on the empty inbox (the setup flow has no rail; leaving it opens the inbox), one click brings a
  // conversation from the agent's own address.
  await page.getByRole('link', { name: 'Exit setup' }).click();
  await page.getByRole('region', { name: 'Get started' }).getByRole('button', { name: 'Send yourself a test message', exact: true }).click();
  await expect(page).toHaveURL(/\/conversations\/[0-9a-f-]{36}$/);
  await expect(page.getByRole('region', { name: /timeline/i }).getByText('This is a test message you sent yourself from Colliedesk.')).toBeVisible();

  // The trial lets this reply go: its only recipient is the workspace's own, verified agent.
  const reply = `Answering my own test (${suffix}).`;
  await page.getByLabel('Message body').last().fill(reply);
  await page.getByRole('button', { name: 'Send reply' }).click();
  await expect(page.getByText('Sent', { exact: true })).toBeVisible({ timeout: 30_000 });

  const delivered = await waitForMail(adminEmail, 30_000, suffix);
  expect(delivered.from).toBe(support);
  expect(delivered.subject).toBe('Re: Test message from Colliedesk');
  expect(delivered.text).toContain(reply);
});

// The Connection tab offers the same test message before any inbound secret exists: like the inbox's action,
// a press opens the conversation it started, and presses fired in one burst open a single conversation.
test('the Connection tab sends one test message before an inbound secret exists and opens its conversation', async ({ page }) => {
  const suffix = uniqueSuffix();
  const adminEmail = `owner-${suffix}@acme.example`;
  expect((await signUp(page, provider, adminEmail, `Connection Test ${suffix}`)).status()).toBe(201);
  await page.goto(baseURL);
  await (await openQuickStart(page)).getByRole('link', { name: /Receive customer email/ }).click();
  await page.getByRole('textbox', { name: 'Support address' }).fill(`support-${suffix}@acme.example`);
  await page.getByRole('button', { name: 'Save support address' }).click();
  await page.getByRole('link', { name: 'Manage this address' }).click();
  await expect(page.getByRole('tab', { name: 'Connection' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Create inbound secret' })).toBeVisible();

  const send = page.getByRole('button', { name: 'Send yourself a test message', exact: true });
  await send.evaluate((button: HTMLButtonElement) => { button.click(); button.click(); button.click(); });
  await expect(page).toHaveURL(/\/conversations\/[0-9a-f-]{36}$/);
  await expect(page.getByRole('region', { name: /timeline/i }).getByText('This is a test message you sent yourself from Colliedesk.')).toBeVisible();
  const list = page.getByRole('region', { name: 'Conversation list' });
  await expect(list.getByText('Test message from Colliedesk')).toHaveCount(1);
});

// openEmailStep signs a new team up and saves its support address in the setup flow, coming from the last step.
async function openEmailStep(page: Page, suffix: string) {
  expect((await signUp(page, provider, `owner-${suffix}@acme.example`, `First Reply ${suffix}`)).status()).toBe(201);
  await page.goto(`${baseURL}/setup/first_reply`);
  await page.getByRole('link', { name: 'Set up email first' }).click();
  await page.getByRole('textbox', { name: 'Support address' }).fill(`support-${suffix}@acme.example`);
  await page.getByRole('button', { name: 'Save support address' }).click();
  return { forward: page.getByRole('group', { name: 'Forward its mail to Colliedesk' }),
    next: page.getByRole('navigation', { name: 'Setup flow' }).getByRole('button', { name: /^Next: / }) };
}

test('the first reply is one press after the support address, before any forwarding; back in the setup, forwarding is what is left', async ({ page }) => {
  const suffix = uniqueSuffix();
  const { forward, next } = await openEmailStep(page, suffix);
  const send = forward.getByRole('button', { name: 'Send yourself a test message', exact: true });
  await expect(send).toBeInViewport();
  await send.click();
  await expect(page).toHaveURL(/\/conversations\/[0-9a-f-]{36}$/);
  await page.getByLabel('Message body').last().fill(`First reply (${suffix}).`);
  await page.getByRole('button', { name: 'Send reply' }).click();
  await expect(page.getByText('Sent', { exact: true })).toBeVisible({ timeout: 30_000 });

  await page.goto(`${baseURL}/setup/email`);
  await expect(page.getByRole('group', { name: 'Try it with a test message' })).toContainText('Reply delivered');
  await expect(forward).toContainText('Step 2 of 4');
  await expect(page.getByRole('status', { name: 'Email is set up' })).toHaveCount(0);
  await expect(next).toBeEnabled();
});

test('skipping the forwarding opens the next step of the setup flow', async ({ page }) => {
  const { forward, next } = await openEmailStep(page, uniqueSuffix());
  await expect(next).toBeDisabled();
  await forward.getByRole('button', { name: 'Skip for now' }).click();
  await expect(next).toBeEnabled();
  await expect(page.getByText(/Your email needs attention/)).toHaveCount(0);
  await next.click();
  await expect(page).toHaveURL(`${baseURL}/setup/import`);
});

// Two first-visitor walkthroughs found the plan sending a new team to the import first, with the first reply last.
test('the plan starts with the test message once there is a mailbox, and drops it after the first reply', async ({ page }) => {
  const suffix = uniqueSuffix();
  await openEmailStep(page, suffix);
  await expect(page.getByRole('group', { name: 'Forward its mail to Colliedesk' })).toContainText('Step 2 of 4');
  await page.goto(`${baseURL}/setup`);
  await page.getByRole('region', { name: 'Send your first reply now' }).getByRole('button', { name: 'Send yourself a test message', exact: true }).click();
  await expect(page).toHaveURL(/\/conversations\/[0-9a-f-]{36}$/);
  await page.getByLabel('Message body').last().fill(`First reply (${suffix}).`);
  await page.getByRole('button', { name: 'Send reply' }).click();
  await expect(page.getByText('Sent', { exact: true })).toBeVisible({ timeout: 30_000 });
  await page.goto(`${baseURL}/setup`);
  await expect(page.getByRole('link', { name: 'Answer your first email' })).toHaveAccessibleDescription('Done');
  await expect(page.getByRole('region', { name: 'Send your first reply now' })).toHaveCount(0);
});

// The mailbox is Mailpit: what it received is posted on as the forwarder would, byte for byte.
test('check forwarding: the email to the support address comes back through the mailbox, and the step says that forwarding works', { tag: '@onboarding' }, async ({ page }) => {
  const suffix = uniqueSuffix();
  const { forward, next } = await openEmailStep(page, suffix);
  await forward.getByRole('button', { name: 'Check forwarding' }).click();
  await expect(forward.getByRole('status')).toContainText('Waiting for it to come back');

  const channels = await (await page.request.get(`${baseURL}/api/v1/channels`)).json() as { items: Array<{ id: string; type: string; summary: string }> };
  const channel = channels.items.find((item) => item.type === 'email')!;
  const check = await waitForMail(channel.summary, 30_000, 'forwarding check');
  expect(check.text).toContain('You do not need to reply or forward it.');
  const raw = await (await fetch(`${mailpit.api}/api/v1/message/${check.id}/raw`)).text();
  const { inbound_secret: secret } = await (await page.request.post(`${baseURL}/api/v1/channels/${channel.id}/email/secret`, { headers: { Origin: baseURL } })).json() as { inbound_secret: string };
  const back = await page.request.post(`${baseURL}/api/v1/channels/email/inbound`, { headers: { 'Content-Type': 'message/rfc822', 'X-Colliedesk-Inbound-Secret': secret }, data: raw });
  expect(await back.json()).toMatchObject({ status: 'dropped', reason: 'forwarding_check' });

  await expect(forward.getByRole('status')).toContainText('Forwarding works. Mail came through your mailbox at');
  await expect(next).toBeEnabled();
  await page.goto(`${baseURL}/setup`);
  await expect(page.getByRole('link', { name: 'Receive customer email' })).toHaveAccessibleDescription('Done');
});
