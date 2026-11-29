import { expect, test } from '@playwright/test';
import { databaseFor, psql, servers, uniqueSuffix } from './support/cli';
import { redeemLink } from './support/browser';
import { waitForMail } from './support/mailpit';
import { createWorkspaceWithSlug } from './support/workspace';

// The mail server sends replies by SMTP to Mailpit, as a real install does, and its address makes links customers open.
const baseURL = servers.mail;
const headers = { Origin: baseURL };
const sql = (query: string) => psql(query, databaseFor(servers.mail));

test('ratings: an agent answers and resolves, an hour later the customer rates Bad with a comment from the email, and the team sees it on the conversation and in Reports', { tag: '@journey' }, async ({ page, browser }) => {
  // The request waits for the send worker, the mail for Mailpit, the numbers for the results worker.
  test.setTimeout(180_000);
  const suffix = uniqueSuffix();
  const support = `support-${suffix}@acme.example`;
  const customer = `erin-${suffix}@customer.example`;
  const subject = `Refund for order 4521 was charged twice on my card ${suffix}`;
  const workspace = createWorkspaceWithSlug(`E2E Ratings ${suffix}`, `admin-${suffix}@acme.example`, servers.mail);
  await redeemLink(page, workspace.url);
  expect((await page.request.put(`${baseURL}/api/v1/channels/email`, { headers, data: { support_address: support } })).status()).toBe(200);
  const { inbound_secret: secret } = await (await page.request.post(`${baseURL}/api/v1/channels/email/secret`, { headers })).json() as { inbound_secret: string };

  // A new workspace asks for ratings: Settings says so and from which channel.
  await page.goto(`${baseURL}/settings/general`);
  const section = page.getByRole('region', { name: 'Customer satisfaction' });
  await expect(section.getByRole('switch', { name: 'Send a rating request' })).toBeChecked();
  await expect(section.getByText(/^Sent by .+, an hour after resolving\.$/)).toBeVisible();

  // The customer writes twice; the conversation is open with its messages.
  const mail = (n: number, inReplyTo?: string) => Buffer.from([`From: Erin Customer <${customer}>`, `To: ${support}`, `Subject: ${n === 1 ? subject : `Re: ${subject}`}`,
    `Message-ID: <rating-${n}-${suffix}@customer.example>`, ...(inReplyTo ? [`In-Reply-To: <${inReplyTo}>`] : []), 'Date: Sun, 29 Nov 2026 09:00:00 +0000', 'MIME-Version: 1.0',
    'Authentication-Results: mx.example.net; spf=pass smtp.mailfrom=customer.example; dkim=pass header.d=customer.example; dmarc=pass header.from=customer.example',
    'Content-Type: text/plain; charset=utf-8', '', n === 1 ? 'I was charged twice for order 4521.' : 'Here is the bank statement line.', ''].join('\r\n'));
  const inbound = await page.request.post(`${baseURL}/api/v1/channels/email/inbound`, { headers: { 'Content-Type': 'message/rfc822', 'X-Colliedesk-Inbound-Secret': secret }, data: mail(1) });
  expect(inbound.status()).toBe(200);
  const { conversation_id: conversation } = await inbound.json() as { conversation_id: string };
  expect((await page.request.post(`${baseURL}/api/v1/channels/email/inbound`, { headers: { 'Content-Type': 'message/rfc822', 'X-Colliedesk-Inbound-Secret': secret },
    data: mail(2, `rating-1-${suffix}@customer.example`) })).status()).toBe(200);
  await page.goto(`${baseURL}/conversations/${conversation}`);
  await expect(page.getByRole('article').filter({ hasText: 'Here is the bank statement line.' })).toBeVisible();

  // The agent answers, then resolves: the header names the rating request, and the toast says when it goes.
  await page.getByLabel('Message body').fill('The duplicate charge is reversed. Your bank shows it in 5 to 7 working days.');
  await page.getByRole('button', { name: 'Send reply' }).click();
  await expect(page.getByRole('article').filter({ hasText: 'The duplicate charge is reversed.' })).toBeVisible();
  await page.getByRole('button', { name: 'Resolve and ask the customer for a rating by email' }).click();
  await expect(page.getByRole('status', { name: 'Resolved' })).toContainText(/Erin Customer gets a rating request at /);
  await page.goto(`${baseURL}/conversations/${conversation}`);
  await expect(page.getByText(/^Rating request goes to Erin Customer at /)).toBeVisible();

  // An hour later (here: now) the request goes by email, in the thread, with a Good and a Bad link the team never sees.
  sql(`UPDATE satisfaction_surveys SET due_at=now() WHERE conversation_id='${conversation}' AND state='scheduled'`);
  const asked = await waitForMail(customer, 60_000, 'How did we do');
  expect(asked.subject).toBe(`Re: ${subject}`);
  const bad = asked.text.match(/https?:\/\/\S+\/r\/\S+\?v=bad/)?.[0];
  expect(bad, asked.text).toBeTruthy();
  await page.reload();
  const request = page.getByRole('article').filter({ hasText: 'Rating request · not a reply' });
  await expect(request.getByText(/^No rating yet · the link works until /)).toBeVisible();
  await expect(request).not.toContainText('/r/');

  // The customer opens Bad in their own browser: opening records nothing, one press does, then a comment of three lines.
  const theirs = await browser.newContext();
  const customerPage = await theirs.newPage();
  await customerPage.goto(bad!);
  expect(sql(`SELECT state FROM satisfaction_surveys WHERE conversation_id='${conversation}'`)).toBe('sent');
  await customerPage.getByRole('button', { name: 'Bad', exact: true }).click();
  await expect(customerPage.getByRole('heading', { name: 'Thanks for telling us' })).toBeVisible();
  const comment = 'The first reply came fast.\nBut the refund took nine days.\nPlease fix the bank step.';
  await customerPage.getByLabel('What could we do better? (optional)').fill(comment);
  await customerPage.getByRole('button', { name: 'Send comment' }).click();
  await expect(customerPage.getByText('The refund took nine days', { exact: false })).toBeVisible();
  // A reload sends nothing again.
  await customerPage.reload();
  expect(sql(`SELECT rating||':'||changed FROM satisfaction_surveys WHERE conversation_id='${conversation}'`)).toBe('bad:false');
  await theirs.close();

  // The team sees it on the conversation: the header mark opens the request; the comment keeps its lines.
  await page.reload();
  await expect(page.getByText('Erin Customer rated Bad', { exact: true })).toBeVisible();
  const mark = page.getByRole('link', { name: /^Erin Customer rated Bad on .+ · open the rating$/ });
  await expect(mark).toHaveText('Rated Bad');
  await mark.click();
  await expect(request).toBeFocused();
  expect(await page.locator('.satisfaction-comment').textContent()).toBe(comment);

  // Reports counts it for the agent, and its Bad number opens this conversation.
  psql(`UPDATE results_state SET computed_at=NULL,claimed_until=NULL WHERE workspace_id=(SELECT workspace_id FROM conversations WHERE id='${conversation}')`, databaseFor(servers.mail));
  await expect.poll(async () => {
    const answer = await (await page.request.get(`${baseURL}/api/v1/results`)).json() as { current: { windows: { '30d': { satisfaction?: { bad: number } | null } } } | null };
    return answer.current?.windows['30d'].satisfaction?.bad ?? 0;
  }, { timeout: 60_000 }).toBe(1);
  await page.goto(`${baseURL}/results`);
  const card = page.getByRole('region', { name: 'Customer satisfaction' });
  await expect(card.getByText('1 of 1 asked')).toBeVisible();
  await expect(card.getByRole('table', { name: 'Ratings by agent' }).getByRole('row')).toHaveCount(2);
  await card.locator('.results-ai-grid').getByRole('link', { name: '1', exact: true }).last().click();
  await expect(page.getByRole('list', { name: 'Active filters' })).toContainText('Bad ratings');
  await expect(page.getByRole('region', { name: 'Conversation list' }).getByRole('button', { name: new RegExp(subject) })).toBeVisible();

  // A phone: nothing scrolls sideways on the conversation or in Reports.
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto(`${baseURL}/results`);
  await expect(page.getByRole('region', { name: 'Customer satisfaction' })).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBe(0);
});
