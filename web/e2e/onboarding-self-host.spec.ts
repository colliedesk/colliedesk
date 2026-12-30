import type { ChildProcess } from 'node:child_process';
import { expect, test } from '@playwright/test';
import { colliedesk, databaseURL, mustColliedesk, psql, startServer, stopServer, uniqueSuffix, withDatabase } from './support/cli';
import { ports } from './support/checkout';
import { appNavigationWith, expectReadablePage, openQuickStart } from './support/browser';

// Journey 1: a self-hoster follows docs/self-host/README.md "From a clone" on an empty database.
const port = ports.fresh;
const origin = `http://localhost:${port}`;
const database = `colliedesk_onboard_fresh_${process.pid}`;
const freshURL = withDatabase(databaseURL, database);
let server: ChildProcess | undefined;
// The owner's browser is in London: their first sign-in starts the new workspace there (docs/user/timezones.md).
test.use({ timezoneId: 'Europe/London' });

test.beforeAll(async () => {
  psql(`DROP DATABASE IF EXISTS ${database}`, withDatabase(databaseURL, 'postgres'));
  psql(`CREATE DATABASE ${database}`, withDatabase(databaseURL, 'postgres'));
});

test.afterAll(async () => {
  await stopServer(server);
  psql(`DROP DATABASE IF EXISTS ${database} WITH (FORCE)`, withDatabase(databaseURL, 'postgres'));
});

test('self-host first run: fresh database, create-workspace, pairing link, empty inbox that explains the next step', { tag: '@onboarding' }, async ({ page }) => {
  expect(mustColliedesk(['migrate'], { databaseURL: freshURL, origin })).toBe('migrations applied');
  server = await startServer(port, { DATABASE_URL: freshURL, APP_ORIGIN: origin });

  const suffix = uniqueSuffix();
  const created = colliedesk(['create-workspace', '--name', 'Acme Support', '--admin-email', `owner-${suffix}@example.com`],
    { databaseURL: freshURL, origin });
  expect(created.status, created.stderr).toBe(0);
  // stdout carries only the link (install.sh captures it); the next-step hint goes to stderr.
  const pairingURL = created.stdout.trim();
  expect(pairingURL).toMatch(new RegExp(`^${origin}/sign-in\\?token=[A-Za-z0-9_-]{32,}$`));

  // The person who installed the server is asked for their name once, in place of the inbox; the answer opens it.
  await page.goto(pairingURL);
  await page.getByRole('button', { name: 'Continue to Colliedesk' }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'What is your name?' })).toBeVisible();
  await expect(page.getByText(`Your team sees owner-${suffix}@example.com until you add one.`)).toBeVisible();
  await page.getByRole('textbox', { name: 'First name' }).fill('Olive');
  await page.getByRole('button', { name: 'Save and continue' }).click();
  await expect(page).toHaveURL(`${origin}/`);
  await expect(appNavigationWith(page, 'Acme Support')).toHaveCount(1);
  await expect(appNavigationWith(page, `owner-${suffix}@example.com`)).toHaveCount(1);
  const me = await page.request.get(`${origin}/api/v1/auth/me`);
  expect(me.status()).toBe(200);
  expect((await me.json()).workspace.timezone, "the workspace starts on the creator's browser timezone").toBe('Europe/London');

  // The list says it has nothing yet; the centre pane leads to the first step, email, with the import beside it and the
  // way off Freshdesk at the team's own pace in one line (#267).
  const empty = page.getByRole('region', { name: 'Get started' });
  await expect(page.getByRole('region', { name: 'Conversation list' })).toContainText('No conversations yet');
  await expect(empty.getByRole('heading', { level: 2, name: 'Receive customer email' })).toBeVisible();
  await expect(empty.locator('.primary-action')).toHaveCount(1);
  await expect(empty.getByRole('link', { name: 'Connect your support email' })).toHaveAttribute('href', '/setup/email');
  await expect(empty.getByRole('link', { name: 'Coming from Freshdesk? Import your history' })).toHaveAttribute('href', '/setup/import');
  await expect(empty).toContainText('Keep Freshdesk, import again, forward email last.');
  // A self-hosted server has no plan: no trial line, no Founding.
  await expect(empty.locator('.plan-line')).toHaveCount(0);
  await expect(page.getByRole('textbox', { name: 'Message body' })).toHaveCount(0);
  // Quick start, beside the workspace name, carries the amber dot while a Set up step is left, and opens the steps.
  await expect(page.locator('.quick-start-dot')).toBeVisible();
  const guide = await openQuickStart(page);
  await expect(guide.getByRole('link', { name: /Receive customer email/ })).toHaveAttribute('href', '/setup/email');
  // No help desk was named yet (About your team, #242): the import is not named after one.
  await expect(guide.getByRole('link', { name: /Import your history/ })).toHaveAttribute('href', '/setup/import');
  await expect(guide.getByRole('link', { name: /Invite your team/ })).toHaveAttribute('href', '/setup/invite');
  await expectReadablePage(page);

  // A failed list (server error) is reported with a retry, not as "No conversations yet".
  await page.route('**/api/v1/conversations?*', (route) => route.fulfill({ status: 500, body: '{}' }));
  await page.reload();
  await expect(page.getByRole('alert')).toContainText('Conversations could not be loaded.');
  await expect(page.getByRole('region', { name: 'Get started' })).toHaveCount(0);
  await page.unroute('**/api/v1/conversations?*');
  await page.getByRole('button', { name: 'Try again' }).click();
  await expect(empty.getByRole('heading', { level: 2, name: 'Receive customer email' })).toBeVisible();

  // Next steps open inside the app (no full page load).
  await page.evaluate(() => { (window as unknown as { stillHere: boolean }).stillHere = true; });
  await (await openQuickStart(page)).getByRole('link', { name: /Receive customer email/ }).click();
  // The email step of the setup flow.
  await expect(page.getByRole('heading', { level: 1, name: 'Receive customer email', exact: true })).toBeVisible();
  expect(await page.evaluate(() => (window as unknown as { stillHere?: boolean }).stillHere)).toBe(true);

  // The docs: "The link works once". A second open of the same link must not sign anyone in.
  const reuse = await page.request.post(`${origin}/api/v1/auth/redeem`, { data: { token: new URL(pairingURL).searchParams.get('token') } });
  expect(reuse.status()).toBe(401);

  // The docs: "If it expires, print a new one" with `pair --workspace <slug>`. The slug must be told
  // to the self-hoster at creation time; they cannot sign in to look it up once the link expired.
  const hint = created.stderr.match(/collie pair --workspace (\S+) --email (\S+)/);
  expect(hint, `create-workspace stderr: ${created.stderr}`).not.toBeNull();
  expect(hint?.[2]).toBe(`owner-${suffix}@example.com`);
  const repaired = mustColliedesk(['pair', '--workspace', hint?.[1] ?? '', '--email', hint?.[2] ?? ''], { databaseURL: freshURL, origin });
  expect(repaired).toMatch(new RegExp(`^${origin}/sign-in\\?token=`));
});
