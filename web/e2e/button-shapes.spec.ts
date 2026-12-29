import { expect, test } from '@playwright/test';
import type { Page } from '@playwright/test';
import { servers } from './support/cli';
import { redeemLink } from './support/browser';
import { createWorkspaceWithSlug } from './support/workspace';

// docs/internals/design.md (Rules): a button with a face is a key: one edge on a solid base, that rises under the
// mouse and sinks when pressed. A button without a face (Dismiss, Spam, an icon) has no base and does not move.
// One area has at most one filled button. Run on the main pages, light and dark, wide and on a phone.
const pages = ['/', '/knowledge', '/knowledge/media', '/knowledge/templates', '/knowledge/settings', '/results', '/mentions', '/review',
  '/settings/account', '/settings/general', '/settings/members', '/settings/roles', '/settings/rules', '/settings/fields', '/settings/tags', '/settings/targets',
  '/settings/saved-replies', '/settings/webhooks', '/settings/data', '/settings/help-chat', '/settings/ai', '/settings/channels/type/email'];

interface Scan { keys: number; problems: string[] }

function scan(page: Page): Promise<Scan> {
  return page.evaluate(() => {
    const problems = new Set<string>();
    let keys = 0;
    const clear = (colour: string) => colour === 'transparent' || /, 0\)$/.test(colour);
    const filled = new Map<Element, string[]>();
    for (const element of Array.from(document.querySelectorAll<HTMLElement>('button, a.button, a.primary-action, a.button-link'))) {
      const box = element.getBoundingClientRect();
      const style = getComputedStyle(element);
      if (box.width < 2 || box.height < 2 || style.visibility === 'hidden') continue;
      const name = `${element.getAttribute('aria-label') || element.textContent?.trim().slice(0, 30) || '?'} (.${element.className || element.parentElement?.className || ''})`;
      // Each shadow as "x y blur spread", without its colour; an inset one is a mark inside the face, not an edge.
      const shadows = style.boxShadow === 'none' ? [] : style.boxShadow.split(/,(?![^(]*\))/).filter((one) => !one.includes('inset'))
        .map((one) => one.replace(/(rgba?|color|oklch)\([^)]*\)/, '').trim());
      const face = !clear(style.borderTopColor) && parseFloat(style.borderTopWidth) > 0 && !clear(style.backgroundColor);
      const base = shadows.some((one) => /^0px [123]px 0px 0px$/.test(one));
      if (base) keys += 1;
      if (!element.matches('.link-button, .link-action, .danger-action, .primary-action') && base && style.color !== getComputedStyle(document.body).color) {
        problems.add(`${name}: coloured words on a plain key`);
      }
      if (shadows.some((one) => /^0px 0px 0px [1-9]/.test(one)) && parseFloat(style.borderTopWidth) > 0 && !clear(style.borderTopColor)) problems.add(`${name}: a second edge (${style.boxShadow})`);
      if (base && !face) problems.add(`${name}: a base without a face`);
      if (element.matches('.primary-action') && !(element as HTMLButtonElement).disabled) {
        const area = element.closest('dialog, [role="dialog"], form, li, article, section, header, aside, main') ?? document.body;
        filled.set(area, [...filled.get(area) ?? [], name]);
      }
    }
    for (const names of filled.values()) if (names.length > 1) problems.add(`filled buttons in one area: ${names.join(' + ')}`);
    return { keys, problems: [...problems] };
  });
}

for (const viewport of [{ width: 1440, height: 900 }, { width: 390, height: 844 }]) {
  test(`a button is a key or plain words, on every main page (${viewport.width}px)`, async ({ page }) => {
    test.setTimeout(120_000);
    const suffix = `${Date.now()}-${process.pid}-${viewport.width}`;
    await page.setViewportSize(viewport);
    await redeemLink(page, createWorkspaceWithSlug(`e2e-buttons-${suffix}`, `owner-${suffix}@example.com`).url);
    const headers = { Origin: servers.main };
    const contact = await page.request.post(`${servers.main}/api/v1/contacts`, { headers, data: { name: 'Button Customer', email: `customer-${suffix}@example.com` } });
    const { id: contactId } = await contact.json() as { id: string };
    const conversation = await page.request.post(`${servers.main}/api/v1/conversations`, { headers, data: { contact_id: contactId, subject: `Buttons ${suffix}` } });
    expect(conversation.status()).toBe(201);
    const { id } = await conversation.json() as { id: string };

    let keys = 0;
    const problems: string[] = [];
    for (const path of [`/conversations/${id}`, ...pages]) {
      await page.goto(`${servers.main}${path}`, { waitUntil: 'networkidle' });
      const found = await scan(page);
      keys += found.keys;
      problems.push(...found.problems.map((problem) => `${path}: ${problem}`));
      if (process.env.BUTTON_SHOTS) await page.screenshot({ path: `${process.env.BUTTON_SHOTS}/${viewport.width}${path.replaceAll('/', '_').replace(id, 'one')}.png` });
    }
    expect(problems).toEqual([]);
    expect(keys).toBeGreaterThan(20);

    if (viewport.width < 1000) return;
    // The press: up a pixel under the mouse, down when held; plain words stay where they are.
    await page.goto(`${servers.main}/conversations/${id}`);
    const resolve = page.getByRole('button', { name: 'Resolve', exact: true });
    await expect(resolve).toHaveCSS('translate', 'none');
    await resolve.hover();
    await expect(resolve).toHaveCSS('translate', '0px -1px');
    await page.mouse.down();
    await expect(resolve).toHaveCSS('translate', '0px 1px');
    await page.mouse.move(0, 0);
    await page.mouse.up();
    const spam = page.getByRole('button', { name: /^Spam/ });
    await spam.hover();
    await expect(spam).toHaveCSS('translate', 'none');
    await expect(spam).toHaveCSS('box-shadow', 'none');
  });
}
