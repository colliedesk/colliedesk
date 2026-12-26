import { expect, test } from '@playwright/test';
import { databaseFor, psql, servers, uniqueSuffix } from './support/cli';
import { redeemLink } from './support/browser';
import { waitForMail } from './support/mailpit';
import { createWorkspaceWithSlug } from './support/workspace';

// The team's domain is a name below localhost, which a browser opens on this machine without DNS.
const baseURL = servers.mail;
const headers = { Origin: baseURL };
const sql = (query: string) => psql(query, databaseFor(servers.mail));

test('ratings on the team\'s own domain: the email links there, and the customer rates Good on it', async ({ page, browser }) => {
  test.setTimeout(120_000);
  const suffix = uniqueSuffix();
  const [support, customer, host] = [`support-${suffix}@acme.example`, `erin-${suffix}@customer.example`, `help.e2e-${suffix}.localhost`];
  await redeemLink(page, createWorkspaceWithSlug(`E2E Own domain ${suffix}`, `admin-${suffix}@acme.example`, baseURL).url);
  expect((await page.request.put(`${baseURL}/api/v1/channels/email`, { headers, data: { support_address: support } })).status()).toBe(200);
  const { inbound_secret: secret } = await (await page.request.post(`${baseURL}/api/v1/channels/email/secret`, { headers })).json() as { inbound_secret: string };
  expect((await page.request.put(`${baseURL}/api/v1/help-center`, { headers, data: { enabled: true, title: 'Own domain help', locale: 'en' } })).status()).toBe(200);
  const mail = [`From: Erin Customer <${customer}>`, `To: ${support}`, `Subject: Order ${suffix}`, `Message-ID: <own-domain-${suffix}@customer.example>`,
    'Authentication-Results: mx.example.net; spf=pass smtp.mailfrom=customer.example; dkim=pass header.d=customer.example; dmarc=pass header.from=customer.example',
    'Content-Type: text/plain; charset=utf-8', '', 'Where is my order?', ''].join('\r\n');
  const inbound = await page.request.post(`${baseURL}/api/v1/channels/email/inbound`, { headers: { 'Content-Type': 'message/rfc822', 'X-Colliedesk-Inbound-Secret': secret }, data: Buffer.from(mail) });
  const { conversation_id: conversation } = await inbound.json() as { conversation_id: string };
  sql(`INSERT INTO help_center_domains(workspace_id,help_center_id,hostname,claim,token,status,verified_at,checked_at,address_checked_at)
    SELECT workspace_id,primary_help_center_id(workspace_id),'${host}',left(md5('${host}'),24),md5('${host}'),'active',now(),now(),now() FROM conversations WHERE id='${conversation}'`);
  expect((await page.request.post(`${baseURL}/api/v1/conversations/${conversation}/messages`, { headers, data: { kind: 'outgoing', body: 'It arrives on Monday.' } })).status()).toBe(201);
  expect((await page.request.patch(`${baseURL}/api/v1/conversations/${conversation}`, { headers, data: { status: 'resolved' } })).status()).toBe(200);
  sql(`UPDATE satisfaction_surveys SET due_at=now() WHERE conversation_id='${conversation}' AND state='scheduled'`);

  const asked = await waitForMail(customer, 60_000, 'How did we do');
  const good = asked.text.match(/https?:\/\/\S+\/r\/\S+\?v=good/)?.[0] ?? '';
  expect(new URL(good).host).toBe(`${host}:${new URL(baseURL).port}`);

  const theirs = await browser.newContext();
  const customerPage = await theirs.newPage();
  await customerPage.goto(good);
  await customerPage.getByRole('button', { name: 'Good', exact: true }).click();
  await expect(customerPage.getByRole('heading', { name: 'Thanks' })).toBeVisible();
  expect(new URL(customerPage.url()).hostname).toBe(host);
  expect(sql(`SELECT rating FROM satisfaction_surveys WHERE conversation_id='${conversation}'`)).toBe('good');
  await theirs.close();
});
