import { readFileSync } from 'node:fs';
import { expect, test } from '@playwright/test';
import type { APIRequestContext, Page } from '@playwright/test';
import { servers, uniqueSuffix } from './support/cli';
import { redeemLink } from './support/browser';
import { createWorkspaceWithSlug } from './support/workspace';

// docs/user/results.md "Team report". The main server refreshes the report's facts every second in e2e builds
// (COLLIEDESK_E2E_REPORT_EVERY_SECONDS, playwright.config.ts), so the journey waits for the numbers, never the clock.
const baseURL = servers.main;
const headers = { Origin: baseURL };

interface Report { from: string; to: string; ready: boolean; total: { created: number; resolved: number }; by_agent: { agent: { id: string; name: string } | null }[] }

async function mail(request: APIRequestContext, secret: string, support: string, from: string, subject: string): Promise<string> {
  const inbound = await request.post(`${baseURL}/api/v1/channels/email/inbound`, {
    headers: { 'Content-Type': 'message/rfc822', 'X-Colliedesk-Inbound-Secret': secret },
    data: Buffer.from([`From: ${from}`, `To: ${support}`, `Subject: ${subject}`, `Message-ID: <${subject.replace(/\W+/g, '-')}@customer.example>`,
      'MIME-Version: 1.0', 'Content-Type: text/plain; charset=utf-8', '', 'My invoice was charged twice this month.', ''].join('\r\n')),
  });
  expect(inbound.status(), await inbound.text()).toBe(200);
  return (await inbound.json() as { conversation_id: string }).conversation_id;
}

async function answer(request: APIRequestContext, conversation: string, resolve: boolean) {
  const reply = await request.post(`${baseURL}/api/v1/conversations/${conversation}/messages`, { headers, data: { kind: 'outgoing', body: 'The duplicate charge is reversed.' } });
  expect(reply.status(), await reply.text()).toBe(201);
  if (resolve) expect((await request.patch(`${baseURL}/api/v1/conversations/${conversation}`, { headers, data: { status: 'resolved' } })).status()).toBe(200);
}

const card = (page: Page) => page.getByRole('region', { name: 'Team report' });

test('team report: a team lead reads the last 7 days per agent, opens one agent’s resolved conversations, comes back to the same days, reads the tags and downloads the CSV', { tag: '@journey' }, async ({ page, browser }) => {
  test.setTimeout(120_000);
  const suffix = uniqueSuffix();
  const support = `support-${suffix}@acme.example`;
  const workspace = createWorkspaceWithSlug(`E2E Team Report ${suffix}`, `lead-${suffix}@acme.example`);
  await page.setViewportSize({ width: 1280, height: 900 });
  await redeemLink(page, workspace.url);
  expect((await page.request.put(`${baseURL}/api/v1/channels/email`, { headers, data: { support_address: support } })).status()).toBe(200);
  const { inbound_secret: secret } = await (await page.request.post(`${baseURL}/api/v1/channels/email/secret`, { headers })).json() as { inbound_secret: string };
  const tag = async (name: string) => (await (await page.request.post(`${baseURL}/api/v1/tags`, { headers, data: { name } })).json() as { id: string }).id;
  const billing = await tag(`billing-${suffix}`);
  const refund = await tag(`refund-${suffix}`);
  const lead = (await (await page.request.get(`${baseURL}/api/v1/auth/me`)).json() as { agent: { id: string } }).agent.id;

  // A teammate joins: Bao.
  const invite = await page.request.post(`${baseURL}/api/v1/auth/invites`, { headers, data: { email: `bao-${suffix}@acme.example`, roles: ['Agent'] } });
  expect(invite.status()).toBe(201);
  const baoContext = await browser.newContext();
  const bao = await baoContext.newPage();
  await redeemLink(bao, (await invite.json() as { url: string }).url);
  const baoID = (await (await bao.request.get(`${baseURL}/api/v1/auth/me`)).json() as { agent: { id: string } }).agent.id;

  // Four customers write. The lead answers two and resolves one (tagged billing and refund); Bao answers and resolves one
  // (billing); one waits, unassigned.
  const subject = (n: number) => `Charged twice ${n} ${suffix}`;
  const ids = [];
  for (const n of [1, 2, 3, 4]) ids.push(await mail(page.request, secret, support, `Customer ${n} <c${n}-${suffix}@customer.example>`, subject(n)));
  const [leadResolved, leadOpen, baoResolved] = ids;
  for (const [id, who] of [[leadResolved, lead], [leadOpen, lead], [baoResolved, baoID]]) {
    expect((await page.request.patch(`${baseURL}/api/v1/conversations/${id}`, { headers, data: { assignee_id: who } })).status()).toBe(200);
  }
  for (const [id, t] of [[leadResolved, billing], [leadResolved, refund], [baoResolved, billing]]) {
    expect((await page.request.put(`${baseURL}/api/v1/conversations/${id}/tags/${t}`, { headers })).ok()).toBe(true);
  }
  await answer(page.request, leadResolved, true);
  await answer(page.request, leadOpen, false);
  await answer(bao.request, baoResolved, true);
  await baoContext.close();

  // The facts are refreshed in the background: wait until the report counts all of it.
  await expect.poll(async () => {
    const report = await (await page.request.get(`${baseURL}/api/v1/results/report`)).json() as Report;
    return `${report.ready}:${report.total.created}:${report.total.resolved}`;
  }, { timeout: 60_000 }).toBe('true:4:2');
  const report = await (await page.request.get(`${baseURL}/api/v1/results/report`)).json() as Report;
  // 7 days end today in the workspace's timezone, as the default 30 do.
  const week = new Date(Date.parse(`${report.to}T00:00:00Z`) - 6 * 86_400_000).toISOString().slice(0, 10);
  const nameOf = (id: string) => report.by_agent.find((row) => row.agent?.id === id)!.agent!.name;

  // Reports opens on the Team report, above the rolling cards; the lead picks 7 days.
  await page.goto(`${baseURL}/results`);
  await expect(page.getByRole('heading', { level: 2, name: 'Results' })).toBeVisible();
  await expect(page.getByRole('group', { name: 'Period' })).toBeVisible();
  const days = card(page).getByRole('combobox', { name: 'Team report days' });
  await expect(days).toHaveValue('30d');
  await days.selectOption('7d');
  await expect(page).toHaveURL(/[?&]days=7d/);
  await expect(card(page).getByRole('link', { name: '4', exact: true })).toBeVisible();
  const table = card(page).getByRole('table', { name: /^Team report by agent/ });
  const row = (name: string) => table.getByRole('row').filter({ has: page.getByRole('rowheader', { name }) });
  await expect(row(nameOf(lead)).getByRole('link', { name: 'Created 2' })).toBeVisible();
  await expect(row(nameOf(lead)).getByRole('link', { name: 'Resolved 1' })).toBeVisible();
  await expect(row(nameOf(baoID)).getByRole('link', { name: 'Resolved 1' })).toBeVisible();
  await expect(row('Unassigned').getByRole('link', { name: 'Waiting 1' })).toBeVisible();
  await expect(table.getByRole('rowheader').last()).toHaveText('Unassigned');

  // Bao's resolved count opens exactly that conversation, in any status, and the chip says what it counts.
  await row(nameOf(baoID)).getByRole('link', { name: 'Resolved 1' }).click();
  await expect(page).toHaveURL(new RegExp(`report=resolved(%3A|:)${week}(%3A|:)${report.to}(%3A|:)agent(%3A|:)${baoID}`));
  await expect(page.getByText(`Counted in: Team report, resolved · ${nameOf(baoID)}, `)).toBeVisible();
  await expect(page.getByText('The conversations behind this number, in any status.')).toBeVisible();
  await expect(page.getByRole('button', { name: new RegExp(subject(3)) })).toBeVisible();
  for (const n of [1, 2, 4]) await expect(page.getByRole('button', { name: new RegExp(subject(n)) })).toHaveCount(0);

  // Back to Reports comes back to the same 7 days.
  await page.getByRole('link', { name: 'Back to Reports' }).click();
  await expect(card(page).getByRole('combobox', { name: 'Team report days' })).toHaveValue('7d');

  // By tag: a conversation with two tags counts under each; the rest are under No tag.
  await card(page).getByRole('tab', { name: /^By tag/ }).click();
  const tags = card(page).getByRole('table', { name: /^Team report by tag/ });
  const tagRow = (name: string) => tags.getByRole('row').filter({ has: page.getByRole('rowheader', { name }) });
  await expect(tagRow(`billing-${suffix}`).getByRole('link', { name: 'Created 2' })).toBeVisible();
  await expect(tagRow(`refund-${suffix}`).getByRole('link', { name: 'Resolved 1' })).toBeVisible();
  await expect(tagRow('No tag').getByRole('link', { name: 'Created 2' })).toBeVisible();
  await expect(card(page).getByText('A conversation counts under each of its tags.')).toBeVisible();

  // The CSV holds the same days: the total, each agent, each tag.
  const [download] = await Promise.all([page.waitForEvent('download'), card(page).getByRole('link', { name: 'Download CSV' }).click()]);
  expect(download.suggestedFilename()).toBe(`colliedesk-report-${week}-${report.to}.csv`);
  const csv = readFileSync((await download.path())!, 'utf8');
  expect(csv.charCodeAt(0)).toBe(0xfeff);
  const lines = csv.slice(1).trim().split(/\r?\n/);
  expect(lines[0]).toMatch(/^group,name,active,created,answered,waiting,/);
  expect(lines[1]).toMatch(/^total,/);
  expect(lines.some((line) => line.startsWith(`tag,billing-${suffix},`))).toBe(true);
  expect(lines.some((line) => line.startsWith(`agent,Unassigned,`))).toBe(true);

  // On a phone each row is a card: no sideways scroll, the counts still open their conversations.
  await page.setViewportSize({ width: 390, height: 844 });
  await page.reload();
  await expect(row(nameOf(lead)).getByRole('link', { name: 'Created 2' })).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)).toBe(0);
});
