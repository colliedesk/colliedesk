import { expect, test } from '@playwright/test';
import type { APIRequestContext, Page } from '@playwright/test';
import { servers, uniqueSuffix } from './support/cli';
import { redeemLink } from './support/browser';
import { createWorkspaceWithSlug } from './support/workspace';

const baseURL = servers.main;
const headers = { Origin: baseURL };
const details = (page: Page) => page.getByRole('complementary', { name: 'Conversation details' });

// mail delivers one message to the workspace's email channel, as forwarded mail arrives, and answers the conversation it opened.
async function mail(request: APIRequestContext, secret: string, support: string, from: string, subject: string, id: string): Promise<string> {
  const inbound = await request.post(`${baseURL}/api/v1/channels/email/inbound`, {
    headers: { 'Content-Type': 'message/rfc822', 'X-Colliedesk-Inbound-Secret': secret },
    data: Buffer.from([`From: ${from}`, `To: ${support}`, `Subject: ${subject}`, `Message-ID: <${id}@customer.example>`, 'Date: Wed, 02 Dec 2026 09:00:00 +0000',
      'MIME-Version: 1.0', 'Content-Type: text/plain; charset=utf-8', '', 'Invoice INV-2291 was charged twice this month.', ''].join('\r\n')),
  });
  expect(inbound.status(), await inbound.text()).toBe(200);
  return (await inbound.json() as { conversation_id: string }).conversation_id;
}

test('arrival rules: an admin adds a rule, mail from that domain arrives assigned, tagged and urgent with the rule named on its timeline; turned off, the next mail arrives untouched', { tag: '@journey' }, async ({ page }) => {
  const suffix = uniqueSuffix();
  const support = `support-${suffix}@acme.example`;
  const domain = `globex-${suffix}.example`;
  const ruleName = `Globex → billing ${suffix}`;
  const workspace = createWorkspaceWithSlug(`E2E Arrival Rules ${suffix}`, `admin-${suffix}@acme.example`);
  await page.setViewportSize({ width: 1280, height: 900 });
  await redeemLink(page, workspace.url);
  expect((await page.request.put(`${baseURL}/api/v1/channels/email`, { headers, data: { support_address: support } })).status()).toBe(200);
  const { inbound_secret: secret } = await (await page.request.post(`${baseURL}/api/v1/channels/email/secret`, { headers })).json() as { inbound_secret: string };
  expect((await page.request.post(`${baseURL}/api/v1/tags`, { headers, data: { name: 'billing' } })).status()).toBe(201);
  const me = await (await page.request.get(`${baseURL}/api/v1/auth/me`)).json() as { agent: { id: string } };
  // The inbox already holds a conversation from before the rule: it stays as it was.
  const before = await mail(page.request, secret, support, `Kim <kim-${suffix}@${domain}>`, `Before the rule ${suffix}`, `before-${suffix}`);

  // Settings → Rules: empty (each group says what it is for, with its own first step), then one rule from the sheet.
  await page.goto(`${baseURL}/settings/rules`);
  await expect(page.getByText('No rules yet')).toBeVisible();
  const arrivalGroup = page.getByRole('region', { name: 'On arrival' });
  await expect(arrivalGroup).toContainText('Assign, tag or prioritize new mail by sender or words.');
  await expect(page.getByRole('region', { name: 'After a wait' })).toContainText('Escalate a conversation that waited too long.');
  await arrivalGroup.getByRole('button', { name: 'New rule on arrival' }).click();
  const sheet = page.getByRole('dialog', { name: 'New rule' });
  await sheet.getByLabel('Name').fill(ruleName);
  await sheet.getByLabel('Condition 1: what to check').selectOption('from_domain');
  await sheet.getByLabel('Condition 1: value').fill(domain);
  await sheet.getByLabel('Assign to').selectOption(me.agent.id);
  await sheet.getByRole('button', { name: 'Add tag' }).click();
  await sheet.getByRole('checkbox', { name: 'billing' }).check();
  await sheet.getByLabel('Priority').selectOption('urgent');
  await sheet.getByRole('button', { name: 'Add rule' }).click();
  await expect(sheet).toBeHidden();
  const row = page.getByRole('listitem').filter({ has: page.getByRole('button', { name: ruleName }) });
  await expect(row).toContainText(`When from anyone at ${domain}`);
  // The rule names the person it assigns as the team sees them (the address while they have no display name).
  const assigneeName = (await (await page.request.get(`${baseURL}/api/v1/rules`)).json() as { items: { actions: { assignee: { name: string } } }[] }).items[0]!.actions.assignee.name;
  await expect(row).toContainText(`Then assign ${assigneeName}`);
  await expect(row).toContainText('No match in the last 30 days');

  // Mail from a person under that domain (a subdomain, other case) arrives assigned, tagged and urgent, and its timeline names the rule.
  const routed = await mail(page.request, secret, support, `Maria <maria-${suffix}@EU.${domain.toUpperCase()}>`, `Charged twice ${suffix}`, `routed-${suffix}`);
  await page.goto(`${baseURL}/conversations/${routed}`);
  const line = page.locator('.rule-event');
  await expect(line).toContainText(`Rule ${ruleName} assigned ${assigneeName}, added billing, set priority Urgent`);
  await expect(line.getByRole('link', { name: ruleName })).toHaveAttribute('href', /\/settings\/rules\?rule=/);
  await expect(details(page).getByRole('combobox', { name: 'Priority' })).toHaveValue('urgent');
  await expect(details(page).getByLabel('Assignee')).toHaveValue(me.agent.id);
  await expect(details(page)).toContainText('billing');
  // Opened from the inbox list, not by its address, the timeline names the rule too (the list's row has no rule runs;
  // the messages read brings them).
  await page.goto(`${baseURL}/`);
  await page.getByRole('button', { name: new RegExp(`Charged twice ${suffix}`) }).click();
  await expect(page.getByRole('heading', { name: `Charged twice ${suffix}` })).toBeVisible();
  await expect(page.locator('.rule-event')).toContainText(`Rule ${ruleName} assigned ${assigneeName}`);

  // The conversation from before is untouched: no rule line, its priority as it came.
  await page.goto(`${baseURL}/conversations/${before}`);
  await expect(details(page).getByRole('combobox', { name: 'Priority' })).toHaveValue('normal');
  await expect(page.getByRole('article').first()).toContainText('charged twice');
  await expect(page.locator('.rule-event')).toHaveCount(0);

  // The rule's link opens it in Settings, which counts the match; turned off, the next mail from that domain arrives untouched.
  await page.goto(`${baseURL}/conversations/${routed}`);
  await page.locator('.rule-event').getByRole('link', { name: ruleName }).click();
  await expect(page).toHaveURL(/\/settings\/rules\?rule=/);
  await expect(row).toContainText(/Matched 1 time in 30 days/);
  await row.getByRole('switch', { name: `Run ${ruleName}` }).click();
  await expect(row.getByRole('switch', { name: `Run ${ruleName}` })).not.toBeChecked();
  await expect(row).toContainText('Off: skipped on new conversations');
  const untouched = await mail(page.request, secret, support, `Lee <lee-${suffix}@${domain}>`, `After the rule ${suffix}`, `after-${suffix}`);
  await page.goto(`${baseURL}/conversations/${untouched}`);
  await expect(details(page).getByRole('combobox', { name: 'Priority' })).toHaveValue('normal');
  await expect(page.getByRole('article').first()).toContainText('charged twice');
  await expect(page.locator('.rule-event')).toHaveCount(0);
});

// A rule after a wait (#867): when it acts is checked by the server's tests (a browser cannot move the clock); here the
// admin adds one from its group's own button, sees it in that group with when it can first act, turns it off and on,
// and moves it to the trash and back, on a desk and on a phone.
for (const width of [1280, 390]) {
  test(`rules after a wait: an admin adds one, it shows in its group, off and on, trashed and restored (${width} px)`, async ({ page }) => {
    const suffix = uniqueSuffix();
    const ruleName = `Escalate after a day ${suffix}`;
    const workspace = createWorkspaceWithSlug(`E2E Time Rules ${suffix}`, `admin-${suffix}@acme.example`);
    await page.setViewportSize({ width, height: 900 });
    await redeemLink(page, workspace.url);
    const me = await (await page.request.get(`${baseURL}/api/v1/auth/me`)).json() as { agent: { id: string } };

    await page.goto(`${baseURL}/settings/rules`);
    const waitGroup = page.getByRole('region', { name: 'After a wait' });
    await waitGroup.getByRole('button', { name: 'New rule after a wait' }).click();
    const sheet = page.getByRole('dialog', { name: 'New rule' });
    await expect(sheet.getByRole('radio', { name: 'After a wait' })).toBeChecked();
    await expect(sheet.getByLabel('A conversation is')).toHaveValue('waiting_on_team');
    await expect(sheet.getByLabel('For more than, hours')).toHaveValue('24');
    await expect(sheet.getByLabel('Condition 1: what to check')).toHaveCount(0);
    await sheet.getByLabel('Name').fill(ruleName);
    await sheet.getByLabel('Assign to').selectOption(me.agent.id);
    await sheet.getByLabel('Priority').selectOption('urgent');
    await sheet.getByRole('button', { name: 'Add rule' }).click();
    await expect(sheet).toBeHidden();

    const row = waitGroup.getByRole('listitem').filter({ has: page.getByRole('button', { name: ruleName }) });
    await expect(row).toContainText('After 24 h waiting on the team');
    await expect(row).toContainText(/Then assign .+, priority\s↑\sUrgent/);
    await expect(row).toContainText(/Acts from .+ at the earliest/);
    await expect(waitGroup.getByRole('status')).toContainText(/Added as rule 1 of 1 after a wait\. It acts from .+ at the earliest\./);
    await expect(page.getByRole('region', { name: 'On arrival' }).getByRole('listitem')).toHaveCount(0);
    const saved = (await (await page.request.get(`${baseURL}/api/v1/rules`)).json() as { items: { trigger: string; wait: unknown }[] }).items;
    expect(saved).toEqual([expect.objectContaining({ trigger: 'time', wait: { state: 'waiting_on_team', hours: 24 } })]);
    // No row may push the page sideways.
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);

    // Off, then on again: on says when it can first act, counted from now.
    const toggle = row.getByRole('switch', { name: `Run ${ruleName}` });
    await toggle.click();
    await expect(toggle).not.toBeChecked();
    await expect(row).toContainText('Off: waiting conversations are left as they are');
    await toggle.click();
    await expect(toggle).toBeChecked();
    await expect(waitGroup.getByRole('status')).toContainText(`“${ruleName}” is on. It acts from`);

    // To the trash and back with Undo.
    await row.getByRole('button', { name: `Actions for ${ruleName}` }).click();
    await page.getByRole('menuitem', { name: 'Move to trash' }).click();
    await expect(waitGroup).toContainText('Escalate a conversation that waited too long.');
    await waitGroup.getByRole('button', { name: 'Undo' }).click();
    await expect(row).toBeVisible();
    await expect(waitGroup.getByRole('status')).toContainText(`“${ruleName}” is back as rule 1 after a wait.`);
  });
}
