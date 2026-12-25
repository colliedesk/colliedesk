import { expect, test } from '@playwright/test';
import { databaseFor, psql, servers, uniqueSuffix } from './support/cli';
import { IdentityProvider } from './support/identity-provider';
import { paid } from './support/polar';
import { signUp } from './support/signup';

// The checkout sends the browser back before the payment provider has said so (#350): until it does, the locked
// screen waits instead of selling the plan a second time, and the workspace then opens by itself.
const baseURL = servers.cloud;
const provider = new IdentityProvider();

test('paid from the locked screen: it waits for the confirmation, also after a reload, then opens the workspace', async ({ page }) => {
  const suffix = uniqueSuffix();
  const signed = await signUp(page, provider, `owner-${suffix}@example.com`, `Locked Desk ${suffix}`);
  expect(signed.status()).toBe(201);
  const { workspace } = await signed.json() as { workspace: { id: string; slug: string } };
  psql(`UPDATE workspaces SET trial_ends_at = now() - interval '1 hour' WHERE slug = '${workspace.slug}'`, databaseFor(baseURL));
  await page.goto(baseURL);
  const locked = page.getByRole('heading', { level: 1, name: 'Your trial has ended' });
  const confirming = page.getByRole('heading', { name: 'Confirming your payment' });
  const buy = page.getByRole('button', { name: /Founding, \$99 per quarter/ });
  await expect(locked).toBeVisible();

  // The stand-in for Polar's page: it never says it loaded inside the app, so it opens in this tab and, here, is the way back.
  await page.route('**/api/v1/billing/checkout', (route) => route.fulfill({ json: { url: `${baseURL}/settings/billing?checkout=success` } }));
  await buy.click();
  await expect(page).toHaveURL(/checkout=success/, { timeout: 30_000 });
  await expect(confirming).toBeVisible();
  await expect(buy).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Export all data' })).toBeVisible();
  await page.goto(baseURL);
  await expect(confirming).toBeVisible();
  await expect(buy).toHaveCount(0);

  await paid(page, workspace.id);
  await expect(locked).toHaveCount(0, { timeout: 30_000 });
  await expect(confirming).toHaveCount(0);
});
