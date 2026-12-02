import { expect, test } from '@playwright/test';
import type { Page } from '@playwright/test';
import { servers } from './support/cli';
import { redeemLink } from './support/browser';
import { createWorkspaceWithSlug } from './support/workspace';

// The reply toolbar on a laptop or desktop: both send buttons together on the first row, Cc at its right end; the tools,
// each with its name, on the row under them until the box reaches 45 rem, then on the same row (#269).
async function openTicket(page: Page): Promise<void> {
  const suffix = `${Date.now()}-${process.pid}`;
  await redeemLink(page, createWorkspaceWithSlug(`Toolbar Desk ${suffix}`, `owner-${suffix}@example.com`).url);
  const headers = { Origin: servers.main };
  const contact = await page.request.post(`${servers.main}/api/v1/contacts`, { headers, data: { name: 'Toolbar Customer', email: `customer-${suffix}@example.com` } });
  expect(contact.status()).toBe(201);
  const { id } = await contact.json() as { id: string };
  expect((await page.request.post(`${servers.main}/api/v1/conversations`, { headers, data: { contact_id: id, subject: 'Toolbar ticket' } })).status()).toBe(201);
  await page.goto(`${servers.main}/`);
  await page.getByRole('button', { name: /Toolbar ticket/ }).click();
  await expect(page.getByRole('region', { name: 'Timeline' }).getByRole('heading', { name: 'Toolbar ticket' })).toBeVisible();
}

// The widths of common laptop and desktop screens: the reply box is narrower than its 46rem cap on the smaller ones.
for (const width of [1280, 1440, 1536, 1920]) {
  test(`at ${width} px Send reply stays on the row of Send and resolve`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await openTicket(page);
    const send = (await page.getByRole('button', { name: 'Send reply' }).boundingBox())!;
    const resolve = (await page.getByRole('button', { name: 'Send and resolve' }).boundingBox())!;
    expect(Math.abs(send.y - resolve.y), 'Send reply is on the row of Send and resolve').toBeLessThanOrEqual(1);
    // The AI tool says its name at every width; here AI drafts are off, so it is the way to turn them on.
    const tools = page.getByRole('group', { name: 'Writing tools' });
    await expect(tools.getByRole('link', { name: 'Turn on AI drafts' })).toBeVisible();
    await expect(tools.getByText('Turn on AI drafts')).toBeVisible();
    // Attach is a tool like the others: on their row, not on a row of its own above them.
    const attach = (await tools.getByRole('button', { name: 'Attach' }).boundingBox())!;
    const saved = (await tools.getByRole('button', { name: 'Saved replies' }).boundingBox())!;
    expect(Math.abs(attach.y - saved.y), 'Attach is on the row of the tools').toBeLessThanOrEqual(1);
    // Every tool shows its word, not only an icon.
    for (const name of ['Attach', 'Saved replies', 'Articles']) await expect(tools.getByText(name, { exact: true })).toBeVisible();
    const overflow = await page.locator('.composer-actions').evaluate((bar) => bar.scrollWidth - bar.clientWidth);
    expect(overflow, 'the toolbar does not overflow sideways').toBeLessThanOrEqual(0);
  });
}

// Changed (#269): Attach and Send reply no longer share a row at 1440 px: below a 45 rem box the tools take the row under
// the send buttons.
test('a chosen file is listed above the toolbar, the send buttons share a row, and the tools keep the row under it', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await openTicket(page);
  await page.getByLabel('Attach files').setInputFiles({ name: 'invoice.pdf', mimeType: 'application/pdf', buffer: Buffer.from('%PDF-1.4') });
  const file = (await page.getByRole('list', { name: 'Files to send' }).boundingBox())!;
  const tools = page.getByRole('group', { name: 'Writing tools' });
  const attach = (await tools.getByRole('button', { name: 'Attach' }).boundingBox())!;
  const saved = (await tools.getByRole('button', { name: 'Saved replies' }).boundingBox())!;
  const send = (await page.getByRole('button', { name: 'Send reply' }).boundingBox())!;
  const resolve = (await page.getByRole('button', { name: 'Send and resolve' }).boundingBox())!;
  expect(file.y + file.height, 'the file sits above Send reply').toBeLessThanOrEqual(send.y);
  expect(Math.abs(send.y - resolve.y), 'Send reply and Send and resolve share a row').toBeLessThanOrEqual(1);
  expect(Math.abs(attach.y - saved.y), 'Attach shares a row with Saved replies').toBeLessThanOrEqual(1);
  expect(attach.y, 'the tools row is under the send row').toBeGreaterThanOrEqual(send.y + send.height);
  const overflow = await page.locator('.composer-actions').evaluate((bar) => bar.scrollWidth - bar.clientWidth);
  expect(overflow, 'the toolbar does not overflow sideways').toBeLessThanOrEqual(0);
});
