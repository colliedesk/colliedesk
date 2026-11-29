import { createServer } from 'node:http';
import type { AddressInfo } from 'node:net';
import { expect, test } from '@playwright/test';
import { databaseFor, psql, servers, uniqueSuffix } from './support/cli';
import { redeemLink } from './support/browser';
import { untilShown } from './support/clock';
import { waitForMail } from './support/mailpit';
import { createWorkspaceWithSlug } from './support/workspace';

// The mail server sends replies by SMTP to Mailpit, as a real install does.
const baseURL = servers.mail;
const headers = { Origin: baseURL };
const sql = (query: string) => psql(query, databaseFor(servers.mail));

// articleModel stands in for an OpenAI-compatible provider that answers from the knowledge base article it was given.
async function articleModel() {
  const server = createServer((request, response) => {
    request.resume();
    request.on('end', () => {
      const content = JSON.stringify({ reply_text: 'Hi Erin, open tray two and pull the paper out gently.', source_ids: ['kb1'], missing_info: '', reply_needed: true });
      response.setHeader('Content-Type', 'application/json');
      response.end(JSON.stringify({ id: 'fake', model: 'llama-4-scout', choices: [{ message: { content }, finish_reason: 'stop' }], usage: { prompt_tokens: 900, completion_tokens: 40 } }));
    });
  });
  await new Promise<void>((resolve) => server.listen(0, '127.0.0.1', resolve));
  return { url: `http://127.0.0.1:${(server.address() as AddressInfo).port}/v1`, close: () => server.close() };
}

test('auto-answer: an admin lets AI send; a held reply is stopped and sent by a person; the next one AI sends by email, and a person checks it right from the list to check; the customer says it did not help and the conversation goes back to a person, and Knowledge gaps has it for an article', { tag: '@journey' }, async ({ page }) => {
  // Two drafts wait for an AI worker tick each, the held reply for the send worker, the mail for Mailpit.
  test.setTimeout(210_000);
  await page.clock.install();
  const suffix = uniqueSuffix();
  const support = `support-${suffix}@acme.example`;
  const customer = `erin-${suffix}@customer.example`;
  const workspace = createWorkspaceWithSlug(`E2E Auto Send ${suffix}`, `admin-${suffix}@acme.example`, servers.mail);
  const model = await articleModel();
  try {
    await redeemLink(page, workspace.url);
    expect((await page.request.put(`${baseURL}/api/v1/channels/email`, { headers, data: { support_address: support } })).status()).toBe(200);
    const { inbound_secret: secret } = await (await page.request.post(`${baseURL}/api/v1/channels/email/secret`, { headers })).json() as { inbound_secret: string };
    const provider = await page.request.post(`${baseURL}/api/v1/ai/providers`, { headers,
      data: { kind: 'openai_compatible', label: 'Office model', base_url: model.url, models: ['llama-4-scout'] } });
    expect(provider.status(), await provider.text()).toBe(201);
    const { id: providerID } = await provider.json() as { id: string };
    const slot = await page.request.put(`${baseURL}/api/v1/ai/slots/draft`, { headers, data: { source: 'provider', provider_id: providerID, enabled: true, default_level: 'suggest' } });
    expect(slot.status(), await slot.text()).toBe(200);
    const collection = await page.request.post(`${baseURL}/api/v1/kb/collections`, { headers, data: { name: 'Printers' } });
    expect(collection.status(), await collection.text()).toBe(201);
    const article = await page.request.post(`${baseURL}/api/v1/kb/articles`, { headers, data: { collection_id: (await collection.json() as { id: string }).id,
      title: 'Printer paper jams', body_md: 'Open tray two and pull the paper out gently.', status: 'published' } });
    expect(article.status(), await article.text()).toBe(201);
    const { id: articleID } = await article.json() as { id: string };
    await expect.poll(() => sql(`SELECT count(*) FROM ai_retrieval_docs WHERE kb_article_id='${articleID}'`), { timeout: 30_000 }).not.toBe('0');

    // The team's earlier decisions: 10 automatic drafts that cited the article, sent as written, so the article is ready.
    // The workspace has no imported history, so it needs no check on past conversations.
    sql(`WITH k AS (INSERT INTO contacts(workspace_id,name,email) SELECT workspace_id,'Earlier','earlier-${suffix}@customer.example' FROM kb_articles WHERE id='${articleID}' RETURNING workspace_id,id),
      c AS (INSERT INTO conversations(workspace_id,contact_id,subject,status,created_at,updated_at) SELECT k.workspace_id,k.id,'Earlier jam '||g,'resolved',now()-interval '5 days',now()-interval '5 days' FROM k, generate_series(1,10) g RETURNING workspace_id,id),
      d AS (INSERT INTO ai_drafts(workspace_id,conversation_id,status,automatic,text,created_at,ready_at,reply_needed,auto_send_candidate,would_auto_send,auto_send_excluded,outcome,similarity,decided_at)
        SELECT workspace_id,id,'ready',true,'Earlier draft',now()-interval '5 days',now()-interval '5 days',true,true,false,'workspace_not_ready','sent_unchanged',1,now()-interval '5 days'+interval '1 minute' FROM c RETURNING workspace_id,id)
      INSERT INTO ai_draft_sources(workspace_id,draft_id,kb_article_id,created_at) SELECT workspace_id,id,'${articleID}',now() FROM d`);

    // Settings → AI & agents → Reply drafts → Auto asks first, listing the ready article.
    await page.goto(`${baseURL}/settings/ai`);
    await page.getByRole('button', { name: 'Reply drafts settings' }).click();
    await page.getByRole('group', { name: 'Reply drafts: default for channels' }).getByRole('radio', { name: 'Auto' }).click();
    const dialog = page.getByRole('alertdialog', { name: 'Let AI send replies by itself?' });
    // The admin sees the workspace's check first: this one has no imported history to check.
    await expect(dialog.getByText('No imported history')).toBeVisible();
    await expect(dialog.getByText('Printer paper jams')).toBeVisible();
    await dialog.getByRole('button', { name: 'Let AI send' }).click();
    await expect(dialog).toHaveCount(0);
    await expect(page.getByRole('group', { name: 'Reply drafts: default for channels' }).getByRole('radio', { name: 'Auto' })).toBeChecked();

    const mail = (n: number) => Buffer.from([`From: Erin Customer <${customer}>`, `To: ${support}`, `Subject: Printer jams ${n} ${suffix}`,
      `Message-ID: <auto-send-${n}-${suffix}@customer.example>`, 'Date: Sun, 29 Nov 2026 09:00:00 +0000', 'MIME-Version: 1.0',
      'Authentication-Results: mx.example.net; spf=pass smtp.mailfrom=customer.example; dkim=pass header.d=customer.example; dmarc=pass header.from=customer.example',
      'Content-Type: text/plain; charset=utf-8', '', 'The office printer jams on tray two.', ''].join('\r\n'));
    const write = async (n: number) => {
      const inbound = await page.request.post(`${baseURL}/api/v1/channels/email/inbound`, { headers: { 'Content-Type': 'message/rfc822', 'X-Colliedesk-Inbound-Secret': secret }, data: mail(n) });
      expect(inbound.status()).toBe(200);
      const { conversation_id: id } = await inbound.json() as { conversation_id: string };
      sql(`UPDATE ai_tasks SET next_run_at=now() WHERE conversation_id='${id}' AND kind='draft' AND automatic AND state='queued'`);
      return id;
    };

    // The first email: the draft is held with Stop; a person stops it and sends it after reading.
    const first = await write(1);
    await page.goto(`${baseURL}/conversations/${first}`);
    const card = page.getByRole('region', { name: 'Automatic AI draft' });
    await untilShown(page, () => expect(card.getByText(/^AI sends this at /)).toBeVisible({ timeout: 1_000 }));
    await card.getByRole('button', { name: 'Stop AI sending this reply' }).click();
    await expect(card.getByText(/^Stopped by /)).toBeVisible();
    await card.getByRole('button', { name: 'Use draft' }).click();
    await page.getByRole('button', { name: 'Send reply' }).click();
    await expect(page.getByRole('article').filter({ hasText: 'Hi Erin, open tray two' })).toBeVisible();
    expect(sql(`SELECT outcome FROM ai_drafts WHERE conversation_id='${first}' AND automatic`)).toBe('sent_unchanged');

    // The second email: nobody stops it. Its hold is over at once here; AI emails the customer by itself.
    const second = await write(2);
    await expect.poll(() => sql(`SELECT count(*) FROM ai_drafts WHERE conversation_id='${second}' AND automatic AND auto_send_at IS NOT NULL`), { timeout: 30_000 }).toBe('1');
    sql(`UPDATE ai_drafts SET auto_send_at=now() WHERE conversation_id='${second}' AND automatic`);
    const delivered = await waitForMail(customer, 60_000, 'Printer jams 2');
    expect(delivered.headers['Auto-Submitted']).toEqual(['auto-replied']);
    expect(delivered.text).toContain('Hi Erin, open tray two');

    // The list to check has it; a person opens it, sees AI sent it, and checks it right.
    await page.goto(`${baseURL}/?status=all&ai_to_check=true`);
    const list = page.getByRole('region', { name: 'Conversation list' });
    // One row: the first conversation a person answered is not in it.
    await expect(list.getByRole('checkbox', { name: /^Select / })).toHaveCount(1);
    await list.getByRole('button', { name: new RegExp(`^Pending Erin Customer .*Printer jams 2 ${suffix}`) }).click();
    const reply = page.getByRole('article').filter({ hasText: 'Sent by AI' });
    await expect(reply.getByRole('link', { name: 'Printer paper jams' })).toBeVisible();
    await reply.getByRole('group', { name: 'Check AI’s answer' }).getByRole('button', { name: 'Right' }).click();
    await expect(reply.getByText(/^Checked right by /)).toBeVisible();
    expect(sql(`SELECT status FROM conversations WHERE id='${second}'`)).toBe('pending');

    // The email says AI wrote it and asks; the customer follows "No, I need a person". The link only opens a page:
    // the answer counts once they press its button.
    expect(delivered.text).toContain('This reply was written by AI');
    const didnt = delivered.text.match(/https?:\/\/\S+\/f\/\S+\?v=didnt/)?.[0];
    expect(didnt, delivered.text).toBeTruthy();
    const customerPage = await page.context().newPage();
    await customerPage.goto(didnt!);
    expect(sql(`SELECT status FROM conversations WHERE id='${second}'`)).toBe('pending');
    await customerPage.getByRole('button', { name: 'No, I need a person' }).click();
    await expect(customerPage.getByRole('heading', { name: 'A person will reply' })).toBeVisible();
    await customerPage.close();
    await expect.poll(() => sql(`SELECT status FROM conversations WHERE id='${second}'`)).toBe('open');
    await page.goto(`${baseURL}/conversations/${second}`);
    await expect(page.getByText(/^Reopened: the customer said AI’s answer did not help/)).toBeVisible();

    // Knowledge → Gaps: the answer that did not help is a gap naming the article AI cited; Start a draft opens the
    // editor beside the conversation, and the gap says AI sends from the new article only after its own labels.
    // The gaps worker gathers pending signals every 30 s. A gap's words never keep a long number (the suffix here).
    await expect.poll(async () => JSON.stringify(await (await page.request.get(`${baseURL}/api/v1/kb/gaps?status=open`)).json()), { timeout: 60_000 })
      .toContain('auto_answer_handoff');
    await page.goto(`${baseURL}/knowledge/gaps`);
    const gap = page.getByRole('listitem').filter({ has: page.getByRole('button', { name: /^Printer jams/ }) });
    await gap.getByRole('button', { name: /^Printer jams/ }).click();
    await expect(gap.getByText('Customer said AI did not help', { exact: true }).first()).toBeVisible();
    await expect(gap.getByText('AI cited: Printer paper jams')).toBeVisible();
    await expect(gap.getByText('AI sends from it after 10 drafts are sent as written.')).toBeVisible();
    await gap.getByRole('button', { name: 'Start a draft' }).click();
    await expect(page).toHaveURL(/\/knowledge\/articles\/[0-9a-f-]{36}/);

    // A phone: nothing scrolls sideways.
    await page.setViewportSize({ width: 390, height: 844 });
    expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBe(0);
  } finally {
    model.close();
  }
});
