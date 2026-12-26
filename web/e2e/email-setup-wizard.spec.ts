import { expect, test } from '@playwright/test';
import { createWorkspace, servers, uniqueSuffix } from './support/cli';
import { redeemLink } from './support/browser';
import { untilShown } from './support/clock';
import { waitForMail } from './support/mailpit';

// docs/user/email-channel.md: Settings → Email walks a new workspace through four steps on one page. Each
// step's state is the server's: the first forwarded mail flips step 2 without a reload, and the test
// message's reply, delivered by SMTP (Mailpit), finishes step 4.
const baseURL = servers.mail;

test('email setup: a new workspace saves its address, the first forwarded mail flips step 2 without a reload, and the delivered test reply finishes step 4', async ({ page }) => {
  // The first email shows on the app's inbox poll, every 20 s; the page's clock runs ahead to it.
  test.setTimeout(120_000);
  await page.clock.install();
  const suffix = uniqueSuffix();
  const admin = `admin-${suffix}@acme.example`;
  const support = `support-${suffix}@acme.example`;
  await redeemLink(page, createWorkspace(`Setup Desk ${suffix}`, admin, baseURL));

  // Settings → Email: without an address, the page is the setup at step 1.
  await page.getByRole('link', { name: 'Settings' }).click();
  // A new workspace's Channels page offers to connect the support email; the menu has no item for a channel type.
  await page.getByRole('navigation', { name: 'Settings sections' }).getByRole('link', { name: 'Channels', exact: true }).click();
  await page.getByRole('link', { name: /Connect your support email/ }).click();
  await expect(page).toHaveURL(/\/settings\/channels\/(type|new)\/email$/);
  await expect(page.getByRole('heading', { name: 'Connect your support email' })).toBeVisible();
  const address = page.getByRole('group', { name: 'Your support address' });
  await expect(address).toContainText('Step 1 of 4');
  await expect(page.getByRole('group', { name: 'Forward its mail to Colliedesk' })).toHaveAttribute('aria-disabled', 'true');
  await address.getByRole('textbox', { name: 'Support address' }).fill(support);
  await address.getByRole('button', { name: 'Save support address' }).click();
  await page.waitForURL(/\/settings\/channels\/[0-9a-f-]{36}\/setup$/);

  // Step 2 on a server without forwarding addresses: Other / own server, with the inbound secret.
  const forward = page.getByRole('group', { name: 'Forward its mail to Colliedesk' });
  await expect(forward).toContainText('Step 2 of 4');
  await expect(address).toContainText(support);
  await expect(forward.getByRole('tab', { name: 'Other / own server' })).toHaveAttribute('aria-selected', 'true');
  await forward.getByRole('button', { name: 'Create inbound secret' }).click();
  // The secret is shown once: it opens below its button with the focus and a Copy button of its own.
  const secretField = forward.getByRole('textbox', { name: /Inbound secret/ });
  await expect(secretField).toBeFocused();
  await expect(forward.getByRole('button', { name: 'Copy inbound secret' })).toBeVisible();
  const secret = await secretField.inputValue();
  // Coming back to this tab with the arrow keys keeps the focus on the tab, so the keys go on working.
  const ownServer = forward.getByRole('tab', { name: 'Other / own server' });
  await ownServer.focus();
  await page.keyboard.press('ArrowLeft');
  await expect(ownServer).toHaveAttribute('aria-selected', 'false');
  await page.keyboard.press('ArrowRight');
  await expect(ownServer).toBeFocused();
  const inboundURL = await forward.getByRole('textbox', { name: 'Inbound URL' }).inputValue();
  await expect(forward.getByText('Waiting for first email')).toBeVisible();
  await expect(forward.getByRole('button', { name: 'Continue' })).toBeDisabled();
  await expect(forward.getByRole('button', { name: 'Skip for now' })).toBeEnabled();
  await expect(page.getByRole('complementary', { name: 'Customers see' })).toContainText(`To: ${support}`);

  // The forwarder posts the first customer email; the step flips on the inbox poll, with no reload.
  await page.evaluate(() => { (window as unknown as { stillHere: boolean }).stillHere = true; });
  const inbound = await page.request.post(inboundURL, {
    headers: { 'Content-Type': 'message/rfc822', 'X-Colliedesk-Inbound-Secret': secret },
    data: Buffer.from([`From: Erin Customer <erin-${suffix}@customer.example>`, `To: ${support}`, `Subject: First one ${suffix}`,
      `Message-ID: <first-${suffix}@customer.example>`, 'MIME-Version: 1.0', 'Content-Type: text/plain; charset=utf-8', '', 'Hello there.', ''].join('\r\n')),
  });
  expect(inbound.status()).toBe(200);
  await untilShown(page, () => expect(forward.getByText(/^First email received/)).toBeVisible({ timeout: 1_000 }), 45_000);
  expect(await page.evaluate(() => (window as unknown as { stillHere?: boolean }).stillHere)).toBe(true);
  await expect(forward.getByRole('button', { name: 'Continue' })).toBeEnabled();

  // Continue moves to the next step to do on the same page: replies already leave by the server's relay
  // (step 3 done), so step 4 opens. Measured from the click to the open step on screen.
  const stepChange = await page.evaluate(async () => {
    const button = Array.from(document.querySelectorAll<HTMLButtonElement>('.setup-open button')).find((item) => item.textContent === 'Continue')!;
    const started = performance.now();
    button.click();
    await new Promise<void>((resolve) => {
      const look = () => (document.querySelector('.setup-open')?.textContent?.includes('Step 4 of 4') ? resolve() : requestAnimationFrame(look));
      look();
    });
    return performance.now() - started;
  });
  test.info().annotations.push({ type: 'step change ms', description: stepChange.toFixed(1) });
  console.log(`email setup step change: ${stepChange.toFixed(1)} ms`);
  expect(stepChange).toBeLessThan(200);
  await expect(page.getByRole('group', { name: new RegExp(`Send replies from ${support}`) })).toContainText(`Replies are sent from ${support}.`);

  // Step 4: the test message opens its conversation; the reply goes out by SMTP.
  const setupURL = page.url();
  const test4 = page.getByRole('group', { name: 'Try it with a test message' });
  await expect(test4).toContainText('Step 4 of 4');
  await test4.getByRole('button', { name: 'Send yourself a test message', exact: true }).click();
  await expect(page).toHaveURL(/\/conversations\/[0-9a-f-]{36}$/);
  const reply = `Answering my test (${suffix}).`;
  await page.getByLabel('Message body').last().fill(reply);
  await page.getByRole('button', { name: 'Send reply' }).click();
  await expect(page.getByText('Sent', { exact: true })).toBeVisible({ timeout: 30_000 });
  const delivered = await waitForMail(admin, 30_000, suffix);
  expect(delivered.text).toContain(reply);

  // Back in the setup, step 4 is done because its reply was delivered, and so is the setup.
  await page.goto(setupURL);
  await expect(page.getByRole('group', { name: 'Try it with a test message' })).toContainText('Reply delivered');
  await expect(page.getByRole('status', { name: 'Email is set up' })).toBeVisible();

  // Settings → Email is now the table of addresses.
  await page.goto(`${baseURL}/settings/channels/type/email`);
  const row = page.getByRole('table', { name: 'Support addresses' }).getByRole('row', { name: new RegExp(support) });
  await expect(row).toContainText('Working');
  await expect(row.getByRole('link', { name: `Manage ${support}` })).toBeVisible();
});

// Gmail's confirmation email (SYNTHETIC, written from Google's documented format) reaches the channel through
// the inbound route with a passing sender check from the trusted receiving server: step 2 shows its code and
// Google's confirm link within one 5 s poll, and the email still opens its conversation.
test('email setup: Gmail\'s forwarding confirmation shows its code and confirm link in step 2', async ({ page }) => {
  const suffix = uniqueSuffix();
  const support = `support-${suffix}@acme.example`;
  await redeemLink(page, createWorkspace(`Confirm Desk ${suffix}`, `admin-${suffix}@acme.example`, baseURL));
  await page.goto(`${baseURL}/settings/channels/type/email`);
  await page.getByRole('textbox', { name: 'Support address' }).fill(support);
  await page.getByRole('button', { name: 'Save support address' }).click();
  const forward = page.getByRole('group', { name: 'Forward its mail to Colliedesk' });
  // This server has no forwarding addresses: the step says what to set up, and nothing points at an address.
  await expect(forward).toContainText("Your mailbox can't send here by itself. Set up a forwarder");
  await expect(forward).not.toContainText('address above');
  await forward.getByRole('button', { name: 'Create inbound secret' }).click();
  const secret = await forward.getByRole('textbox', { name: /Inbound secret/ }).inputValue();
  const inboundURL = await forward.getByRole('textbox', { name: 'Inbound URL' }).inputValue();
  await forward.getByRole('tab', { name: 'Gmail' }).click();
  const box = forward.getByRole('region', { name: "Gmail's confirmation email" });
  await expect(box).toContainText('Waiting');

  const confirm = `https://mail-settings.google.com/mail/vf-%5BSYNTHETIC${suffix.replace(/[^0-9a-z]/gi, '')}%5D-abc`;
  const inbound = await page.request.post(inboundURL, {
    headers: { 'Content-Type': 'message/rfc822', 'X-Colliedesk-Inbound-Secret': secret },
    data: Buffer.from([
      'Authentication-Results: mx.example.net; spf=pass smtp.mailfrom=google.com; dkim=pass header.d=google.com; dmarc=pass header.from=google.com',
      'From: Gmail Team <forwarding-noreply@google.com>', `To: ${support}`,
      `Subject: (#482913557) Gmail Forwarding Confirmation - Receive Mail from ${support}`, `Message-ID: <confirm-${suffix}@google.com>`,
      'MIME-Version: 1.0', 'Content-Type: text/plain; charset=utf-8', '',
      `${support} has requested to automatically forward mail to your email address.`, 'Confirmation code: 482913557', '',
      'To allow it, please click the link below to confirm the request:', '', confirm, '',
    ].join('\r\n')),
  });
  expect(inbound.status()).toBe(200);
  const { conversation_id: conversation } = await inbound.json() as { conversation_id: string };
  await expect(box).toContainText('Confirmation code 482913557', { timeout: 10_000 });
  const link = box.getByRole('link', { name: /Open confirm link/ });
  await expect(link).toHaveAttribute('href', confirm);
  await expect(link).toHaveAttribute('target', '_blank');
  await expect(link).toHaveAttribute('rel', 'noreferrer');
  await expect(box.getByRole('link', { name: 'Open its conversation' })).toHaveAttribute('href', `/conversations/${conversation}`);
});
