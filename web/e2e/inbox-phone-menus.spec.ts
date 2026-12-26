import { expect, test } from '@playwright/test';
import type { Locator, Page } from '@playwright/test';
import { servers } from './support/cli';
import { redeemLink } from './support/browser';
import { createWorkspaceWithSlug } from './support/workspace';

// On a phone the list is as tall as its rows, so with few or no conversations the menus of its header are taller than
// the list: they must reach past it, never end at its edge (#422).
test.use({ viewport: { width: 390, height: 844 } });

async function newInbox(page: Page, conversations: number): Promise<void> {
  const suffix = `${Date.now()}-${process.pid}-${conversations}`;
  await redeemLink(page, createWorkspaceWithSlug(`Phone Menus ${suffix}`, `phone-menus-${suffix}@example.com`).url);
  const headers = { Origin: servers.main };
  for (let index = 0; index < conversations; index++) {
    const contact = await page.request.post(`${servers.main}/api/v1/contacts`, { headers, data: { name: `Customer ${index}`, email: `phone-${index}-${suffix}@example.com` } });
    const { id } = await contact.json() as { id: string };
    expect((await page.request.post(`${servers.main}/api/v1/conversations`, { headers, data: { contact_id: id, subject: `Question ${index}` } })).status()).toBe(201);
  }
  await page.goto(`${servers.main}/`);
  if (conversations > 0) await expect(page.locator('.conversation-scroll > .conversation-item')).toHaveCount(conversations);
  else await expect(page.getByRole('region', { name: 'Get started' })).toBeVisible();
}

// What a person can put a finger on now: a box a parent cuts, or something else covers, is not hit. Nothing is scrolled
// for them here, as Playwright's own click would (it also scrolls a parent that hides its overflow, which nobody can).
const reachable = (target: Locator) => target.evaluate((element) => {
  const box = element.getBoundingClientRect();
  const hit = document.elementFromPoint(box.left + box.width / 2, box.top + box.height / 2);
  return hit !== null && element.contains(hit);
});

async function expectMenuReachesItsEnd(page: Page, menu: Locator, last: Locator): Promise<void> {
  await expect(menu).toBeVisible();
  const foot = await menu.evaluate((element) => {
    const box = element.getBoundingClientRect();
    const hit = document.elementFromPoint(box.left + box.width / 2, box.bottom - 4);
    return { shown: hit !== null && element.contains(hit), bottom: box.bottom, screen: window.innerHeight };
  });
  expect(foot.bottom, 'the menu ends on the screen').toBeLessThanOrEqual(foot.screen);
  expect(foot.shown, 'the menu is not cut above its own end').toBe(true);
  const box = (await menu.boundingBox())!;
  await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
  await page.mouse.wheel(0, 3000);
  await expect.poll(() => reachable(last), { message: 'the last choice can be reached' }).toBe(true);
}

async function useEveryMenu(page: Page, conversations: number): Promise<void> {
  await newInbox(page, conversations);
  const header = page.getByRole('search', { name: 'Inbox' });

  await header.locator('summary').filter({ hasText: 'Filter' }).click();
  const filter = header.getByRole('group', { name: 'Filter', exact: true });
  const channel = filter.getByRole('group', { name: 'Channel', exact: true });
  await expectMenuReachesItsEnd(page, filter, channel.getByRole('checkbox').last());
  await channel.getByText('Imported', { exact: true }).click();
  await expect(page).toHaveURL(/channel=imported/);
  await page.keyboard.press('Escape');

  await header.locator('summary').filter({ hasText: 'Views' }).click();
  const views = header.getByRole('group', { name: 'Views' });
  await views.getByLabel('View name').fill('Imported mail');
  await expectMenuReachesItsEnd(page, views, views.locator('summary').filter({ hasText: 'Recently deleted' }));
  await views.getByRole('button', { name: 'Save view' }).click();
  await expect(views.getByRole('button', { name: 'Imported mail', exact: true })).toBeVisible();
  await header.locator('summary').filter({ hasText: 'Views' }).click();
  await expect(views).toBeHidden();

  await header.getByRole('button', { name: /^Status: / }).click();
  const status = page.locator('.status-menu');
  await expectMenuReachesItsEnd(page, status, status.getByRole('menuitemradio').last());

  // The menus reach past the list, never past the screen's side.
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
}

test('with no conversations on a phone, every choice of Filter, Views and Status can be reached, and a view saved', { tag: '@journey' }, async ({ page }) => {
  await useEveryMenu(page, 0);
});

test('with one conversation on a phone, every choice of Filter, Views and Status can be reached, and a view saved', { tag: '@journey' }, async ({ page }) => {
  await useEveryMenu(page, 1);
});
