import { expect, test } from '@playwright/test';
import { createWorkspace, servers, uniqueSuffix } from './support/cli';
import { expectIdentityVisible, redeemLink } from './support/browser';

// The setup flow (docs/user/setup-guide.md, "Setup flow"): one step per screen, each done in place, a main
// button that names the next step once the server reports the person's own part done, "I'll do this later" to move on, and a summary.
// The mail server relays replies by SMTP, so a saved address with its inbound secret waits for its first email.
const baseURL = servers.mail;

test('setup flow: a new admin opens the plan, connects email in place, skips the import, invites a teammate, reads the summary and opens the inbox', async ({ page }) => {
  const suffix = uniqueSuffix();
  const workspace = `Flow Desk ${suffix}`;
  const admin = `admin-${suffix}@acme.example`;
  await redeemLink(page, createWorkspace(workspace, admin, baseURL));
  // The team says it moves from Freshdesk (About your team, #242): the import step is named after it.
  expect((await page.request.patch(`${baseURL}/api/v1/workspace/onboarding`, { headers: { Origin: baseURL }, data: { current_tool: 'freshdesk' } })).status()).toBe(200);
  // The moves between steps. The main button names the step it opens; the email setup has a Continue of its
  // own for its own parts.
  const flow = page.getByRole('navigation', { name: 'Setup flow' });
  const continueButton = flow.getByRole('button', { name: /^(Next: |Finish setup$)/ });
  const later = flow.getByRole('link', { name: 'I\'ll do this later' });

  // /setup is the plan (#242), full screen, with the workspace and address on screen; Start opens the first step.
  await page.goto(`${baseURL}/setup`);
  await expect(page.getByRole('heading', { level: 1, name: 'Your setup plan' })).toBeVisible();
  await expect(page.getByRole('navigation', { name: 'Main' })).toHaveCount(0);
  await page.getByRole('link', { name: 'Start: Receive customer email' }).click();
  await expect(page).toHaveURL(`${baseURL}/setup/email`);
  await expect(page.getByRole('heading', { level: 1, name: 'Receive customer email' })).toBeVisible();
  await expect(page.getByRole('progressbar', { name: 'Setup progress' })).toHaveText('Step 1 of 9 · Email');
  await expect(page.getByRole('navigation', { name: 'Main' })).toHaveCount(0);
  await expectIdentityVisible(page, workspace, admin);
  await expect(continueButton).toBeDisabled();
  await expect(page.getByText('Save your support address above to continue.')).toBeVisible();

  // The address is saved here; the email setup goes on on this screen, not on the channel's Settings page.
  await page.getByRole('textbox', { name: 'Support address' }).fill(`support-${suffix}@acme.example`);
  await page.getByRole('button', { name: 'Save support address' }).click();
  await expect(page.getByRole('group', { name: 'Forward its mail to Colliedesk' })).toContainText('Step 2 of 4');
  await expect(page).toHaveURL(`${baseURL}/setup/email`);
  // Without an inbound secret nothing can arrive yet: the main button still waits, and says so.
  await expect(continueButton).toBeDisabled();
  await expect(page.getByText('Your email needs attention. Finish the steps above to continue.')).toBeVisible();
  await page.getByRole('button', { name: 'Create inbound secret' }).click();
  await expect(page.getByRole('textbox', { name: /Inbound secret/ })).toBeVisible();
  // The server now reports the address waiting for its first email: the person's own part is done.
  await expect(continueButton).toBeEnabled();
  await expect(continueButton).toHaveText('Next: Import from Freshdesk');
  const setup = await (await page.request.get(`${baseURL}/api/v1/workspace/setup`)).json() as { steps: { key: string; state: string }[] };
  expect(setup.steps.find((step) => step.key === 'email')?.state).toBe('waiting');
  await continueButton.click();

  // The import can wait.
  await expect(page).toHaveURL(`${baseURL}/setup/import`);
  await expect(page.getByRole('heading', { level: 1, name: 'Import from Freshdesk' })).toBeVisible();
  await expect(page.getByRole('progressbar', { name: 'Setup progress' })).toHaveText('Step 2 of 9 · Import');
  await expect(page.getByLabel('Freshdesk address')).toBeVisible();
  await expect(continueButton).toBeDisabled();
  await later.click();

  // An invite is made here and its link stays on screen: this server sends no mail of its own.
  await expect(page).toHaveURL(`${baseURL}/setup/invite`);
  await expect(page.getByRole('heading', { level: 1, name: 'Invite your team' })).toBeVisible();
  await expect(continueButton).toBeDisabled();
  await page.getByRole('textbox', { name: 'Email addresses' }).fill(`kim-${suffix}@acme.example`);
  await page.getByRole('button', { name: 'Make 1 link' }).click();
  const link = page.getByRole('textbox', { name: `Invite link for kim-${suffix}@acme.example` });
  await expect(link).toHaveValue(new RegExp(`^${baseURL}/sign-in\\?token=`));
  await expect(continueButton).toBeEnabled();
  await expect(link).toBeVisible();
  await continueButton.click();

  // A saved reply and reason tags can wait too.
  await expect(page).toHaveURL(`${baseURL}/setup/saved_replies`);
  await expect(page.getByRole('heading', { level: 1, name: 'Add a saved reply' })).toBeVisible();
  await expect(continueButton).toBeDisabled();
  await later.click();
  await expect(page).toHaveURL(`${baseURL}/setup/tags`);
  await expect(page.getByRole('heading', { level: 1, name: 'Add reason tags' })).toBeVisible();
  await later.click();

  await expect(page).toHaveURL(`${baseURL}/setup/first_reply`);
  await expect(page.getByRole('heading', { level: 1, name: 'Answer your first email' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Send yourself a test message', exact: true })).toBeVisible();
  // Back returns to the step before, as it was left.
  await flow.getByRole('link', { name: 'Back' }).click();
  await expect(page).toHaveURL(`${baseURL}/setup/tags`);
  await later.click();
  await expect(page).toHaveURL(`${baseURL}/setup/first_reply`);
  await later.click();

  // The offers follow the plan's steps: AI drafts and reply targets can wait too. This server has no built-in AI: the drafts step offers to add a provider.
  await expect(page).toHaveURL(`${baseURL}/setup/ai_drafts`);
  await expect(page.getByRole('heading', { level: 1, name: 'Let AI draft your replies' })).toBeVisible();
  await expect(flow.getByRole('link', { name: /Add a provider/ })).toHaveAttribute('target', '_blank');
  await later.click();
  await expect(page).toHaveURL(`${baseURL}/setup/reply_targets`);
  await expect(flow.getByRole('button', { name: 'Use Same day' })).toBeVisible();
  await later.click();

  // An AI agent connects with this server's address and OAuth, no token; a server of its own has no Add to Claude.
  await expect(page).toHaveURL(`${baseURL}/setup/agent`);
  await expect(page.getByRole('heading', { level: 1, name: 'Connect your AI agent' })).toBeVisible();
  await expect(page.getByText(`${baseURL}/mcp`, { exact: true })).toBeVisible();
  await expect(page.getByRole('link', { name: /Add to Claude/ })).toHaveCount(0);
  await expect(continueButton).toBeDisabled();
  await later.click();

  // The summary: where each step stands, the way back to each unfinished one, and the inbox.
  await expect(page).toHaveURL(`${baseURL}/setup/done`);
  await expect(page.getByRole('heading', { level: 1, name: 'You\'re ready to answer customers' })).toBeVisible();
  const rows = page.getByRole('list', { name: 'Setup steps' }).getByRole('listitem');
  await expect(rows).toHaveText([/Receive customer email.*Waiting for the first email/, /Import from Freshdesk.*To do/, /Invite your team.*Invite sent/, /Add a saved reply.*To do/,
    /Add reason tags.*To do/, /Answer your first email.*To do/, /Turn on AI drafts.*Nothing to do: no built-in AI on this server/, /Set reply targets.*To do/, /Connect your AI agent.*To do/]);
  await expect(rows.nth(1).getByRole('link', { name: 'Import from Freshdesk' })).toHaveAttribute('href', '/setup/import');
  await expectIdentityVisible(page, workspace, admin);
  await page.getByRole('link', { name: 'Open the inbox' }).click();
  await expect(page).toHaveURL(`${baseURL}/`);
  await expect(page.getByRole('navigation', { name: 'Main' })).toBeVisible();
});
