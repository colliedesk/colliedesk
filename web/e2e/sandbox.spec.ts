import type { ChildProcess } from 'node:child_process';
import { expect, test, type Page } from '@playwright/test';
import { sayNotNow } from './support/browser';
import { createWorkspace, databaseFor, databaseURL, mustColliedesk, psql, servers, startServer, stopServer, uniqueSuffix, withDatabase } from './support/cli';
import { ports } from './support/checkout';
import { mailpit } from './support/mailpit';

// From Settings to a sandbox and back: sample conversations, a reply that reaches nobody, a reset, and the way
// home still signed in. Once on one address (self-hosted), once with a host per workspace.

const subject = 'Charged twice for this month';

// In a sandbox an agent connects with a token only: no sign-in from the app (it would land in the real workspace),
// and the token reaches the sandbox at the address the steps show.
async function connectWithAToken(page: Page) {
  const origin = new URL(page.url()).origin;
  await page.goto(`${origin}/settings/account`);
  await expect(page.getByRole('heading', { name: 'Profile' })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Connected AI apps' })).toHaveCount(0);
  await page.goto(`${origin}/settings/ai?tab=external`);
  const claudeCode = page.getByRole('group', { name: 'Claude Code', exact: true });
  await expect(claudeCode).toContainText(`claude mcp add --transport http colliedesk-sandbox ${origin}/mcp`);
  await expect(page.getByRole('main')).not.toContainText(/mcp login|OAuth|needs no token/);
  await page.getByRole('button', { name: 'Create token' }).click();
  const dialog = page.getByRole('dialog', { name: 'Create a token' });
  await dialog.getByRole('textbox', { name: 'Name' }).fill('E2E agent');
  await dialog.getByRole('button', { name: 'Create token' }).click();
  const token = await dialog.getByRole('textbox', { name: /^Your token/ }).inputValue();
  expect(token).toMatch(/^cdk_agent_/);
  // Asked from the page: the browser knows *.localhost hosts, and no cookie goes with the call.
  const answer = await page.evaluate(async (bearer) => (await fetch('/mcp', { method: 'POST', credentials: 'omit',
    headers: { Authorization: `Bearer ${bearer}`, 'Content-Type': 'application/json', Accept: 'application/json, text/event-stream' },
    body: JSON.stringify({ jsonrpc: '2.0', id: 1, method: 'tools/call', params: { name: 'colliedesk_whoami', arguments: {} } }) })).text(), token);
  expect(answer).toMatch(/\\?"sandbox\\?":\s*true/);
  await dialog.getByRole('button', { name: 'I saved it, hide the token' }).click();
  await expect(dialog).toHaveCount(0);
}

async function tryTheSandbox(page: Page, name: string, workspaceOrigin: string, sandboxOrigin: RegExp) {
  await page.goto(`${workspaceOrigin}/settings/ai?tab=external`);
  await page.getByRole('button', { name: 'Create sandbox' }).click();
  await page.getByRole('button', { name: 'Open sandbox' }).click();
  const strip = page.getByRole('region', { name: 'Sandbox', exact: true });
  await expect(strip).toContainText('replies look sent and reach nobody.');
  await expect(page).toHaveURL(sandboxOrigin);
  await expect(page.getByRole('link', { name: 'Invite teammates' })).toHaveCount(0);

  await page.getByRole('button', { name: new RegExp(subject) }).click();
  const reply = `Sandbox reply ${uniqueSuffix()}`;
  await page.getByLabel('Message body').last().fill(reply);
  await page.getByRole('button', { name: 'Send reply' }).click();
  await expect(page.getByText('Sent (sandbox)')).toBeVisible();
  // Nothing left for the mail server: it holds no message with this text.
  const found = await (await fetch(`${mailpit.api}/api/v1/search?query=${encodeURIComponent(`"${reply}"`)}`)).json() as { messages: unknown[] };
  expect(found.messages).toHaveLength(0);

  await connectWithAToken(page);

  await strip.getByRole('button', { name: 'Reset' }).click();
  await page.getByRole('alertdialog', { name: 'Reset the sandbox?' }).getByRole('button', { name: 'Reset sandbox' }).click();
  await expect(strip.getByRole('status')).toHaveText(/^Sandbox reset: \d+ sample conversations are back\.$/);
  await page.getByRole('button', { name: new RegExp(subject) }).click();
  await expect(page.getByText(reply)).toHaveCount(0);

  await strip.getByRole('button', { name: `Back to ${name}` }).click();
  // The one-time link has signed in once the address is the inbox's again.
  await expect(page).toHaveURL(`${workspaceOrigin}/`);
  await expect(page.getByRole('heading', { level: 1, name: 'Inbox' })).toBeAttached();
  await expect(page.getByRole('region', { name: 'Sandbox', exact: true })).toHaveCount(0);
  const me = await page.request.get(`${workspaceOrigin}/api/v1/auth/me`);
  expect(me.status()).toBe(200);
  expect(await me.json()).toMatchObject({ workspace: { name, sandbox: false } });
}

async function signIn(page: Page, link: string) {
  await page.goto(link);
  await page.getByRole('button', { name: 'Continue to Colliedesk' }).click();
  await sayNotNow(page);
  await expect(page.getByRole('heading', { level: 1, name: 'Inbox' })).toBeAttached();
}

test('a sandbox on one address: try a reply, reset, go back', { tag: '@journey' }, async ({ page }) => {
  const name = `E2E Sandbox ${uniqueSuffix()}`;
  await signIn(page, createWorkspace(name, `admin-${uniqueSuffix()}@example.com`, servers.mail, databaseFor(servers.mail)));
  await tryTheSandbox(page, name, servers.mail, new RegExp(`^${servers.mail}/`));
});

// One address, two tabs: the session is one per browser, so the tab left in the sandbox is the workspace's once the
// other goes back. Nothing it sends may reach anyone, and it shows the workspace under no sandbox strip.
test('a tab left in the sandbox sends nothing once another tab went back', { tag: '@journey' }, async ({ page, context }) => {
  const name = `E2E Tabs ${uniqueSuffix()}`;
  await signIn(page, createWorkspace(name, `admin-${uniqueSuffix()}@example.com`, servers.mail, databaseFor(servers.mail)));
  await page.goto(`${servers.mail}/settings/ai?tab=external`);
  await page.getByRole('button', { name: 'Create sandbox' }).click();
  await page.getByRole('button', { name: 'Open sandbox' }).click();
  await expect(page.getByRole('region', { name: 'Sandbox', exact: true })).toBeVisible();
  // Only the reply may find out: the poll that would reload this tab first is held back.
  await page.route('**/api/v1/inbox/activity*', (route) => route.abort());
  await page.getByRole('button', { name: new RegExp(subject) }).click();
  const reply = `Stale tab reply ${uniqueSuffix()}`;
  await page.getByLabel('Message body').last().fill(reply);

  const other = await context.newPage();
  await other.goto(`${servers.mail}/`);
  await other.getByRole('region', { name: 'Sandbox', exact: true }).getByRole('button', { name: `Back to ${name}` }).click();
  await expect(other.getByRole('region', { name: 'Sandbox', exact: true })).toHaveCount(0);

  await page.getByRole('button', { name: 'Send reply' }).click();
  await expect(page.getByRole('region', { name: 'Sandbox', exact: true })).toHaveCount(0);
  await expect(page.getByRole('heading', { level: 1, name: 'Inbox' })).toBeAttached();
  const found = await (await fetch(`${mailpit.api}/api/v1/search?query=${encodeURIComponent(`"${reply}"`)}`)).json() as { messages: unknown[] };
  expect(found.messages).toHaveLength(0);
});

test.describe('a host per workspace', () => {
  const port = ports.sandboxHosts;
  const appOrigin = `http://localhost:${port}`;
  const database = `colliedesk_sandbox_hosts_${process.pid}`;
  const hostsURL = withDatabase(databaseURL, database);
  const env = { DATABASE_URL: hostsURL, APP_ORIGIN: appOrigin, HELP_CENTER_DOMAIN: 'desk.localhost', SMTP_HOST: '127.0.0.1', SMTP_PORT: mailpit.smtpPort, SMTP_STARTTLS: 'false' };
  let server: ChildProcess | undefined;

  test.beforeAll(async () => {
    psql(`DROP DATABASE IF EXISTS ${database}`, withDatabase(databaseURL, 'postgres'));
    psql(`CREATE DATABASE ${database}`, withDatabase(databaseURL, 'postgres'));
    expect(mustColliedesk(['migrate'], { databaseURL: hostsURL, origin: appOrigin })).toBe('migrations applied');
    server = await startServer(port, env);
  });

  test.afterAll(async () => {
    await stopServer(server);
    psql(`DROP DATABASE IF EXISTS ${database} WITH (FORCE)`, withDatabase(databaseURL, 'postgres'));
  });

  test('the sandbox has its own host, and the workspace is still signed in on the way back', { tag: '@journey' }, async ({ page }) => {
    const name = `E2E Hosts ${uniqueSuffix()}`;
    const link = createWorkspace(name, `admin-${uniqueSuffix()}@example.com`, appOrigin, hostsURL);
    await signIn(page, link);
    const workspaceOrigin = new URL(page.url()).origin;
    await tryTheSandbox(page, name, workspaceOrigin, new RegExp(`^http://[^/]*-sandbox[^/]*\\.desk\\.localhost:${port}/`));
  });
});
