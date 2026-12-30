import { expect, test } from '@playwright/test';
import type { Browser } from '@playwright/test';
import { createWorkspace, servers, uniqueSuffix } from './support/cli';
import { fakeClerk, signInByCode } from './support/fake-clerk';
import { IdentityProvider } from './support/identity-provider';
import { newClientAddress, signUp } from './support/signup';

// Start free trial with an account that already has workspaces (docs/user/sign-in.md "Create a workspace"), on a
// phone. Clerk's library is the stand-in (support/fake-clerk.ts); the server and its database are real.
const baseURL = servers.cloud;
const provider = new IdentityProvider();

async function startsFromTheTrialLink(browser: Browser, teams: string[]) {
  const suffix = uniqueSuffix();
  const email = `second-${suffix}@example.com`;
  const names = teams.map((team) => `${team} ${suffix}`);
  for (const name of names) createWorkspace(name, email, baseURL);

  const visit = async () => {
    const context = await browser.newContext({ viewport: { width: 390, height: 844 }, hasTouch: true, extraHTTPHeaders: { 'X-Forwarded-For': newClientAddress() } });
    const page = await context.newPage();
    await fakeClerk(page, provider);
    await page.goto(`${baseURL}/sign-in?intent=trial`);
    await signInByCode(page, email);
    return page;
  };
  const page = await visit();
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Choose a workspace');
  for (const name of names) await expect(page.getByRole('button', { name })).toBeVisible();
  const create = page.getByRole('button', { name: 'Create a workspace' });
  await expect(create).toBeInViewport();
  expect(Math.round((await create.boundingBox())?.height ?? 0)).toBeGreaterThanOrEqual(44);

  expect(await page.evaluate(() => document.documentElement.scrollWidth), 'nothing runs past the screen').toBe(390);

  // Into the form and back: nothing is lost on the way.
  await create.click();
  await expect(page.getByRole('heading', { level: 1, name: 'Create your workspace' })).toBeFocused();
  await expect(page.getByText(/No workspace uses this email/)).toHaveCount(0);
  await page.getByRole('button', { name: 'Choose a workspace' }).click();
  await expect(page.getByRole('button', { name: names[0] })).toBeEnabled();

  await create.click();
  await page.getByRole('textbox', { name: 'First name' }).fill('Ada');
  await page.getByLabel('Workspace name').fill(`Second ${suffix}`);
  await page.getByRole('button', { name: 'Start free trial' }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'About your team' })).toBeVisible();
  expect(((await (await page.request.get(`${baseURL}/api/v1/auth/me`)).json()) as { workspace: { name: string } }).workspace.name).toBe(`Second ${suffix}`);
  await page.context().close();

  // The mailbox had its one trial now: the list no longer offers what sign-up refuses.
  const again = await visit();
  await expect(again.getByRole('button', { name: `Second ${suffix}` })).toBeVisible();
  await expect(again.getByRole('button', { name: 'Create a workspace' })).toHaveCount(0);
  expect((await signUp(again, provider, email, `Third ${suffix}`)).status()).toBe(409);
  await again.context().close();
}

test('start free trial: a person with two workspaces opens one or creates a new one, and is offered no second trial', { tag: '@onboarding' }, async ({ browser }) => {
  await startsFromTheTrialLink(browser, ['Alpha', 'Beta']);
});

test('start free trial: a person with one workspace opens it or creates a new one, and is offered no second trial', { tag: '@onboarding' }, async ({ browser }) => {
  await startsFromTheTrialLink(browser, ['Alpha']);
});
