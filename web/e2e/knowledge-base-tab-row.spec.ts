import { expect, test } from '@playwright/test';
import type { Browser, Page } from '@playwright/test';
import { createWorkspace, servers, uniqueSuffix } from './support/cli';
import { redeemLink } from './support/browser';

// Issue #789: the knowledge base tab row draws once. The Reviews tab shows only when something asks approval or waits
// for me, and it is decided by three answers; until then it and every tab after it keep their place unseen, so no tab
// that shows ever moves. On a phone the row scrolls sideways and fades at the edge that has more tabs.
const baseURL = servers.main;
const headers = { Origin: baseURL };
const slow = ['**/api/v1/kb/reviews?*', '**/api/v1/help-center', '**/api/v1/kb/collections'];
const tabs = ['/knowledge', '/knowledge/media', '/knowledge/languages', '/knowledge/templates', '/knowledge/reviews', '/knowledge/searches', '/knowledge/gaps', '/knowledge/settings'];

interface Seen { first: Record<string, number[]>; pending: boolean }

// watch records, frame by frame from the page's first script, where each tab is the first frame it is seen, and whether
// the row ever waited for the Reviews tab (data-pending).
async function watch(page: Page) {
  await page.addInitScript(() => {
    const seen: Seen = { first: {}, pending: false };
    (window as unknown as { tabRow: Seen }).tabRow = seen;
    const frame = () => {
      // The web font swapping in widens text by a pixel or two on a first load: not what this checks.
      if (document.fonts.status !== 'loaded') { requestAnimationFrame(frame); return; }
      const nav = document.querySelector('nav.kb-sections');
      if (nav?.hasAttribute('data-pending')) seen.pending = true;
      for (const tab of Array.from(document.querySelectorAll<HTMLAnchorElement>('nav.kb-sections a'))) {
        const href = tab.getAttribute('href')!;
        if (href in seen.first || getComputedStyle(tab).visibility === 'hidden') continue;
        const box = tab.getBoundingClientRect();
        seen.first[href] = [box.left - nav!.getBoundingClientRect().left + nav!.scrollLeft, box.width];
      }
      requestAnimationFrame(frame);
    };
    requestAnimationFrame(frame);
  });
}

// The three answers the Reviews tab waits for come late, on every page load and every move; the collections last, as
// they do now and then for real: they bring the Articles count, which widens the first tab.
async function slowAnswers(page: Page) {
  for (const glob of slow) {
    const late = glob.endsWith('/collections') ? 1600 : 800;
    await page.route(glob, async (route) => { await new Promise((done) => setTimeout(done, late)); await route.continue(); });
  }
}

// answers resolves once the three answers the Reviews tab waits for are in; set it up before the page asks.
const answers = (page: Page) => Promise.all(slow.map((glob) => page.waitForResponse((response) => new URL(response.url()).pathname === glob.replace('**', '').replace('?*', ''))));

const nav = (page: Page) => page.getByRole('navigation', { name: 'Knowledge base sections' });

// expectNoTabMoved waits until every answer is in and the row is decided, then compares each tab with where it was first seen.
async function expectNoTabMoved(page: Page, which: string[], label: string) {
  await expect(nav(page)).not.toHaveAttribute('data-pending', /.*/, { timeout: 10_000 });
  await page.waitForTimeout(300);
  const result = await page.evaluate(() => {
    const row = document.querySelector('nav.kb-sections')!;
    const now: Record<string, number[]> = {};
    for (const tab of Array.from(document.querySelectorAll<HTMLAnchorElement>('nav.kb-sections a'))) {
      const box = tab.getBoundingClientRect();
      now[tab.getAttribute('href')!] = [box.left - row.getBoundingClientRect().left + row.scrollLeft, box.width];
    }
    return { first: (window as unknown as { tabRow: Seen }).tabRow.first, now };
  });
  for (const href of which.filter((tab) => tab in result.now)) {
    const [left, width] = result.first[href] ?? [];
    expect(left, `${label}: ${href} was seen (${JSON.stringify(result)})`).toBeDefined();
    // Measured inside the row (its scroll added back), so bringing the current tab into sight is not a move.
    expect(Math.abs(result.now[href][0] - left), `${label}: ${href} stayed where it was first seen (${JSON.stringify(result)})`).toBeLessThanOrEqual(0.5);
    expect(Math.abs(result.now[href][1] - width), `${label}: ${href} kept its width`).toBeLessThanOrEqual(0.5);
  }
  return result.now;
}

async function rowShape(page: Page) {
  return nav(page).evaluate((row) => ({ scrollWidth: row.scrollWidth, clientWidth: row.clientWidth, mask: getComputedStyle(row).maskImage,
    start: row.hasAttribute('data-more-start'), end: row.hasAttribute('data-more-end'), page: document.documentElement.scrollWidth - document.documentElement.clientWidth }));
}

// fadesAtTheEdgeWithMore scrolls the row from its start to its end and checks the fade follows the hidden tabs.
async function fadesAtTheEdgeWithMore(page: Page, label: string) {
  await nav(page).evaluate((row) => { row.scrollLeft = 0; });
  await expect.poll(async () => (await rowShape(page)).end, `${label}: more tabs past the end fade it`).toBe(true);
  let shape = await rowShape(page);
  expect(shape.start, `${label}: nothing hides before the start (${shape.scrollWidth}/${shape.clientWidth})`).toBe(false);
  expect(shape.mask, `${label}: the end edge is masked`).not.toBe('none');
  expect(shape.page, `${label}: the page itself does not scroll sideways`).toBeLessThanOrEqual(0);
  await nav(page).evaluate((row) => { row.scrollLeft = row.scrollWidth; });
  await expect.poll(async () => (await rowShape(page)).start, `${label}: tabs scrolled past the start fade it`).toBe(true);
  shape = await rowShape(page);
  expect(shape.end, `${label}: at its end nothing more hides (${shape.scrollWidth}/${shape.clientWidth})`).toBe(false);
}

async function waitingForMe(suffix: string, browser: Browser) {
  const ownerContext = await browser.newContext();
  const owner = await ownerContext.newPage();
  await redeemLink(owner, createWorkspace(`Tab Row ${suffix}`, `ada-${suffix}@example.com`));
  expect((await owner.request.put(`${baseURL}/api/v1/help-center`, { headers, data: { enabled: true, title: 'Help', locale: 'en', require_approval: true } })).status()).toBe(200);
  const { id: billing } = await (await owner.request.post(`${baseURL}/api/v1/kb/collections`, { headers, data: { name: 'Billing' } })).json() as { id: string };
  const invite = await owner.request.post(`${baseURL}/api/v1/auth/invites`, { headers, data: { email: `long-${suffix}@example.com`, roles: ['Agent'] } });
  expect(invite.status()).toBe(201);
  const context = await browser.newContext({ viewport: { width: 390, height: 844 } });
  const page = await context.newPage();
  await redeemLink(page, (await invite.json() as { url: string }).url);
  const { agent } = await (await page.request.get(`${baseURL}/api/v1/auth/me`)).json() as { agent: { id: string } };
  for (const title of ['Get a VAT invoice', 'Change your plan']) {
    const article = await (await owner.request.post(`${baseURL}/api/v1/kb/articles`, { headers, data: { collection_id: billing, title, body_md: 'Ask within 30 days.' } })).json() as { id: string };
    const asked = await owner.request.post(`${baseURL}/api/v1/kb/articles/${article.id}/reviews`, { headers: { ...headers, 'Idempotency-Key': `review-${article.id}` }, data: { reviewer_ids: [agent.id], note: '' } });
    expect(asked.status(), await asked.text()).toBe(201);
  }
  await ownerContext.close();
  return { page, context };
}

// steadyRow runs the whole check for one workspace: with texts waiting for me (Reviews and its count) or with nothing
// that asks approval (no Reviews).
async function steadyRow(browser: Browser, waiting: boolean) {
  const suffix = uniqueSuffix();
  const { page, context } = waiting ? await waitingForMe(suffix, browser) : await (async () => {
    const ctx = await browser.newContext({ viewport: { width: 390, height: 844 } });
    const p = await ctx.newPage();
    await redeemLink(p, createWorkspace(`Tab Row ${suffix}`, `ada-${suffix}@example.com`));
    return { page: p, context: ctx };
  })();
  await watch(page);
  await slowAnswers(page);
  const reviews = page.getByRole('link', { name: waiting ? /^Reviews\b.*2 waiting for you$/ : /^Reviews/ });

  // A page opened from its address: the tabs before Reviews are there and work at once; Reviews and the tabs after it
  // show once, where they stay. The Articles count comes last, with the collections, into the place kept for it (#951).
  let answered = answers(page);
  await page.goto(`${baseURL}/knowledge`);
  await expect(nav(page).getByRole('link', { name: 'Templates', exact: true })).toBeVisible();
  await expect(nav(page).getByRole('link', { name: 'Articles', exact: true }), 'the tabs show before the count').toBeVisible();
  await answered;
  await expectNoTabMoved(page, tabs, 'reload /knowledge');
  await expect(nav(page).getByRole('link', { name: waiting ? /^Articles\s*2$/ : /^Articles\s*0$/ })).toBeVisible();
  await expect(reviews).toHaveCount(waiting ? 1 : 0);
  await fadesAtTheEdgeWithMore(page, '/knowledge');

  // The keyboard brings a tab partly under an edge into the row, 24 px clear of the fade, both ways.
  await nav(page).evaluate((row) => { row.scrollLeft = 0; });
  await nav(page).getByRole('link', { name: 'Templates', exact: true }).focus();
  for (const key of ['Tab', 'Tab', 'Shift+Tab', 'Shift+Tab', 'Shift+Tab', 'Shift+Tab', 'Shift+Tab']) {
    await page.keyboard.press(key);
    const seen = await page.evaluate(() => {
      const row = document.querySelector('nav.kb-sections')!.getBoundingClientRect();
      const tab = document.activeElement!.getBoundingClientRect();
      const strip = document.querySelector('nav.kb-sections')!;
      // At either end of the row there is no fade on that side: the tab only has to be inside.
      const atStart = strip.scrollLeft <= 1;
      const atEnd = strip.scrollLeft + strip.clientWidth >= strip.scrollWidth - 1;
      return { tab: document.activeElement!.getAttribute('href'), left: tab.left - row.left, right: row.right - tab.right, atStart, atEnd };
    });
    expect(seen.left, `${key} to ${seen.tab}: clear of the start fade (${JSON.stringify(seen)})`).toBeGreaterThanOrEqual(seen.atStart ? -0.5 : 23.5);
    expect(seen.right, `${key} to ${seen.tab}: clear of the end fade (${JSON.stringify(seen)})`).toBeGreaterThanOrEqual(seen.atEnd ? -0.5 : 23.5);
  }

  // A click on a tab partly under the end fade opens it: the row does not move between the press and the release.
  await nav(page).evaluate((row) => { row.scrollLeft = 0; });
  await page.mouse.move(0, 0);
  const cut = await nav(page).evaluate((row) => {
    const edge = row.getBoundingClientRect().right;
    const tab = Array.from(row.querySelectorAll('a')).find((a) => { const box = a.getBoundingClientRect(); return box.left < edge - 8 && box.right > edge; })!;
    const box = tab.getBoundingClientRect();
    // Pressed near the edge: a row that moved under the press would put the release past the tab.
    return { href: tab.getAttribute('href')!, x: edge - 3, y: box.top + box.height / 2 };
  });
  await page.mouse.click(cut.x, cut.y);
  await expect(page, `a click on ${cut.href}, partly hidden, opens it`).toHaveURL(new RegExp(`${cut.href}$`));

  answered = answers(page);
  await page.goto(`${baseURL}/knowledge/media`);
  await answered;
  await expectNoTabMoved(page, tabs, 'reload /knowledge/media');
  // The widest count that has its place: three digits are no wider than one.
  const count = nav(page).locator('a[href="/knowledge"] .kb-count-tag');
  const width = await count.evaluate((tag) => tag.getBoundingClientRect().width);
  expect(await count.evaluate((tag) => { tag.firstChild!.nodeValue = '888'; return tag.getBoundingClientRect().width; })).toBeCloseTo(width, 1);

  // A page with no count: the whole row stays put, and a tab before Reviews opens while the answers are on their way.
  await page.goto(`${baseURL}/knowledge/searches`);
  await nav(page).getByRole('link', { name: 'Media', exact: true }).click();
  await expect(page).toHaveURL(/\/knowledge\/media$/);
  answered = answers(page);
  await page.goto(`${baseURL}/knowledge/searches`);
  await answered;
  await expectNoTabMoved(page, tabs, 'reload /knowledge/searches');

  // From the inbox through the rail: pointing at the link asks the answers ahead, so the row never waits.
  await page.goto(`${baseURL}/`);
  const rail = page.getByRole('link', { name: 'Knowledge base', exact: true });
  answered = answers(page);
  await rail.hover();
  await answered;
  await page.evaluate(() => { const seen = (window as unknown as { tabRow: Seen }).tabRow; seen.first = {}; seen.pending = false; });
  await rail.click();
  await expect(page).toHaveURL(/\/knowledge$/);
  await expectNoTabMoved(page, tabs, 'inside the app');
  expect(await page.evaluate(() => (window as unknown as { tabRow: Seen }).tabRow.pending), 'inside the app the row never waits').toBe(false);
  await expect(reviews).toHaveCount(waiting ? 1 : 0);

  // Wide enough for every tab: no fade, no scroll, the badge's hidden words add no width (1280 and 768).
  for (const width of [1280, 768]) {
    await page.setViewportSize({ width, height: 900 });
    await expect.poll(async () => (await rowShape(page)).end, `${width}: no fade`).toBe(false);
    const shape = await rowShape(page);
    expect(shape.scrollWidth - shape.clientWidth, `${width}: the row fits (${shape.scrollWidth}/${shape.clientWidth})`).toBeLessThanOrEqual(1);
    expect(shape.start || shape.end, `${width}: no edge fades`).toBe(false);
    expect(shape.mask, `${width}: no mask`).toBe('none');
    expect(shape.page, `${width}: the page does not scroll sideways`).toBeLessThanOrEqual(0);
  }
  await page.screenshot({ path: test.info().outputPath(`kb-tab-row-${waiting ? 'waiting' : 'none'}.png`) });
  await context.close();
}

test('knowledge base tab row at 390 px with texts waiting for me: Reviews shows with its count, no tab moves on a reload or a move inside the app, and the row fades at the edge with more', { tag: '@journey' }, async ({ browser }) => {
  await steadyRow(browser, true);
});

test('knowledge base tab row at 390 px with nothing that asks approval: Reviews does not show, no tab moves on a reload or a move inside the app, and the row fades at the edge with more', { tag: '@journey' }, async ({ browser }) => {
  await steadyRow(browser, false);
});
