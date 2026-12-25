import { expect, test, type Page } from '@playwright/test';
import { servers, uniqueSuffix } from './support/cli';
import { FakeFreshdesk, recentTopics } from './support/fake-freshdesk';
import { IdentityProvider } from './support/identity-provider';
import { paid } from './support/polar';
import { signUp } from './support/signup';

// #350: a trial that imported Freshdesk reads in Results what its own history is worth, keeps the workspace
// from there, comes back from the payment to the switch off Freshdesk, and nothing is made up on the way.
const baseURL = servers.cloud;
const headers = { Origin: baseURL };
const apiKey = 'fd-e2e-history-key-never-shown';
const provider = new IdentityProvider();

// waiting is a page while the payment is not confirmed yet: it says so, and nothing on it sells the plan again.
async function waiting(page: Page) {
  await expect(page.getByRole('heading', { name: 'Confirming your payment' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Keep this workspace' })).toHaveCount(0);
  await expect(page.locator('.plan-picker')).toHaveCount(0);
}

const sideways = (page: Page) => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);

test('in your history: a trial reads its Freshdesk history in hours, opens what a number counts, keeps the workspace and starts the switch', { tag: '@journey' }, async ({ page }) => {
  // The import, then a worker tick or more to read its questions.
  test.setTimeout(300_000);
  const suffix = uniqueSuffix();
  const adminEmail = `lead-${suffix}@acme.example`;
  const fake = new FakeFreshdesk({ apiKey, agentEmail: adminEmail, fixed: true, history: true, knowledgeBase: true });
  await fake.start();
  try {
    expect((await signUp(page, provider, adminEmail, `History Desk ${suffix}`)).status()).toBe(201);
    await page.setViewportSize({ width: 1280, height: 900 });
    await page.goto(`${baseURL}/setup/import`);
    await page.getByLabel('Freshdesk address').fill('acme.freshdesk.com');
    await page.getByLabel('API key of a Freshdesk admin', { exact: true }).fill(apiKey);
    await page.getByRole('button', { name: 'Read account' }).click();
    await expect(page.getByRole('heading', { name: 'Found in acme.freshdesk.com' })).toBeVisible({ timeout: 60_000 });
    await page.getByRole('button', { name: 'Start import' }).click();
    await expect(page.getByRole('heading', { name: 'Import complete' })).toBeVisible({ timeout: 180_000 });

    // Results opens on the history; the hours show once the questions are read, without a reload. The time
    // entries of the import already say what a reply takes.
    await page.goto(`${baseURL}/results`);
    await expect(page.getByRole('tab', { name: 'In your history', selected: true })).toBeVisible();
    // By keyboard the arrows move between the two views, and the focus stays on the tabs.
    await page.getByRole('tab', { name: 'In your history' }).press('ArrowRight');
    await expect(page.getByRole('tab', { name: 'Before and after', selected: true })).toBeFocused();
    await page.keyboard.press('ArrowLeft');
    await expect(page.getByRole('tab', { name: 'In your history', selected: true })).toBeFocused();
    const view = page.getByRole('tabpanel', { name: 'In your history' });
    const conclusion = view.getByRole('heading', { level: 2, name: /^About [\d,.]+ hours a month off your team$/ });
    await expect(conclusion).toBeVisible({ timeout: 120_000 });
    const fromEntries = await conclusion.textContent();
    // The days named are the days from the first date to the last: the difference, or one more, both ends counted.
    const source = await view.getByText(/^An estimate from \d+ days of Freshdesk, /).textContent();
    const [, days, from, to] = source!.match(/from (\d+) days of Freshdesk, (.+) – (.+)$/)!;
    const at = (day: string) => Date.parse(`${day.replace(/, \d{4}$/, '')}, ${new Date().getUTCFullYear()} UTC`);
    const between = Math.round((at(to!) - at(from!)) / 86_400_000);
    expect([0, 1]).toContain(Number(days) - ((between + 365) % 365));
    // Of 300 tickets: 90 ask what an article written since answers; 120 ask what an older article did not stop,
    // so no article hours are counted for them; 90 ask what has no article.
    await expect(view.getByRole('row', { name: /^Questions an article answers/ })).toContainText('90 tickets in 76 days');
    await expect(view.getByText('120 tickets ask a question that already has an article, so no article hours are counted for them.')).toBeVisible();
    await expect(view.getByText('90 tickets repeat a question with no article yet.')).toBeVisible();
    await expect(view.getByRole('row').filter({ hasText: recentTopics[0] })).toContainText('Article exists, still asked');
    await expect(view.getByRole('row').filter({ hasText: recentTopics[1] })).toContainText('Published');

    // The person types their own minutes: the total follows.
    await view.getByRole('button', { name: 'Change', exact: true }).first().click();
    await view.getByLabel('Minutes your team spends on one reply').fill('6');
    await view.getByRole('button', { name: 'Save' }).first().click();
    await expect(conclusion).not.toHaveText(fromEntries!);
    // 90 tickets in 76 days are 36 a month; 6 minutes each.
    await expect(conclusion).toHaveText('About 3.6 hours a month off your team');
    await expect(view.getByRole('button', { name: 'Use the measured 30 min' })).toBeVisible();

    // A number opens the conversations it counts, and no other.
    const question = view.getByRole('row').filter({ hasText: recentTopics[1] });
    const count = question.getByRole('link', { name: new RegExp(`^\\d+ tickets: ${recentTopics[1]}$`) });
    const counted = Number(await count.textContent());
    expect(counted).toBeGreaterThan(1);
    await count.click();
    await expect(page).toHaveURL(/result=/);
    await expect(page.getByRole('button', { name: `Status: All statuses, ${counted}` })).toBeVisible();
    await page.goBack();

    // Keep this workspace: the plan is chosen in place, and the payment comes back to this view.
    const workspaceID = (await (await page.request.get(`${baseURL}/api/v1/auth/me`, { headers })).json() as { workspace: { id: string } }).workspace.id;
    let asked: unknown;
    await page.route('**/api/v1/billing/checkout', async (route) => {
      asked = route.request().postDataJSON();
      // The stand-in for Polar's page: it never says it loaded inside the app, so it opens in this tab and, here, is the way back.
      await route.fulfill({ json: { url: `${baseURL}/results?view=history&checkout=success` } });
    });
    await page.getByRole('button', { name: 'Keep this workspace' }).click();
    const dialog = page.getByRole('dialog', { name: 'Keep this workspace' });
    await expect(dialog.getByRole('heading', { level: 3, name: 'Founding' })).toBeVisible();
    await dialog.getByRole('button', { name: 'Continue to payment' }).click();
    await expect(page).toHaveURL(/checkout=success/, { timeout: 30_000 });
    expect(asked).toEqual({ plan: 'founding', return_to: 'results' });
    await waiting(page);

    // The provider has not confirmed yet, and no way back sells the plan again: a number and Back to Reports, the
    // inbox and Reports, a reload without checkout in the address, another browser tab, the billing page.
    await view.getByRole('row', { name: /^Questions an article answers/ }).getByRole('link').click();
    await page.getByRole('link', { name: 'Back to Reports' }).click();
    await waiting(page);
    await page.getByRole('link', { name: 'Inbox' }).first().click();
    await page.getByRole('link', { name: 'Reports' }).first().click();
    await waiting(page);
    await page.goto(`${baseURL}/results`);
    await waiting(page);
    const other = await page.context().newPage();
    await other.goto(`${baseURL}/results`);
    await waiting(other);
    await other.goto(`${baseURL}/settings/billing`);
    await waiting(other);
    await other.close();

    await paid(page, workspaceID);
    await expect(view.getByRole('heading', { level: 2, name: 'Switch from Freshdesk' })).toBeVisible({ timeout: 30_000 });
    await expect(view.getByText('1 of 6 done')).toBeVisible();
    await expect(view.getByRole('heading', { level: 3, name: /Done:/ })).toHaveCount(1);
    expect(await sideways(page)).toBeLessThanOrEqual(0);

    // The same on a phone: nothing runs off the side.
    await page.setViewportSize({ width: 390, height: 844 });
    await expect(view.getByRole('heading', { level: 2, name: 'Switch from Freshdesk' })).toBeVisible();
    expect(await sideways(page)).toBeLessThanOrEqual(0);
  } finally {
    await fake.stop();
  }
});
