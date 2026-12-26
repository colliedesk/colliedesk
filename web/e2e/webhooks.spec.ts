import { createHmac } from 'node:crypto';
import { createServer } from 'node:http';
import type { IncomingHttpHeaders } from 'node:http';
import type { AddressInfo } from 'node:net';
import { expect, test } from '@playwright/test';
import { redeemLink } from './support/browser';
import { servers, uniqueSuffix } from './support/cli';
import { createWorkspaceWithSlug } from './support/workspace';

const baseURL = servers.main;
const headers = { Origin: baseURL };

// Settings → Webhooks (#336): add an address, check it, and see a change of a conversation arrive there.
test('webhooks: add one, send a test, change a conversation and see it sent and signed', async ({ page }) => {
  test.setTimeout(120_000);
  // The other system: it keeps what it was sent and answers 200.
  const got: { headers: IncomingHttpHeaders; body: string }[] = [];
  const receiver = createServer((request, response) => {
    const chunks: Buffer[] = [];
    request.on('data', (chunk: Buffer) => chunks.push(chunk));
    request.on('end', () => { got.push({ headers: request.headers, body: Buffer.concat(chunks).toString() }); response.end('ok'); });
  });
  await new Promise<void>((done) => receiver.listen(0, '127.0.0.1', done));
  const address = `http://127.0.0.1:${(receiver.address() as AddressInfo).port}/colliedesk`;
  try {
    const suffix = uniqueSuffix();
    await redeemLink(page, createWorkspaceWithSlug(`E2E Webhooks ${suffix}`, `owner-${suffix}@example.com`).url);
    await page.setViewportSize({ width: 1280, height: 900 });

    await page.goto(`${baseURL}/settings/webhooks`);
    await expect(page.getByRole('heading', { level: 2, name: 'Keep your other tools up to date' })).toBeVisible();
    await page.getByRole('button', { name: 'Add webhook' }).click();
    const box = page.getByRole('dialog');
    await box.getByLabel('Address (URL)').fill(address);
    await box.getByRole('button', { name: 'Add webhook' }).click();
    const secret = box.getByRole('textbox', { name: 'Signing secret' });
    await expect(secret).toBeFocused();
    const value = await secret.inputValue();
    expect(value).toMatch(/^whsec_/);
    await box.getByRole('button', { name: 'Send test' }).click();
    await expect(box.getByText(/^It arrived\. The address answered 200 in \d+ ms\.$/)).toBeVisible();
    await box.getByRole('button', { name: 'Done' }).click();
    await expect(page.getByRole('button', { name: 'Open 127.0.0.1' })).toBeFocused();

    // The test is signed with the secret shown, over the id, the time and the exact bytes.
    const sent = got[0]!;
    const key = Buffer.from(value.slice('whsec_'.length), 'base64');
    const expected = createHmac('sha256', key).update(`${sent.headers['webhook-id']}.${sent.headers['webhook-timestamp']}.${sent.body}`).digest('base64');
    expect(String(sent.headers['webhook-signature']).split(' ')).toContain(`v1,${expected}`);
    expect((JSON.parse(sent.body) as { type: string }).type).toBe('webhook.test');

    // A status change of a conversation reaches the address, and the log says so.
    const contact = await (await page.request.post(`${baseURL}/api/v1/contacts`, { headers, data: { name: 'Maya Chen', email: `maya-${suffix}@customer.example` } })).json() as { id: string };
    const conversation = await (await page.request.post(`${baseURL}/api/v1/conversations`, { headers, data: { contact_id: contact.id, subject: 'Desk arrived bent' } })).json() as { id: string };
    expect((await page.request.patch(`${baseURL}/api/v1/conversations/${conversation.id}`, { headers, data: { status: 'resolved' } })).ok()).toBeTruthy();
    await expect.poll(() => got.map((each) => (JSON.parse(each.body) as { type: string }).type).sort(), { timeout: 30_000 })
      .toEqual(['conversation.created', 'conversation.status_changed', 'webhook.test']);

    await page.getByRole('button', { name: 'Open 127.0.0.1' }).click();
    await expect(page.getByRole('heading', { level: 2, name: '127.0.0.1' })).toBeFocused();
    const log = page.getByRole('list', { name: 'Deliveries' });
    const changed = log.getByRole('button', { name: /^Status changed/ });
    await expect(changed).toContainText('Sent, answered 200', { timeout: 30_000 });
    await changed.click();
    await expect(page.getByRole('region', { name: 'What was sent' })).toContainText('"to": "resolved"');
    // The page is as wide as the window, at a phone's width too.
    await page.setViewportSize({ width: 390, height: 844 });
    await expect(changed).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBe(0);
  } finally {
    receiver.closeAllConnections();
    await new Promise((done) => receiver.close(done));
  }
});
