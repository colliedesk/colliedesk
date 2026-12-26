import { expect, test } from '@playwright/test';
import type { Locator, Page } from '@playwright/test';
import { databaseFor, psql, servers, uniqueSuffix } from './support/cli';
import { IdentityProvider } from './support/identity-provider';
import { paid } from './support/polar';
import { signUp } from './support/signup';

// A phone lays the page out as wide as its widest part, so one wide row puts a dialog's close button off the screen.
// Only mobile emulation shows it: a narrow desktop window keeps its width and lets the row overflow.
const baseURL = servers.cloud;
const provider = new IdentityProvider();
const width = 390;

test.use({ viewport: { width, height: 844 }, hasTouch: true, isMobile: true });

// The expected width is the phone's own, never window.innerWidth, which grows with the page here.
async function expectFits(page: Page, state: string) {
  const laidOut = () => page.evaluate((phone) => ({
    page: Math.max(document.documentElement.scrollWidth, window.innerWidth),
    wider: Array.from(document.querySelectorAll('main *')).filter((part) => part.getBoundingClientRect().right > phone && !part.closest('.sr-only')).map((part) => `${part.tagName.toLowerCase()}.${part.className}`),
  }), width);
  await expect.poll(laidOut, state).toEqual({ page: width, wider: [] });
}

async function expectInside(control: Locator, name: string) {
  const box = (await control.boundingBox())!;
  expect(box.x, name).toBeGreaterThanOrEqual(0);
  expect(box.x + box.width, name).toBeLessThanOrEqual(width);
}

test('Plan and billing is as wide as a phone in every state, and the welcome dialog closes with its button on the screen', async ({ page }) => {
  const suffix = uniqueSuffix();
  const signed = await signUp(page, provider, `owner-${suffix}@example.com`, `Phone Desk ${suffix}`);
  expect(signed.status()).toBe(201);
  const { workspace } = await signed.json() as { workspace: { id: string; slug: string } };
  const billing = (change: string) => psql(`UPDATE workspace_billing SET ${change} WHERE workspace_id = '${workspace.id}'`, databaseFor(baseURL));

  await page.goto(`${baseURL}/settings/billing`);
  await expect(page.getByRole('button', { name: /^Choose / }).first()).toBeVisible();
  await expectFits(page, 'the trial');
  // The stand-in for Polar's page: here it is only the way back.
  await page.route('**/api/v1/billing/checkout', (route) => route.fulfill({ json: { url: `${baseURL}/settings/billing?checkout=success` } }));
  await page.getByRole('button', { name: /^Choose / }).first().click();
  await expect(page.getByRole('heading', { name: 'Confirming your payment' })).toBeVisible({ timeout: 30_000 });
  await expectFits(page, 'the payment being confirmed');

  await paid(page, workspace.id);
  await page.goto(`${baseURL}/settings/billing?checkout=success`);
  const welcome = page.getByRole('dialog', { name: 'Welcome to Founding' });
  const close = welcome.getByRole('button', { name: 'Close' });
  await expect(close).toBeVisible();
  await expect(page.getByText('Payment and invoices')).toBeVisible();
  await expectFits(page, 'the welcome after paying');
  await expectInside(close, 'the close button of the welcome');
  await close.tap();
  await expect(welcome).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Send your Freshdesk address' })).toBeVisible();
  await expectFits(page, 'the paid plan');

  await page.getByRole('button', { name: 'Send your Freshdesk address' }).tap();
  const move = page.getByRole('dialog', { name: 'Move your Freshdesk data' });
  await expectInside(move.getByRole('button', { name: 'Close' }), 'the close button of the Freshdesk form');
  await move.getByLabel('Freshdesk address').fill('a-long-company-name-for-a-small-support-team.freshdesk.com');
  await move.getByRole('button', { name: 'Send to Colliedesk' }).tap();
  await expect(move.getByRole('button', { name: 'Done' })).toBeVisible();
  await expectFits(page, 'the Freshdesk address sent');
  await move.getByRole('button', { name: 'Done' }).tap();
  await expect(page.getByText(/^Requested /)).toBeVisible();
  await expectFits(page, 'the migration requested');

  billing(`status = 'past_due'`);
  await page.reload();
  await expect(page.getByText(/^Your last payment failed/)).toBeVisible();
  await expectFits(page, 'a failed payment');
  billing(`status = 'active', cancel_at_period_end = true`);
  await page.reload();
  await expect(page.getByText(/^Cancels /)).toBeVisible();
  await expectFits(page, 'a cancelled plan');

  psql(`DELETE FROM workspace_billing WHERE workspace_id = '${workspace.id}'`, databaseFor(baseURL));
  psql(`UPDATE workspaces SET trial_ends_at = now() - interval '1 hour' WHERE slug = '${workspace.slug}'`, databaseFor(baseURL));
  await page.goto(baseURL);
  await expect(page.getByRole('heading', { level: 1, name: 'Your trial has ended' })).toBeVisible();
  await expectFits(page, 'the ended trial');
});
