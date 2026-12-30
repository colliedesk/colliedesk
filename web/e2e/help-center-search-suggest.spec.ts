import { expect, test } from '@playwright/test';
import { sayNotNow } from './support/browser';
import type { Page } from '@playwright/test';
import { mkdirSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { servers } from './support/cli';
import { createWorkspaceWithSlug } from './support/workspace';

// Pictures of the list go to the system temp folder, never into the repository.
const shots = process.env.SUGGEST_SHOTS ?? join(tmpdir(), 'cc-spawn', 'r19-733-fe');
mkdirSync(shots, { recursive: true });

const dev = 'The constructor reference';
const hostile = 'Getting <script>alert(1)</script> started';
const titles = [
  'Getting started', 'Getting started with billing', 'Getting your team in', 'Getting paid on time',
  'Getting started with the API for developers who read every word of a very long title like this one so it must be cut',
  hostile, 'Getting a refund', 'Getting started on mobile', 'Billing and invoices', dev,
];

// helpCenter signs in to a new workspace, publishes its help center and nine articles, eight of whose titles share "Getting".
async function helpCenter(page: Page) {
  const suffix = `${Date.now()}-${process.pid}`;
  const { url, slug } = createWorkspaceWithSlug(`e2e-suggest ${suffix}`, `admin-${suffix}@example.com`);
  await page.goto(url);
  await page.getByRole('button', { name: 'Continue to Colliedesk' }).click();
  await expect(page).toHaveURL(`${servers.main}/`);
  await sayNotNow(page);
  const headers = { Origin: servers.main };
  expect((await page.request.put(`${servers.main}/api/v1/help-center`, { headers, data: { enabled: true, title: 'Acme help', locale: 'en' } })).status()).toBe(200);
  const made = await page.request.post(`${servers.main}/api/v1/kb/collections`, { headers, data: { name: 'Basics' } });
  const { id: collection } = await made.json() as { id: string };
  for (const title of titles) {
    const created = await page.request.post(`${servers.main}/api/v1/kb/articles`, { headers, data: {
      collection_id: collection, title, status: 'published', body_md: `Open **Settings** and read about ${title.slice(0, 20)}.` } });
    expect(created.status(), title).toBe(201);
  }
  return { slug, base: `${servers.main}/help/${slug}` };
}

const overflow = (page: Page) => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);

test.describe('help center search as you type', () => {
  test.describe.configure({ mode: 'serial' });
  let base = '';
  // The help center is public: one workspace serves every test, made with the first test's page.
  test.beforeEach(async ({ page }) => {
    if (!base) ({ base } = await helpCenter(page));
  });

  test('typing "gett" shows "Getting started" under the box before Search is pressed, and the combobox says so', async ({ page }) => {
    const problems: string[] = [];
    page.on('console', (message) => { if (message.type() === 'error') problems.push(message.text()); });
    await page.goto(base);
    const box = page.getByRole('combobox');
    await expect(box).toHaveAttribute('aria-expanded', 'false');
    await box.click();
    await page.keyboard.type('gett');
    const list = page.getByRole('listbox');
    await expect(list.getByRole('option', { name: 'Getting started, Basics', exact: true })).toBeVisible();
    await expect(box).toHaveAttribute('aria-expanded', 'true');
    await expect(box).not.toHaveAttribute('aria-activedescendant', /.+/);
    await expect(page.getByRole('status')).toHaveText('8 results are available');
    expect(await list.getByRole('option').count()).toBe(8);
    await expect(list.getByRole('option').first().locator('.suggest-title mark')).toHaveText('Gett');
    expect(page.url()).toBe(base);
    // The hostile title is text, not markup.
    await expect(list.getByRole('option', { name: /<script>alert\(1\)<\/script>/ })).toBeVisible();
    expect(await list.locator('script').count()).toBe(0);
    expect(problems, problems.join('\n')).toEqual([]);
  });

  test('a word that is also an Object.prototype key ("constructor") still lists its article', async ({ page }) => {
    await page.goto(base);
    await page.getByRole('combobox').click();
    await page.keyboard.type('constructor');
    await expect(page.getByRole('listbox').getByRole('option', { name: /constructor reference/ })).toBeVisible();
  });

  test('keyboard: type, Down, Down, Enter opens the second article; Up wraps; Esc closes and keeps focus; Enter with no choice searches', async ({ page }) => {
    await page.goto(base);
    const box = page.getByRole('combobox');
    await box.click();
    await page.keyboard.type('gett');
    const list = page.getByRole('listbox');
    await expect(list.getByRole('option')).toHaveCount(8);
    const second = await list.getByRole('option').nth(1).getAttribute('aria-label');
    const secondTitle = second!.replace(/, Basics$/, '');
    await page.keyboard.press('ArrowDown');
    await expect(list.getByRole('option').nth(0)).toHaveAttribute('aria-selected', 'true');
    await expect(box).toHaveAttribute('aria-activedescendant', /q-suggest-0$/);
    await page.keyboard.press('ArrowDown');
    await expect(list.getByRole('option').nth(1)).toHaveAttribute('aria-selected', 'true');
    await expect(list.locator('[aria-selected="true"]')).toHaveCount(1);
    await page.keyboard.press('ArrowUp');
    await page.keyboard.press('ArrowUp');
    await expect(box).not.toHaveAttribute('aria-activedescendant', /.+/);
    await page.keyboard.press('ArrowUp');
    await expect(list.getByRole('option').nth(7)).toHaveAttribute('aria-selected', 'true');
    await page.keyboard.press('ArrowDown');
    await page.keyboard.press('ArrowDown');
    await page.keyboard.press('Enter');
    await expect(page.getByRole('heading', { level: 1, name: secondTitle })).toBeVisible();
    expect(page.url()).toContain('/a/');
    expect(page.url()).not.toContain('sq=');

    // Esc closes the list only; the words and the focus stay.
    await page.goto(base);
    await box.click();
    await page.keyboard.type('gett');
    await expect(list).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(list).toBeHidden();
    await expect(box).toBeFocused();
    await expect(box).toHaveValue('gett');
    await expect(box).toHaveAttribute('aria-expanded', 'false');

    // Enter with no row chosen is the form, as before.
    await box.fill('getting');
    await expect(list.getByRole('option').first()).toBeVisible();
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL(`${base}/search?q=getting`);
    // The results page marks the words, and its own box lists too.
    await expect(page.locator('.results mark').first()).toBeVisible();
    await page.getByRole('combobox').fill('getting started');
    await expect(page.getByRole('listbox').getByRole('option').first()).toBeVisible();
    // Back/forward from the bfcache never leaves an open list.
    await page.goBack();
    await expect(page.getByRole('listbox')).toBeHidden();
  });

  test('a click on a row opens it, a click outside and a blur close the list, and fewer than two letters show nothing', async ({ page }) => {
    await page.goto(`${base}/a/1-getting-started`);
    const box = page.getByRole('combobox');
    await expect(box).toHaveAttribute('id', 'q-top');
    await box.click();
    await page.keyboard.type('g');
    await page.waitForTimeout(400);
    await expect(page.getByRole('listbox')).toBeHidden();
    await page.keyboard.type('ett');
    const list = page.getByRole('listbox');
    await expect(list.getByRole('option').first()).toBeVisible();
    await page.mouse.click(5, 400);
    await expect(list).toBeHidden();
    await box.fill('gettin');
    await expect(list.getByRole('option').first()).toBeVisible();
    await page.keyboard.press('Tab');
    await expect(list).toBeHidden();
    await box.fill('billing');
    const row = list.getByRole('option', { name: /billing/i }).first();
    const chosen = (await row.getAttribute('aria-label'))!.replace(/, Basics$/, '');
    await row.hover();
    await row.click();
    await expect(page.getByRole('heading', { level: 1, name: chosen })).toBeVisible();
  });

  test('a limit or a network error closes the list quietly, the form still works, and the script stops asking until Retry-After', async ({ page }) => {
    let calls = 0;
    await page.route('**/search/suggest?**', async (route) => {
      calls += 1;
      await route.fulfill({ status: 429, headers: { 'Retry-After': '3', 'Cache-Control': 'no-store' }, body: '' });
    });
    await page.goto(base);
    const box = page.getByRole('combobox');
    await box.click();
    await page.keyboard.type('gett');
    await expect.poll(() => calls).toBe(1);
    await expect(page.getByRole('listbox')).toBeHidden();
    await page.keyboard.type('i');
    await page.waitForTimeout(500);
    expect(calls).toBe(1);
    await expect(box).toHaveValue('getti');
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL(`${base}/search?q=getti`);
    // A network error is the same: nothing shown, nothing said.
    await page.unroute('**/search/suggest?**');
    await page.route('**/search/suggest?**', (route) => route.abort());
    await page.getByRole('combobox').fill('getting');
    await page.waitForTimeout(500);
    await expect(page.getByRole('listbox')).toBeHidden();
  });

  test('without JavaScript the form is a plain GET and the page has no list', async ({ browser }) => {
    const context = await browser.newContext({ javaScriptEnabled: false });
    const page = await context.newPage();
    await page.goto(base);
    await expect(page.getByRole('combobox')).toHaveCount(0);
    await page.getByRole('searchbox').fill('getting');
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL(`${base}/search?q=getting`);
    await expect(page.locator('.results mark').first()).toBeVisible();
    await context.close();
  });

  for (const colorScheme of ['light', 'dark'] as const) {
    test(`the list fits every width in ${colorScheme}: no sideways scroll, rows of 44 px or more, the page's own scroll bar`, async ({ page }) => {
      await page.emulateMedia({ colorScheme });
      for (const width of [1280, 1024, 768, 390]) {
        for (const where of ['', '/a/1-getting-started']) {
          const label = `${width} ${colorScheme} ${where || 'home'}`;
          await page.setViewportSize({ width, height: 900 });
          await page.goto(`${base}${where}`);
          const box = page.getByRole('combobox');
          await box.click();
          await page.keyboard.type('gett');
          const list = page.getByRole('listbox');
          await expect(list.getByRole('option')).toHaveCount(8);
          await page.keyboard.press('ArrowDown');
          await page.keyboard.press('ArrowDown');
          expect(await overflow(page), label).toBeLessThanOrEqual(0);
          const frame = (await list.boundingBox())!;
          const field = (await box.boundingBox())!;
          expect(frame.x, label).toBeGreaterThanOrEqual(0);
          expect(frame.x + frame.width, label).toBeLessThanOrEqual(width);
          // The list is as wide as its field's row (home) or as the 20 rem header box (never wider).
          if (where === '') expect(frame.width, label).toBeGreaterThanOrEqual(field.width - 1);
          else expect(frame.width, label).toBeLessThanOrEqual(width <= 640 ? width : 321);
          for (const option of await list.getByRole('option').all()) {
            expect((await option.boundingBox())!.height, label).toBeGreaterThanOrEqual(44);
          }
          // The list's scroll bar is the help center's slim one, not the system's.
          const bar = await list.evaluate((node) => getComputedStyle(node, '::-webkit-scrollbar').width);
          expect(bar, label).toBe('8px');
          expect(await list.evaluate((node) => getComputedStyle(node).overflowX), label).toBe('hidden');
          await page.screenshot({ path: join(shots, `e2e-${where ? 'header' : 'hero'}-${width}-${colorScheme}.png`) });
        }
      }
    });
  }
});
