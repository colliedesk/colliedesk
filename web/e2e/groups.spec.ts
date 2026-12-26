import { expect, test } from '@playwright/test';
import type { Browser, Page } from '@playwright/test';
import { servers, uniqueSuffix } from './support/cli';
import { redeemLink } from './support/browser';
import { createWorkspaceWithSlug } from './support/workspace';

// Journey: docs/user/groups.md (#442). An admin puts three people in Billing and moves a conversation there; one of
// them finds it under Groups in the sidebar and assigns it among those three.
const baseURL = servers.main;
const headers = { Origin: baseURL };

// join invites name by email and signs them in, in a browser of their own.
async function join(browser: Browser, admin: Page, name: string, suffix: string): Promise<Page> {
  const invited = await admin.request.post(`${baseURL}/api/v1/auth/invites`, { headers, data: { email: `${name.toLowerCase()}-${suffix}@example.com` } });
  expect(invited.status()).toBe(201);
  const { url } = await invited.json() as { url: string };
  const page = await (await browser.newContext()).newPage();
  const redeemed = await page.request.post(`${baseURL}/api/v1/auth/redeem`, { headers, data: { token: new URL(url).searchParams.get('token'), session_type: 'cookie' } });
  expect(redeemed.status()).toBe(200);
  const { items } = await (await admin.request.get(`${baseURL}/api/v1/agents`)).json() as { items: { id: string; email: string }[] };
  const { id } = items.find((agent) => agent.email.startsWith(`${name.toLowerCase()}-`))!;
  expect((await admin.request.patch(`${baseURL}/api/v1/agents/${id}`, { headers, data: { display_name: name } })).status()).toBe(200);
  return page;
}

test('a group of three: the admin moves a conversation into Billing, and a person of Billing finds it and assigns it among the three', { tag: '@journey' }, async ({ page: admin, browser }) => {
  const suffix = uniqueSuffix();
  await redeemLink(admin, createWorkspaceWithSlug(`Groups Desk ${suffix}`, `alice-${suffix}@example.com`).url);
  const sam = await join(browser, admin, 'Sam', suffix);
  await join(browser, admin, 'Bob', suffix);
  await join(browser, admin, 'Emi', suffix);
  const contact = await (await admin.request.post(`${baseURL}/api/v1/contacts`, { headers, data: { name: 'Casey', email: `casey-${suffix}@example.net` } })).json() as { id: string };
  const created = await admin.request.post(`${baseURL}/api/v1/conversations`, { headers, data: { contact_id: contact.id, subject: 'Charged twice' } });
  expect(created.status()).toBe(201);
  const { id } = await created.json() as { id: string };
  const read = async () => (await (await admin.request.get(`${baseURL}/api/v1/conversations/${id}`)).json()) as { group: { name: string } | null; assignee_id: string | null };

  // The admin makes the group with its three people.
  await admin.goto(`${baseURL}/settings/members?tab=groups`);
  await admin.getByRole('button', { name: 'New group' }).click();
  const dialog = admin.getByRole('dialog', { name: 'New group' });
  await dialog.getByLabel('Name', { exact: true }).fill('Billing');
  for (const name of ['Sam', 'Bob', 'Emi']) await dialog.getByRole('checkbox', { name: new RegExp(`^${name}`) }).check();
  await dialog.getByRole('button', { name: 'Create group' }).click();
  await expect(admin.getByText('Added Billing with 3 people.')).toBeVisible();

  // They move a conversation in from its details.
  await admin.goto(`${baseURL}/conversations/${id}`);
  const details = admin.getByRole('complementary', { name: 'Conversation details' });
  await details.locator('summary', { hasText: 'No group' }).click();
  await details.getByRole('button', { name: 'Billing' }).click();
  await expect.poll(async () => (await read()).group?.name).toBe('Billing');

  // Sam has Billing in the sidebar; the conversation is in it.
  await sam.goto(`${baseURL}/`);
  await sam.getByRole('navigation').getByRole('link', { name: 'Billing' }).click();
  await expect(sam.getByRole('region', { name: 'Conversation list' }).getByText('Charged twice')).toBeVisible();
  await sam.goto(`${baseURL}/conversations/${id}`);
  const theirs = sam.getByRole('complementary', { name: 'Conversation details' });
  const assignee = theirs.locator('summary', { hasText: 'Unassigned' });
  await assignee.click();
  const menu = theirs.getByRole('group', { name: 'Assignee' });
  await expect(menu.getByRole('listitem')).toHaveText(['Me', 'Bob', 'Emi', 'Unassigned']);
  // Everyone else is one press further, and the menu stays open while its list changes.
  await menu.getByRole('button', { name: 'Someone outside Billing…' }).click();
  await expect(menu.getByRole('listitem')).toHaveCount(5);
  await menu.getByRole('button', { name: 'Bob' }).click();
  await expect.poll(async () => (await read()).assignee_id).not.toBeNull();
  await expect(theirs.locator('summary', { hasText: 'Bob' })).toBeVisible();
});
