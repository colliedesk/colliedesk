import { expect, test } from '@playwright/test';
import { servers, uniqueSuffix } from './support/cli';
import { openQuickStart, redeemLink } from './support/browser';
import { FakeFreshdesk, fileBody, fixture } from './support/fake-freshdesk';
import { createWorkspaceWithSlug } from './support/workspace';

// Journey: docs/user/import-freshdesk.md, "Import in the app". The real server runs the import in the
// background against the local Freshdesk API v2 (the only fake), with the same counts as the CLI journey.
const baseURL = servers.main;
const apiKey = 'fd-e2e-in-app-key-never-shown';

test('in-app freshdesk import: an admin reads the account, imports it in the background, reconcile OK with exact counts, and undoes it', { tag: '@onboarding' }, async ({ page }) => {
  test.setTimeout(240_000);
  const suffix = uniqueSuffix();
  const adminEmail = `alice-${suffix}@acme.example`;
  const workspace = createWorkspaceWithSlug(`In-app Import ${suffix}`, adminEmail);
  const fake = new FakeFreshdesk({ apiKey, agentEmail: adminEmail, fixed: true });
  await fake.start();
  try {
    await redeemLink(page, workspace.url);
    // The team said it moves from Freshdesk (About your team, #242): the import step is named after it.
    expect((await page.request.patch(`${baseURL}/api/v1/workspace/onboarding`, { headers: { Origin: baseURL }, data: { current_tool: 'freshdesk' } })).status()).toBe(200);
    await page.reload();
    // Quick start leads an admin to the import, on its step of the setup flow.
    await (await openQuickStart(page)).getByRole('link', { name: /Import from Freshdesk/ }).click();
    await expect(page).toHaveURL(`${baseURL}/setup/import`);
    await expect(page.getByRole('heading', { name: 'Import from Freshdesk', level: 1 })).toBeVisible();
    // Under the import, the path off Freshdesk at the team's own pace (#267); a self-hosted server has no plan line.
    const move = page.getByRole('region', { name: 'Move at your own pace' });
    await expect(move.getByRole('listitem')).toHaveCount(3);
    await expect(page.locator('.plan-line')).toHaveCount(0);

    await page.getByLabel('Freshdesk address').fill('acme.freshdesk.com');
    await page.getByLabel('API key of a Freshdesk admin', { exact: true }).fill(apiKey);
    // An import run once: the sync with Freshdesk (on by default) is unticked; the next journey keeps it.
    await page.getByRole('checkbox', { name: 'Keep Colliedesk in sync with Freshdesk until you switch' }).uncheck();
    await page.getByRole('button', { name: 'Read account' }).click();
    await expect(page.getByRole('heading', { name: 'Found in acme.freshdesk.com' })).toBeVisible({ timeout: 60_000 });
    await expect(page.getByText('Stays in sync with Freshdesk until you switch.')).toHaveCount(0);
    await expect(page.getByRole('row', { name: /Tickets/ })).toContainText(`at least ${fixture.tickets - 1}`);
    await expect(page.getByRole('row', { name: /Contacts/ })).toContainText(String(fixture.contacts));
    // The Freshdesk agents come along: the admin is linked by email, the former agent can be invited.
    const agents = page.getByRole('region', { name: 'Freshdesk agents' });
    await expect(agents.getByRole('listitem').filter({ hasText: 'Alice Agent' })).toContainText('Linked to');
    await expect(agents.getByRole('listitem').filter({ hasText: 'Bob Former' }).getByRole('button', { name: 'Make a link for Bob Former' })).toBeVisible();
    // Nothing is written by the preview.
    const before = await (await page.request.get(`${baseURL}/api/v1/conversations`)).json() as { items: unknown[] };
    expect(before.items).toHaveLength(0);

    await expect(page.getByRole('heading', { name: '2 ticket fields come across, with their values' })).toBeVisible();
    await expect(page.getByRole('heading', { name: '2 groups come across, with their people' })).toBeVisible();

    await page.getByRole('button', { name: 'Start import' }).click();
    await expect(page.getByRole('heading', { name: 'Import complete' })).toBeVisible({ timeout: 180_000 });
    const tickets = page.getByRole('row', { name: /^Tickets/ });
    await expect(tickets.getByRole('cell')).toHaveText(['300', '300', '—']);
    await expect(page.getByRole('row', { name: /^Messages/ }).getByRole('cell')).toHaveText(['960', '960', '—']);
    await expect(page.getByRole('row', { name: /^Order number/ }).getByRole('cell')).toHaveText([`${fixture.orderNumbers}`, `${fixture.orderNumbers}`]);
    await expect(page.getByRole('row', { name: /^Plan/ }).getByRole('cell')).toHaveText([`${fixture.plans}`, `${fixture.plans}`]);
    await expect(page.getByRole('row', { name: /^Attachments/ }).getByRole('cell')).toHaveText(['40', '40', '—']);
    // Each Freshdesk group arrives with its tickets; Bob has not joined yet, so Billing waits for him.
    await expect(page.getByRole('row', { name: /^Billing/ }).getByRole('cell')).toHaveText([`${fixture.billingTickets}`, `${fixture.billingTickets}`]);
    await expect(page.getByRole('row', { name: /^Billing/ })).toContainText('1 of 2 people in it · 1 waiting to join');
    await expect(page.getByRole('row', { name: /^Technical/ }).getByRole('cell')).toHaveText([`${fixture.technicalTickets}`, `${fixture.technicalTickets}`]);
    await expect(page.getByRole('link', { name: 'Open groups' })).toHaveAttribute('href', '/settings/members?tab=groups');
    await expect(page.getByRole('link', { name: 'Download report' })).toHaveAttribute('href', /\/report\?format=markdown$/);
    expect(await page.content()).not.toContain(apiKey);

    // The imported conversations are in the inbox with the original timestamps' order.
    const list = await (await page.request.get(`${baseURL}/api/v1/conversations?page_size=100`)).json() as { items: Array<{ channel: string }> };
    expect(list.items.length).toBe(100);
    expect(list.items.every((item) => item.channel === 'imported')).toBe(true);

    // Bob left the team in Freshdesk: the group says so, and no one press lets him in.
    const groupsPage = await page.context().newPage();
    await groupsPage.goto(`${baseURL}/settings/members?tab=groups`);
    await expect(groupsPage.getByText('Waiting to join: Bob Former (deactivated in Freshdesk)')).toBeVisible();
    await expect(groupsPage.getByRole('button', { name: /as Agent$/ })).toHaveCount(0);
    await expect(groupsPage.getByRole('link', { name: 'import page' })).toHaveAttribute('href', '/settings/data');
    await groupsPage.close();

    // Undo asks first, then removes exactly the import.
    await page.getByRole('button', { name: 'Undo import' }).click();
    await page.getByRole('button', { name: 'Remove imported data' }).click();
    await expect(page.getByText(/^Import removed: 300 conversations and 120 contacts\./)).toBeVisible({ timeout: 120_000 });
    // The way back in: a new import.
    await expect(page.getByRole('button', { name: 'New import' })).toBeVisible();
    const after = await (await page.request.get(`${baseURL}/api/v1/conversations`)).json() as { items: unknown[] };
    expect(after.items).toHaveLength(0);
  } finally {
    await fake.stop();
  }
});

// Journey: docs/user/import-freshdesk.md, "Keep in sync until you switch" (#98). The team keeps answering in Freshdesk
// while it tries Colliedesk: a reply and a status set there come over on the next pass, replies here are refused
// until the admin says I have switched, and from that moment the team replies in Colliedesk.
test('in-app freshdesk sync: changes made in Freshdesk come over, replies wait for I have switched, then the switch ends with reconcile OK', { tag: '@onboarding' }, async ({ page }) => {
  test.setTimeout(300_000);
  const suffix = uniqueSuffix();
  const adminEmail = `alice-${suffix}@acme.example`;
  const workspace = createWorkspaceWithSlug(`In-app Sync ${suffix}`, adminEmail);
  const fake = new FakeFreshdesk({ apiKey, agentEmail: adminEmail, fixed: true });
  await fake.start();
  try {
    await redeemLink(page, workspace.url);
    await page.goto(`${baseURL}/settings/data`);
    await page.getByLabel('Freshdesk address').fill('acme.freshdesk.com');
    await page.getByLabel('API key of a Freshdesk admin', { exact: true }).fill(apiKey);
    await expect(page.getByRole('checkbox', { name: 'Keep Colliedesk in sync with Freshdesk until you switch' })).toBeChecked();
    await page.getByRole('button', { name: 'Read account' }).click();
    await expect(page.getByText('Stays in sync with Freshdesk until you switch.')).toBeVisible({ timeout: 60_000 });
    await page.getByRole('button', { name: 'Start import' }).click();

    // The import ends in the sync: the first import's report below, reconciled as in the one-time import.
    const sync = page.getByRole('region', { name: 'Sync with Freshdesk' });
    await expect(sync.getByRole('status')).toHaveText('In sync', { timeout: 180_000 });
    await expect(page.getByRole('row', { name: /^Tickets/ }).getByRole('cell')).toHaveText(['300', '300', '—']);
    await expect(sync.getByRole('row', { name: /Freshdesk key/ })).toContainText('Kept since');
    expect(await page.content()).not.toContain(apiKey);

    // Ticket 42 is answered in Freshdesk: the customer writes again with a photo, and the team opens it there.
    fake.changeTicket(fixture.searchableTicket, 2);
    await sync.getByRole('button', { name: 'Sync now' }).click();
    await expect(sync.getByRole('row', { name: /Changed in the last sync/ })).toContainText('1 ticket', { timeout: 60_000 });
    await expect(sync.getByRole('status')).toHaveText('In sync');

    // Opened from the list, the conversation has the reply, the photo and the status Freshdesk set; replies wait.
    await page.goto(`${baseURL}/?search=${encodeURIComponent(fixture.searchableWord)}&status=all`);
    await page.getByRole('button', { name: /Fixture ticket 42: parcel stuck in Rotterdam/ }).click();
    await expect(page.frameLocator('iframe.email-frame').last().getByText(FakeFreshdesk.changedReply(fixture.searchableTicket))).toBeVisible();
    const photo = page.getByRole('link', { name: FakeFreshdesk.changedAttachment(fixture.searchableTicket) });
    expect(Buffer.from(await (await page.request.get(`${baseURL}${await photo.getAttribute('href')}`)).body())).toEqual(fileBody(920_000 + fixture.searchableTicket));
    await expect(page.getByRole('button', { name: 'Resolve' })).toBeVisible();
    await expect(page.getByText(`Synced from Freshdesk ticket #${fixture.searchableTicket}: reply there until your team switches.`)).toBeVisible();
    const box = page.getByLabel('Message body').last();
    await expect(page.getByRole('button', { name: 'Add private note' }).last()).toBeVisible();
    await page.getByRole('button', { name: /^Reply/ }).last().click();
    await expect(box).toHaveAttribute('placeholder', 'Replies to this conversation cannot be sent. Write a private note instead (N).');
    await expect(page.getByRole('button', { name: 'Send reply' })).toBeDisabled();
    // An agent's MCP or API reply is refused the same way, and says how to go on.
    const id = new URL(page.url()).pathname.split('/').pop();
    const refused = await page.request.post(`${baseURL}/api/v1/conversations/${id}/messages`, { headers: { Origin: baseURL }, data: { kind: 'outgoing', body: 'Hi from Colliedesk' } });
    expect(refused.status()).toBe(409);
    expect((await refused.json() as { error: { code: string } }).error.code).toBe('synced_from_freshdesk');

    // I have switched: the question says the order, then the team can reply here at once.
    await page.goto(`${baseURL}/settings/data`);
    await sync.getByRole('button', { name: 'I have switched' }).click();
    const question = page.getByRole('alertdialog', { name: 'Switch to Colliedesk?' });
    await expect(question).toContainText('Forward your support email to Colliedesk.');
    await question.getByRole('button', { name: 'I have switched' }).click();
    await expect(question).toHaveCount(0);
    await page.goto(`${baseURL}/?search=${encodeURIComponent(fixture.searchableWord)}&status=all`);
    await page.getByRole('button', { name: /Fixture ticket 42: parcel stuck in Rotterdam/ }).click();
    await expect(page.getByText(/Synced from Freshdesk/)).toHaveCount(0);
    await page.getByRole('button', { name: /^Reply/ }).last().click();
    await page.getByLabel('Message body').last().fill('Answered in Colliedesk after the switch.');
    await page.getByRole('button', { name: 'Send reply' }).click();
    await expect(page.getByText('Answered in Colliedesk after the switch.')).toBeVisible();
    await expect(page.getByLabel('Message body').last()).toHaveValue('');
    const thread = await (await page.request.get(`${baseURL}/api/v1/conversations/${id}/messages`)).json() as { items: Array<{ kind: string; body: string }> };
    expect(thread.items.filter((item) => item.kind === 'outgoing').map((item) => item.body)).toContain('Answered in Colliedesk after the switch.');

    // The last check finds everything: the sync stops and the key is erased.
    await page.goto(`${baseURL}/settings/data`);
    await expect(page.getByRole('heading', { name: /Switched to Colliedesk/ })).toBeVisible({ timeout: 180_000 });
    await expect(page.getByText(/Sync stopped and the Freshdesk key was erased\./)).toBeVisible();
    const jobs = await (await page.request.get(`${baseURL}/api/v1/imports`)).json() as { items: Array<{ has_key: boolean; sync: { state: string } | null }> };
    expect(jobs.items[0]).toMatchObject({ has_key: false, sync: { state: 'switched' } });
  } finally {
    await fake.stop();
  }
});
