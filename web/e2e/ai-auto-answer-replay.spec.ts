import { createServer } from 'node:http';
import type { AddressInfo } from 'node:net';
import { expect, test } from '@playwright/test';
import { psql, servers, uniqueSuffix } from './support/cli';
import { redeemLink } from './support/browser';
import { createWorkspaceWithSlug } from './support/workspace';

const baseURL = servers.main;
const headers = { Origin: baseURL };

// draftModel stands in for an OpenAI-compatible provider; this journey seeds the check's scores, so it only answers.
// After hold() it takes a question and never answers: a check started then is still running when it is stopped,
// however fast the worker is (#861).
async function draftModel() {
  let held = false;
  const server = createServer((request, response) => {
    request.resume();
    request.on('end', () => {
      if (held) return;
      const content = JSON.stringify({ reply_text: 'Hi, open tray two.', source_ids: ['kb1'], missing_info: '', reply_needed: true });
      response.setHeader('Content-Type', 'application/json');
      response.end(JSON.stringify({ id: 'fake', model: 'llama-4-scout', choices: [{ message: { content }, finish_reason: 'stop' }], usage: { prompt_tokens: 900, completion_tokens: 40 } }));
    });
  });
  await new Promise<void>((resolve) => server.listen(0, '127.0.0.1', resolve));
  return { url: `http://127.0.0.1:${(server.address() as AddressInfo).port}/v1`, hold: () => { held = true; }, close: () => { server.closeAllConnections(); server.close(); } };
}

test('auto-answer check: imported history locks Auto until a check on past conversations; with none wrong Auto opens, and a newer check with one wrong keeps AI from sending and links the wrong answer', { tag: '@journey' }, async ({ page }) => {
  test.setTimeout(120_000);
  const suffix = uniqueSuffix();
  const workspace = createWorkspaceWithSlug(`E2E Replay Gate ${suffix}`, `admin-${suffix}@acme.example`);
  const model = await draftModel();
  try {
    await redeemLink(page, workspace.url);
    const workspaceID = psql(`SELECT id FROM workspaces WHERE slug='${workspace.slug}'`);
    const provider = await page.request.post(`${baseURL}/api/v1/ai/providers`, { headers,
      data: { kind: 'openai_compatible', label: 'Office model', base_url: model.url, models: ['llama-4-scout'] } });
    expect(provider.status(), await provider.text()).toBe(201);
    const { id: providerID } = await provider.json() as { id: string };
    const slot = await page.request.put(`${baseURL}/api/v1/ai/slots/draft`, { headers, data: { source: 'provider', provider_id: providerID, enabled: true, default_level: 'suggest' } });
    expect(slot.status(), await slot.text()).toBe(200);
    expect((await page.request.put(`${baseURL}/api/v1/channels/email`, { headers, data: { support_address: `support-${suffix}@acme.example` } })).status()).toBe(200);
    const collection = await page.request.post(`${baseURL}/api/v1/kb/collections`, { headers, data: { name: 'Printers' } });
    const article = await page.request.post(`${baseURL}/api/v1/kb/articles`, { headers, data: { collection_id: (await collection.json() as { id: string }).id,
      title: 'Printer paper jams', body_md: 'Open tray two and pull the paper out gently.', status: 'published' } });
    expect(article.status(), await article.text()).toBe(201);
    const { id: articleID } = await article.json() as { id: string };

    // The article earned its own gate: 10 drafts that cited it, sent as written.
    psql(`WITH k AS (INSERT INTO contacts(workspace_id,name,email) VALUES ('${workspaceID}','Earlier','earlier-${suffix}@customer.example') RETURNING workspace_id,id),
      c AS (INSERT INTO conversations(workspace_id,contact_id,subject,status,created_at,updated_at) SELECT k.workspace_id,k.id,'Earlier jam '||g,'resolved',now()-interval '5 days',now()-interval '5 days' FROM k, generate_series(1,10) g RETURNING workspace_id,id),
      d AS (INSERT INTO ai_drafts(workspace_id,conversation_id,status,automatic,text,created_at,ready_at,reply_needed,auto_send_candidate,would_auto_send,auto_send_excluded,outcome,similarity,decided_at)
        SELECT workspace_id,id,'ready',true,'Earlier draft',now()-interval '5 days',now()-interval '5 days',true,true,false,'article_not_ready','sent_unchanged',1,now()-interval '5 days'+interval '1 minute' FROM c RETURNING workspace_id,id)
      INSERT INTO ai_draft_sources(workspace_id,draft_id,kb_article_id,created_at) SELECT workspace_id,id,'${articleID}',now() FROM d`);
    // 800 conversations imported from the old helpdesk, each a customer question a person answered.
    psql(`WITH k AS (INSERT INTO contacts(workspace_id,name,email) VALUES ('${workspaceID}','Imported','imported-${suffix}@customer.example') RETURNING workspace_id,id),
      c AS (INSERT INTO conversations(workspace_id,contact_id,subject,channel,status) SELECT k.workspace_id,k.id,'Imported '||g,'imported','resolved' FROM k, generate_series(1,800) g RETURNING workspace_id,id)
      INSERT INTO messages(workspace_id,conversation_id,kind,body,created_at)
        SELECT workspace_id,id,'incoming','It jams',now()-interval '2 days' FROM c UNION ALL SELECT workspace_id,id,'outgoing','Pull it out',now()-interval '1 day' FROM c`);

    // Settings → AI & agents → Reply drafts: Auto waits for a check on past conversations.
    await page.goto(`${baseURL}/settings/ai`);
    await page.getByRole('button', { name: 'Reply drafts settings' }).click();
    const levels = page.getByRole('group', { name: 'Reply drafts: default for channels' });
    await expect(levels.getByRole('radio', { name: 'Auto' })).toBeDisabled();
    await expect(page.getByRole('button', { name: 'Why Auto is locked' })).toHaveAccessibleDescription(/at least 300 of your past questions/);
    const readiness = page.getByRole('list', { name: 'Would send by itself' });
    await expect(readiness.getByText('Workspace: needs a check on your past conversations')).toBeVisible();

    // The check starts from the readiness row, through the backtest's run dialog: its estimate, nothing to type.
    await readiness.getByRole('button', { name: 'Check AI on 400 past conversations' }).click();
    const dialog = page.getByRole('dialog', { name: 'Check AI on past conversations' });
    await expect(dialog.getByText('400 past conversations')).toBeVisible();
    model.hold();
    await dialog.getByRole('button', { name: 'Check 400 conversations' }).click();
    await expect(dialog).toHaveCount(0);
    const started = psql(`SELECT id FROM ai_backtest_runs WHERE workspace_id='${workspaceID}' AND purpose='auto_answer_gate' ORDER BY created_at DESC LIMIT 1`);
    expect(started).not.toBe('');
    // The journey does not wait for 400 drafts and scores: it stops the run and writes the check's answers itself.
    expect((await page.request.patch(`${baseURL}/api/v1/ai/backtests/${started}`, { headers, data: { state: 'cancelled' } })).status()).toBe(200);
    const seedCheck = (close: number, wrong: number, finished: string) => {
      const run = psql(`INSERT INTO ai_backtest_runs(workspace_id,state,trigger,knowledge,requested_size,sample_size,considered,eligible,draft_source,draft_provider_id,
          draft_provider_label,draft_model,draft_effort,judge_source,judge_provider_label,judge_model,grader_version,created_at,started_at,finished_at,purpose)
        SELECT workspace_id,'finished','manual','as_of_reply',400,400,400,400,CASE WHEN uses_server THEN 'server' ELSE 'provider' END,provider_id,'Office model',model,'low',
          'server','Colliedesk AI','claude-haiku-5-5','grade-1',${finished},${finished},${finished},'auto_answer_gate' FROM ai_slots WHERE workspace_id='${workspaceID}' AND slot='draft'
        RETURNING id`).split('\n')[0];
      psql(`WITH pick AS (SELECT cv.id, (SELECT m.id FROM messages m WHERE m.workspace_id=cv.workspace_id AND m.conversation_id=cv.id AND m.kind='outgoing' LIMIT 1) AS reply,
          row_number() OVER (ORDER BY cv.id) AS n FROM conversations cv WHERE cv.workspace_id='${workspaceID}' AND cv.channel='imported'
          AND NOT EXISTS (SELECT 1 FROM ai_backtest_rows x JOIN ai_backtest_runs r ON r.workspace_id=x.workspace_id AND r.id=x.run_id
            WHERE x.workspace_id=cv.workspace_id AND x.conversation_id=cv.id AND r.state='finished') ORDER BY cv.id LIMIT ${close + wrong})
        INSERT INTO ai_backtest_rows(workspace_id,run_id,conversation_id,position,reply_message_id,replay_at,state,reply_needed,has_missing_info,score)
          SELECT '${workspaceID}','${run}',id,n,reply,now()-interval '1 day','scored',true,false,CASE WHEN n<=${close} THEN 'close' ELSE 'partly' END FROM pick`);
      psql(`INSERT INTO ai_backtest_sources(workspace_id,run_id,conversation_id,position,kb_article_id)
        SELECT workspace_id,run_id,conversation_id,1,'${articleID}' FROM ai_backtest_rows WHERE run_id='${run}'`);
      return run;
    };

    // (a) The check drafted 300 with none wrong: the readiness row says so with its numbers, and Auto opens.
    const passed = seedCheck(300, 0, "now()-interval '1 minute'");
    await page.reload();
    await page.getByRole('button', { name: 'Reply drafts settings' }).click();
    await expect(readiness.getByText('Workspace: checked · 0 wrong of 300 drafted')).toBeVisible();
    await expect(readiness.getByRole('link', { name: '300 sendable as written: open these replayed conversations' }))
      .toHaveAttribute('href', `/results/backtest/${passed}?auto_answer=sendable#rows`);
    await levels.getByRole('radio', { name: 'Auto' }).click();
    const send = page.getByRole('alertdialog', { name: 'Let AI send replies by itself?' });
    await expect(send.getByText('Checked on 300 past questions: 0 wrong')).toBeVisible();
    await send.getByRole('button', { name: 'Let AI send' }).click();
    await expect(levels.getByRole('radio', { name: 'Auto' })).toBeChecked();
    await page.goto(`${baseURL}/results/backtest/${passed}`);
    await expect(page.getByText('Opens auto-answer: 0 wrong in 300 drafted')).toBeVisible();

    // (b) A newer check on other past conversations answered one wrong: AI sends nothing, the wrong one is a link,
    // and the next step is another check.
    const failed = seedCheck(299, 1, 'now()');
    await page.goto(`${baseURL}/settings/ai`);
    await page.getByRole('button', { name: 'Reply drafts settings' }).click();
    await expect(page.getByText('Sends nothing now: the workspace check has wrong answers.')).toBeVisible();
    await expect(readiness.getByText(/Articles you fix are proven by live drafts/)).toBeVisible();
    await expect(readiness.getByRole('button', { name: 'Check another 400 past conversations' })).toBeVisible();
    await readiness.getByRole('link', { name: '1 wrong: open these replayed conversations' }).click();
    await expect(page).toHaveURL(new RegExp(`/results/backtest/${failed}\\?auto_answer=wrong#rows`));
    await expect(page.getByText('Keeps auto-answer off: 1 wrong in 300 drafted')).toBeVisible();
    await expect(page.getByRole('button', { name: 'Remove Auto-answer: wrong' })).toBeVisible();
    await expect(page.locator('#rows .bt-row')).toHaveCount(1);
  } finally {
    model.close();
  }
});
