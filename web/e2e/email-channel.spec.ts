import { execFileSync } from 'node:child_process';
import { expect, test } from '@playwright/test';
import { redeemLink, sayNotNow } from './support/browser';
import { createWorkspace, databaseFor, databaseURL, goEnv, psql, servers, uniqueSuffix } from './support/cli';

const baseURL = servers.main;

test('connects email, receives a customer email and shows why the reply is not emailed', async ({ page }) => {
  const suffix = `${Date.now()}-${process.pid}`;
  const pairingURL = execFileSync('go', [
    'run', './cmd/collie', 'create-workspace',
    '--name', `E2E Mail ${suffix}`, '--admin-email', `admin-${suffix}@example.com`,
  ], {
    cwd: '../server', encoding: 'utf8',
    env: {
      ...process.env, APP_ORIGIN: baseURL, DATABASE_URL: databaseURL,
      ...goEnv,
    },
  }).trim();
  await page.goto(pairingURL);
  await page.getByRole('button', { name: 'Continue to Colliedesk' }).click();
  await expect(page).toHaveURL(`${baseURL}/`);
  await sayNotNow(page);

  await page.goto(`${baseURL}/settings`);
  await page.getByRole('navigation', { name: 'Settings sections' }).getByRole('link', { name: 'Channels' }).click();
  await page.getByRole('link', { name: 'Connect your support email' }).click();
  await page.getByRole('textbox', { name: 'Support address' }).fill(`support-${suffix}@example.com`);
  await page.getByRole('button', { name: 'Save support address' }).click();
  await page.getByRole('button', { name: 'Create inbound secret' }).click();
  const secret = await page.getByRole('textbox', { name: /Inbound secret/ }).inputValue();
  expect(secret).toContain('.');
  // How replies leave is the setup's step 3, reached by skipping forwarding for now.
  await page.getByRole('group', { name: 'Forward its mail to Colliedesk' }).getByRole('button', { name: 'Skip for now' }).click();
  await expect(page.getByText(/Outgoing email is not configured/)).toBeVisible();
  await expect(page.getByText(/Replies cannot be emailed yet/)).toBeVisible();
  await expect(page.getByRole('textbox', { name: 'TXT record name' })).toHaveValue(`_colliedesk.example.com`);

  const raw = [
    `From: Erin Customer <erin-${suffix}@customer.example>`,
    `To: support-${suffix}@example.com`,
    'Subject: E2E email thread',
    `Message-ID: <e2e-${suffix}@customer.example>`,
    'Authentication-Results: mx.example.net; dmarc=fail header.from=customer.example',
    'MIME-Version: 1.0',
    'Content-Type: multipart/mixed; boundary="e2e"',
    '',
    '--e2e',
    'Content-Type: text/plain; charset=utf-8',
    '',
    'My order never arrived.',
    '--e2e',
    'Content-Type: application/pdf; name="receipt.pdf"',
    'Content-Disposition: attachment; filename="receipt.pdf"',
    'Content-Transfer-Encoding: base64',
    '',
    Buffer.from('%PDF-1.4 e2e receipt').toString('base64'),
    '--e2e--',
  ].join('\r\n');
  const inbound = await page.request.post(`${baseURL}/api/v1/channels/email/inbound`, {
    headers: { 'Content-Type': 'message/rfc822', 'X-Colliedesk-Inbound-Secret': secret }, data: Buffer.from(raw),
  });
  expect(inbound.status()).toBe(200);
  expect((await inbound.json() as { status: string }).status).toBe('created');

  await page.goto(`${baseURL}/`);
  await page.getByRole('button', { name: /E2E email thread/i }).click();
  await expect(page.getByRole('region', { name: /timeline/i }).getByText('My order never arrived.')).toBeVisible();
  await expect(page.getByText(`erin-${suffix}@customer.example`)).toBeVisible();
  await expect(page.getByText('Failed sender verification')).toBeVisible();
  const receipt = page.getByRole('link', { name: 'receipt.pdf' });
  await expect(receipt).toBeVisible();
  const download = await page.request.get(`${baseURL}${await receipt.getAttribute('href')}`);
  expect(await download.text()).toBe('%PDF-1.4 e2e receipt');
  await expect(page.getByRole('link', { name: 'Download original email' })).toBeVisible();
  await expect(page.getByRole('status')).toHaveText(/Outgoing email is not configured on this server/);

  await page.getByLabel('Message body').last().fill('We are on it.');
  await page.getByRole('button', { name: 'Send reply' }).click();
  await expect(page.getByText('We are on it.')).toBeVisible();
  // exact: the closed Filter menu holds a hidden "Reply delivery failed" option.
  const failed = page.getByText('Delivery failed', { exact: true });
  await expect(failed).toBeVisible();
  await expect(failed).toHaveAttribute('title', /not configured/);
});

// A busy address that went quiet (the worker's pass is the server's test): the channel list and the channel say
// when its last email came and what to check, the Settings menu lights its dot, and the next email ends it with
// nothing to press. It needs a server that can send replies (the mail server): without that, sending is the problem.
test('an address that stopped receiving email says so, with a long address and a long forwarding address, until the next email', async ({ page }) => {
  const suffix = uniqueSuffix();
  const support = `customer-success-and-onboarding-team-international-${suffix}@very-long-company-name-example.com`;
  const mailURL = servers.mail;
  const mailDatabase = databaseFor(mailURL);
  await redeemLink(page, createWorkspace(`Quiet Desk ${suffix}`, `admin-${suffix}@acme.example`, mailURL));
  await page.goto(`${mailURL}/settings/channels`);
  await page.getByRole('link', { name: 'Connect your support email' }).click();
  await page.getByRole('textbox', { name: 'Support address' }).fill(support);
  await page.getByRole('button', { name: 'Save support address' }).click();
  await page.getByRole('button', { name: 'Create inbound secret' }).click();
  const secret = await page.getByRole('textbox', { name: /Inbound secret/ }).inputValue();
  const send = (id: string) => page.request.post(`${mailURL}/api/v1/channels/email/inbound`, {
    headers: { 'Content-Type': 'message/rfc822', 'X-Colliedesk-Inbound-Secret': secret },
    data: Buffer.from([`From: Erin Customer <erin-${suffix}@customer.example>`, `To: ${support}`, `Subject: Quiet ${id}`,
      `Message-ID: <quiet-${id}-${suffix}@customer.example>`, '', 'Hello.'].join('\r\n')),
  });
  expect((await send('first')).status()).toBe(200);

  const quietWords = new RegExp(`No email has arrived at ${support.replaceAll('.', '\\.')} since .*\\. Check that .*\\. This clears by itself when the next email arrives\\.`);
  await page.goto(`${mailURL}/settings/channels`);
  await expect(page.getByText('Needs attention:')).toHaveCount(0);
  const [workspaceID, channelID, lastEmail] = psql(`SELECT e.workspace_id,e.channel_id,max(e.received_at) FROM channel_inbound_events e
    JOIN workspaces w ON w.id=e.workspace_id WHERE w.name='Quiet Desk ${suffix}' GROUP BY 1,2`, mailDatabase).split('|');
  psql(`INSERT INTO channel_quiet_spells(workspace_id,channel_id,since,detected_at) VALUES('${workspaceID}','${channelID}','${lastEmail}',now())`, mailDatabase);

  await page.goto(`${mailURL}/settings/channels`);
  await expect(page.getByText('Needs attention:')).toBeVisible();
  await expect(page.getByText(quietWords)).toBeVisible();
  await expect(page.getByRole('navigation', { name: 'Settings sections' }).getByRole('img', { name: 'A channel needs attention' })).toBeVisible();
  await page.goto(`${mailURL}/settings/channels/${channelID}`);
  await expect(page.getByText(quietWords)).toBeVisible();

  expect((await send('again')).status()).toBe(200);
  await page.goto(`${mailURL}/settings/channels`);
  await expect(page.getByText(support).first()).toBeVisible();
  await expect(page.getByText('Needs attention:')).toHaveCount(0);
  await expect(page.getByText(quietWords)).toHaveCount(0);
});
