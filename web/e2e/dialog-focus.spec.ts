import { expect, test } from '@playwright/test';
import type { Locator, Page } from '@playwright/test';
import { servers, uniqueSuffix } from './support/cli';
import { redeemLink } from './support/browser';
import { createWorkspaceWithSlug } from './support/workspace';

// A dialog holds the focus from the moment it opens: Escape closes it at once, whether a key or the mouse opened it,
// and the focus goes back to the button that opened it.
const baseURL = servers.main;

async function newDesk(page: Page) {
  const suffix = uniqueSuffix();
  await redeemLink(page, createWorkspaceWithSlug(`Dialog Desk ${suffix}`, `alice-${suffix}@example.com`).url);
  // With a channel already there, Add channel opens a dialog.
  const made = await page.request.post(`${baseURL}/api/v1/channels`, { headers: { Origin: baseURL }, data: { type: 'web_form', name: 'Website form', config: { allowed_origins: ['https://example.com'] } } });
  expect(made.status()).toBe(201);
}

const outline = (part: Locator) => part.evaluate((element) => getComputedStyle(element).outlineStyle);

// Every row is a dialog of another kind: one where nothing asks for the focus, one whose field asks for it, and a
// question (alertdialog) that starts on Cancel.
const dialogs = [
  { path: '/settings/channels', opener: (page: Page) => page.getByRole('button', { name: 'Add channel' }), role: 'dialog', name: 'Add channel', starts: (dialog: Locator) => dialog },
  { path: '/settings/members?tab=groups', opener: (page: Page) => page.getByRole('button', { name: 'New group' }), role: 'dialog', name: 'New group', starts: (dialog: Locator) => dialog.getByLabel('Name', { exact: true }) },
  { path: '/settings/channels', opener: (page: Page) => page.getByRole('switch', { name: 'Website form' }), role: 'alertdialog', name: /Website form/, starts: (dialog: Locator) => dialog.getByRole('button', { name: 'Cancel' }) },
] as const;

test('a dialog opened with a key or with the mouse has the focus inside it, Escape closes it at once, and the focus returns to its button', async ({ page }) => {
  await newDesk(page);
  for (const { path, opener, role, name, starts } of dialogs) {
    for (const how of ['key', 'mouse'] as const) {
      await page.goto(`${baseURL}${path}`);
      const button = opener(page);
      await expect(button).toBeVisible();
      if (how === 'key') { await button.focus(); await page.keyboard.press('Space'); }
      else await button.click();
      const dialog = page.getByRole(role, { name });
      await expect(dialog).toBeVisible();
      await expect(starts(dialog), `${path}: opened with the ${how}`).toBeFocused();
      expect(await outline(dialog), `${path}: no ring around the dialog itself`).toBe('none');
      await page.keyboard.press('Escape');
      await expect(dialog, `${path}: opened with the ${how}`).toHaveCount(0);
      await expect(button, `${path}: opened with the ${how}`).toBeFocused();
    }
  }
});

test('Tab and Shift+Tab right after Add channel opens stay in the dialog', async ({ page }) => {
  await newDesk(page);
  await page.goto(`${baseURL}/settings/channels`);
  const dialog = page.getByRole('dialog', { name: 'Add channel' });
  for (const [key, first] of [['Tab', 'Close'], ['Shift+Tab', 'Cancel']] as const) {
    await page.getByRole('button', { name: 'Add channel' }).click();
    await expect(dialog).toBeVisible();
    await page.keyboard.press(key);
    await expect(dialog.getByRole('button', { name: first })).toBeFocused();
    await page.keyboard.press('Escape');
    await expect(dialog).toHaveCount(0);
  }
});

test.describe('on a 390 px phone', () => {
  test.use({ viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true });
  test('Add channel takes the focus itself, so no field has it and the keyboard stays down', async ({ page }) => {
    await newDesk(page);
    await page.goto(`${baseURL}/settings/channels`);
    await page.getByRole('button', { name: 'Add channel' }).tap();
    const dialog = page.getByRole('dialog', { name: 'Add channel' });
    await expect(dialog).toBeFocused();
    expect(await outline(dialog), 'no ring around the dialog itself').toBe('none');
  });
});
