import { createServer } from 'node:http';
import { expect, test } from '@playwright/test';
import { ports } from './support/checkout';
import { openQuickStart } from './support/browser';
import { servers, uniqueSuffix } from './support/cli';
import { FakeFreshdesk, fixture, requesterEmail, ticketSubject } from './support/fake-freshdesk';
import { IdentityProvider } from './support/identity-provider';
import { waitForMail } from './support/mailpit';
import { signUp } from './support/signup';

// The golden path (#105): the first hour of a team leaving Freshdesk, on the hosted cloud, in one test.
// It signs up, imports the account in the app, sees the reconcile report OK and answers its first
// conversation by email. The stand-ins are the identity provider, the Freshdesk API v2 and Mailpit as the
// SMTP relay. Later steps extend this test, never a copy of it:
//   #99: the AI backtest, after the baseline: drafts were turned on after the import, so it did not start by itself;
//   Results offers it, its report says how close the drafts came, and one conversation opens side by side.
//   #98: the import keeps Colliedesk in sync with Freshdesk; once the support email is connected, the admin
//   selects I have switched, and the first answer goes to an imported customer.
const baseURL = servers.cloud;
const apiKey = 'fd-e2e-golden-path-key-never-shown';
const provider = new IdentityProvider();

interface ChatRequest { messages?: Array<{ role: string; content: string }> }

// backtestModel stands in for the cloud's built-in AI at its address (ports.aiModel) while the backtest runs: a sort of
// each conversation of the inbox, a draft that cites what the prompt offered, and a grade of it. It is closed before
// the first email.
async function backtestModel() {
  const server = createServer((request, response) => {
    let body = '';
    request.on('data', (chunk: Buffer) => { body += chunk.toString(); });
    request.on('end', () => {
      const chat = JSON.parse(body || '{}') as ChatRequest;
      const system = chat.messages?.find((message) => message.role === 'system')?.content ?? '';
      const user = chat.messages?.filter((message) => message.role === 'user').map((message) => message.content).join('\n') ?? '';
      const content = system.startsWith('You grade')
        ? JSON.stringify({ score: 'partly', cause: 'needed_lookup', reason: 'The agent checked the order first.' })
        : system.startsWith('You sort') ? JSON.stringify({ automated: false, need: 'lookup', type: '', reason: 'The customer asks about an order.' })
        : JSON.stringify({ reply_text: 'Thanks for writing in, we are looking into it.', source_ids: [...user.matchAll(/id="((?:kb|past)\d+)"/g)].map((match) => match[1]),
          missing_info: '', reply_needed: true });
      response.setHeader('Content-Type', 'application/json');
      response.end(JSON.stringify({ id: 'fake', model: 'e2e-draft', choices: [{ message: { content }, finish_reason: 'stop' }], usage: { prompt_tokens: 900, completion_tokens: 40 } }));
    });
  });
  await new Promise<void>((resolve) => server.listen(ports.aiModel, '127.0.0.1', resolve));
  // The server's client keeps its connections alive: they are closed too, or close would wait for them.
  return { close: () => new Promise<void>((resolve) => { server.close(() => resolve()); server.closeAllConnections(); }) };
}

test('golden path: a new team signs up on the cloud, imports Freshdesk in the app, reconcile OK, answers its first conversation by email', { tag: '@onboarding' }, async ({ page }) => {
  test.setTimeout(240_000);
  const suffix = uniqueSuffix();
  const adminEmail = `lead-${suffix}@acme.example`;
  const fake = new FakeFreshdesk({ apiKey, agentEmail: adminEmail, fixed: true });
  await fake.start();
  try {
    // Sign up: the trial opens on the empty inbox, which leads to the import.
    expect((await signUp(page, provider, adminEmail, `Golden Desk ${suffix}`)).status()).toBe(201);
    await page.goto(baseURL);
    await expect(page.getByRole('region', { name: 'Plan notices' })).toContainText(/Trial ends [A-Z][a-z]{2} \d{1,2}/);
    // The centre pane of the empty inbox leads to the import, the goal of the sign-up (#267): one primary button, the
    // 30 days a first import adds to the trial, and the path off Freshdesk at the team's own pace.
    const start = page.getByRole('region', { name: 'Get started' });
    await expect(start.getByRole('heading', { level: 2, name: 'Bring your Freshdesk history over' })).toBeVisible();
    await expect(start.locator('.primary-action')).toHaveCount(1);
    await expect(start.getByText('Your first import extends your trial to 30 days.')).toBeVisible();
    await expect(start.getByRole('region', { name: 'Move at your own pace' }).getByRole('listitem')).toHaveText([
      'Keep answering in Freshdesk while you try Colliedesk', 'Import again to bring over new replies', 'Forward your support email here to switch']);
    await start.getByRole('link', { name: 'Import from Freshdesk' }).click();
    await expect(page).toHaveURL(`${baseURL}/setup/import`);
    // The import step says the same: the 30 days above the import, the path off Freshdesk under it.
    await expect(page.getByText('Your first import extends your trial to 30 days.')).toBeVisible();
    await expect(page.getByRole('region', { name: 'Move at your own pace' })).toBeVisible();

    // Import in the app, in the background, until the reconcile report is ready and OK.
    await page.getByLabel('Freshdesk address').fill('acme.freshdesk.com');
    await page.getByLabel('API key of a Freshdesk admin', { exact: true }).fill(apiKey);
    await page.getByRole('button', { name: 'Read account' }).click();
    await expect(page.getByRole('heading', { name: 'Found in acme.freshdesk.com' })).toBeVisible({ timeout: 60_000 });
    await page.getByRole('button', { name: 'Start import' }).click();
    await expect(page.getByRole('heading', { name: 'Import complete' })).toBeVisible({ timeout: 180_000 });
    // The first import extended the trial: the page stops promising it, without a reload.
    await expect(page.getByText('Your first import extends your trial to 30 days.')).toHaveCount(0);
    await expect(page.getByRole('region', { name: 'Move at your own pace' })).toBeVisible();
    await expect(page.getByRole('row', { name: /^Tickets/ }).getByRole('cell')).toHaveText([String(fixture.tickets), String(fixture.tickets), '—']);
    const imports = await (await page.request.get(`${baseURL}/api/v1/imports`)).json() as { items: Array<{ kind: string; status: string | null }> };
    expect(imports.items.filter((job) => job.kind === 'import').map((job) => job.status)).toEqual(['OK']);

    // The plan's steps follow the import (#242): the invites, a saved reply, reason tags and the first answer, each
    // of which can wait; then the offers, AI drafts and reply targets (#514). Drafts turn on with the server's
    // built-in AI (the same call as Settings → Built-in AI, so the consent is recorded), triage stays off, and the
    // suggested preset is applied: the imported history is older than 30 days, so Same day is suggested.
    const flow = page.getByRole('navigation', { name: 'Setup flow' });
    await flow.getByRole('button', { name: 'Next: Invite your team' }).click();
    for (const step of ['invite', 'saved_replies', 'tags', 'first_reply']) {
      await expect(page).toHaveURL(`${baseURL}/setup/${step}`);
      await flow.getByRole('link', { name: "I'll do this later" }).click();
    }
    await expect(page).toHaveURL(`${baseURL}/setup/ai_drafts`);
    await expect(page.getByRole('heading', { level: 1, name: 'Let AI draft your replies' })).toBeVisible();
    await flow.getByRole('button', { name: 'Turn on AI drafts' }).click();
    await expect(page.getByText('The first draft comes with the next customer message.')).toBeVisible();
    await flow.getByRole('button', { name: 'Next: Set reply targets' }).click();
    await expect(page.getByRole('heading', { level: 1, name: 'Choose when a reply is due' })).toBeVisible();
    await expect(page.getByText(/Your import has no answered conversation from the last 30 days to learn from, so we suggest Same day/)).toBeVisible();
    await expect(page.getByRole('radio', { name: /Same day/ })).toBeChecked();
    await flow.getByRole('button', { name: 'Use Same day' }).click();
    // Connecting an AI agent comes next, before the invites; it can wait too.
    await expect(page).toHaveURL(`${baseURL}/setup/agent`);
    await expect(page.getByRole('heading', { level: 1, name: 'Connect your AI agent' })).toBeVisible();
    const ai = await (await page.request.get(`${baseURL}/api/v1/ai`)).json() as { slots: Array<{ slot: string; source: string; enabled: boolean; default_level: string; consented_at: string | null }> };
    expect(ai.slots.find((slot) => slot.slot === 'draft')).toMatchObject({ source: 'server', enabled: true, default_level: 'suggest', consented_at: expect.any(String) as unknown });
    expect(ai.slots.find((slot) => slot.slot === 'triage')).toMatchObject({ enabled: false });
    const targets = await (await page.request.get(`${baseURL}/api/v1/response-targets`)).json() as Record<string, unknown>;
    expect(targets).toMatchObject({ enabled: true, warn_before_minutes: 30, targets: { urgent: { first_response_minutes: 60, resolution_minutes: 240 }, normal: { first_response_minutes: 480, resolution_minutes: 1620 } } });

    // The results page shows the baseline measured from the import (#100). Every ticket of the fixture got
    // its first reply 20 minutes after the customer's first message (not after the follow-up at 10), and
    // the resolved and closed ones were resolved at 40 minutes (Freshdesk stats, read with the list).
    // The import ran in the setup flow, which has no rail: leaving it brings the rail back.
    await page.getByRole('link', { name: 'Exit setup' }).click();
    await page.getByRole('link', { name: 'Reports' }).click();
    await expect(page).toHaveURL(`${baseURL}/results`);
    // A trial with an imported history opens on it (#350); the baseline is one tab over.
    await expect(page.getByRole('tab', { name: 'In your history', selected: true })).toBeVisible();
    await page.getByRole('tab', { name: 'Before and after' }).click();
    const firstResponse = page.getByRole('region', { name: 'First response time' });
    await expect(firstResponse.getByRole('link', { name: '20 min' }).first()).toBeVisible({ timeout: 60_000 });
    await expect(firstResponse.getByRole('link', { name: `${fixture.tickets} answered` })).toBeVisible();
    await expect(page.getByRole('region', { name: 'Time to resolve' }).getByRole('link', { name: '40 min' }).first()).toBeVisible();
    await expect(page.getByText('Freshdesk, before you moved')).toBeVisible();

    // The AI backtest (#99): drafts were turned on after the import, so the first run did not start by itself.
    // Results offers it; the dialog shows what it sends where, and the report then says how close the drafts came.
    const model = await backtestModel();
    try {
      const card = page.getByRole('region', { name: 'AI backtest' });
      await expect(card.getByText('See how AI drafts would answer your tickets')).toBeVisible();
      await card.getByRole('link', { name: 'Run backtest' }).click();
      await expect(page).toHaveURL(`${baseURL}/results/backtest`);
      await expect(page.getByText('Reply drafts were off at the import, so it did not start.')).toBeVisible();
      await page.getByRole('button', { name: 'Run backtest' }).click();
      const dialog = page.getByRole('dialog', { name: 'Run an AI backtest' });
      await expect(dialog.getByText(/Latest resolved, with an agent reply\. \d+ available\./)).toBeVisible();
      await dialog.getByLabel('Conversations').fill('20');
      // 20 replayed (a draft and a score each) and the 20 latest conversations sorted.
      await expect(dialog.getByRole('definition').filter({ hasText: /^About 60a draft and a score each, and 20 sorted$/ })).toBeVisible();
      await expect(dialog.getByText('Colliedesk AI', { exact: true })).toBeVisible();
      await dialog.getByRole('button', { name: 'Run backtest' }).click();
      await expect(page).toHaveURL(new RegExp(`${baseURL}/results/backtest/[0-9a-f-]{36}`));
      // The AI backtest is ready.
      await expect(page.getByText('20 conversations replayed')).toBeVisible({ timeout: 120_000 });
      const totals = page.getByRole('region', { name: 'How close the drafts came' });
      for (const score of ['Close', 'Partly', 'Off']) await expect(totals.getByText(score, { exact: true })).toBeVisible();
      await expect(totals.getByRole('link', { name: '100%' })).toBeVisible();
      // What came in: the inbox sorted before the replays.
      await expect(page.getByRole('heading', { level: 2, name: 'What came in' })).toBeVisible();
      await expect(page.getByText(/^Automated mail: 0 of 20 \(0%\)/)).toBeVisible();
      await page.getByRole('region', { name: 'Conversations' }).getByRole('listitem').first().getByRole('link').click();
      await expect(page.getByRole('heading', { name: 'AI draft' })).toBeVisible();
      await expect(page.getByRole('heading', { name: /^What .+ sent$/ })).toBeVisible();
      await expect(page.getByText('Thanks for writing in, we are looking into it.')).toBeVisible();
      const runs = await (await page.request.get(`${baseURL}/api/v1/ai/backtests`)).json() as { items: Array<{ state: string; counts: { scored: number } }> };
      expect(runs.items[0]).toMatchObject({ state: 'finished', counts: { scored: 20 } });
    } finally {
      await model.close();
    }
    await page.getByRole('link', { name: 'Back to backtest' }).click();

    // Connect the support address: replies now go out by email.
    const support = `support-${suffix}@acme.example`;
    await page.getByRole('link', { name: 'Settings' }).click();
    await page.getByRole('navigation', { name: 'Settings sections' }).getByRole('link', { name: 'Channels' }).click();
    await page.getByRole('link', { name: 'Connect your support email' }).click();
    await page.getByRole('textbox', { name: 'Support address' }).fill(support);
    await page.getByRole('button', { name: 'Save support address' }).click();
    // The setup opens at forwarding; how replies leave is its step 3, done already by the server's relay.
    await expect(page.getByRole('group', { name: new RegExp(`Send replies from ${support}`) })).toContainText(`Replies are sent from ${support}.`);

    // Answer a first conversation: a customer who wrote in Freshdesk (ticket 296, open, an active contact)
    // gets the reply by SMTP from the support address.
    const subject = ticketSubject(296);
    const customer = requesterEmail(296)!;
    // Back to app returns to Reports, where the team was before Settings; the inbox is one place over.
    await page.getByRole('link', { name: 'Back to app' }).click();
    // The import keeps Colliedesk in sync with Freshdesk (on by default, #98), so replies to imported tickets wait
    // in Freshdesk until the team switches: with the support email connected, the admin selects I have switched.
    // Replies are allowed from that moment, while the last catch-up runs.
    await page.goto(`${baseURL}/settings/data`);
    await page.getByRole('button', { name: 'I have switched' }).click();
    await page.getByRole('alertdialog', { name: 'Switch to Colliedesk?' }).getByRole('button', { name: 'I have switched' }).click();
    await expect(page.getByRole('heading', { name: /Switching to Colliedesk|Switched to Colliedesk/ })).toBeVisible();
    await page.goto(`${baseURL}/`);
    await page.getByRole('button', { name: new RegExp(subject) }).click();
    const reply = `Thanks for your patience, this is Golden Desk (${suffix}).`;
    await page.getByLabel('Message body').last().fill(reply);
    await page.getByRole('button', { name: 'Send reply' }).click();
    await expect(page.getByText('Sent', { exact: true })).toBeVisible({ timeout: 30_000 });

    const delivered = await waitForMail(customer, 30_000, suffix);
    expect(delivered.from).toBe(support);
    expect(delivered.subject).toBe(`Re: ${subject}`);
    expect(delivered.text).toContain(reply);
  } finally {
    await fake.stop();
  }
});
