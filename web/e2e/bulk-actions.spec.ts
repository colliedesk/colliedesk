import { execFileSync } from 'node:child_process';
import { expect, test, type Page } from '@playwright/test';
import { expectIdentityVisible, sayNotNow } from './support/browser';
import { databaseURL, goEnv, servers } from './support/cli';

const baseURL = servers.main;

// signInWithThreeConversations makes a workspace, signs its admin in on page and opens three email
// conversations, Bulk first to Bulk third.
async function signInWithThreeConversations(page: Page, { workspaceName = 'Bulk Desk', adminName = 'admin' } = {}) {
  const suffix = `${Date.now()}-${process.pid}`;
  const workspace = `${workspaceName} ${suffix}`;
  const email = `${adminName}-${suffix}@example.com`;
  const pairingURL = execFileSync('go', [
    'run', './cmd/collie', 'create-workspace',
    '--name', workspace, '--admin-email', email,
  ], {
    cwd: '../server', encoding: 'utf8',
    env: {
      ...process.env, APP_ORIGIN: baseURL, DATABASE_URL: databaseURL,
      ...goEnv,
    },
  }).trim();
  await page.goto(pairingURL);
  await page.getByRole('button', { name: 'Continue to Colliedesk' }).click();
  await expect(page).toHaveURL(`${baseURL}/`);
  await sayNotNow(page);

  const headers = { Origin: baseURL };
  const contact = await (await page.request.post(`${baseURL}/api/v1/contacts`, {
    headers, data: { name: 'Bulk Customer', email: `customer-${suffix}@example.com` },
  })).json() as { id: string };
  const ids: string[] = [];
  for (const subject of ['Bulk first', 'Bulk second', 'Bulk third']) {
    const created = await page.request.post(`${baseURL}/api/v1/conversations`, { headers, data: { contact_id: contact.id, subject } });
    expect(created.status()).toBe(201);
    ids.push(((await created.json()) as { id: string }).id);
  }
  return { workspace, email, ids };
}

test('selects conversations with the keyboard and resolves them in one action', { tag: '@journey' }, async ({ page }) => {
  const { ids } = await signInWithThreeConversations(page);
  const statusOf = async (id: string) => ((await (await page.request.get(`${baseURL}/api/v1/conversations/${id}`)).json()) as { status: string }).status;

  await page.reload();
  // Whole flow from the keyboard: Space ticks a row, Enter opens the menu, Tab and Enter choose.
  await page.getByRole('checkbox', { name: /^Select .*: Bulk first/ }).focus();
  await page.keyboard.press('Space');
  await page.getByRole('checkbox', { name: /^Select .*: Bulk third/ }).focus();
  await page.keyboard.press('Space');
  const bar = page.getByRole('group', { name: 'Bulk actions' });
  await expect(bar.getByText(/^2 of \d+ selected$/)).toBeVisible();
  await bar.getByLabel('Set status', { exact: true }).and(page.locator('summary')).focus();
  await page.keyboard.press('Enter');
  await page.keyboard.press('Tab'); // Open
  await page.keyboard.press('Tab'); // Pending
  await page.keyboard.press('Tab'); // Resolved
  await expect(bar.getByRole('button', { name: 'Resolved' })).toBeFocused();
  await page.keyboard.press('Enter');

  await expect(page.getByText('Updated 2 conversations')).toBeVisible();
  await expect(bar).toBeHidden();
  await expect(page.getByRole('region', { name: 'Conversation list' })).toBeFocused();
  const byStatus = await Promise.all(ids.map(statusOf));
  expect(byStatus).toEqual(['resolved', 'open', 'resolved']);
});

// tipsPastTheEdge names the tooltips that would reach past the right edge of a pane. A tip is always laid out, only
// transparent, so one that reaches past the edge makes the pane scroll sideways even while hidden.
function tipsPastTheEdge(pane: Element): string[] {
  const edge = pane.getBoundingClientRect();
  return Array.from(pane.querySelectorAll('[data-tip]')).map((element) => {
    const box = element.getBoundingClientRect();
    const tip = getComputedStyle(element, '::after');
    const width = parseFloat(tip.width);
    const shift = tip.translate.split(' ')[0] ?? '0';
    const right = box.left + parseFloat(tip.left) + (shift.endsWith('%') ? parseFloat(shift) / 100 * width : parseFloat(shift) || 0) + width;
    return { tip: element.getAttribute('data-tip'), right, width };
  }).filter(({ right, width }) => width > 0 && right > edge.right).map(({ tip, right }) => `${tip} tip right ${right.toFixed(2)}`);
}

// whatSticksOut names what reaches past the right edge of a pane, and the pane's own sizes, so a failure says what to fix.
function whatSticksOut(pane: Element): string {
  const edge = pane.getBoundingClientRect();
  const name = (element: Element) => `${element.tagName.toLowerCase()}${typeof element.className === 'string' && element.className ? `.${element.className.trim().split(/\s+/).join('.')}` : ''}`;
  const past = Array.from(pane.querySelectorAll('*')).map((element) => ({ element, box: element.getBoundingClientRect() }))
    .filter(({ box }) => box.width > 0 && box.right > edge.right - 0.5)
    .map(({ element, box }) => `${name(element)} right ${box.right.toFixed(2)}${element.scrollWidth > element.clientWidth ? ` scrolls ${element.scrollWidth - element.clientWidth}` : ''}`).slice(0, 8);
  const bars = Array.from(pane.querySelectorAll('*')).filter((element) => element instanceof HTMLElement && element.offsetWidth - element.clientWidth > 2 && element.clientWidth > 0)
    .map((element) => `${name(element)} bar ${(element as HTMLElement).offsetWidth - element.clientWidth}`);
  const own = pane as HTMLElement;
  return `pane right ${edge.right.toFixed(2)} width ${edge.width.toFixed(2)} client ${own.clientWidth} scroll ${own.scrollWidth} offset-client ${own.offsetWidth - own.clientWidth}; past the edge: ${past.join(', ') || 'none'}; bars: ${bars.join(', ') || 'none'}`;
}

interface Box { name: string; left: number; right: number; top: number; bottom: number }
const overlaps = (a: Box, b: Box) => a.left < b.right - 0.5 && b.left < a.right - 0.5 && a.top < b.bottom - 0.5 && b.top < a.bottom - 0.5;

// A tablet held either way and a laptop with the sidebar open: the top bar keeps the field's key cap, the workspace,
// the person and Help apart, and the bulk bar takes a second line instead of pushing Clear selection out of the list.
test('bulk select at 1280, 1024, 768 and 390 px, with a mouse and a fingertip: nothing in the top bar overlaps, the workspace stays readable and the bulk bar never scrolls sideways', { tag: '@journey' }, async ({ browser, page }) => {
  test.setTimeout(180_000);
  // A long workspace name and address: they end in an ellipsis at half the bar, and the field keeps its width.
  const { workspace, email } = await signInWithThreeConversations(page, { workspaceName: 'Northwind Customer Support Europe', adminName: 'customer-support-team-lead' });
  // Enough tags that the Tags menu reaches its full height.
  for (let number = 1; number <= 15; number += 1) {
    const tag = await page.request.post(`${baseURL}/api/v1/tags`, { headers: { Origin: baseURL }, data: { name: `Bulk tag ${number}` } });
    expect(tag.status()).toBe(201);
  }
  const storageState = await page.context().storageState();
  // 500 px tall, a tablet on its side with the keyboard's bar or a short laptop window: a menu still ends inside the list.
  for (const width of [1280, 1024, 768, 390]) {
    for (const hasTouch of [false, true]) {
      const where = `${width} px, ${hasTouch ? 'fingertip' : 'mouse'}`;
      const context = await browser.newContext({ viewport: { width, height: width === 390 ? 844 : 500 }, hasTouch, storageState });
      const p = await context.newPage();
      await p.goto(`${baseURL}/`);
      await expect(p.getByRole('checkbox', { name: /^Select .*: Bulk first/ })).toBeVisible();
      expect(await p.evaluate(() => matchMedia('(pointer: coarse)').matches), `${where}: pointer`).toBe(hasTouch);

      const topBar = await p.locator('.app-topbar').evaluate((bar) => {
        const boxOf = (name: string, element: Element | null) => {
          if (!element) return null;
          const { left, right, top, bottom, width } = element.getBoundingClientRect();
          return width > 0 ? { name, left, right, top, bottom } : null;
        };
        const parts = [['title', '.topbar-title'], ['search', '.topbar-search'], ['workspace', '.identity-bar strong'], ['person', '.identity-bar span'], ['help', '.topbar-help']]
          .map(([name, selector]) => boxOf(name, bar.querySelector(selector))).filter((box) => box !== null);
        return { parts, keyCap: boxOf('key cap', bar.querySelector('.topbar-search kbd')), overflow: bar.scrollWidth - bar.clientWidth, viewport: window.innerWidth };
      });
      for (const [index, a] of topBar.parts.entries()) {
        for (const b of topBar.parts.slice(index + 1)) expect.soft(overlaps(a, b), `${where}: ${a.name} and ${b.name} overlap`).toBe(false);
        expect.soft(a.right, `${where}: ${a.name} inside the screen`).toBeLessThanOrEqual(topBar.viewport);
      }
      const search = topBar.parts.find((box) => box.name === 'search');
      const help = topBar.parts.find((box) => box.name === 'help');
      if (topBar.keyCap && search && help) {
        expect.soft(topBar.keyCap.left >= search.left && topBar.keyCap.right <= search.right, `${where}: key cap inside the field`).toBe(true);
        expect.soft(topBar.keyCap.right, `${where}: Help after the key cap`).toBeLessThanOrEqual(help.left);
      }
      expect.soft(topBar.overflow, `${where}: top bar scrolls sideways`).toBe(0);
      if (topBar.keyCap && search) expect.soft(search.right - search.left, `${where}: the field keeps its width`).toBeGreaterThanOrEqual(120);
      if (width === 1024 || width === 768) await expectIdentityVisible(p, workspace, email);

      await p.getByRole('checkbox', { name: /^Select .*: Bulk first/ }).click();
      await p.getByRole('checkbox', { name: /^Select .*: Bulk third/ }).click();
      const bar = p.getByRole('group', { name: 'Bulk actions' });
      await expect(bar.getByText(/^2 of \d+ selected$/)).toBeVisible();
      const sideways = (selector: string) => p.locator(selector).evaluate((element) => element.scrollWidth - element.clientWidth);
      expect.soft(await sideways('.bulk-bar'), `${where}: bulk bar scrolls sideways`).toBe(0);
      expect.soft(await p.locator('.list-pane').evaluate(tipsPastTheEdge), `${where}: a tip reaches past the list's edge`).toEqual([]);
      expect.soft(await sideways('.list-pane'), `${where}: list scrolls sideways; ${await p.locator('.list-pane').evaluate(whatSticksOut)}`).toBe(0);
      const clear = bar.getByRole('button', { name: 'Clear selection' });
      await clear.focus();
      expect.soft(await p.locator('.list-pane').evaluate((pane) => pane.scrollLeft), `${where}: focus scrolled the list`).toBe(0);
      const [pane, button] = await Promise.all([p.locator('.list-pane').boundingBox(), clear.boundingBox()]);
      expect.soft(pane && button && button.x >= pane.x - 0.5 && button.x + button.width <= pane.x + pane.width + 0.5, `${where}: Clear selection inside the list`).toBe(true);
      expect.soft(await p.evaluate(() => document.documentElement.scrollWidth - window.innerWidth), `${where}: page scrolls sideways`).toBeLessThanOrEqual(0);
      // Each menu of the bar opens inside the list: the list clips sideways, so a menu past its edge loses its choices.
      for (const label of ['Set status', 'Assign to', 'Tags']) {
        const summary = bar.getByLabel(label, { exact: true }).and(p.locator('summary'));
        await summary.click();
        const popover = summary.locator('xpath=following-sibling::*[contains(@class, "action-popover")]');
        await expect(popover).toBeVisible();
        const [list, menu] = await Promise.all([p.locator('.list-pane').boundingBox(), popover.boundingBox()]);
        expect.soft(list && menu && menu.x >= list.x - 0.5 && menu.x + menu.width <= list.x + list.width + 0.5, `${where}: ${label} menu inside the list`).toBe(true);
        if (width !== 390) expect.soft(list && menu && menu.y + menu.height <= list.y + list.height + 0.5, `${where}: ${label} menu ends inside the list`).toBe(true);
        await p.keyboard.press('Escape');
        await expect(popover).toBeHidden();
      }
      const [check, count] = await Promise.all([p.locator('.inbox-filters > .select-all input').boundingBox(), bar.locator('.bulk-count').boundingBox()]);
      expect.soft(check && count && Math.abs((check.y + check.height / 2) - (count.y + count.height / 2)), `${where}: select all on the count's line`).toBeLessThanOrEqual(2);
      await context.close();
    }
  }
});
