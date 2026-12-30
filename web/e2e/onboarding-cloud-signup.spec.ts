import { readFileSync } from 'node:fs';
import { expect, request as playwrightRequest, test } from '@playwright/test';
import { appNavigationWith, openQuickStart } from './support/browser';
import { databaseFor, psql, servers, uniqueSuffix } from './support/cli';
import { fakeClerk, signInByCode } from './support/fake-clerk';
import { IdentityProvider } from './support/identity-provider';
import { newClientAddress, signUp } from './support/signup';

// Journey 9: a new customer on the hosted cloud (docs/user/sign-in.md "Create a workspace",
// docs/user/billing.md). The identity provider is the only local stand-in; Clerk's own widget is not
// part of this journey, so the verified token it would hand over is signed by the stand-in.
const baseURL = servers.cloud;
const database = databaseFor(baseURL);
const provider = new IdentityProvider();

test('cloud signup: a verified identity starts a trial, the same email cannot start a second one, the expired trial is locked and still exports', { tag: '@onboarding' }, async ({ browser, page }) => {
  const suffix = uniqueSuffix();
  const email = `owner-${suffix}@example.com`;
  const name = `Signup Desk ${suffix}`;

  const config = await (await page.request.get(`${baseURL}/api/v1/config`)).json() as { signup: { enabled: boolean } };
  expect(config.signup).toEqual({ enabled: true });

  // A sign-up needs a verified identity: no token and a token for another audience are refused.
  const unauthenticated = await page.request.post(`${baseURL}/api/v1/auth/cloud/signup`, { headers: { Origin: baseURL }, data: { workspace_name: name } });
  expect(unauthenticated.status()).toBe(401);
  const unverified = await page.request.post(`${baseURL}/api/v1/auth/cloud/signup`, {
    headers: { Origin: baseURL, Authorization: `Bearer ${provider.token({ email, email_verified: false })}`, 'X-Forwarded-For': newClientAddress() },
    data: { workspace_name: name },
  });
  expect(unverified.status()).toBe(401);

  // The visitor comes from a TikTok post to colliedesk.com's Zendesk comparison page: the sign-in page keeps the
  // link's keys and that landing page for the sign-up, which sends them as the page does once the identity
  // provider verified the email.
  await page.goto(`${baseURL}/sign-in?intent=trial&utm_source=tiktok&utm_content=post-07&landing_path=%2Fvs%2Fzendesk`);
  await expect.poll(() => page.evaluate(() => window.sessionStorage.getItem('colliedesk.signup-attribution'))).not.toBeNull();
  const attribution = await page.evaluate(() => (JSON.parse(window.sessionStorage.getItem('colliedesk.signup-attribution') ?? '{}') as { values: Record<string, string> }).values);
  const created = await page.request.post(`${baseURL}/api/v1/auth/cloud/signup`, {
    headers: { Origin: baseURL, Authorization: `Bearer ${provider.token({ email })}`, 'X-Forwarded-For': newClientAddress() },
    data: { workspace_name: name, first_name: 'Ada', goal: 'leave_helpdesk', role: 'support_lead', source: 'ai_claude', attribution },
  });
  expect(created.status()).toBe(201);
  const body = await created.json() as { workspace: { slug: string; name: string }; agent: { email: string; roles: { name: string; system: string | null }[] } };
  expect(body.agent).toMatchObject({ email, roles: [{ name: 'Admin', system: 'admin' }] });
  expect(psql(`SELECT concat_ws(' ', source, utm_source, utm_content, landing_path) FROM workspace_onboarding JOIN workspaces ON workspaces.id=workspace_onboarding.workspace_id WHERE slug='${body.workspace.slug}'`, database).trim()).toBe('ai_claude tiktok post-07 /vs/zendesk');

  // The session cookie from the sign-up opens the new workspace with its trial banner.
  await page.goto(baseURL);
  await expect(appNavigationWith(page, name)).toHaveCount(1);
  await expect(page.getByRole('region', { name: 'Plan notices' })).toContainText(/Trial ends [A-Z][a-z]{2} \d{1,2}/);
  await expect(page.getByRole('button', { name: 'Choose a plan' })).toBeVisible();
  // The goal given at sign-up marks its step in Quick start; the plan keeps its order, email first (#242). No help desk
  // was named yet, so the import is not named after one.
  const steps = (await openQuickStart(page)).getByRole('listitem');
  await expect(steps.first()).toContainText('Receive customer email');
  await expect(steps.filter({ hasText: 'Recommended' })).toHaveCount(1);
  await expect(steps.filter({ hasText: 'Recommended' })).toContainText('Import your history');
  // An unknown answer is refused before anything is created.
  const refused = await page.request.post(`${baseURL}/api/v1/auth/cloud/signup`, {
    headers: { Origin: baseURL, Authorization: `Bearer ${provider.token({ email: `other-${email}` })}`, 'X-Forwarded-For': newClientAddress() },
    data: { workspace_name: `Refused ${name}`, goal: 'world_domination' },
  });
  expect(refused.status()).toBe(400);

  // One trial per mailbox, however it is written.
  const again = await signUp(page, provider, email.toUpperCase(), `Another ${name}`);
  expect(again.status()).toBe(409);
  expect(await again.text()).toContain('trial_already_used');

  // The trial ends: the whole workspace becomes the locked screen. Only the clock moves; the
  // server derives the state on every request.
  psql(`UPDATE workspaces SET trial_ends_at = now() - interval '1 hour' WHERE slug = '${body.workspace.slug}'`, database);
  await page.goto(baseURL);
  await expect(page.getByRole('heading', { level: 1, name: 'Your trial has ended' })).toBeVisible();
  await expect(appNavigationWith(page, name)).toHaveCount(1);
  // While Founding has free slots it is the plan on sale, as on the website.
  await expect(page.getByRole('button', { name: /Founding, \$99 per quarter/ })).toBeVisible();
  await expect(page.getByRole('textbox', { name: 'Message body' })).toHaveCount(0);

  // Locked is not lost: the admin still takes everything out as one ZIP with its manifest.
  const download = page.waitForEvent('download');
  await page.getByRole('button', { name: 'Export all data' }).click();
  const file = await download;
  expect(file.suggestedFilename()).toMatch(/^colliedesk-.*\.zip$/);
  const archive = readFileSync(await file.path());
  expect(archive.subarray(0, 2).toString()).toBe('PK');
  expect(archive.includes(Buffer.from('manifest.json'))).toBe(true);
  await expect(page.getByRole('status')).toContainText('download is starting');

  // The link behind the button is single use and needs no session: it works once, then it is gone.
  const made = await page.request.post(`${baseURL}/api/v1/export/link`, { headers: { Origin: baseURL } });
  expect(made.status()).toBe(201);
  const { url } = await made.json() as { url: string };
  const bare = await playwrightRequest.newContext();
  expect((await bare.get(`${baseURL}${url}`)).status(), 'first use, no cookie').toBe(200);
  const second = await bare.get(`${baseURL}${url}`, { maxRedirects: 0 });
  expect(second.status(), 'second use').toBe(303);
  expect(second.headers().location).toBe('/settings?export_error=link_invalid');
  await bare.dispose();
  // A browser that opens the spent link lands back in the app with the reason, never on a JSON page.
  await page.goto(`${baseURL}${url}`);
  await expect(page.getByRole('alert')).toContainText('already used or has expired');
  await expect(page.getByRole('heading', { level: 1, name: 'Your trial has ended' })).toBeVisible();

  // Signing out ends the session and lands on the sign-in page. The locked screen has no button of its own: the way out is the account menu.
  await page.getByRole('button', { name: 'Account' }).click();
  await page.getByRole('button', { name: 'Sign out' }).click();
  await expect(page).toHaveURL(`${baseURL}/sign-in?signed_out=true`);
  await expect(page.getByRole('alert')).toContainText('You are signed out');
  expect((await page.request.get(`${baseURL}/api/v1/auth/me`)).status()).toBe(401);

  // A team in New York signs up through the page itself (#267): the emailed code, then one page titled for the
  // step, the workspace's name and the three questions. Start free trial opens the setup flow and it stays there:
  // the identity, now an agent of the new workspace, is not signed in a second time behind it, which opened the
  // inbox instead. The workspace starts on the browser's timezone. Clerk's library is the stand-in
  // (support/fake-clerk.ts).
  const newYork = await browser.newContext({ timezoneId: 'America/New_York', extraHTTPHeaders: { 'X-Forwarded-For': newClientAddress() } });
  const visitor = await newYork.newPage();
  await fakeClerk(visitor, provider);
  const identityCalls: string[] = [];
  visitor.on('request', (sent) => { const path = new URL(sent.url()).pathname; if (path.startsWith('/api/v1/auth/cloud/')) identityCalls.push(path); });
  await visitor.goto(`${baseURL}/sign-in?intent=trial`);
  await expect(visitor.getByRole('heading', { level: 1, name: 'Start your free trial' })).toBeVisible();
  await signInByCode(visitor, `new-york-${email}`);
  const naming = visitor.getByRole('heading', { level: 1, name: 'Create your workspace' });
  await expect(naming).toBeFocused();
  await expect(visitor.getByRole('heading')).toHaveCount(1);
  await expect(visitor.getByText(/one-time code|same form signs you in|one-time link/)).toHaveCount(0);
  // Their own name comes first: without a first name nothing is sent.
  await visitor.getByLabel('Workspace name').fill(`New York ${name}`);
  await visitor.getByRole('button', { name: 'Start free trial' }).click();
  await expect(visitor.getByRole('textbox', { name: 'First name' })).toBeFocused();
  await expect(visitor.getByText('Enter your first name.')).toBeVisible();
  await visitor.getByRole('textbox', { name: 'First name' }).fill('Nora');
  // The two names share one row, as wide as the field under it.
  const [last, workspace] = await Promise.all([visitor.getByRole('textbox', { name: 'Last name' }).boundingBox(), visitor.getByLabel('Workspace name').boundingBox()]);
  expect(Math.round(last!.x + last!.width)).toBe(Math.round(workspace!.x + workspace!.width));
  await visitor.getByRole('textbox', { name: 'Last name' }).fill('York');
  await visitor.getByRole('radio', { name: 'Move off Freshdesk or another helpdesk' }).check();
  await visitor.getByRole('combobox', { name: 'What is your role?' }).selectOption({ label: 'Support lead or manager' });
  await visitor.getByRole('combobox', { name: 'Where did you hear about Colliedesk?' }).selectOption({ label: 'An email from us' });
  // Every page the browser opens from here is a screen of the setup flow, About your team first (#242): the inbox
  // never shows in between.
  const opened: string[] = [];
  visitor.on('framenavigated', (frame) => { if (frame === visitor.mainFrame()) opened.push(new URL(frame.url()).pathname); });
  await visitor.getByRole('button', { name: 'Start free trial' }).click();
  await expect(visitor.getByRole('heading', { level: 1, name: 'About your team' })).toBeVisible();
  await expect(visitor).toHaveURL(/\/setup\/about\/agents$/);
  await visitor.waitForLoadState('networkidle');
  await expect(visitor.getByRole('heading', { level: 1, name: 'About your team' })).toBeVisible();
  await expect(visitor).toHaveURL(/\/setup\/about\/agents$/);
  expect(opened.filter((path) => !path.startsWith('/setup'))).toEqual([]);
  expect(identityCalls).toEqual(['/api/v1/auth/cloud/exchange', '/api/v1/auth/cloud/signup']);
  expect(await (await visitor.request.get(`${baseURL}/api/v1/auth/me`)).json()).toMatchObject({ ask_name: false, agent: { first_name: 'Nora', last_name: 'York', display_name: 'Nora York' } });
  await visitor.goto(`${baseURL}/settings/general`);
  await expect(visitor.getByRole('combobox', { name: 'Workspace timezone' })).toHaveValue('America/New_York');
  await newYork.close();
});
