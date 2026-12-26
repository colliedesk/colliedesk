import { expect, test } from '@playwright/test';
import type { Locator, Page } from '@playwright/test';
import { servers, uniqueSuffix } from './support/cli';
import { IdentityProvider } from './support/identity-provider';
import { paid } from './support/polar';
import { signUp } from './support/signup';

// Every dialog closes with the same X: a 16 px icon in a box as large as any control, and pointing at it fills that
// box quietly, with no border that makes it look like another button.
const baseURL = servers.cloud;
const provider = new IdentityProvider();

async function expectCloseButton(page: Page, dialog: Locator, size: number, label: string) {
  await expect(dialog).toBeVisible();
  const close = dialog.locator('header button.icon-button');
  await page.mouse.move(0, 0);
  const looks = () => close.evaluate((button) => {
    const style = getComputedStyle(button);
    const box = button.getBoundingClientRect();
    const icon = button.querySelector('svg')?.getBoundingClientRect();
    const probe = document.body.appendChild(document.createElement('i'));
    probe.style.background = 'var(--surface-2)';
    const quiet = getComputedStyle(probe).backgroundColor;
    probe.remove();
    return { box: [Math.round(box.width), Math.round(box.height)], icon: icon && [icon.width, icon.height], border: style.borderTopColor, filled: style.backgroundColor === quiet, background: style.backgroundColor };
  });
  const nothing = 'rgba(0, 0, 0, 0)';
  await expect.poll(looks, `${label}: at rest`).toEqual({ box: [size, size], icon: [16, 16], border: nothing, filled: false, background: nothing });
  await close.hover();
  await expect.poll(looks, `${label}: pointed at`).toMatchObject({ box: [size, size], border: nothing, filled: true });
}

for (const { pointer, size, width } of [{ pointer: 'a mouse', size: 28, width: 1280 }, { pointer: 'a fingertip', size: 44, width: 390 }]) {
  test.describe(`with ${pointer} at ${width}px`, () => {
    test.use({ viewport: { width, height: 844 }, hasTouch: size === 44 });
    test('the close button of a dialog is an X in a full-size target, filled without a border when pointed at', async ({ page }) => {
      const suffix = uniqueSuffix();
      const signed = await signUp(page, provider, `close-${suffix}@example.com`, `Close Desk ${suffix}`);
      expect(signed.status()).toBe(201);
      await paid(page, (await signed.json() as { workspace: { id: string } }).workspace.id);
      // With a channel already there, Add channel opens a dialog.
      expect((await page.request.post(`${baseURL}/api/v1/channels`, { headers: { Origin: baseURL }, data: { type: 'web_form', name: 'Website form', config: { allowed_origins: ['https://example.com'] } } })).status()).toBe(201);
      for (const theme of ['light', 'dark']) {
        await page.goto(`${baseURL}/settings/channels`);
        // As Preferences keeps it in this browser.
        await page.evaluate((chosen) => localStorage.setItem('colliedesk.theme', chosen), theme);
        await page.reload();
        await expect(page.locator('html')).toHaveAttribute('data-theme', theme);
        await page.getByRole('button', { name: 'Add channel' }).click();
        await expectCloseButton(page, page.getByRole('dialog', { name: 'Add channel' }), size, `${theme}: Add channel`);
        await page.goto(`${baseURL}/settings/members?tab=groups`);
        await page.getByRole('button', { name: 'New group' }).click();
        await expectCloseButton(page, page.getByRole('dialog', { name: 'New group' }), size, `${theme}: New group`);
        await page.goto(`${baseURL}/settings/billing?checkout=success`);
        await expectCloseButton(page, page.getByRole('dialog', { name: /Founding/ }), size, `${theme}: the welcome after paying`);
      }
    });
  });
}
