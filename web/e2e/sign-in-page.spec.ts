import { expect, test } from '@playwright/test';
import type { Page } from '@playwright/test';
import { servers, uniqueSuffix } from './support/cli';
import { clerkHost, fakeClerk, keyedForClerk, signInByCode } from './support/fake-clerk';
import { IdentityProvider } from './support/identity-provider';

// docs/user/sign-in.md "Create a workspace": the cloud sign-in page as the website's links open it.
// Clerk's own form loads from the network and is not part of this page test: where a test goes past the email, a
// stand-in signs the email in (support/fake-clerk.ts).
const baseURL = servers.cloud;

const sidewaysScroll = (page: Page) => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);

for (const viewport of [{ width: 1440, height: 900 }, { width: 768, height: 1024 }, { width: 390, height: 844 }]) {
  test(`the trial link titles the page for a new team, with one h1 and no sideways scroll (${viewport.width}px)`, async ({ page }) => {
    await page.setViewportSize(viewport);
    await page.goto(`${baseURL}/sign-in?intent=trial`);
    await expect(page.getByRole('heading', { level: 1, name: 'Start your free trial' })).toBeVisible();
    await expect(page.getByRole('link', { name: 'What general availability guarantees' })).toBeVisible();
    await expect(page.getByRole('link', { name: 'Service status' })).toHaveAttribute('href', 'https://status.colliedesk.com');
    await expect(page.getByRole('heading', { level: 1 })).toHaveCount(1);
    expect(await sidewaysScroll(page)).toBe(0);
  });
}

// The page's own form stands until a person touches it: nothing of Clerk is downloaded before (#268,
// docs/internals/auth.md). No stand-in here: Clerk's library would download from the key's host, which is refused.
test.describe('on a phone', () => {
  test.use({ viewport: { width: 390, height: 844 }, hasTouch: true });
  test('nothing of Clerk is downloaded until the email field is touched', async ({ page }) => {
    await keyedForClerk(page);
    await page.route(`https://${clerkHost}/**`, (route) => route.abort());
    const clerkRequests: string[] = [];
    page.on('request', (request) => {
      const { hostname, pathname } = new URL(request.url());
      if (hostname === clerkHost || /\/assets\/cloud-sign-in-[^/]+\.js$/.test(pathname)) clerkRequests.push(request.url());
    });
    await page.goto(`${baseURL}/sign-in?intent=trial`);
    await expect(page.getByRole('button', { name: 'Continue with Google' })).toBeVisible();
    await page.waitForLoadState('networkidle');
    expect(clerkRequests).toEqual([]);
    await page.getByRole('textbox', { name: 'Email address' }).focus();
    await expect.poll(() => clerkRequests.length).toBeGreaterThan(0);
  });
});

test('after a Founding link, "Log in" in the same tab opens a sign-in, not Join Founding', async ({ page }) => {
  await page.goto(`${baseURL}/sign-in?buy=founding`);
  await expect(page.getByRole('heading', { level: 1, name: 'Join Founding' })).toBeVisible();
  // The identity provider comes back to the same address: still the buyer's page.
  await page.reload();
  await expect(page.getByRole('heading', { level: 1, name: 'Join Founding' })).toBeVisible();
  await page.goto(`${baseURL}/sign-in`);
  await expect(page.getByRole('heading', { level: 1, name: 'Sign in to Colliedesk' })).toBeVisible();
  expect(await page.evaluate(() => window.sessionStorage.getItem('colliedesk.checkout-intent'))).toBeNull();
});

// #602: a live Clerk session (or a return from Google) loads Clerk with the page. An ad blocker or a network that
// cannot reach Clerk then left the loading shape there for good.
test('when Clerk is needed at once and cannot load, the page stays and the form says so, with a retry', async ({ page }) => {
  // Clerk waits 15 seconds for its script before it gives up: the page's clock moves past them.
  await page.clock.install();
  await keyedForClerk(page);
  await page.context().addCookies([{ name: '__client_uat', value: '1766600000', url: baseURL }]);
  let scriptRequests = 0;
  await page.route(`https://${clerkHost}/**`, (route) => { scriptRequests += 1; return route.abort('blockedbyclient'); });
  await page.goto(`${baseURL}/sign-in?intent=trial`);

  const notLoaded = page.getByRole('alert').filter({ hasText: 'Sign-in could not load.' });
  await expect.poll(() => scriptRequests).toBeGreaterThan(0);
  await expect(notLoaded).toHaveCount(0);
  await page.clock.fastForward(16_000);
  await expect(notLoaded).toBeVisible();
  await expect(page.getByRole('heading', { level: 1, name: 'Start your free trial' })).toBeVisible();
  await expect(page.getByRole('link', { name: 'Service status' })).toBeVisible();

  const before = scriptRequests;
  await page.getByRole('button', { name: 'Try again' }).click();
  await expect.poll(() => scriptRequests).toBeGreaterThan(before);
  await page.clock.fastForward(16_000);
  await expect(notLoaded).toBeVisible();
});

// The e2e server's key names no Clerk host, so Clerk's library throws as soon as the form is touched (#602).
test('a key Clerk refuses says sign-in is not set up in the form\'s place, and the page around it stays', async ({ page }) => {
  await page.goto(`${baseURL}/sign-in?intent=trial`);
  await page.getByRole('textbox', { name: 'Email address' }).focus();
  await expect(page.getByRole('alert')).toHaveText('Sign-in is not set up correctly on this server. Ask the person who runs it.');
  await expect(page.getByRole('heading', { level: 1, name: 'Start your free trial' })).toBeVisible();
  await expect(page.getByText('Something went wrong')).toHaveCount(0);
});

// On a touch screen, a tablet too, every link beside the form is a 44px target, the one-word ones (Pricing, Terms)
// included, and the lines they sit in keep their height and their words.
for (const viewport of [{ width: 1024, height: 768 }, { width: 768, height: 1024 }, { width: 390, height: 844 }]) {
  test.describe(`on a ${viewport.width}px touch screen`, () => {
    test.use({ viewport, hasTouch: true });
    test('the brand side and the terms line offer tap-sized links without taller lines', async ({ page }) => {
      await page.goto(`${baseURL}/sign-in?intent=trial`);
      await expect(page.getByRole('link', { name: 'Pricing' })).toBeVisible();
      await expect(page.getByRole('link', { name: 'Terms' })).toBeVisible();
      // The status and consent lines come with the sign-in chunk; measure once both have their links.
      await expect(page.locator('.signin-status a').first()).toBeVisible();
      await expect(page.locator('.signin-consent a').first()).toBeVisible();
      // Read again until both lines are there: the form beside them can render once more as its script settles.
      let sizes: { name: string | null; width: number; height: number }[] = [];
      await expect.poll(async () => {
        sizes = await page.locator('.signin-status a, .signin-consent a').evaluateAll((links) => links.map((link) => {
          const box = link.getBoundingClientRect();
          return { name: link.textContent, width: Math.round(box.width), height: Math.round(box.height) };
        }));
        return sizes.length;
      }).toBeGreaterThanOrEqual(4);
      for (const size of sizes) {
        expect(size.width, `${size.name} width`).toBeGreaterThanOrEqual(44);
        expect(size.height, `${size.name} height`).toBeGreaterThanOrEqual(44);
      }
      // The tap area adds no room: each line keeps its height and its words stay where they are without it.
      const layout = await page.locator('.signin-status, .signin-consent').evaluateAll((paragraphs) => paragraphs.map((paragraph) => {
        const links = Array.from(paragraph.querySelectorAll('a'));
        const wordsLeft = (link: Element) => { const range = document.createRange(); range.selectNodeContents(link); return Math.round(range.getClientRects()[0].left); };
        const measure = () => ({ height: paragraph.getBoundingClientRect().height, lefts: links.map(wordsLeft) });
        const now = measure();
        for (const link of links) link.style.cssText = 'display: inline; padding: 0; margin: 0; min-width: 0';
        const plain = measure();
        for (const link of links) link.removeAttribute('style');
        return { now, plain, text: paragraph.textContent };
      }));
      for (const line of layout) {
        expect(line.now.height, `${line.text} keeps its height`).toBeLessThanOrEqual(line.plain.height + 1);
        expect(line.now.lefts, `${line.text} keeps its words in place`).toEqual(line.plain.lefts);
      }
      expect(await sidewaysScroll(page)).toBe(0);
    });
  });
}

// The page after the code (#267), at each width people use: one title that takes the focus, the email step's words
// gone, role and source one under the other, every control a fingertip tall on touch, no sideways scroll.
const provider = new IdentityProvider();

// The form is as tall as Clerk's own first step, so nothing moves when Clerk takes its place, and what it says
// about a bad address moves no button (#268).
for (const { viewport, touch, height } of [
  { viewport: { width: 1280, height: 800 }, touch: false, height: 339 },
  { viewport: { width: 1024, height: 768 }, touch: true, height: 393 },
  { viewport: { width: 768, height: 1024 }, touch: true, height: 393 },
  { viewport: { width: 390, height: 844 }, touch: true, height: 393 },
]) {
  test.describe(`the quick form at ${viewport.width}px${touch ? ' (touch)' : ''}`, () => {
    test.use({ viewport, hasTouch: touch });
    test(`is ${height} px tall and says what is wrong with an address without moving a button`, async ({ page }) => {
      // The touch of the email field loads Clerk, which the stand-in answers for.
      await fakeClerk(page, provider);
      await page.goto(`${baseURL}/sign-in?intent=trial`);
      const form = page.locator('form.signin-start');
      const google = page.getByRole('button', { name: 'Continue with Google' });
      const submit = page.getByRole('button', { name: 'Continue', exact: true });
      await expect(submit).toBeVisible();
      const boxes = async () => Promise.all([form, google, submit].map(async (element) => {
        const box = (await element.boundingBox())!;
        return { y: Math.round(box.y), height: Math.round(box.height) };
      }));
      const before = await boxes();
      expect(Math.abs(before[0].height - height), `form height ${before[0].height}`).toBeLessThanOrEqual(1);
      for (const [name, value, words] of [['empty', '', 'Enter your work email.'], ['wrong', 'maria@northwind', 'Use a full address, like you@company.com.']]) {
        await page.getByRole('textbox', { name: 'Email address' }).fill(value);
        await submit.click();
        await expect(page.locator('#signin-email-error'), name).toHaveText(words);
        // A key rises a pixel under the mouse; the form is measured with the mouse away from it.
        await page.mouse.move(0, 0);
        expect(await boxes(), name).toEqual(before);
      }
      expect(await sidewaysScroll(page)).toBe(0);
    });
  });
}

for (const { viewport, touch } of [
  { viewport: { width: 1280, height: 800 }, touch: false },
  { viewport: { width: 1024, height: 768 }, touch: true },
  { viewport: { width: 768, height: 1024 }, touch: true },
  { viewport: { width: 390, height: 844 }, touch: true },
]) {
  test.describe(`naming the workspace at ${viewport.width}px${touch ? ' (touch)' : ''}`, () => {
    test.use({ viewport, hasTouch: touch });
    test('the page after the code has one title, no code wording and controls of a usable size', async ({ page }) => {
      await fakeClerk(page, provider);
      await page.goto(`${baseURL}/sign-in?intent=trial`);
      await signInByCode(page, `naming-${uniqueSuffix()}@example.com`);
      await expect(page.getByRole('heading', { level: 1, name: 'Create your workspace' })).toBeFocused();
      await expect(page.getByRole('heading')).toHaveCount(1);
      await expect(page.getByText(/one-time code|same form signs you in|one-time link/)).toHaveCount(0);
      const role = await page.getByRole('combobox', { name: 'What is your role?' }).boundingBox();
      const source = await page.getByRole('combobox', { name: 'Where did you hear about Colliedesk?' }).boundingBox();
      expect(source!.y, 'source under role').toBeGreaterThan(role!.y + role!.height);
      if (touch) {
        const controls = page.locator('.cloud-signup .check-row, .cloud-signup select, .cloud-signup input:not([type=radio]), .cloud-signup button');
        const heights = await controls.evaluateAll((all) => all.map((control) => ({ name: control.textContent || control.getAttribute('name') || control.tagName, height: Math.round(control.getBoundingClientRect().height) })));
        expect(heights.length).toBeGreaterThanOrEqual(10);
        for (const { name, height } of heights) expect(height, `${name} height`).toBeGreaterThanOrEqual(44);
      }
      expect(await sidewaysScroll(page)).toBe(0);
    });
  });
}
