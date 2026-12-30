import { expect, test } from '@playwright/test';
import type { Locator, Page } from '@playwright/test';

// redeemLink opens a one-time link and uses it: Continue on a pairing link's page, Join <workspace> on an invite's page
// (which names the workspace and asks for a first name before it is used). Someone who is then asked for a name says Not now.
export async function redeemLink(page: Page, url: string, firstName = 'Robin'): Promise<void> {
  await page.goto(url);
  const go = page.getByRole('button', { name: /^(Continue to Colliedesk|Join .+)$/ });
  await expect(go).toBeVisible();
  const name = page.getByRole('textbox', { name: 'First name' });
  if (await name.count() > 0) await name.fill(firstName);
  await go.click();
  await expect(page).toHaveURL(`${new URL(url).origin}/`);
  await sayNotNow(page);
}

// sayNotNow answers What is your name? where the app asks it: the server says who is asked (ask_name). The question
// leaves the page once the answer is stored; a test that opens another page before that is asked again there.
export async function sayNotNow(page: Page): Promise<void> {
  await page.waitForURL((url) => url.pathname !== '/sign-in');
  const me = await page.request.get(`${new URL(page.url()).origin}/api/v1/auth/me`);
  if (((await me.json()) as { ask_name: boolean }).ask_name) {
    await page.getByRole('button', { name: 'Not now' }).click();
    await expect(page.getByRole('heading', { name: 'What is your name?' })).toBeHidden();
  }
}

// openQuickStart presses Quick start, beside the workspace name, and returns the checklist it opens under it.
export async function openQuickStart(page: Page): Promise<Locator> {
  await page.getByRole('navigation', { name: 'Main' }).getByRole('button', { name: /^Quick start/ }).click();
  const checklist = page.getByRole('dialog', { name: /^Get .+ ready$/ });
  await expect(checklist).toBeVisible();
  return checklist;
}

// expectNoRawJSON fails when the page shows an API error body instead of a sentence.
export async function expectReadablePage(page: Page): Promise<void> {
  const text = (await page.locator('body').innerText()).trim();
  expect(text.length, 'page is blank').toBeGreaterThan(0);
  expect(text).not.toMatch(/^\s*[{[]/);
  expect(text).not.toMatch(/"(code|message|error)"\s*:/);
}

// appNavigationWith finds the bar that shows the workspace name and the signed-in address. It
// does not depend on how the design lays the bar out, only on its landmark name.
export function appNavigationWith(page: Page, text: string) {
  return page.getByRole('region', { name: 'Signed in as' }).filter({ hasText: text });
}

// expectIdentityVisible proves a person can read the workspace and address. Playwright counts text
// with opacity 0 or scrolled out of the viewport as visible, so this also checks opacity, position and size.
export async function expectIdentityVisible(page: Page, ...texts: string[]): Promise<void> {
  const bar = page.getByRole('region', { name: 'Signed in as' });
  await expect(bar).toBeVisible();
  for (const text of texts) {
    const part = bar.getByText(text, { exact: true });
    await expect(part).toBeVisible();
    await expect(part).toHaveCSS('opacity', '1');
    const readable = await part.evaluate((element) => {
      const box = element.getBoundingClientRect();
      // On screen (not scrolled away) and on top: nothing, such as a sticky bar, covers it.
      const hit = document.elementFromPoint(box.left + Math.min(box.width / 2, 8), box.top + box.height / 2);
      return element.checkVisibility({ opacityProperty: true, visibilityProperty: true }) && box.width > 8 && box.height > 8
        && box.right <= window.innerWidth && box.left >= 0 && box.top >= 0 && box.bottom <= window.innerHeight
        && hit !== null && (hit === element || element.contains(hit));
    });
    expect(readable, `${text} is readable on screen`).toBe(true);
  }
}

// An answer from the API that a test expects to see in the browser, with the reason it is not a failure.
export interface ExpectedAPIError { method: string; path: RegExp; status: number; why: string }

// Every redeemLink of a pairing link asks for an invite preview first, and the API answers 401: the token is
// not an invite, so the link page stays (features/auth/redeem-route.tsx).
const pairingLinkPreview: ExpectedAPIError = {
  method: 'GET', path: /^\/api\/v1\/auth\/invite-preview$/, status: 401, why: 'a pairing link is not an invite',
};

// watchAPIErrors records every API answer of 400 or more the page receives (#796), and expectNone fails the
// test with each one as "METHOD path status". Call it before the page's first request (in beforeEach) and
// expectNone in afterEach. Requests the page abandons (a goto or an unmount cancels a fetch: net::ERR_ABORTED)
// have no answer and are normal, so they only go to the test's annotations, for diagnosis. Calls a test makes
// with page.request do not pass through the page: the test checks their status itself.
export function watchAPIErrors(page: Page, expected: ExpectedAPIError[] = []) {
  const allowed = [pairingLinkPreview, ...expected];
  const info = test.info(); // read now: a request can fail after the test ended
  const errors: string[] = [];
  const apiPath = (url: string) => {
    const path = new URL(url).pathname;
    return path.startsWith('/api/') ? path : undefined;
  };
  page.on('response', (response) => {
    const path = apiPath(response.url());
    const method = response.request().method();
    const status = response.status();
    if (path === undefined || status < 400) return;
    if (allowed.some((entry) => entry.method === method && entry.path.test(path) && entry.status === status)) return;
    errors.push(`${method} ${path} ${status}`);
  });
  page.on('requestfailed', (request) => {
    const path = apiPath(request.url());
    if (path !== undefined) info.annotations.push({ type: 'api request abandoned', description: `${request.method()} ${path} ${request.failure()?.errorText ?? ''}` });
  });
  return { expectNone: () => expect(errors, 'API answers of 400 or more the test does not expect').toEqual([]) };
}
