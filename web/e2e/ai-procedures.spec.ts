import { expect, test } from '@playwright/test';
import { psql, servers, uniqueSuffix } from './support/cli';
import { redeemLink } from './support/browser';
import { startLookupServer } from './support/mcp-lookup';
import { startToolModel } from './support/stand-in';
import { createWorkspaceWithSlug } from './support/workspace';

const baseURL = servers.main;
const headers = { Origin: baseURL };

test('procedures: an admin writes one with a tool, tries it on past conversations, makes it live, and the next draft follows it and shows what it looked up', { tag: '@journey' }, async ({ page }) => {
  test.setTimeout(240_000);
  const suffix = uniqueSuffix();
  const workspace = createWorkspaceWithSlug(`E2E Procedures ${suffix}`, `alice-${suffix}@acme.example`);
  const billing = await startLookupServer([
    { name: 'get_subscription', title: 'Get subscription', description: 'Returns the plan of a customer.',
      inputSchema: { type: 'object', properties: { email: { type: 'string' } }, required: ['email'] }, readOnly: true, answer: () => JSON.stringify({ plan: 'Pro', seats: 8 }) },
  ]);
  const model = await startToolModel(() => [{ tool: 'get_subscription' }]);
  try {
    await redeemLink(page, workspace.url);
    const provider = await page.request.post(`${baseURL}/api/v1/ai/providers`, { headers,
      data: { kind: 'openai_compatible', label: 'Office model', base_url: model.url, models: ['llama-4-scout'] } });
    expect(provider.status()).toBe(201);
    const { id: providerID } = await provider.json() as { id: string };
    expect((await page.request.put(`${baseURL}/api/v1/ai/slots/draft`, { headers, data: { source: 'provider', provider_id: providerID, enabled: true } })).status()).toBe(200);
    const server = await (await page.request.post(`${baseURL}/api/v1/ai/lookup-servers`, { headers: { ...headers, 'Idempotency-Key': `procedure-${suffix}` },
      data: { label: 'Billing', url: billing.url, auth_kind: 'none' } })).json() as { id: string; tools: Array<{ name: string; fingerprint: string }> };
    expect((await page.request.patch(`${baseURL}/api/v1/ai/lookup-servers/${server.id}`, { headers,
      data: { tools: [{ name: 'get_subscription', fingerprint: server.tools[0]!.fingerprint, customer_argument: 'email' }] } })).status()).toBe(200);
    const contact = await (await page.request.post(`${baseURL}/api/v1/contacts`, { headers, data: { name: 'Anna Berg', email: `anna-${suffix}@customer.example` } })).json() as { id: string; workspace_id?: string };
    // Past conversations to try it on: 25 resolved questions a person answered.
    psql(`WITH k AS (SELECT workspace_id,id FROM contacts WHERE id='${contact.id}'),
      c AS (INSERT INTO conversations(workspace_id,contact_id,subject,status) SELECT k.workspace_id,k.id,'Earlier refund '||g,'resolved' FROM k, generate_series(1,25) g RETURNING workspace_id,id)
      INSERT INTO messages(workspace_id,conversation_id,kind,body,created_at)
        SELECT workspace_id,id,'incoming','I want my money back',now()-interval '2 days' FROM c UNION ALL SELECT workspace_id,id,'outgoing','We refunded it',now()-interval '1 day' FROM c`);

    await page.goto(`${baseURL}/settings/ai#procedures`);
    await page.getByRole('button', { name: 'New procedure' }).click();
    await page.getByLabel('Name').fill('Refund request');
    await page.getByLabel('Use when').fill('The customer wants their money back.');
    await page.getByLabel('Steps').fill('1. Look up the subscription.\n2. Say what happens with the money.');
    await page.getByRole('checkbox', { name: /Get subscription/ }).check();
    await page.getByRole('button', { name: 'Save', exact: true }).click();
    await expect(page.getByRole('heading', { name: 'Refund request' })).toBeVisible();

    // The try says the most it can cost before anything is sent, and looks nothing up.
    await page.getByRole('button', { name: 'Try on past conversations' }).click();
    const dialog = page.getByRole('dialog', { name: 'Try on past conversations' });
    await expect(dialog.getByRole('checkbox', { name: /^Refund request version 1, not live/ })).toBeChecked();
    await expect(dialog).toContainText('Nothing is looked up');
    await dialog.getByRole('button', { name: 'Try 25 conversations' }).click();
    await expect(page.getByRole('heading', { level: 1, name: 'Try of procedures' })).toBeVisible();
    const card = page.getByRole('region', { name: 'By procedure' });
    await expect(card).toContainText('AI found a procedure for 25 of 25 conversations.', { timeout: 120_000 });
    await expect(card.getByRole('row', { name: /Refund request/ })).toContainText('100%', { timeout: 120_000 });
    expect(billing.calls).toEqual([]);

    // Every number opens its conversations.
    await card.getByRole('row', { name: /Refund request/ }).getByRole('link', { name: '25' }).click();
    await expect(page.getByRole('region', { name: 'Conversations' }).getByRole('button', { name: 'Remove Procedure: Refund request' })).toBeVisible();

    await card.getByRole('link', { name: 'Make it live in Procedures' }).click();
    await page.getByRole('button', { name: 'Make Refund request live' }).click();
    await page.getByRole('alertdialog', { name: 'Make “Refund request” live?' }).getByRole('button', { name: 'Make live' }).click();
    await expect(page.getByText('Live now, version 1.')).toBeVisible();

    const conversation = await (await page.request.post(`${baseURL}/api/v1/conversations`, { headers, data: { contact_id: contact.id, subject: 'Refund please' } })).json() as { id: string };
    await page.goto(`${baseURL}/conversations/${conversation.id}`);
    await page.getByRole('button', { name: /^Draft with AI/ }).click();
    const panel = page.getByRole('region', { name: 'Draft with AI' });
    await panel.getByRole('button', { name: 'Write draft' }).click();
    // The name is a link that says it opens a new tab, so the line is read around it.
    await expect(panel.getByRole('link', { name: /^Refund request/ })).toBeVisible({ timeout: 30_000 });
    await expect(panel).toContainText(/Follows ?Refund request.*, version 1/);
    await expect(panel.getByRole('list', { name: 'Looked up' })).toContainText('plan: Pro · seats: 8');
    expect(billing.calls).toEqual([{ name: 'get_subscription', arguments: { email: `anna-${suffix}@customer.example` } }]);

    // The history suggests a second one: it is not live, names no tool, and is read and confirmed before it is.
    await page.goto(`${baseURL}/settings/ai#procedures`);
    const offer = page.getByRole('region', { name: 'Suggestions' });
    await offer.getByRole('button', { name: 'Suggest procedures' }).click();
    const ask = page.getByRole('dialog', { name: 'Suggest procedures from your history' });
    await expect(ask).toContainText('25 conversations');
    await ask.getByRole('button', { name: 'Suggest procedures' }).click();
    await expect(page.getByText('1 suggestion from your history. Read it before you make it live.')).toBeVisible({ timeout: 60_000 });
    await page.getByRole('button', { name: 'Read Money back' }).click();
    await expect(page.getByText('Suggested from 5 of your conversations.')).toBeVisible();
    await expect(page.getByRole('group', { name: 'Check these before you make it live.' })).toContainText('refunds@pay-desk.example');
    await expect(page.getByRole('checkbox', { name: /Get subscription/ })).not.toBeChecked();
    await page.getByRole('button', { name: 'Make live' }).click();
    const live = page.getByRole('alertdialog', { name: 'Make “Money back” live?' });
    await expect(live.getByRole('button', { name: 'Make live' })).toBeDisabled();
    await live.getByRole('checkbox', { name: 'I read every step, and this is how we work.' }).check();
    await live.getByRole('button', { name: 'Make live' }).click();
    await expect(page.getByText('Live now, version 1.')).toBeVisible();

    // Asking again adds no copy of what is there, and a try says what it leaves out of the history.
    // On a phone, the menu stays on the line of the buttons, and what comes of it is on the screen.
    await page.setViewportSize({ width: 390, height: 844 });
    const [add, menu] = await Promise.all(['New procedure', 'Actions for Procedures'].map((name) => page.getByRole('button', { name }).boundingBox()));
    expect(Math.abs(add!.y + add!.height / 2 - (menu!.y + menu!.height / 2))).toBeLessThan(4);
    await page.getByRole('button', { name: 'Actions for Procedures' }).click();
    await page.getByRole('menuitem', { name: 'Suggest again' }).click();
    await page.getByRole('dialog', { name: 'Suggest procedures from your history' }).getByRole('button', { name: 'Suggest procedures' }).click();
    await expect(offer.getByRole('heading', { name: 'Nothing new to suggest' })).toBeInViewport({ timeout: 60_000 });
    await page.setViewportSize({ width: 1280, height: 720 });
    await expect(page.getByRole('list', { name: 'Procedures' }).getByRole('button', { name: /^Open / })).toHaveCount(2);
    await page.getByRole('button', { name: 'Try on past conversations' }).click();
    await expect(dialog).toContainText('Leaves out 5 conversations these procedures were written from.');
    await expect(dialog.getByRole('button', { name: 'Try 20 conversations' })).toBeEnabled();
  } finally {
    model.close();
    billing.close();
  }
});
