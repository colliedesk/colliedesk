import { expect, test } from '@playwright/test';
import type { Page } from '@playwright/test';
import { servers } from './support/cli';
import { redeemLink } from './support/browser';
import { createWorkspaceWithSlug } from './support/workspace';

// Settings → Members: a row's actions are in its "⋯" menu, moved with the keyboard, and a pending invite can get a new
// link. On a phone the invite form and the email checklist fit the screen.
const baseURL = servers.main;

async function newDesk(page: Page, label: string, viewport = { width: 1440, height: 900 }): Promise<{ email: string }> {
  const suffix = `${Date.now()}-${process.pid}`;
  const email = `owner-${suffix}@example.com`;
  await redeemLink(page, createWorkspaceWithSlug(`${label} ${suffix}`, email).url);
  await page.setViewportSize(viewport);
  return { email };
}

test('a member row opens its menu with Enter or Space, arrows move, Esc closes it, returns the focus and stays on Settings', async ({ page }) => {
  const { email } = await newDesk(page, 'E2E members menu');
  await page.goto(`${baseURL}/settings/members`);
  const trigger = page.getByRole('button', { name: `Actions for ${email}` });
  await expect(trigger).toBeVisible();
  // No inline Change roles, Rename or Deactivate button is left on the row.
  await expect(page.getByRole('button', { name: /^(Change roles|Rename|Deactivate)/ })).toHaveCount(0);

  await trigger.focus();
  await page.keyboard.press('Enter');
  const menu = page.getByRole('menu', { name: `Actions for ${email}` });
  await expect(menu).toBeVisible();
  const items = menu.getByRole('menuitem');
  await expect(items).toHaveText(['Change roles', 'Rename']);
  await expect(items.first()).toBeFocused();
  await page.keyboard.press('ArrowDown');
  await expect(items.nth(1)).toBeFocused();
  await page.keyboard.press('ArrowDown');
  await expect(items.first()).toBeFocused();
  await page.keyboard.press('ArrowUp');
  await expect(items.nth(1)).toBeFocused();

  // Esc closes the menu only: the page stays Settings and the focus is back on the button.
  await page.keyboard.press('Escape');
  await expect(menu).toBeHidden();
  await expect(trigger).toBeFocused();
  await expect(page).toHaveURL(`${baseURL}/settings/members`);

  // Space opens it again; Enter on an action runs it and the form it opens takes the focus.
  await page.keyboard.press('Space');
  await expect(menu).toBeVisible();
  await page.keyboard.press('ArrowDown');
  await page.keyboard.press('Enter');
  const name = page.getByRole('textbox', { name: `First name of ${email}` });
  await expect(name).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(name).toBeHidden();
  await expect(trigger).toBeFocused();
  await expect(page).toHaveURL(`${baseURL}/settings/members`);
});

test('an admin corrects a first name in Rename: the display name follows, and Enter saves both', async ({ page }) => {
  const { email } = await newDesk(page, 'E2E members names');
  await page.goto(`${baseURL}/settings/members`);
  const rename = async (shown: string) => {
    await page.getByRole('button', { name: `Actions for ${shown}` }).click();
    await page.getByRole('menuitem', { name: `Rename ${shown}` }).click();
  };
  await rename(email);
  await page.getByRole('textbox', { name: `First name of ${email}` }).fill('Sma');
  await page.getByRole('textbox', { name: `Last name of ${email}` }).fill('Okafor');
  await page.keyboard.press('Enter');
  await rename('Sma Okafor');
  await page.getByRole('textbox', { name: 'First name of Sma Okafor' }).fill('Sam');
  await expect(page.getByRole('textbox', { name: 'Display name of Sma Okafor' })).toHaveValue('Sam Okafor');
  await page.keyboard.press('Enter');
  await expect(page.getByRole('button', { name: 'Actions for Sam Okafor' })).toBeVisible();
  const team = (await (await page.request.get(`${baseURL}/api/v1/agents`)).json()) as { items: { first_name: string; last_name: string; display_name: string }[] };
  expect(team.items).toEqual([expect.objectContaining({ first_name: 'Sam', last_name: 'Okafor', display_name: 'Sam Okafor' })]);
});

// The token of an invite link, and what the invite page would say of it.
const state = async (page: Page, url: string) => ((await (await page.request.get(`${baseURL}/api/v1/auth/invite-preview?token=${new URL(url).searchParams.get('token')}`)).json()) as { state?: string }).state;

test('a pending invite gets a new link: it is the same invite, the earlier link works until Revoke stops both', async ({ page }) => {
  await newDesk(page, 'E2E new invite link');
  const headers = { Origin: baseURL };
  const first = await (await page.request.post(`${baseURL}/api/v1/auth/invites`, { headers: { ...headers, 'Idempotency-Key': `first-${Date.now()}` }, data: { email: 'kim@example.com' } })).json() as { invite: { id: string }; url: string };
  await page.goto(`${baseURL}/settings/members?tab=invites`);
  const row = page.getByRole('list', { name: 'Invites' }).getByRole('listitem').filter({ hasText: 'kim@example.com' });
  await row.getByRole('button', { name: 'Actions for kim@example.com' }).click();
  await expect(page.getByRole('menuitem')).toHaveText(['Copy new link', 'Revoke']);
  await page.getByRole('menuitem', { name: 'Copy new link' }).click();
  const linkField = page.getByRole('textbox', { name: 'Invite link for kim@example.com' });
  const link = await linkField.inputValue();
  expect(link).not.toBe(first.url);
  // The new link takes the focus and the page says what it means; Esc from there does not leave Settings.
  await expect(linkField).toBeFocused();
  await expect(page.getByText('Earlier links also work until one is used. Revoke stops them all.')).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(page).toHaveURL(`${baseURL}/settings/members?tab=invites`);

  expect(await state(page, first.url)).toBe('pending');
  expect(await state(page, link)).toBe('pending');
  const listed = await (await page.request.get(`${baseURL}/api/v1/auth/invites`)).json() as { items: { id: string; email: string }[] };
  expect(listed.items.filter((invite) => invite.email === 'kim@example.com').map((invite) => invite.id)).toEqual([first.invite.id]);

  await row.getByRole('button', { name: 'Actions for kim@example.com' }).click();
  await page.getByRole('menuitem', { name: 'Revoke' }).click();
  await expect(row).toContainText('Revoked');
  await expect.poll(() => state(page, first.url)).toBe('revoked');
  expect(await state(page, link)).toBe('revoked');
});

test('on a phone the invite form fits one screen with its button at the foot and every control a touch target', async ({ page }) => {
  await newDesk(page, 'E2E phone invite', { width: 390, height: 844 });
  await page.goto(`${baseURL}/settings/members?tab=invites`);
  const email = page.getByRole('textbox', { name: 'Email addresses' });
  const roles = page.getByRole('button', { name: /^Roles/ });
  const create = page.getByRole('button', { name: /^Make (links|1 link)$/ });
  await expect(email).toBeVisible();
  for (const control of [email, roles, create]) {
    const box = (await control.boundingBox())!;
    expect(box.x, 'inside the screen').toBeGreaterThanOrEqual(0);
    expect(box.x + box.width, 'inside the screen').toBeLessThanOrEqual(390);
    expect(box.y + box.height, 'on the first screen, without scrolling').toBeLessThanOrEqual(844);
    expect(box.height, 'a touch target').toBeGreaterThanOrEqual(44);
  }
  const mail = (await email.boundingBox())!;
  const send = (await create.boundingBox())!;
  expect(send.y, 'the button is below the email field').toBeGreaterThan(mail.y);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), 'no sideways scroll').toBe(true);
  await email.fill('phone-invite@example.com');
  await create.click();
  await expect(page.getByRole('textbox', { name: 'Invite link for phone-invite@example.com' })).toBeVisible();
  await expect(page.getByRole('list', { name: 'Invites' }).getByRole('listitem').filter({ hasText: 'phone-invite@example.com' })).toBeVisible();
});

test('on a phone the email checklist is one column and every step is inside the screen', async ({ page }) => {
  await newDesk(page, 'E2E phone email checklist', { width: 390, height: 844 });
  await page.goto(`${baseURL}/settings/channels/type/email`);
  await page.getByRole('textbox', { name: 'Support address' }).fill(`support-${Date.now()}@example.com`);
  await page.getByRole('button', { name: 'Save support address' }).click();
  await expect(page.getByRole('textbox', { name: 'TXT record name' }).or(page.getByRole('button', { name: 'Create inbound secret' }))).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), 'no sideways scroll').toBe(true);
  const steps = page.locator('[role="group"], section').filter({ has: page.getByRole('heading') });
  const boxes = await Promise.all((await steps.all()).map((step) => step.boundingBox()));
  for (const box of boxes) {
    if (!box || box.width === 0) continue;
    expect(box.x, 'inside the screen').toBeGreaterThanOrEqual(0);
    expect(box.x + box.width, 'inside the screen').toBeLessThanOrEqual(390);
  }
  const headings = await page.getByRole('heading', { level: 2 }).all();
  const lefts = await Promise.all(headings.map(async (heading) => Math.round((await heading.boundingBox())?.x ?? 0)));
  expect(new Set(lefts).size, 'the steps share one column').toBe(1);
});

test('a person who may invite but not revoke gets a new link for the same invite', async ({ page, browser }) => {
  await newDesk(page, 'E2E new link no revoke');
  const headers = { Origin: baseURL };
  const suffix = Date.now();
  expect((await page.request.post(`${baseURL}/api/v1/roles`, { headers: { ...headers, 'Idempotency-Key': `inviter-${suffix}` }, data: { name: 'Inviter', permissions: ['team:read', 'team:invite', 'profile:update'] } })).status()).toBe(201);
  const joined = await (await page.request.post(`${baseURL}/api/v1/auth/invites`, { headers: { ...headers, 'Idempotency-Key': `who-${suffix}` }, data: { email: `inviter-${suffix}@example.com`, roles: ['Inviter'] } })).json() as { url: string };
  const context = await browser.newContext();
  const inviter = await context.newPage();
  // A role that reads no conversation lands on Settings, not the inbox: join by hand.
  await inviter.goto(joined.url);
  await inviter.getByRole('textbox', { name: 'First name' }).fill('Ivo');
  await inviter.getByRole('button', { name: /^Join / }).click();
  await inviter.waitForLoadState('networkidle');
  await inviter.setViewportSize({ width: 1440, height: 900 });
  const made = await inviter.request.post(`${baseURL}/api/v1/auth/invites`, { headers: { ...headers, 'Idempotency-Key': `kim-${suffix}` }, data: { email: 'kim@example.com', roles: ['Inviter'] } });
  expect(made.status(), await made.text()).toBe(201);
  await inviter.goto(`${baseURL}/settings/members?tab=invites`);
  await inviter.getByRole('button', { name: 'Actions for kim@example.com' }).click();
  await expect(inviter.getByRole('menuitem')).toHaveText(['Copy new link']);
  await inviter.getByRole('menuitem', { name: 'Copy new link' }).click();
  await expect(inviter.getByRole('textbox', { name: 'Invite link for kim@example.com' })).toBeVisible();
  const listed = await (await inviter.request.get(`${baseURL}/api/v1/auth/invites`)).json() as { items: { email: string; revoked_at: string | null }[] };
  expect(listed.items.filter((invite) => invite.email === 'kim@example.com' && invite.revoked_at === null)).toHaveLength(1);
  await context.close();
});
