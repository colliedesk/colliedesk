import { expect, test } from '@playwright/test';
import type { Page } from '@playwright/test';
import { psql, servers, uniqueSuffix } from './support/cli';
import { redeemLink } from './support/browser';
import { createWorkspaceWithSlug } from './support/workspace';

// docs/user/knowledge-base.md "Out of date articles". Clearing the flag takes the box and the list's mark away at once:
// the page never reloads, so the article and the list are read from what the page already holds.
const baseURL = servers.main;
const headers = { Origin: baseURL };
const desktop = { width: 1280, height: 800 };
const phone = { width: 390, height: 844 };

interface Flagged { title: string }

// flaggedArticle signs a new admin in and publishes an article that two sent replies contradict. Two replies, as the
// small model flags each article once per reply; the flags are written as the worker writes them.
async function flaggedArticle(page: Page, label: string): Promise<Flagged> {
  const suffix = uniqueSuffix();
  const support = `support-${suffix}@acme.example`;
  await redeemLink(page, createWorkspaceWithSlug(`E2E ${label} ${suffix}`, `admin-${suffix}@acme.example`).url);
  expect((await page.request.put(`${baseURL}/api/v1/channels/email`, { headers, data: { support_address: support } })).status()).toBe(200);
  const { inbound_secret: secret } = await (await page.request.post(`${baseURL}/api/v1/channels/email/secret`, { headers })).json() as { inbound_secret: string };
  const collection = await page.request.post(`${baseURL}/api/v1/kb/collections`, { headers, data: { name: 'Account' } });
  expect(collection.status()).toBe(201);
  const title = `Reset your password ${suffix}`;
  const created = await page.request.post(`${baseURL}/api/v1/kb/articles`, { headers,
    data: { collection_id: (await collection.json() as { id: string }).id, title, body_md: 'The reset link works for 24 hours.', status: 'published' } });
  expect(created.status(), await created.text()).toBe(201);
  const { id: article } = await created.json() as { id: string };
  for (const [at, said] of ['The reset link works for 48 hours.', 'Links last two days now.'].entries()) {
    const inbound = await page.request.post(`${baseURL}/api/v1/channels/email/inbound`, {
      headers: { 'Content-Type': 'message/rfc822', 'X-Colliedesk-Inbound-Secret': secret },
      data: Buffer.from([`From: Nora <nora-${at}-${suffix}@customer.example>`, `To: ${support}`, `Subject: Link expired ${at}`,
        `Message-ID: <link-${at}-${suffix}@customer.example>`, 'MIME-Version: 1.0', 'Content-Type: text/plain; charset=utf-8', '', 'My reset link does not work.', ''].join('\r\n')),
    });
    expect(inbound.status(), await inbound.text()).toBe(200);
    const { conversation_id: conversation } = await inbound.json() as { conversation_id: string };
    const reply = await page.request.post(`${baseURL}/api/v1/conversations/${conversation}/messages`, { headers, data: { kind: 'outgoing', body: said } });
    expect(reply.status(), await reply.text()).toBe(201);
    const { id: message } = await reply.json() as { id: string };
    psql(`INSERT INTO kb_article_conflicts (workspace_id, article_id, message_id, reason)
      SELECT workspace_id, '${article}', id, 'The reply says 48 hours, the article says 24 hours.' FROM messages WHERE id='${message}'`);
  }
  return { title };
}

const conflictsBox = (page: Page) => page.locator('section.kb-conflicts-box');

test('knowledge base out of date: an editor clears the flag of a published article and the box and the list mark go at once, without a reload', { tag: '@journey' }, async ({ page }) => {
  await page.setViewportSize(desktop);
  const { title } = await flaggedArticle(page, 'KB Out Of Date');
  await page.goto(`${baseURL}/knowledge`);
  const row = page.getByRole('link', { name: new RegExp(`^${title}`) });
  await expect(row).toContainText('May be out of date');
  // Set once on this page: a reload or a full page load would drop it.
  await page.evaluate(() => { (window as unknown as { samePage: boolean }).samePage = true; });
  const samePage = () => page.evaluate(() => (window as unknown as { samePage?: boolean }).samePage === true);

  await row.click();
  const box = page.getByRole('region', { name: 'May be out of date' });
  await expect(box).toContainText('2 sent replies say something the article does not.');
  await expect(box.getByRole('listitem')).toHaveCount(2);
  await box.getByRole('button', { name: 'Clear the flag' }).click();
  // No box at all, under either heading.
  await expect(conflictsBox(page)).toHaveCount(0);
  await expect(page.getByRole('heading', { name: 'Readers\' votes' })).toBeFocused();
  expect(await samePage()).toBe(true);

  // Back to the list inside the app: the mark is gone.
  await page.getByRole('navigation', { name: 'Breadcrumb' }).getByRole('link', { name: 'Knowledge base' }).click();
  const again = page.getByRole('link', { name: new RegExp(`^${title}`) });
  await expect(again).toBeVisible();
  await expect(again).not.toContainText('May be out of date');
  expect(await samePage()).toBe(true);

  // Open again at once, while the page still holds the article it read before the clear: no box, not even for the
  // moment the box would take to read its replies and leave.
  await page.evaluate(() => {
    const seen = window as unknown as { boxShown?: boolean };
    new MutationObserver(() => { if (document.querySelector('section.kb-conflicts-box')) seen.boxShown = true; })
      .observe(document.body, { childList: true, subtree: true });
  });
  await again.click();
  await expect(page.getByRole('textbox', { name: 'Title', exact: true })).toHaveValue(title);
  await expect(page.getByRole('region', { name: 'Readers\' votes' })).toBeVisible();
  await expect(conflictsBox(page)).toHaveCount(0);
  expect(await page.evaluate(() => (window as unknown as { boxShown?: boolean }).boxShown ?? false)).toBe(false);
  expect(await samePage()).toBe(true);
});

test('knowledge base out of date on a phone: clearing the flag in Details takes the box away and keeps the sheet open with the focus in it', { tag: '@journey' }, async ({ page }) => {
  await page.setViewportSize(phone);
  const { title } = await flaggedArticle(page, 'KB Out Of Date Phone');
  await page.goto(`${baseURL}/knowledge`);
  await page.getByRole('link', { name: new RegExp(`^${title}`) }).click();
  await page.getByRole('button', { name: /^Details/ }).click();
  const sheet = page.getByRole('dialog', { name: 'Details' });
  const box = sheet.getByRole('region', { name: 'May be out of date' });
  await expect(box).toContainText('2 sent replies say something the article does not.');
  await box.getByRole('button', { name: 'Clear the flag' }).click();
  await expect(conflictsBox(page)).toHaveCount(0);
  await expect(sheet).toBeVisible();
  await expect(sheet.getByRole('heading', { name: 'Readers\' votes' })).toBeFocused();
});
