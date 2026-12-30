import { expect, test } from '@playwright/test';
import { createWorkspace, databaseFor, psql, servers, uniqueSuffix } from './support/cli';
import { waitForMail } from './support/mailpit';
import { appNavigationWith, expectReadablePage, redeemLink } from './support/browser';

// Journey 2: docs/user/invites.md and docs/user/sessions.md with two real browsers.
const baseURL = servers.main;
const headers = { Origin: baseURL };

test('invite teammate: admin invites, teammate joins with the Agent role, admin revokes, revoked session refused', { tag: '@onboarding' }, async ({ browser }) => {
  const suffix = uniqueSuffix();
  const adminEmail = `admin-${suffix}@example.com`;
  const teammateEmail = `Sam.${suffix}@Example.com`;
  const adminContext = await browser.newContext();
  const admin = await adminContext.newPage();
  await redeemLink(admin, createWorkspace(`Invite Desk ${suffix}`, adminEmail));

  // Settings opens Account; invites are on Members, in the Invites tab.
  await admin.getByRole('link', { name: 'Settings' }).click();
  await admin.getByRole('navigation', { name: 'Settings sections' }).getByRole('link', { name: 'Members' }).click();
  await admin.getByRole('tab', { name: /^Invites/ }).click();
  await admin.getByRole('textbox', { name: 'Email addresses' }).fill(teammateEmail);
  // An invite gives the Agent role unless the admin picks other roles.
  await expect(admin.getByRole('button', { name: 'Roles Agent' })).toBeVisible();
  // This server sends no mail, so the admin gets a link to hand over.
  await expect(admin.getByText('This server cannot send email, so send each person their link yourself.')).toBeVisible();
  await admin.getByRole('button', { name: 'Make 1 link' }).click();
  const inviteURL = await admin.getByRole('textbox', { name: `Invite link for ${teammateEmail.toLowerCase()}` }).inputValue();
  expect(inviteURL).toMatch(new RegExp(`^${baseURL}/sign-in\\?token=`));
  const invites = admin.getByRole('list', { name: 'Invites' });
  await expect(invites.getByRole('listitem').filter({ hasText: teammateEmail.toLowerCase() })).toContainText('Link made');

  const teammateContext = await browser.newContext();
  const teammate = await teammateContext.newPage();
  // The invite gives roles; asking to sign in as more than they give is refused and keeps the link usable.
  const escalate = await teammate.request.post(`${baseURL}/api/v1/auth/redeem`, {
    data: { token: new URL(inviteURL).searchParams.get('token'), requested_role: 'admin', session_type: 'cookie' },
  });
  expect(escalate.status()).toBe(401);
  // This browser is already signed in to another workspace: the invite's Join still signs in to this one.
  await redeemLink(teammate, createWorkspace(`Other Desk ${suffix}`, `other-${suffix}@example.com`));
  // The invite page names the workspace, who invited and the role before the link is used.
  await teammate.goto(inviteURL);
  await expect(teammate.getByRole('heading', { level: 1, name: `Join Invite Desk ${suffix}` })).toBeVisible();
  await expect(teammate.getByText(`${adminEmail} invited you to the support team.`)).toBeVisible();
  const facts = teammate.getByRole('list', { name: 'Invite' });
  await expect(facts).toContainText(teammateEmail.toLowerCase());
  await expect(facts).toContainText('Agent');
  // The page asks for a name, and Join waits for the first one.
  await teammate.getByRole('button', { name: `Join Invite Desk ${suffix}` }).click();
  await expect(teammate.getByText('Enter your first name.')).toBeVisible();
  await teammate.getByRole('textbox', { name: 'First name' }).fill('Sam');
  await teammate.getByRole('textbox', { name: 'Last name' }).fill('Rivera');
  await teammate.getByRole('button', { name: `Join Invite Desk ${suffix}` }).click();
  await expect(teammate).toHaveURL(`${baseURL}/`);
  await expect(appNavigationWith(teammate, teammateEmail.toLowerCase())).toHaveCount(1);
  const me = await (await teammate.request.get(`${baseURL}/api/v1/auth/me`)).json() as { agent: { id: string; roles: { name: string }[]; email: string }; permissions: string[] };
  expect(me.agent).toMatchObject({ roles: [{ name: 'Agent' }], email: teammateEmail.toLowerCase() });
  expect(me.permissions).not.toContain('team:invite');

  // Agents work conversations but cannot invite, manage the email channel or change the workspace timezone.
  await teammate.getByRole('link', { name: 'Settings' }).click();
  await expect(teammate.getByRole('heading', { name: 'Account', level: 1 })).toBeVisible();
  await expect(teammate.getByRole('textbox', { name: 'Email addresses' })).toHaveCount(0);
  await expect(teammate.getByLabel('Workspace timezone')).toHaveCount(0);
  // The email channel lives under Channels; an agent reads it there and cannot change it.
  await teammate.getByRole('navigation', { name: 'Settings sections' }).getByRole('link', { name: 'Channels' }).click();
  await expect(teammate.getByRole('heading', { name: 'Channels', level: 1 })).toBeVisible();
  await expect(teammate.getByRole('button', { name: 'Add channel' })).toHaveCount(0);
  await teammate.goto(`${baseURL}/settings/channels/type/email`);
  await expect(teammate.getByRole('heading', { name: 'Email', exact: true })).toBeVisible();
  await expect(teammate.getByText('Support address:')).toBeVisible();
  await expect(teammate.getByRole('button', { name: 'Save support address' })).toHaveCount(0);
  for (const [method, path, data] of [
    ['post', '/api/v1/auth/invites', { email: `x-${suffix}@example.com` }],
    ['put', '/api/v1/channels/email', { support_address: `support-${suffix}@example.com` }],
    ['patch', '/api/v1/workspace/timezone', { timezone: 'Europe/Berlin' }],
  ] as const) {
    const response = await teammate.request[method](`${baseURL}${path}`, { headers, data });
    expect(response.status(), `${method} ${path}`).toBe(403);
  }

  // The admin sees the accepted invite and the teammate's device, then revokes the device.
  await admin.reload();
  await admin.getByRole('tab', { name: /^Invites/ }).click();
  await expect(invites.getByRole('listitem').filter({ hasText: teammateEmail.toLowerCase() })).toContainText('Joined');
  // The devices signed in are listed on Account.
  await admin.getByRole('navigation', { name: 'Settings sections' }).getByRole('link', { name: 'Account' }).click();
  const sessions = admin.getByRole('region', { name: 'Sessions' });
  const teammateSession = sessions.getByRole('article').filter({ hasText: teammateEmail.toLowerCase() });
  await expect(teammateSession).toHaveCount(1);
  await teammateSession.getByRole('button', { name: 'Revoke' }).click();
  await expect(teammateSession).toHaveCount(0);

  expect((await teammate.request.get(`${baseURL}/api/v1/auth/me`)).status()).toBe(401);
  // Still on the page, the teammate keeps working: the first refused request signs the app out.
  await teammate.getByRole('link', { name: 'Back to app' }).click();
  await expect(teammate.getByRole('alert')).toContainText('You are signed out');
  await teammate.goto(baseURL);
  await expect(teammate.getByRole('alert')).toContainText('You are signed out');
  await expect(teammate.getByRole('alert')).toContainText('Ask your workspace admin for a new link');
  await expectReadablePage(teammate);

  // The admin's own session is unaffected.
  expect((await admin.request.get(`${baseURL}/api/v1/auth/me`)).status()).toBe(200);

  // The team list shows the teammate; deactivating asks first, ends their access and can be undone.
  await admin.getByRole('navigation', { name: 'Settings sections' }).getByRole('link', { name: 'Members' }).click();
  const team = admin.getByRole('region', { name: 'Team' });
  const teammateRow = team.getByRole('article').filter({ hasText: teammateEmail.toLowerCase() });
  await expect(teammateRow).toContainText('Active');
  await teammateRow.getByRole('button', { name: 'Actions for Sam Rivera' }).click();
  await teammateRow.getByRole('menuitem', { name: 'Deactivate Sam Rivera' }).click();
  await team.getByRole('button', { name: 'Yes, deactivate' }).click();
  await expect(teammateRow).toContainText('Deactivated');
  expect((await admin.request.get(`${baseURL}/api/v1/agents`)).status()).toBe(200);
  await teammateRow.getByRole('button', { name: 'Actions for Sam Rivera' }).click();
  await teammateRow.getByRole('menuitem', { name: 'Reactivate Sam Rivera' }).click();
  await expect(teammateRow).toContainText('Active');
  await expect(teammateRow).not.toContainText('Deactivated');

  // The admin's inbox offers the teammate by first name, in the conversation's Assignee list and in the filter.
  const desk = await adminContext.newPage();
  const contact = await (await admin.request.post(`${baseURL}/api/v1/contacts`, { headers, data: { name: 'Cleo Customer', email: `cleo-${suffix}@example.com` } })).json() as { id: string };
  const opened = await (await admin.request.post(`${baseURL}/api/v1/conversations`, { headers, data: { contact_id: contact.id, subject: 'Who answers this' } })).json() as { id: string };
  await desk.goto(`${baseURL}/conversations/${opened.id}`);
  const assignee = desk.getByRole('combobox', { name: 'Assignee' });
  await expect(assignee.getByRole('option')).toHaveText(['Me', 'Sam', 'Unassigned']);
  await assignee.selectOption({ label: 'Sam' });
  await expect.poll(async () => ((await (await admin.request.get(`${baseURL}/api/v1/conversations/${opened.id}`)).json()) as { assignee_id: string | null }).assignee_id).toBe(me.agent.id);
  await desk.getByRole('search', { name: 'Inbox' }).locator('summary').filter({ hasText: 'Filter' }).click();
  await expect(desk.getByRole('group', { name: 'Assignee' }).getByRole('checkbox', { name: 'Sam', exact: true })).toBeVisible();
  await desk.close();

  // An unused invite can be revoked; its link then signs nobody in. Invites are their own tab.
  await admin.getByRole('tab', { name: /^Invites/ }).click();
  await admin.getByRole('textbox', { name: 'Email addresses' }).fill(`late-${suffix}@example.com`);
  await admin.getByRole('button', { name: 'Make 1 link' }).click();
  const lateURL = await admin.getByRole('textbox', { name: `Invite link for late-${suffix}@example.com` }).inputValue();
  expect(lateURL).not.toBe(inviteURL);
  const late = invites.getByRole('listitem').filter({ hasText: `late-${suffix}@example.com` });
  await late.getByRole('button', { name: `Actions for late-${suffix}@example.com` }).click();
  await late.getByRole('menuitem', { name: 'Revoke' }).click();
  await expect(late).toContainText('Revoked');
  const lateContext = await browser.newContext();
  const latePage = await lateContext.newPage();
  await latePage.goto(lateURL);
  // The page says the invite was cancelled and whom to ask, and offers no Join.
  await expect(latePage.getByRole('heading', { level: 1, name: 'This invite no longer works' })).toBeVisible();
  await expect(latePage.getByText(`This invite to Invite Desk ${suffix} was cancelled. Ask ${adminEmail} if you still need access.`)).toBeVisible();
  await expect(latePage.getByRole('button', { name: /^Join/ })).toHaveCount(0);
  await expect(latePage).toHaveURL(/\/sign-in\?token=/);
  const lateRedeem = await latePage.request.post(`${baseURL}/api/v1/auth/redeem`, { data: { token: new URL(lateURL).searchParams.get('token'), session_type: 'cookie' } });
  expect(lateRedeem.status()).toBe(401);
  await expectReadablePage(latePage);

  await Promise.all([adminContext.close(), teammateContext.close(), lateContext.close()]);
});

// A team of five invited in one paste, on a server that sends mail (docs/user/invites.md).
test('invite five teammates by email: each gets a working link, one joins, one is sent again', { tag: '@onboarding' }, async ({ browser }) => {
  const suffix = uniqueSuffix();
  const cloud = servers.cloud;
  const adminContext = await browser.newContext();
  const admin = await adminContext.newPage();
  await redeemLink(admin, createWorkspace(`Team Desk ${suffix}`, `admin-${suffix}@example.com`, cloud));
  await admin.goto(`${cloud}/settings/members?tab=invites`);
  const emails = [1, 2, 3, 4, 5].map((n) => `mate${n}-${suffix}@example.com`);
  await admin.getByRole('textbox', { name: 'Email addresses' }).fill(emails.join(', '));
  await admin.getByRole('button', { name: 'Send 5 invites' }).click();
  const results = admin.getByRole('region', { name: 'Last invites' });
  await expect(results.getByRole('status')).toContainText(/5 invites (on their way|sent)/);

  // Everyone has a link of their own, and it opens their own invite.
  const links: string[] = [];
  for (const email of emails) {
    const link = /https?:\/\/\S+\/sign-in\?token=[\w-]+/.exec((await waitForMail(email)).text)![0];
    const preview = await admin.request.get(`${cloud}/api/v1/auth/invite-preview?token=${new URL(link).searchParams.get('token')}`);
    expect(await preview.json()).toMatchObject({ email, state: 'pending' });
    links.push(link);
  }
  expect(new Set(links).size).toBe(5);
  const invites = admin.getByRole('list', { name: 'Invites' });
  await expect(invites.getByRole('listitem').filter({ hasText: emails[4] })).toContainText('Sent');

  const mateContext = await browser.newContext();
  const mate = await mateContext.newPage();
  await mate.goto(links[0]!);
  await mate.getByRole('textbox', { name: 'First name' }).fill('Mattea');
  await mate.getByRole('button', { name: `Join Team Desk ${suffix}` }).click();
  await expect(mate).toHaveURL(`${cloud}/`);

  // A second email waits a minute after the first; the clock of this workspace's invite mail is moved back instead.
  psql(`UPDATE invite_emails SET created_at = created_at - interval '2 minutes' WHERE link_id IN (SELECT id FROM pairing_links WHERE lower(email) = '${emails[1]}')`, databaseFor(cloud));
  await admin.reload();
  await expect(invites.getByRole('listitem').filter({ hasText: emails[0] })).toContainText('Joined');
  await admin.getByRole('button', { name: `Actions for ${emails[1]}` }).click();
  await admin.getByRole('menuitem', { name: 'Resend' }).click();
  await expect(admin.getByText(/^On its way again\. The link works until /)).toBeVisible();
  // The second email carries another link, and both open the same invite.
  await expect.poll(async () => {
    const link = /https?:\/\/\S+\/sign-in\?token=[\w-]+/.exec((await waitForMail(emails[1]!)).text)![0];
    return link !== links[1];
  }).toBe(true);
  const first = await admin.request.get(`${cloud}/api/v1/auth/invite-preview?token=${new URL(links[1]!).searchParams.get('token')}`);
  expect(await first.json()).toMatchObject({ email: emails[1], state: 'pending' });

  await Promise.all([adminContext.close(), mateContext.close()]);
});
