import { expect, test } from '@playwright/test';
import { openQuickStart } from './support/browser';
import { servers, uniqueSuffix } from './support/cli';
import { waitForMail } from './support/mailpit';
import { FakeFreshdesk, ticketSubject } from './support/fake-freshdesk';
import { IdentityProvider } from './support/identity-provider';
import { signUp } from './support/signup';

// The personal setup plan (#242, docs/user/setup-guide.md): a team that signed up answers About your team, two
// questions on one screen, and the plan that follows is built from its words: "2 agents, moving from Freshdesk", the import
// named after Freshdesk, an invite for the one teammate. Each step is done on its own screen and the plan says where
// it stands; once every step is done the plan says it is complete and Quick start is gone. The stand-ins are the
// identity provider, the Freshdesk API v2 and Mailpit as the SMTP relay.
const baseURL = servers.cloud;
const apiKey = 'fd-e2e-setup-plan-key-never-shown';
const provider = new IdentityProvider();

test('setup plan: sign-up answers shape the plan, import, invite, a saved reply and tags, the first answer, and the plan is complete', { tag: '@onboarding' }, async ({ page, browser }) => {
  test.setTimeout(240_000);
  const suffix = uniqueSuffix();
  const adminEmail = `plan-${suffix}@acme.example`;
  const fake = new FakeFreshdesk({ apiKey, agentEmail: adminEmail, fixed: true });
  await fake.start();
  try {
    expect((await signUp(page, provider, adminEmail, `Plan Desk ${suffix}`)).status()).toBe(201);
    const headers = { Origin: baseURL };

    // About your team: two questions on one screen; a quick pick fills the number.
    await page.goto(`${baseURL}/setup/about/agents`);
    await expect(page.getByRole('heading', { level: 1, name: 'About your team' })).toBeFocused();
    await expect(page.getByRole('navigation', { name: 'Main' })).toHaveCount(0);
    const seePlan = page.getByRole('button', { name: 'See your plan' });
    await expect(seePlan).toBeDisabled();
    // "2-3" typed in the box is refused, not dropped: a browser reads it as an empty number.
    await page.getByRole('radio', { name: 'Freshdesk' }).check();
    await page.getByLabel('Number of people').pressSequentially('2-3');
    await seePlan.click();
    await expect(page.getByText('Enter a number from 1 to 1000.')).toBeVisible();
    await page.getByText('2–3', { exact: true }).click();
    await expect(page.getByLabel('Number of people')).toHaveValue('2');
    await seePlan.click();

    // The plan says the answers back, in order: email, the import from Freshdesk, one teammate, then the rest.
    await expect(page).toHaveURL(`${baseURL}/setup`);
    await expect(page.getByRole('heading', { level: 1, name: 'Your setup plan' })).toBeVisible();
    await expect(page.getByText('2 agents, moving from Freshdesk.')).toBeVisible();
    const steps = page.getByRole('list', { name: 'Plan steps' }).getByRole('listitem');
    await expect(steps.locator('.plan-step-text > a')).toHaveText(['Receive customer email', 'Import from Freshdesk',
      'Invite your teammate', 'Add a saved reply', 'Add reason tags', 'Answer your first email']);
    await expect(page.getByText('0 of 6 done')).toBeVisible();
    await expect(page.getByRole('link', { name: 'Start: Receive customer email' })).toBeVisible();
    const answers = await (await page.request.get(`${baseURL}/api/v1/workspace/setup`)).json() as { answers: Record<string, unknown>; plan: string[] };
    expect(answers.answers).toMatchObject({ agent_count: 2, current_tool: 'freshdesk', tickets_per_month: null, renewal_month: null, pain: null });
    expect(answers.plan).toEqual(['email', 'import', 'invite', 'saved_replies', 'tags', 'first_reply']);

    // A saved reply from an example, saved on its screen.
    await page.getByRole('link', { name: 'Add a saved reply' }).click();
    await expect(page.getByRole('heading', { level: 1, name: 'Add a saved reply' })).toBeVisible();
    await page.getByRole('button', { name: 'Ask for details' }).click();
    await page.getByRole('button', { name: 'Save reply' }).click();
    await expect(page.getByRole('status').filter({ hasText: 'Saved. Your team can use it in any reply.' })).toBeVisible();
    const flow = page.getByRole('navigation', { name: 'Setup flow' });
    await expect(flow.getByRole('button', { name: 'Next: Add reason tags' })).toBeEnabled();
    await flow.getByRole('button', { name: 'Next: Add reason tags' }).click();

    // Three reason tags, one press each; a second press takes one back, a third makes it again.
    await expect(page.getByRole('heading', { level: 1, name: 'Add reason tags' })).toBeVisible();
    const suggested = page.getByRole('group', { name: 'Suggested tags' });
    for (const name of ['#bug', '#how-to', '#account']) {
      await suggested.getByRole('button', { name }).click();
      await expect(suggested.getByRole('button', { name })).toHaveAttribute('aria-pressed', 'true');
    }
    await suggested.getByRole('button', { name: '#account' }).click();
    await expect(suggested.getByRole('button', { name: '#account' })).toHaveAttribute('aria-pressed', 'false');
    await expect(page.getByText('2 of 3 tags')).toBeVisible();
    await suggested.getByRole('button', { name: '#account' }).click();
    await expect(page.getByText('3 tags. You can add more any time.')).toBeVisible();
    await expect(flow.getByRole('button', { name: 'Next: Answer your first email' })).toBeEnabled();

    // Back on the plan: two done, Start moves to the email.
    await page.goto(`${baseURL}/setup`);
    await expect(page.getByText('2 of 6 done')).toBeVisible();
    await expect(page.getByRole('link', { name: 'Add reason tags' })).toHaveAccessibleDescription('Done');

    // The import, on its step: read the account, import it, reconcile OK.
    await page.getByRole('link', { name: 'Import from Freshdesk' }).click();
    await expect(page.getByRole('heading', { level: 1, name: 'Import from Freshdesk' })).toBeVisible();
    await page.getByLabel('Freshdesk address').fill('acme.freshdesk.com');
    await page.getByLabel('API key of a Freshdesk admin', { exact: true }).fill(apiKey);
    await page.getByRole('button', { name: 'Read account' }).click();
    await expect(page.getByRole('heading', { name: 'Found in acme.freshdesk.com' })).toBeVisible({ timeout: 60_000 });
    await page.getByRole('button', { name: 'Start import' }).click();
    await expect(page.getByRole('heading', { name: 'Import complete' })).toBeVisible({ timeout: 180_000 });

    // The invite: the one teammate the team named joins, and the step counts them.
    await flow.getByRole('button', { name: 'Next: Invite your teammate' }).click();
    await expect(page.getByRole('heading', { level: 1, name: 'Invite your teammate' })).toBeVisible();
    await page.getByRole('textbox', { name: 'Email addresses' }).fill(`kim-${suffix}@acme.example`);
    await page.getByRole('button', { name: 'Send 1 invite' }).click();
    const inviteURL = /https?:\/\/\S+\/sign-in\?token=[\w-]+/.exec((await waitForMail(`kim-${suffix}@acme.example`)).text)![0];
    const teammateContext = await browser.newContext();
    const teammate = await teammateContext.newPage();
    await teammate.goto(inviteURL);
    await teammate.getByRole('textbox', { name: 'First name' }).fill('Kim');
    await teammate.getByRole('button', { name: `Join Plan Desk ${suffix}` }).click();
    await expect(teammate).toHaveURL(`${baseURL}/`);
    await teammateContext.close();

    // The support address receives a customer email: the email step is done.
    const support = `support-${suffix}@acme.example`;
    expect((await page.request.put(`${baseURL}/api/v1/channels/email`, { headers, data: { support_address: support } })).status()).toBe(200);
    const rotated = await page.request.post(`${baseURL}/api/v1/channels/email/secret`, { headers });
    const { inbound_secret: secret } = await rotated.json() as { inbound_secret: string };
    const inbound = await page.request.post(`${baseURL}/api/v1/channels/email/inbound`, {
      headers: { 'Content-Type': 'message/rfc822', 'X-Colliedesk-Inbound-Secret': secret },
      data: Buffer.from([`From: Erin <erin-${suffix}@customer.example>`, `To: ${support}`, `Subject: Plan question ${suffix}`, `Message-ID: <plan-${suffix}@customer.example>`, '', 'Hello.', ''].join('\r\n')),
    });
    expect(inbound.status()).toBe(200);
    await page.goto(`${baseURL}/setup`);
    await expect(page.getByText('5 of 6 done')).toBeVisible();
    await expect(page.getByRole('link', { name: 'Invite your teammate' })).toHaveAccessibleDescription('Done');
    await expect(page.getByRole('link', { name: 'Receive customer email' })).toHaveAccessibleDescription('Done');
    await expect(page.getByRole('link', { name: 'Import from Freshdesk' })).toHaveAccessibleDescription('Done');
    // Quick start follows the same plan.
    await page.getByRole('link', { name: 'Open the inbox' }).click();
    await expect((await openQuickStart(page)).getByRole('link', { name: 'Open your setup plan' })).toHaveAttribute('href', '/setup');
    await page.keyboard.press('Escape');

    // The import keeps Colliedesk in sync with Freshdesk (on by default, #98), so replies to imported tickets wait
    // in Freshdesk until the team switches: with the support email connected, the admin selects I have switched.
    // Replies are allowed from that moment, while the last catch-up runs.
    await page.goto(`${baseURL}/settings/data`);
    await page.getByRole('button', { name: 'I have switched' }).click();
    await page.getByRole('alertdialog', { name: 'Switch to Colliedesk?' }).getByRole('button', { name: 'I have switched' }).click();
    await expect(page.getByRole('heading', { name: /Switching to Colliedesk|Switched to Colliedesk/ })).toBeVisible();
    await page.goto(`${baseURL}/`);

    // The first answer: an imported customer gets the reply by SMTP.
    await page.getByRole('button', { name: new RegExp(ticketSubject(296)) }).click();
    await page.getByLabel('Message body').last().fill(`Thanks for your patience, this is Plan Desk (${suffix}).`);
    await page.getByRole('button', { name: 'Send reply' }).click();
    await expect(page.getByText('Sent', { exact: true })).toBeVisible({ timeout: 30_000 });

    // Every step is done: the plan says so, the inbox is its main button, and Quick start is gone.
    await page.goto(`${baseURL}/setup`);
    await expect(page.getByRole('status').filter({ hasText: 'Your plan is complete.' })).toBeVisible({ timeout: 30_000 });
    await expect(page.getByRole('link', { name: 'Open the inbox' })).toHaveClass(/primary-action/);
    const setup = await (await page.request.get(`${baseURL}/api/v1/workspace/setup`)).json() as { complete: boolean };
    expect(setup.complete).toBe(true);
    await page.getByRole('link', { name: 'Open the inbox' }).click();
    await expect(page.getByRole('navigation', { name: 'Main' })).toBeVisible();
    await expect(page.getByRole('navigation', { name: 'Main' }).getByRole('button', { name: /^Quick start/ })).toHaveCount(0);
  } finally {
    await fake.stop();
  }
});

test('Move my data for me asks tickets, renewal and what hurts most, and the request to support carries them', { tag: '@onboarding' }, async ({ page }) => {
  const suffix = uniqueSuffix();
  expect((await signUp(page, provider, `move-${suffix}@acme.example`, `Move Desk ${suffix}`)).status()).toBe(201);
  await page.goto(`${baseURL}/setup/about/agents`);
  await page.getByRole('radio', { name: 'Zendesk' }).check();
  await page.getByRole('button', { name: 'See your plan' }).click();
  const card = page.getByRole('region', { name: 'Move my data for me' });
  await card.getByRole('button', { name: 'Move my data for me' }).click();
  await expect(card.getByLabel('Help desk')).toHaveValue('zendesk');
  await card.getByLabel('Tickets a month (optional)').selectOption({ label: '100–500' });
  await card.getByLabel('Month your current plan renews (optional)').selectOption({ label: 'December' });
  await card.getByLabel('What hurts most today (optional)').selectOption({ label: 'The price' });
  await card.getByRole('button', { name: 'Send to Colliedesk' }).click();
  // The request answers once the mail left, which waits for the relay, like the reply above.
  await expect(card.getByRole('status')).toContainText('Requested on', { timeout: 30_000 });
  // Saved as the team's answers: the plan says them back, and what hurts most is kept to the request.
  await expect(page.getByText(/^Moving from Zendesk, 100–500 tickets a month, renewal in December( \d{4})?\.$/)).toBeVisible();
  const { answers } = await (await page.request.get(`${baseURL}/api/v1/workspace/setup`)).json() as { answers: Record<string, unknown> };
  expect(answers).toMatchObject({ agent_count: null, current_tool: 'zendesk', tickets_per_month: '100_500', pain: 'cost' });
  // The request is sent, and the answers can still be corrected from the plan.
  await page.getByRole('link', { name: 'Edit answers' }).click();
  await page.getByLabel('Month your current plan renews (optional)').selectOption({ label: 'No answer' });
  await page.getByRole('button', { name: 'Save and go back to your plan' }).click();
  await expect(page.getByText('Moving from Zendesk, 100–500 tickets a month.')).toBeVisible();
});
