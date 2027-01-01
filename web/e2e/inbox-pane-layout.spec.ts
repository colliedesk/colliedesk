import { request as httpRequest } from 'node:http';
import { expect, test } from '@playwright/test';
import type { Locator, Page } from '@playwright/test';
import { servers } from './support/cli';
import { openQuickStart, redeemLink } from './support/browser';
import { createWorkspaceWithSlug } from './support/workspace';
import { IdentityProvider } from './support/identity-provider';
import { signUp } from './support/signup';

// The inbox panes keep to their own columns (Paper "15 Inbox": I5-a nothing open, I1-a a conversation, M-I2 a
// conversation on a phone): nothing open shows no reply box and no details, Quick start's checklist ends inside the
// list column, nothing floats over the rows, and the conversation's header keeps its labels on one line.
const base = servers.main;
const headers = { Origin: base };

async function newWorkspace(page: Page, name: string): Promise<string> {
  const suffix = `${Date.now()}-${process.pid}`;
  await redeemLink(page, createWorkspaceWithSlug(`${name} ${suffix}`, `owner-${suffix}@example.com`).url);
  return suffix;
}

// submitForm posts as a customer at address. A form limits submissions per address, and every test of the run
// is at 127.0.0.1: with the tests before it in the same minute, this one was refused. Linux answers on all of
// 127.0.0.0/8; other systems only on 127.0.0.1.
function submitForm(url: string, origin: string, address: string, data: unknown): Promise<number> {
  return new Promise((resolve, reject) => {
    const request = httpRequest(url, { method: 'POST', headers: { Origin: origin, 'Content-Type': 'application/json' },
      family: 4, localAddress: process.platform === 'linux' ? address : undefined }, (response) => { response.resume(); resolve(response.statusCode ?? 0); });
    request.on('error', reject);
    request.end(JSON.stringify(data));
  });
}

// Two web forms, so each row and thread names its form; every customer writes through one of them.
async function formConversations(page: Page, suffix: string, count: number): Promise<void> {
  const site = 'https://panes.example';
  const paths: string[] = [];
  for (const name of ['Website form', 'Pricing page form']) {
    const form = await page.request.post(`${base}/api/v1/channels`, { headers, data: { type: 'web_form', name, config: { allowed_origins: [site] } } });
    expect(form.status()).toBe(201);
    paths.push((await form.json() as { config: { submit_path: string } }).config.submit_path);
  }
  const address = `127.${1 + Math.floor(Math.random() * 250)}.${Math.floor(Math.random() * 250)}.1`;
  for (let index = 0; index < count; index++) {
    const email = `customer-with-a-long-address-${index}-${suffix}@example.com`;
    const posted = await submitForm(`${base}${paths[index % 2]}`, site, address,
      { name: `Customer ${index}`, email, message: `Question number ${index}: the export button does nothing on Safari.` });
    expect(posted).toBe(202);
  }
  await expect.poll(async () => (await (await page.request.get(`${base}/api/v1/conversations?page_size=50`)).json() as { items: unknown[] }).items.length,
    { timeout: 30_000 }).toBeGreaterThanOrEqual(count);
}

// The placeholder's box of an input, from the browser's own shadow tree (Chromium): its width and how it cuts its words.
async function placeholderOf(page: Page, label: string): Promise<{ width: number; textOverflow: string }> {
  type Node = { nodeId: number; attributes?: string[]; children?: Node[]; shadowRoots?: Node[] };
  const cdp = await page.context().newCDPSession(page);
  const { root } = await cdp.send('DOM.getDocument', { depth: -1, pierce: true }) as { root: Node };
  const attribute = (node: Node, name: string) => { const list = node.attributes ?? []; const at = list.indexOf(name); return at % 2 === 0 ? list[at + 1] : undefined; };
  const find = (node: Node, match: (node: Node) => boolean): Node | undefined => {
    if (match(node)) return node;
    for (const next of [...(node.shadowRoots ?? []), ...(node.children ?? [])]) { const found = find(next, match); if (found) return found; }
    return undefined;
  };
  const input = find(root, (node) => attribute(node, 'aria-label') === label);
  const placeholder = input && find(input, (node) => attribute(node, 'pseudo') === '-webkit-input-placeholder');
  expect(placeholder, 'the input has a placeholder box').toBeDefined();
  const { model } = await cdp.send('DOM.getBoxModel', { nodeId: placeholder!.nodeId }) as { model: { content: number[] } };
  await cdp.send('CSS.enable');
  const { computedStyle } = await cdp.send('CSS.getComputedStyleForNode', { nodeId: placeholder!.nodeId }) as { computedStyle: Array<{ name: string; value: string }> };
  await cdp.detach();
  return { width: model.content[2] - model.content[0], textOverflow: computedStyle.find((entry) => entry.name === 'text-overflow')?.value ?? '' };
}

const box = async (locator: Locator) => {
  const found = await locator.boundingBox();
  expect(found, 'the element is on screen').not.toBeNull();
  return found!;
};

// The text of an element in lines: a wrapped address or a pill squeezed to two lines has more than one.
const linesOf = (locator: Locator) => locator.evaluate((element) => {
  const range = document.createRange();
  range.selectNodeContents(element);
  return new Set(Array.from(range.getClientRects()).filter((rect) => rect.width > 0).map((rect) => Math.round(rect.top))).size;
});

test.describe('at 1440 px', () => {
  test.use({ viewport: { width: 1440, height: 900 } });

  test('with nothing open the inbox and Mentions show no reply box and no details, and the Quick start checklist ends inside the list column', async ({ page }) => {
    await newWorkspace(page, 'Empty Panes');
    await page.goto(`${base}/`);
    const guide = await openQuickStart(page);
    const center = page.locator('.conversation-center');
    // A brand-new workspace has nothing to open: its centre pane holds the next step instead (#267), never a reply box.
    await expect(center.getByRole('region', { name: 'Get started' })).toBeVisible();
    await expect(page.getByLabel('Message body')).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Send reply' })).toHaveCount(0);
    await expect(page.getByRole('complementary', { name: 'Conversation details' })).toHaveCount(0);
    // The thread pane takes the room the details would have had.
    const list = await box(page.locator('.list-pane'));
    expect.soft(Math.round((await box(center)).x + (await box(center)).width), 'the thread pane runs to the right edge of the inbox')
      .toBe(Math.round((await box(page.locator('.inbox-shell'))).x + (await box(page.locator('.inbox-shell'))).width));
    const open = await box(guide);
    expect.soft(open.x + open.width, 'the open checklist ends inside the list column').toBeLessThanOrEqual(list.x + list.width + 0.5);
    await page.screenshot({ path: test.info().outputPath('inbox-nothing-open-1440.png') });
    await page.keyboard.press('Escape');

    await page.goto(`${base}/mentions`);
    await expect(page.getByRole('region', { name: 'Mentions' })).toBeVisible();
    await expect(page.getByLabel('Message body')).toHaveCount(0);
    await expect(page.getByRole('complementary', { name: 'Conversation details' })).toHaveCount(0);
    await page.screenshot({ path: test.info().outputPath('mentions-nothing-open-1440.png') });
  });

  test('a conversation keeps its form and address on one line, nothing floats over a row, and the search field shows its whole placeholder', async ({ page }) => {
    const suffix = await newWorkspace(page, 'Header Panes');
    await formConversations(page, suffix, 10);
    await page.goto(`${base}/`);
    const rows = page.locator('.conversation-scroll > .conversation-item');
    await expect(rows).toHaveCount(10);

    // The search field reads its placeholder in full: its placeholder's box (inside the input) is as wide as the words,
    // beside where it searches. A filter is on (every conversation here came through a web form); Search opens the field.
    await page.goto(`${base}/?channel=web_form`);
    await expect(rows).toHaveCount(10);
    await page.getByRole('search', { name: 'Inbox' }).getByRole('button', { name: 'Search' }).click();
    const search = page.getByRole('searchbox', { name: 'Search conversations' });
    await expect(search).toHaveValue('');
    await expect(search).toBeFocused();
    const scope = page.locator('.list-search-scope');
    await expect(scope).toHaveText('in all channels');
    expect.soft(await scope.evaluate((element) => element.scrollWidth <= element.clientWidth), 'where it searches reads in full').toBe(true);
    const words = await search.evaluate((input: HTMLInputElement) => {
      const style = getComputedStyle(input);
      const context = document.createElement('canvas').getContext('2d')!;
      context.font = `${style.fontStyle} ${style.fontWeight} ${style.fontSize} ${style.fontFamily}`;
      return context.measureText(input.placeholder).width;
    });
    expect.soft(words, 'the placeholder fits its box').toBeLessThanOrEqual((await placeholderOf(page, 'Search conversations')).width);
    // The narrower list of a 1280 px laptop cuts it with an ellipsis, never mid-word without a mark.
    await page.setViewportSize({ width: 1280, height: 900 });
    const narrow = await placeholderOf(page, 'Search conversations');
    expect.soft(words > narrow.width ? narrow.textOverflow : 'ellipsis', 'a cut placeholder ends with an ellipsis').toBe('ellipsis');
    await page.screenshot({ path: test.info().outputPath('search-1280.png'), clip: { x: 0, y: 0, width: 640, height: 160 } });
    await page.setViewportSize({ width: 1440, height: 900 });

    // The header of the first conversation: the form's name in its pill and the customer's address on one line.
    const meta = page.locator('.timeline-meta');
    const pill = meta.locator('.channel-pill');
    const contact = meta.locator('.timeline-contact');
    await expect(pill).toBeVisible();
    expect.soft(await linesOf(pill), 'the form name stays on one line').toBe(1);
    expect.soft(await linesOf(contact), 'the address stays on one line').toBe(1);
    const pillBox = await box(pill);
    const contactBox = await box(contact);
    expect.soft(pillBox.height, 'the pill is one line high, not stretched to an oval').toBeLessThanOrEqual(22);
    expect.soft(Math.abs((pillBox.y + pillBox.height / 2) - (contactBox.y + contactBox.height / 2)), 'the address sits beside the pill').toBeLessThanOrEqual(2);

    // Nothing floats over the list: the point at the foot of the list's last row on screen is that row's own.
    const scroll = await box(page.locator('.conversation-scroll'));
    expect.soft(await page.evaluate(({ x, y }) => Boolean(document.elementFromPoint(x, y)?.closest('.conversation-item')), { x: scroll.x + 24, y: scroll.y + scroll.height - 12 }),
      'the foot of the list shows a row, not a floating guide').toBe(true);
    await page.screenshot({ path: test.info().outputPath('conversation-1440.png') });

    // Quick start's checklist stays inside the list column, never over the conversation.
    const guide = await openQuickStart(page);
    const list = await box(page.locator('.list-pane'));
    const open = await box(guide);
    expect.soft(open.x + open.width, 'the open checklist ends inside the list column').toBeLessThanOrEqual(list.x + list.width + 0.5);
    await page.screenshot({ path: test.info().outputPath('conversation-guide-open-1440.png') });
  });
});

test.describe('at 390 px', () => {
  test.use({ viewport: { width: 390, height: 844 } });

  test('a conversation cuts a long address with an ellipsis and shows the whole notice that replies are not emailed', async ({ page }) => {
    const suffix = await newWorkspace(page, 'Phone Panes');
    await formConversations(page, suffix, 10);
    const list = await (await page.request.get(`${base}/api/v1/conversations?page_size=50`)).json() as { items: Array<{ id: string }> };
    await page.goto(`${base}/conversations/${list.items[0].id}`);
    const meta = page.locator('.timeline-meta');
    const contact = meta.locator('.timeline-contact');
    await expect(contact).toBeVisible();
    const cut = await contact.evaluate((link) => {
      const style = getComputedStyle(link);
      const own = link.getBoundingClientRect();
      const row = link.parentElement!.getBoundingClientRect();
      return { ellipsis: style.textOverflow === 'ellipsis' && link.scrollWidth > link.clientWidth, inside: own.right <= row.right + 0.5 };
    });
    expect.soft(cut.inside, 'the address ends inside its row').toBe(true);
    expect.soft(cut.ellipsis, 'the cut address ends with an ellipsis').toBe(true);

    const notice = page.getByRole('status').filter({ hasText: 'not emailed' });
    await expect(notice).toBeVisible();
    // Every line of its words lies inside the notice: nothing runs past its edge under an ellipsis.
    expect.soft(await notice.evaluate((line) => {
      const range = document.createRange();
      range.selectNodeContents(line.querySelector('.composer-notice-text')!);
      const edge = line.getBoundingClientRect();
      return Array.from(range.getClientRects()).every((rect) => rect.right <= edge.right + 0.5 && rect.bottom <= edge.bottom + 0.5);
    }), 'the notice shows all its words').toBe(true);
    await page.screenshot({ path: test.info().outputPath('conversation-390.png') });

    // The list: once scrolled to its end, nothing floats over the last row.
    await page.goto(`${base}/`);
    const rows = page.locator('.conversation-scroll > .conversation-item');
    await expect(rows).toHaveCount(10);
    await page.screenshot({ path: test.info().outputPath('inbox-list-390.png') });
    await rows.last().scrollIntoViewIfNeeded();
    for (let turn = 0; turn < 4; turn++) await page.mouse.wheel(0, 2000);
    const last = await box(rows.last());
    expect.soft(await page.evaluate(({ x, y }) => document.elementFromPoint(x, y)?.closest('.conversation-item') !== null, { x: last.x + 24, y: last.y + last.height / 2 }),
      'the last row is in sight, with nothing over it').toBe(true);
    await page.screenshot({ path: test.info().outputPath('inbox-list-end-390.png') });
  });
});

// The empty inbox of a new workspace at the widths people use (#267): the list says it has nothing in one line, the
// centre pane holds the next step with one primary button, and on a phone the pane sits under the list, its primary
// as wide as the screen. Nothing scrolls sideways, and every control is a fingertip tall on touch.
for (const { viewport, touch } of [
  { viewport: { width: 1440, height: 900 }, touch: false },
  { viewport: { width: 1024, height: 768 }, touch: true },
  { viewport: { width: 768, height: 1024 }, touch: true },
  { viewport: { width: 390, height: 844 }, touch: true },
]) {
  test.describe(`the empty inbox at ${viewport.width}px${touch ? ' (touch)' : ''}`, () => {
    test.use({ viewport, hasTouch: touch });
    test('the centre pane leads to the next step, in its own column, with no sideways scroll', async ({ page }) => {
      await newWorkspace(page, 'Ánh Dương Hỗ trợ Khách hàng Quốc tế');
      await page.goto(`${base}/`);
      const start = page.getByRole('region', { name: 'Get started' });
      await expect(start.getByRole('heading', { level: 2, name: 'Receive customer email' })).toBeVisible();
      await expect(start.locator('.primary-action')).toHaveCount(1);
      await expect(page.getByRole('region', { name: 'Conversation list' })).toContainText('No conversations yet');
      expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBe(0);
      const primary = await box(start.locator('.primary-action'));
      if (viewport.width <= 704) {
        const list = await box(page.locator('.list-pane'));
        expect((await box(start)).y, 'the pane under the list').toBeGreaterThanOrEqual(list.y + list.height - 1);
        expect(primary.width, 'the primary as wide as the pane').toBeGreaterThan(viewport.width - 64);
      }
      if (touch) {
        const small = await start.evaluate((root) => Array.from(root.querySelectorAll<HTMLElement>('a, button')).flatMap((element) => {
          const rect = element.getBoundingClientRect();
          return rect.height > 0 && Math.round(rect.height) < 44 ? [`${element.textContent?.trim()}: ${rect.height}`] : [];
        }));
        expect(small).toEqual([]);
      }
    });
  });
}

// A trial on a phone (#267): the trial strip's close button sits at the right edge, and its tooltip, laid out even
// while hidden, opens leftwards from it, so the page never scrolls sideways.
test.describe('a trial on a 390px phone', () => {
  test.use({ viewport: { width: 390, height: 844 }, hasTouch: true });
  test('the trial strip and the empty inbox fit the screen', async ({ page }) => {
    const suffix = `${Date.now()}-${process.pid}`;
    expect((await signUp(page, new IdentityProvider(), `phone-${suffix}@example.com`, `Phone Desk ${suffix}`)).status()).toBe(201);
    await page.goto(`${servers.cloud}/`);
    await expect(page.getByRole('region', { name: 'Plan notices' })).toContainText(/Trial ends/);
    await expect(page.getByRole('button', { name: 'Hide the trial notice' })).toBeVisible();
    await expect(page.getByRole('region', { name: 'Get started' })).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBe(0);
  });
});
