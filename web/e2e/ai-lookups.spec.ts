import { expect, test } from '@playwright/test';
import { psql, servers, uniqueSuffix } from './support/cli';
import { redeemLink } from './support/browser';
import { startLookupServer } from './support/mcp-lookup';
import { startToolModel } from './support/stand-in';
import { createWorkspaceWithSlug } from './support/workspace';

const baseURL = servers.main;
const headers = { Origin: baseURL };
const token = 'e2e-lookup-token';
const email = { type: 'object', properties: { email: { type: 'string' } }, required: ['email'] };

test('lookups: an admin connects an MCP server and allows one tool, a draft shows what was looked up, and when the server is down the draft says the lookup failed', { tag: '@journey' }, async ({ page }) => {
  test.setTimeout(180_000);
  const suffix = uniqueSuffix();
  const workspace = createWorkspaceWithSlug(`E2E Lookups ${suffix}`, `alice-${suffix}@acme.example`);
  // The first answer waits until the person has seen what is being asked.
  let answerNow: () => void = () => {};
  const seen = new Promise<void>((resolve) => { answerNow = resolve; });
  const billing = await startLookupServer([
    { name: 'get_subscription', title: 'Get subscription', description: 'Returns the plan of a customer.', inputSchema: email, readOnly: true,
      answer: () => seen.then(() => JSON.stringify({ plan: 'Pro', seats: 8 })) },
    { name: 'refund_payment', title: 'Refund a payment', description: 'Refunds a payment.', inputSchema: email, answer: () => 'refunded' },
  ], { token });
  const model = await startToolModel(() => [{ tool: 'get_subscription' }]);
  try {
    await redeemLink(page, workspace.url);
    const provider = await page.request.post(`${baseURL}/api/v1/ai/providers`, { headers,
      data: { kind: 'openai_compatible', label: 'Office model', base_url: model.url, models: ['llama-4-scout'] } });
    expect(provider.status()).toBe(201);
    const { id: providerID } = await provider.json() as { id: string };
    expect((await page.request.put(`${baseURL}/api/v1/ai/slots/draft`, { headers, data: { source: 'provider', provider_id: providerID, enabled: true } })).status()).toBe(200);
    const contact = await (await page.request.post(`${baseURL}/api/v1/contacts`, { headers, data: { name: 'Anna Berg', email: `anna-${suffix}@customer.example` } })).json() as { id: string };
    const conversation = await (await page.request.post(`${baseURL}/api/v1/conversations`, { headers, data: { contact_id: contact.id, subject: 'Which plan am I on?' } })).json() as { id: string };

    // Connect: the address and the key, then the one tool that reads.
    await page.goto(`${baseURL}/settings/ai#lookups`);
    await page.getByRole('button', { name: 'Add MCP server' }).click();
    const add = page.getByRole('dialog', { name: 'Add an MCP server' });
    await add.getByLabel('Address').fill(billing.url);
    await add.getByLabel('Name').fill('Billing');
    await add.getByLabel('Access token').fill(token);
    await add.getByRole('button', { name: 'Check and continue' }).click();
    const choose = page.getByRole('dialog', { name: 'Choose what AI may look up' });
    await expect(choose.getByRole('checkbox', { name: /^Refund a payment/ })).toBeDisabled();
    await choose.getByRole('checkbox', { name: /^Get subscription/ }).check();
    // The one field that is plainly the email is picked.
    await expect(choose.getByRole('radio', { name: 'By email, in the field' })).toBeChecked();
    await choose.getByRole('button', { name: 'Allow 1 tool' }).click();
    const row = page.getByRole('list', { name: 'MCP servers' }).getByRole('listitem');
    await expect(row).toContainText('1 tool allowed');
    await expect(row).toContainText('Working');

    // A draft reads it, and says what was asked and answered.
    await page.goto(`${baseURL}/conversations/${conversation.id}`);
    await page.getByRole('button', { name: /^Draft with AI/ }).click();
    const panel = page.getByRole('region', { name: 'Draft with AI' });
    await panel.getByRole('button', { name: 'Write draft' }).click();
    // While it is written, the panel says what is being asked, and Stop stays in reach.
    const looked = panel.getByRole('list', { name: 'Looked up' });
    await expect(panel.getByRole('status')).toContainText('Looking up Get subscription in Billing', { timeout: 9_000 });
    await expect(looked).toContainText('Waiting for the answer');
    await expect(panel.getByRole('button', { name: 'Stop' })).toBeInViewport();
    answerNow();
    await expect(panel.getByRole('button', { name: 'Use draft' })).toBeVisible({ timeout: 30_000 });
    await expect(panel.getByRole('heading', { name: 'Looked up', exact: true })).toBeVisible();
    await expect(looked).toContainText(`Filled in by Colliedesk: email = anna-${suffix}@customer.example`);
    await expect(looked).toContainText('plan: Pro · seats: 8');
    await expect(panel.getByText(/^Here is what we have:/)).toBeVisible();
    expect(billing.calls).toEqual([{ name: 'get_subscription', arguments: { email: `anna-${suffix}@customer.example` } }]);

    // The server goes down: the next draft is still written, and says the lookup failed.
    billing.setDown(true);
    await panel.getByRole('button', { name: 'New draft' }).click();
    await panel.getByRole('button', { name: 'Write draft' }).click();
    await expect(panel.getByRole('heading', { name: 'Looked up · failed' })).toBeVisible({ timeout: 30_000 });
    await expect(panel.getByText('Could not look up Get subscription in Billing:')).toBeVisible();
    await expect(panel.getByRole('button', { name: 'Use draft' })).toBeInViewport();

    await page.goto(`${baseURL}/settings/ai#lookups`);
    await expect(page.getByRole('region', { name: 'Recent lookups' }).getByRole('listitem')).toHaveCount(2);
  } finally {
    answerNow();
    model.close();
    billing.close();
  }
});

test('an open automatic draft with lookups leaves Send on the screen, covers nothing above it, and shows three lines of the draft', async ({ page }) => {
  test.setTimeout(180_000);
  const suffix = uniqueSuffix();
  const support = `support-${suffix}@acme.example`;
  const workspace = createWorkspaceWithSlug(`E2E Lookups Card ${suffix}`, `alice-${suffix}@acme.example`);
  const billing = await startLookupServer([
    { name: 'get_subscription', title: 'Get subscription', description: 'Returns the plan of a customer.', inputSchema: email, readOnly: true,
      answer: () => JSON.stringify({ plan: 'Pro', seats: 8, note: 'Annual plan paid by invoice. '.repeat(10) }) },
  ]);
  const model = await startToolModel(() => [{ tool: 'get_subscription' }]);
  try {
    await redeemLink(page, workspace.url);
    expect((await page.request.put(`${baseURL}/api/v1/channels/email`, { headers, data: { support_address: support } })).status()).toBe(200);
    const { inbound_secret: secret } = await (await page.request.post(`${baseURL}/api/v1/channels/email/secret`, { headers })).json() as { inbound_secret: string };
    const provider = await page.request.post(`${baseURL}/api/v1/ai/providers`, { headers,
      data: { kind: 'openai_compatible', label: 'Office model', base_url: model.url, models: ['llama-4-scout'] } });
    const { id: providerID } = await provider.json() as { id: string };
    expect((await page.request.put(`${baseURL}/api/v1/ai/slots/draft`, { headers, data: { source: 'provider', provider_id: providerID, enabled: true } })).status()).toBe(200);
    const server = await (await page.request.post(`${baseURL}/api/v1/ai/lookup-servers`, { headers: { ...headers, 'Idempotency-Key': `card-${suffix}` },
      data: { label: 'Billing', url: billing.url, auth_kind: 'none' } })).json() as { id: string; tools: Array<{ name: string; fingerprint: string }> };
    expect((await page.request.patch(`${baseURL}/api/v1/ai/lookup-servers/${server.id}`, { headers,
      data: { tools: [{ name: 'get_subscription', fingerprint: server.tools[0]!.fingerprint, customer_argument: 'email' }] } })).status()).toBe(200);

    await page.goto(`${baseURL}/settings/ai`);
    await page.getByRole('button', { name: 'Reply drafts settings' }).click();
    const drafts = page.getByRole('group', { name: 'Reply drafts: default for channels' });
    await drafts.getByRole('radio', { name: 'Suggest' }).click();
    await page.getByRole('dialog', { name: 'Write a draft for every customer message?' }).getByRole('button', { name: 'Turn on' }).click();
    await expect(drafts.getByRole('radio', { name: 'Suggest' })).toBeChecked();
    // An email nobody proved: the open card carries the warning about who wrote, its tallest form.
    const inbound = await page.request.post(`${baseURL}/api/v1/channels/email/inbound`, {
      headers: { 'Content-Type': 'message/rfc822', 'X-Colliedesk-Inbound-Secret': secret },
      data: Buffer.from([`From: Erin Customer <erin-${suffix}@customer.example>`, `To: ${support}`, `Subject: What does my plan include ${suffix}`,
        `Message-ID: <lookup-card-${suffix}@customer.example>`, 'Date: Thu, 22 Oct 2026 09:00:00 +0000', 'MIME-Version: 1.0',
        'Content-Type: text/plain; charset=utf-8', '', 'What does my plan include?', ''].join('\r\n')),
    });
    const { conversation_id: conversation } = await inbound.json() as { conversation_id: string };
    psql(`UPDATE ai_tasks SET next_run_at=now() WHERE conversation_id='${conversation}' AND kind='draft' AND automatic AND state='queued'`);
    await expect.poll(() => psql(`SELECT count(*) FROM ai_drafts WHERE conversation_id='${conversation}' AND automatic AND status='ready'`), { timeout: 30_000 }).toBe('1');

    for (const [width, height] of [[1280, 800], [1280, 720], [1024, 768], [390, 844], [390, 664]] as const) {
      const at = `at ${width}×${height}`;
      await page.setViewportSize({ width, height });
      await page.goto(`${baseURL}/conversations/${conversation}`);
      const card = page.getByRole('region', { name: 'Automatic AI draft' });
      const open = card.getByRole('button', { name: 'Show draft' });
      await expect(open.or(card.getByRole('button', { name: 'Hide' }))).toBeVisible();
      if (await open.isVisible()) await open.click();
      await expect(card.getByRole('heading', { name: 'Looked up', exact: true })).toBeVisible();
      await expect(card.getByRole('button', { name: 'Use draft' }), `Use draft ${at}`).toBeInViewport({ ratio: 1 });
      await expect(page.getByRole('button', { name: /^Send( reply)?( ⌘↵)?$/ }), `Send ${at}`).toBeInViewport({ ratio: 1 });
      const measured = await card.evaluate((element) => {
        const body = element.querySelector('.ai-auto-draft-text')!;
        const box = body.getBoundingClientRect();
        const style = getComputedStyle(body);
        const row = element.querySelector('.ai-auto-draft-row')!.getBoundingClientRect();
        const shown = Math.min(box.bottom, row.top, element.getBoundingClientRect().bottom) - box.top - Number.parseFloat(style.paddingTop);
        const notice = document.querySelector('.composer-notice')!.getBoundingClientRect();
        const resolve = Array.from(document.querySelectorAll('button')).find((button) => button.textContent?.trim() === 'Resolve')!.getBoundingClientRect();
        return { lines: shown / Number.parseFloat(style.lineHeight), gap: notice.top - resolve.bottom };
      });
      expect(measured.gap, `room between the conversation's buttons and the notice ${at}`).toBeGreaterThanOrEqual(0);
      expect(measured.lines, `lines of the draft in sight ${at}`).toBeGreaterThanOrEqual(3);
    }
  } finally {
    model.close();
    billing.close();
  }
});
