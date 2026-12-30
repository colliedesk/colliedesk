import AxeBuilder from '@axe-core/playwright';
import { expect, test } from '@playwright/test';
import { sayNotNow } from './support/browser';
import type { Page } from '@playwright/test';
import { servers } from './support/cli';
import { createWorkspaceWithSlug } from './support/workspace';

// Labels of 40 characters, one of them CJK: the header must still wrap inside a phone's width.
const headerLinks = [
  { label: 'Pricing and plans for every size of team', url: 'https://acme.example/pricing' },
  { label: 'Status of every service, updated hourly.', url: 'https://status.acme.example/' },
  { label: '製品ドキュメントとリリースノートとロードマップと開発者向けの資料と移行ガイドとサポートの窓口と相談', url: 'https://acme.example/ja' },
  { label: 'Developer documentation and API referenc', url: 'https://developer.acme.example/' },
  { label: 'Community forum: ask the other customers', url: 'https://community.acme.example/' },
].map((link) => ({ ...link, label: [...link.label].slice(0, 40).join('') }));
const footerLinks = Array.from({ length: 10 }, (_, index) => ({ label: `Footer page ${index + 1}`, url: `https://acme.example/page-${index + 1}` }));
const social = {
  x: 'https://x.com/acme', linkedin: 'https://www.linkedin.com/company/acme', facebook: 'https://facebook.com/acme',
  youtube: 'https://youtube.com/@acme', github: 'https://github.com/acme', instagram: 'https://instagram.com/acme',
};

// helpCenter signs in to a new workspace and publishes its help center, in English and French, with one
// article; it returns the help center's address and the headers the API wants.
async function helpCenter(page: Page) {
  const suffix = `${Date.now()}-${process.pid}`;
  const { url, slug } = createWorkspaceWithSlug(`e2e-site-links ${suffix}`, `admin-${suffix}@example.com`);
  await page.goto(url);
  await page.getByRole('button', { name: 'Continue to Colliedesk' }).click();
  await expect(page).toHaveURL(`${servers.main}/`);
  await sayNotNow(page);
  const headers = { Origin: servers.main };
  expect((await page.request.put(`${servers.main}/api/v1/help-center`, { headers, data: { enabled: true, title: 'Acme help', locale: 'en' } })).status()).toBe(200);
  expect((await page.request.put(`${servers.main}/api/v1/help-center/languages`, { headers, data: { languages: [{ locale: 'fr', visible: true }] } })).status()).toBe(200);
  const created = await page.request.post(`${servers.main}/api/v1/kb/collections`, { headers, data: { name: 'Guides' } });
  const { id: collection } = await created.json() as { id: string };
  expect((await page.request.post(`${servers.main}/api/v1/kb/articles`, { headers, data: {
    collection_id: collection, title: 'Reset your password', status: 'published', body_md: 'Open **Settings**.' } })).status()).toBe(201);
  return { slug, base: `${servers.main}/help/${slug}`, headers };
}

test('help center links: an admin adds a header link and a social account in Brand, and every page shows them', async ({ page, browser }) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  const { base } = await helpCenter(page);
  await page.goto(`${servers.main}/knowledge/settings`);
  const header = page.getByRole('group', { name: 'Header links' });
  await expect(header.getByText('None')).toBeVisible();
  await header.getByRole('button', { name: 'Add header link' }).click();
  const row = header.getByRole('group', { name: 'Link 1' });
  await expect(row.getByRole('textbox', { name: 'Label' })).toBeFocused();
  await page.keyboard.type('Pricing');
  await row.getByRole('textbox', { name: 'Address' }).fill('https://acme.example/pricing');
  await page.getByRole('textbox', { name: 'GitHub' }).fill('https://github.com/acme');
  // The preview shows the link before anything is saved.
  await expect(page.frameLocator('iframe').getByRole('link', { name: 'Pricing' })).toBeVisible();
  await page.getByRole('button', { name: 'Save brand' }).click();
  await expect(page.getByText('Saved. Live on the next page load.')).toBeVisible();

  const reader = await (await browser.newContext({ javaScriptEnabled: false })).newPage();
  for (const path of ['', '/c/', '/c/guides', '/a/1-reset-your-password', '/search?q=password']) {
    await reader.goto(`${base}${path}`);
    await expect(reader.getByRole('navigation', { name: 'Help center' }).getByRole('link', { name: 'Pricing' }), path || '/').toHaveAttribute('href', 'https://acme.example/pricing');
    await expect(reader.getByRole('contentinfo').getByRole('link', { name: 'GitHub' }), path || '/').toHaveAttribute('href', 'https://github.com/acme');
  }
  await reader.context().close();
});

test('help center links: the Brand form with full lists fits every width, and on a touch screen each row button is 44 px', async ({ page, browser }) => {
  const { headers } = await helpCenter(page);
  const saved = await (await page.request.get(`${servers.main}/api/v1/help-center/theme`, { headers })).json() as Record<string, unknown>;
  expect((await page.request.put(`${servers.main}/api/v1/help-center/theme`, { headers, data: {
    logo_media_id: null, favicon_media_id: null, logo_alt: saved.logo_alt, linkback_url: null, contact_url: null, contact_phone: null,
    colors: saved.colors, body_font: null, heading_font: null, custom_css: null, header_links: headerLinks, footer_links: footerLinks, social_links: social,
  } })).status()).toBe(200);
  const overflow = (at: Page) => at.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
  for (const width of [1280, 1024, 768, 390]) {
    await page.setViewportSize({ width, height: 900 });
    await page.goto(`${servers.main}/knowledge/settings`);
    await expect(page.getByRole('group', { name: 'Header links' }).getByText('5 of 5')).toBeVisible();
    expect(await overflow(page), `${width}`).toBeLessThanOrEqual(0);
    await page.getByRole('group', { name: 'Header links' }).screenshot({ path: test.info().outputPath(`brand-links-${width}.png`) });
  }
  const phone = await browser.newContext({ viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true, storageState: await page.context().storageState() });
  const touch = await phone.newPage();
  await touch.goto(`${servers.main}/knowledge/settings`);
  const row = touch.getByRole('group', { name: 'Footer links' }).getByRole('group', { name: 'Link 2' });
  for (const name of ['Move link 2 up', 'Move link 2 down', 'Remove link 2']) {
    const box = await row.getByRole('button', { name }).boundingBox();
    expect(Math.min(box!.width, box!.height), name).toBeGreaterThanOrEqual(44);
  }
  expect(await overflow(touch)).toBeLessThanOrEqual(0);
  await touch.screenshot({ path: test.info().outputPath('brand-links-390-touch.png'), fullPage: true });
  await phone.close();
});

test.describe('the most links at every width', () => {
  // axe is a script the test injects; the help center's own CSP (script-src 'none') would refuse it.
  test.use({ bypassCSP: true });

  test('help center links: 5 long header links, a website, 2 languages, 10 footer links and 6 social accounts fit a phone and a tablet with no sideways scroll', async ({ page }) => {
    // 16 page loads, each with an axe scan: about 21 s on a CI runner, so the default 30 s left no margin.
    test.setTimeout(90_000);
    const { base, headers } = await helpCenter(page);
    const saved = await (await page.request.get(`${servers.main}/api/v1/help-center/theme`, { headers })).json() as Record<string, unknown>;
    const put = await page.request.put(`${servers.main}/api/v1/help-center/theme`, { headers, data: {
      logo_media_id: saved.logo_media_id, favicon_media_id: saved.favicon_media_id, logo_alt: saved.logo_alt,
      linkback_url: 'https://www.acme-international-customers.example/', contact_url: 'mailto:help@acme.example', contact_phone: '+1 (555) 010-2030',
      colors: { primary: '#0b5cad', header: '#0b5cad', header_text: '#ffffff', background: '#ffffff', text: '#1f2328', link: '#0b5cad', footer: '#f6f8fa' },
      body_font: null, heading_font: null, custom_css: null,
      header_links: headerLinks, footer_links: footerLinks, social_links: social,
    } });
    expect(put.status(), await put.text()).toBe(200);

    for (const width of [1280, 1024, 768, 390]) {
      await page.setViewportSize({ width, height: 900 });
      for (const colorScheme of ['light', 'dark'] as const) {
        await page.emulateMedia({ colorScheme });
        for (const path of ['', '/a/1-reset-your-password']) {
          const label = `${width} ${colorScheme} ${path || '/'}`;
          await page.goto(`${base}${path}`);
          const nav = page.getByRole('navigation', { name: 'Help center' });
          for (const link of headerLinks) await expect(nav.getByRole('link', { name: link.label, exact: true }), label).toBeVisible();
          const footer = page.getByRole('contentinfo');
          for (const link of footerLinks) await expect(footer.getByRole('link', { name: link.label, exact: true }), label).toBeVisible();
          for (const name of ['X', 'LinkedIn', 'Facebook', 'YouTube', 'GitHub', 'Instagram']) {
            const icon = footer.getByRole('link', { name, exact: true });
            await expect(icon, label).toBeVisible();
            const box = await icon.boundingBox();
            expect(Math.min(box!.width, box!.height), `${label} ${name} target`).toBeGreaterThanOrEqual(44);
          }
          const sizes = await page.evaluate(() => ({ scroll: document.documentElement.scrollWidth, client: document.documentElement.clientWidth,
            wide: Array.from(document.querySelectorAll('body *')).filter((el) => el.getBoundingClientRect().right > document.documentElement.clientWidth + 0.5).map((el) => el.className || el.tagName).slice(0, 5) }));
          expect(sizes.scroll, `${label}: wider than the screen: ${sizes.wide.join(', ')}`).toBeLessThanOrEqual(sizes.client);
          const { violations } = await new AxeBuilder({ page }).analyze();
          expect(violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(' ')).join(', ')}`), label).toEqual([]);
          if (path === '' && (width === 390 || width === 768)) await page.screenshot({ path: test.info().outputPath(`site-links-${width}-${colorScheme}.png`), fullPage: true });
        }
      }
    }
  });
});
