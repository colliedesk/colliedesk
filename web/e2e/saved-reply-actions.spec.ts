import { expect, test } from '@playwright/test';
import type { Page } from '@playwright/test';
import { servers } from './support/cli';
import { redeemLink } from './support/browser';
import { createWorkspaceWithSlug } from './support/workspace';

// Macros (#117): a saved reply with actions is set up in Settings, picked in the reply box (its text and a chip, nothing
// changed yet), and sent: the reply goes first, then the conversation takes its status, assignee and tag; Undo puts the
// conversation back and the reply stays sent. At the width of a laptop and of a phone.
async function setUp(page: Page) {
  const suffix = `${Date.now()}-${process.pid}-${Math.random().toString(36).slice(2, 6)}`;
  await redeemLink(page, createWorkspaceWithSlug(`Macro Desk ${suffix}`, `owner-${suffix}@example.com`).url);
  const headers = { Origin: servers.main };
  const tag = await page.request.post(`${servers.main}/api/v1/tags`, { headers, data: { name: 'refund' } });
  expect(tag.status()).toBe(201);
  const contact = await page.request.post(`${servers.main}/api/v1/contacts`, { headers, data: { name: 'Macro Customer', email: `customer-${suffix}@example.com` } });
  expect(contact.status()).toBe(201);
  const { id: contactId } = await contact.json() as { id: string };
  const created = await page.request.post(`${servers.main}/api/v1/conversations`, { headers, data: { contact_id: contactId, subject: 'Refund question' } });
  expect(created.status()).toBe(201);
  const { id } = await created.json() as { id: string };
  return { id, headers };
}

async function conversationNow(page: Page, id: string) {
  const read = await page.request.get(`${servers.main}/api/v1/conversations/${id}`);
  expect(read.status()).toBe(200);
  return await read.json() as { status: string; assignee_id: string | null; tags: { name: string }[] };
}

for (const width of [1280, 390]) {
  test(`at ${width} px a saved reply with actions is set up, sent with its reply, and undone`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    const { id } = await setUp(page);

    // Settings → Saved replies: a new reply, its actions opened by Add actions, saved with the page's Save.
    await page.goto(`${servers.main}/settings/saved-replies`);
    await page.getByRole('button', { name: 'New saved reply' }).click();
    await page.getByLabel('Title', { exact: true }).fill('Refund approved');
    await page.getByLabel('Text', { exact: true }).fill('Your refund is approved.');
    await page.getByRole('button', { name: 'Add actions' }).click();
    await expect(page.getByLabel('Status', { exact: true })).toBeFocused();
    await page.getByLabel('Status', { exact: true }).selectOption('resolved');
    await page.getByLabel('Assign to', { exact: true }).selectOption('me');
    await page.getByRole('group', { name: 'Add tags', exact: true }).getByRole('button', { name: 'Add tag' }).click();
    await page.getByRole('group', { name: 'Tags to add' }).getByLabel('refund').check();
    await page.getByRole('button', { name: 'Save', exact: true }).click();
    const row = page.getByRole('listitem').filter({ hasText: 'Refund approved' });
    await expect(row.getByText('On send: Sets Resolved · Assigns to me · Adds refund')).toBeVisible();

    // The reply box: picking it inserts the text and the chip; the conversation is not changed yet.
    await page.goto(`${servers.main}/conversations/${id}`);
    const body = page.getByLabel('Message body');
    await body.click();
    await page.getByRole('button', { name: 'Saved replies' }).click();
    const option = page.getByRole('option', { name: 'Refund approved' });
    await expect(option).toContainText('On send: Sets Resolved · Assigns to me · Adds refund');
    await option.click();
    await expect(body).toHaveValue('Your refund is approved.');
    const chip = page.getByRole('group', { name: /^Actions of Refund approved, on send:/ });
    await expect(chip).toBeVisible();
    // The macro sets a status: Send and resolve is not offered.
    await expect(page.getByRole('button', { name: 'Send and resolve' })).toHaveCount(0);
    expect((await conversationNow(page, id)).status).toBe('open');
    // The chip never makes the box wider than the screen.
    const overflow = await page.locator('.composer-actions').evaluate((bar) => bar.scrollWidth - bar.clientWidth);
    expect(overflow, 'the chip fits in the toolbar').toBeLessThanOrEqual(0);

    await page.getByRole('button', { name: 'Send reply' }).click();
    const applied = page.getByRole('group', { name: 'Applied Refund approved' });
    await expect(applied).toBeVisible();
    await expect(applied).toContainText('Resolved · Assigned to you · Added refund.');
    await expect(page.getByRole('region', { name: 'Timeline' }).getByText('Your refund is approved.').first()).toBeVisible();
    await expect(chip).toHaveCount(0);
    const after = await conversationNow(page, id);
    expect(after.status).toBe('resolved');
    expect(after.assignee_id).not.toBeNull();
    expect(after.tags.map((tag) => tag.name)).toContain('refund');

    // Undo puts the conversation back; the reply stays sent.
    await applied.getByRole('button', { name: 'Undo' }).click();
    const undone = page.getByRole('group', { name: 'Undid Refund approved' });
    await expect(undone).toContainText('The reply stays sent.');
    const back = await conversationNow(page, id);
    expect(back.status).toBe('open');
    expect(back.assignee_id).toBeNull();
    expect(back.tags.map((tag) => tag.name)).not.toContain('refund');
    await expect(page.getByRole('region', { name: 'Timeline' }).getByText('Your refund is approved.').first()).toBeVisible();
  });
}
