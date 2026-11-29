import { createServer } from 'node:http';
import type { AddressInfo } from 'node:net';
import { expect, test } from '@playwright/test';
import { psql, servers, uniqueSuffix } from './support/cli';
import { redeemLink } from './support/browser';
import { untilShown } from './support/clock';
import { createWorkspaceWithSlug } from './support/workspace';

const baseURL = servers.main;
const headers = { Origin: baseURL };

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

test('auto-answer in shadow: a person sends an automatic draft unchanged, the timeline says AI would have sent it, Settings shows the ready article, and Reports counts it and opens that conversation', { tag: '@journey' }, async ({ page }) => {
  // The draft waits for an AI worker tick and the card's next check; the numbers for the results worker.
  test.setTimeout(120_000);
  await page.clock.install();
  const suffix = uniqueSuffix();
  const support = `support-${suffix}@acme.example`;
  const workspace = createWorkspaceWithSlug(`E2E Shadow ${suffix}`, `admin-${suffix}@acme.example`);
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
    // The server indexes the article for AI within seconds.
    await expect.poll(() => psql(`SELECT count(*) FROM ai_retrieval_docs WHERE kb_article_id='${articleID}'`), { timeout: 30_000 }).not.toBe('0');

    // The team's earlier decisions, written days ago: 10 automatic drafts that cited the article, sent as written, so it is
    // ready. The workspace has no imported history, so it needs no check on past conversations.
    psql(`WITH k AS (INSERT INTO contacts(workspace_id,name,email) SELECT workspace_id,'Earlier','earlier-${suffix}@customer.example' FROM kb_articles WHERE id='${articleID}' RETURNING workspace_id,id),
      c AS (INSERT INTO conversations(workspace_id,contact_id,subject,status,created_at,updated_at) SELECT k.workspace_id,k.id,'Earlier jam '||g,'resolved',now()-interval '5 days',now()-interval '5 days' FROM k, generate_series(1,10) g RETURNING workspace_id,id),
      d AS (INSERT INTO ai_drafts(workspace_id,conversation_id,status,automatic,text,created_at,ready_at,reply_needed,auto_send_candidate,would_auto_send,auto_send_excluded,outcome,similarity,decided_at)
        SELECT workspace_id,id,'ready',true,'Earlier draft',now()-interval '5 days',now()-interval '5 days',true,true,false,'workspace_not_ready','sent_unchanged',1,now()-interval '5 days'+interval '1 minute' FROM c RETURNING workspace_id,id)
      INSERT INTO ai_draft_sources(workspace_id,draft_id,kb_article_id,created_at) SELECT workspace_id,id,'${articleID}',now() FROM d`);

    const inbound = await page.request.post(`${baseURL}/api/v1/channels/email/inbound`, {
      headers: { 'Content-Type': 'message/rfc822', 'X-Colliedesk-Inbound-Secret': secret },
      data: Buffer.from([`From: Erin Customer <erin-${suffix}@customer.example>`, `To: ${support}`, `Subject: Printer jams ${suffix}`,
        `Message-ID: <shadow-${suffix}@customer.example>`,
        // A verified sender: only mail whose DMARC passed, aligned with its address, can be sent by AI.
        'Authentication-Results: mx.example.net; spf=pass smtp.mailfrom=customer.example; dkim=pass header.d=customer.example; dmarc=pass header.from=customer.example',
        'Date: Thu, 22 Oct 2026 09:00:00 +0000', 'MIME-Version: 1.0',
        'Content-Type: text/plain; charset=utf-8', '', 'The office printer jams on tray two.', ''].join('\r\n')),
    });
    expect(inbound.status()).toBe(200);
    const { conversation_id: conversation } = await inbound.json() as { conversation_id: string };
    psql(`UPDATE ai_tasks SET next_run_at=now() WHERE conversation_id='${conversation}' AND kind='draft' AND automatic AND state='queued'`);

    await page.goto(`${baseURL}/conversations/${conversation}`);
    const card = page.getByRole('region', { name: 'Automatic AI draft' });
    await untilShown(page, () => expect(card.getByRole('button', { name: 'Use draft' })).toBeVisible({ timeout: 1_000 }));
    // AI would have sent this one, but nothing says so while a person decides.
    expect(psql(`SELECT would_auto_send FROM ai_drafts WHERE conversation_id='${conversation}' AND automatic`)).toBe('t');
    await expect(page.getByText(/AI would (not )?have sent/)).toHaveCount(0);
    await card.getByRole('button', { name: 'Use draft' }).click();
    await page.getByRole('button', { name: 'Send reply' }).click();
    const reply = page.getByRole('article').filter({ hasText: 'Hi Erin, open tray two' });
    await expect(reply).toBeVisible();
    expect(psql(`SELECT outcome FROM ai_drafts WHERE conversation_id='${conversation}' AND automatic`)).toBe('sent_unchanged');
    await expect(reply.getByText('AI would have sent this')).toBeVisible();

    // Settings → AI & agents → Reply drafts: the article is ready and the workspace has its labels.
    await page.goto(`${baseURL}/settings/ai`);
    await page.getByRole('button', { name: 'Reply drafts settings' }).click();
    const readiness = page.getByRole('list', { name: 'Would send by itself' });
    await expect(readiness.getByText('Workspace: no imported history')).toBeVisible();
    await expect(readiness.getByRole('listitem').filter({ has: page.getByRole('link', { name: 'Printer paper jams' }) })).toContainText(/Ready · 1[01] sent as written/);

    // Reports: the sent draft is one labelled draft AI would have sent, and it opens this conversation.
    psql(`UPDATE results_state SET computed_at=NULL,claimed_until=NULL WHERE workspace_id=(SELECT workspace_id FROM conversations WHERE id='${conversation}')`);
    // The results worker looks every few seconds; the page reads what it stored.
    await expect.poll(async () => {
      const answer = await (await page.request.get(`${baseURL}/api/v1/results`)).json() as { current: { windows: { '30d': { ai: { shadow?: { right: number } } | null } } } | null };
      return answer.current?.windows['30d'].ai?.shadow?.right ?? -1;
    }, { timeout: 90_000 }).toBe(1);
    await page.goto(`${baseURL}/results`);
    const shadow = page.locator('.results-shadow');
    await expect(shadow.getByRole('heading', { name: 'Would have sent by itself' })).toBeVisible();
    await expect(shadow.getByText('AI sends nothing: it only marks what it would have sent.')).toBeVisible();
    await shadow.getByText('By day').click();
    await expect(shadow.getByText(/^Days in the workspace timezone, /)).toBeVisible();
    await shadow.getByRole('link', { name: '1 so far' }).click();
    // Exactly that conversation: none of the earlier ones AI would not have sent.
    await expect(page.getByText(/^Counted in: AI would have sent: labelled/)).toBeVisible();
    await expect(page.getByRole('checkbox', { name: /^Select / })).toHaveCount(1);
    await expect(page.getByRole('button', { name: new RegExp(`^Open Erin Customer .*Printer jams ${suffix}`) })).toBeVisible();
  } finally {
    model.close();
  }
});
