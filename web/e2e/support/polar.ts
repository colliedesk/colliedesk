import { createHmac } from 'node:crypto';
import { expect, type Page } from '@playwright/test';
import { servers } from './cli';

// paid is what Polar sends once the Founding plan is paid, signed with the cloud server's webhook secret.
export async function paid(page: Page, workspaceID: string) {
  const now = new Date();
  const body = JSON.stringify({ type: 'subscription.active', timestamp: now.toISOString(), data: {
    id: `sub_${workspaceID}`, status: 'active', product_id: 'e2e-founding', customer_id: `cus_${workspaceID}`,
    current_period_end: new Date(now.getTime() + 30 * 86_400_000).toISOString(), cancel_at_period_end: false, ended_at: null,
    modified_at: now.toISOString(), customer: { id: `cus_${workspaceID}`, external_id: workspaceID },
  } });
  const id = `msg_${workspaceID}`;
  const timestamp = Math.floor(now.getTime() / 1000);
  const signature = createHmac('sha256', 'whsec_e2e').update(`${id}.${timestamp}.${body}`).digest('base64');
  const delivered = await page.request.post(`${servers.cloud}/api/v1/webhooks/polar`, {
    headers: { 'Content-Type': 'application/json', 'webhook-id': id, 'webhook-timestamp': String(timestamp), 'webhook-signature': `v1,${signature}` },
    data: Buffer.from(body),
  });
  expect(delivered.status(), await delivered.text()).toBe(200);
}
