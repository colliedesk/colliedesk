import { expect, test } from '@playwright/test';
import type { Page } from '@playwright/test';
import { redeemLink } from './support/browser';
import { servers } from './support/cli';
import { createWorkspaceWithSlug } from './support/workspace';

const baseURL = servers.main;

async function newDesk(page: Page, label: string): Promise<{ first: string; second: string }> {
  const suffix = `${Date.now()}-${process.pid}`;
  await redeemLink(page, createWorkspaceWithSlug(`${label} ${suffix}`, `owner-${suffix}@example.com`).url);
  const headers = { Origin: baseURL };
  const contact = await (await page.request.post(`${baseURL}/api/v1/contacts`, {
    headers, data: { name: 'Maya Chen', email: `maya-${suffix}@example.com` },
  })).json() as { id: string };
  const open = async (subject: string) => {
    const created = await page.request.post(`${baseURL}/api/v1/conversations`, { headers, data: { contact_id: contact.id, subject } });
    expect(created.status()).toBe(201);
    return ((await created.json()) as { id: string }).id;
  };
  return { first: await open('Desk arrived with a bent frame'), second: await open('Invoice for November') };
}

test('ticket fields: an admin adds a field needed to resolve, an agent is stopped at Resolve and at Send and resolve, fills it and resolves, and finds the conversation by its value', { tag: '@journey' }, async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  const { first, second } = await newDesk(page, 'E2E fields');
  const conversation = async (id: string) => (await (await page.request.get(`${baseURL}/api/v1/conversations/${id}`)).json()) as { status: string };

  // The admin adds the field from Settings.
  await page.goto(`${baseURL}/settings/fields`);
  await page.getByRole('button', { name: 'Add field', exact: true }).click();
  const dialog = page.getByRole('dialog', { name: 'Add field' });
  await dialog.getByLabel('Name', { exact: true }).fill('Order number');
  await dialog.getByRole('checkbox', { name: /^Needed to resolve/ }).check();
  await dialog.getByRole('button', { name: 'Add field', exact: true }).click();
  await expect(page.getByRole('status').filter({ hasText: 'Added Order number. It is now on every conversation.' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Edit Order number', exact: true })).toBeVisible();

  // Resolve is stopped and says which field; once filled, the card's button resolves.
  await page.goto(`${baseURL}/conversations/${first}`);
  const fields = page.getByRole('region', { name: 'Fields', exact: true });
  await expect(fields.getByLabel('Order number', { exact: true })).toHaveAttribute('aria-required', 'true');
  const timeline = page.getByRole('region', { name: 'Timeline', exact: true });
  await timeline.getByRole('button', { name: 'Resolve', exact: true }).click();
  await expect(fields.getByText(/Fill in Order number, then resolve\./)).toBeVisible();
  await expect(fields.getByLabel('Order number', { exact: true })).toBeFocused();
  expect((await conversation(first)).status).toBe('open');
  await page.keyboard.type('A-10424');
  await expect(fields.getByText('Everything needed is filled in.')).toBeVisible();
  await fields.getByRole('button', { name: 'Resolve', exact: true }).click();
  await expect.poll(async () => (await conversation(first)).status).toBe('resolved');

  // Send and resolve on the other one sends nothing until the field is filled.
  await page.goto(`${baseURL}/conversations/${second}`);
  const box = page.getByLabel('Message body');
  await box.fill('Here is the invoice.');
  await page.getByRole('button', { name: 'Send and resolve', exact: true }).click();
  await expect(page.getByText('To resolve, fill in Order number first.')).toBeVisible();
  await expect(box).toHaveValue('Here is the invoice.');
  await page.getByRole('button', { name: 'Fill it in', exact: true }).click();
  await expect(fields.getByLabel('Order number', { exact: true })).toBeFocused();
  await page.keyboard.type('A-20551');
  await fields.getByRole('button', { name: 'Send and resolve', exact: true }).click();
  await expect.poll(async () => (await conversation(second)).status).toBe('resolved');
  await expect(timeline.getByText('Here is the invoice.')).toBeVisible();

  // The list finds a conversation by the value.
  await page.goto(`${baseURL}/?status=all`);
  const list = page.getByRole('region', { name: 'Conversation list' });
  await expect(list.getByText('Invoice for November')).toBeVisible();
  await page.locator('details.filter-menu > summary').click();
  const menu = page.getByRole('group', { name: 'Filter', exact: true });
  await menu.getByRole('button', { name: 'Order number', exact: true }).click();
  await menu.getByLabel('Is exactly').fill('a-10424');
  await menu.getByLabel('Is exactly').press('Enter');
  await expect(page.getByRole('list', { name: 'Active filters' }).getByText('a-10424')).toBeVisible();
  await expect(list.getByText('Desk arrived with a bent frame')).toBeVisible();
  await expect(list.getByText('Invoice for November')).toHaveCount(0);
});

test('ticket fields: a plain Send reply ends the stop, and a value typed before the browser Back is kept', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  const { first, second } = await newDesk(page, 'E2E fields kept');
  const created = await page.request.post(`${baseURL}/api/v1/conversation-fields`, { headers: { Origin: baseURL }, data: { name: 'Order number', type: 'text', required_on_close: true } });
  expect(created.status()).toBe(201);

  await page.goto(`${baseURL}/conversations/${first}`);
  const box = page.getByLabel('Message body');
  await box.fill('We are looking into it.');
  await page.getByRole('button', { name: 'Send and resolve', exact: true }).click();
  await expect(page.getByText('To resolve, fill in Order number first.')).toBeVisible();
  await page.getByRole('button', { name: 'Send reply', exact: true }).click();
  await expect(box).toHaveValue('');
  await expect(page.getByText('To resolve, fill in Order number first.')).toHaveCount(0);

  // Out to the contact and back, so the browser's own history leaves the inbox while the field is still being typed in.
  await page.goto(`${baseURL}/conversations/${second}`);
  await page.getByRole('link', { name: 'Open Maya Chen\'s page', exact: true }).click();
  await expect(page).toHaveURL(/\/contacts\//);
  await page.goBack();
  const fields = page.getByRole('region', { name: 'Fields', exact: true });
  await fields.getByLabel('Order number', { exact: true }).fill('B-7');
  await page.goForward();
  await expect(page).toHaveURL(/\/contacts\//);
  await expect.poll(async () => {
    const answer = await page.request.get(`${baseURL}/api/v1/conversations/${second}/fields`);
    return ((await answer.json()) as { items: { value: string | null }[] }).items[0]?.value;
  }).toBe('B-7');
});
