import { expect, test } from '@playwright/test';
import { createWorkspace, psql, servers, uniqueSuffix } from './support/cli';
import { redeemLink } from './support/browser';
import { IdentityProvider } from './support/identity-provider';
import { signUp } from './support/signup';

// docs/user/knowledge-base.md "Link an article in a reply". The reply is sent as it is stored, as
// text/plain (server/internal/email/compose_article_link_test.go); delivering it over SMTP is the
// email channel journey's (onboarding-email.spec.ts).
const baseURL = servers.main;

test('knowledge base: Articles in the reply box links a published article as its title and address on lines of their own, and the address opens it', async ({ page }) => {
  const suffix = uniqueSuffix();
  await redeemLink(page, createWorkspace(`Links Desk ${suffix}`, `admin-${suffix}@acme.example`, baseURL));
  const headers = { Origin: baseURL };
  const collection = await page.request.post(`${baseURL}/api/v1/kb/collections`, { headers, data: { name: 'Guides' } });
  expect(collection.status()).toBe(201);
  const title = `Reset your password ${suffix}`;
  const created = await page.request.post(`${baseURL}/api/v1/kb/articles`, {
    headers, data: { collection_id: (await collection.json() as { id: string }).id, title, body_md: 'Open **Settings**, then *Password*.', status: 'published' },
  });
  expect(created.status()).toBe(201);
  const { url } = await created.json() as { url: string };
  expect(url).toMatch(new RegExp(`^${baseURL}/help/[a-z0-9-]+/a/1-reset-your-password-`));
  const contact = await page.request.post(`${baseURL}/api/v1/contacts`, { headers, data: { name: 'Lan Customer', email: `lan-${suffix}@customer.example` } });
  expect(contact.status()).toBe(201);
  const conversation = await page.request.post(`${baseURL}/api/v1/conversations`, { headers, data: { subject: `Locked out ${suffix}`, contact_id: (await contact.json() as { id: string }).id } });
  expect(conversation.status()).toBe(201);
  const { id } = await conversation.json() as { id: string };

  await page.goto(`${baseURL}/conversations/${id}`);
  const body = page.getByLabel('Message body').last();
  await expect(body).toBeEnabled();
  await body.fill('Hi Lan, these steps help:\n\nBest regards');

  // While the help center is off nothing is public: the list says why and leads an admin to Settings.
  const articles = page.getByRole('button', { name: 'Articles' });
  await articles.click();
  const picker = page.getByRole('dialog', { name: 'Articles' });
  await expect(picker.getByText('The help center is off, so no article has a public page to link to.')).toBeVisible();
  await expect(picker.getByRole('button', { name: 'Open help center settings' })).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(picker).toBeHidden();
  await expect(body).toBeFocused();

  const on = await page.request.put(`${baseURL}/api/v1/help-center`, { headers, data: { enabled: true, title: '', locale: 'en' } });
  expect(on.status()).toBe(200);

  // From the keyboard: open the list, search at once, Enter puts the link where the cursor is.
  await body.evaluate((field: HTMLTextAreaElement) => field.setSelectionRange('Hi Lan, these steps help:\n'.length, 'Hi Lan, these steps help:\n'.length));
  await articles.focus();
  await page.keyboard.press('Enter');
  await page.getByRole('combobox', { name: 'Search published articles' }).fill('password');
  await expect(picker.getByRole('option', { name: title, selected: true })).toBeVisible();
  await page.keyboard.press('Enter');
  await expect(picker).toBeHidden();
  await expect(body).toBeFocused();
  const sent = `Hi Lan, these steps help:\n${title}\n${url}\nBest regards`;
  await expect(body).toHaveValue(sent);

  await page.getByRole('button', { name: 'Send reply' }).click();
  await expect(body).toHaveValue('');
  // What is stored is what the mail carries: the title and the address on lines of their own, no Markdown.
  const timeline = await (await page.request.get(`${baseURL}/api/v1/conversations/${id}/messages`)).json() as { items: Array<{ kind: string; body: string }> };
  expect(timeline.items.filter((message) => message.kind === 'outgoing').map((message) => message.body)).toEqual([sent]);

  // The address in the reply is the article on the public help center.
  const article = await page.request.get(url);
  expect(article.status()).toBe(200);
  expect(await article.text()).toContain(title);
});

// A workspace with two help centers: the link is on the one the conversation came in through, and an article it does
// not show goes in as its text (docs/user/knowledge-base.md "Link an article in a reply").
test('knowledge base: a reply links an article on the help center the conversation came through, and puts in the text of one it does not show', async ({ page }) => {
  const suffix = uniqueSuffix();
  await redeemLink(page, createWorkspace(`Two Centers ${suffix}`, `admin-${suffix}@acme.example`, baseURL));
  const headers = { Origin: baseURL };
  const post = async (path: string, data: unknown) => {
    const response = await page.request.post(`${baseURL}${path}`, { headers, data });
    expect(response.status(), await response.text()).toBe(201);
    return await response.json() as { id: string; url: string };
  };
  expect((await page.request.put(`${baseURL}/api/v1/help-center`, { headers, data: { enabled: true, title: 'Main', locale: 'en' } })).status()).toBe(200);
  const hardware = await post('/api/v1/help-centers', { name: 'Hardware', handle: 'hardware', locale: 'en', enabled: true });
  const collection = async (name: string, on?: string) => (await post('/api/v1/kb/collections', { name, ...(on && { help_center_ids: [on] }) })).id;
  const cable = await post('/api/v1/kb/articles', { collection_id: await collection('Cables', hardware.id), title: `Replace a cable ${suffix}`, body_md: 'Unplug it first.', status: 'published' });
  const invoice = await post('/api/v1/kb/articles', { collection_id: await collection('Billing'), title: `Read an invoice ${suffix}`, body_md: 'The total is at the top.', status: 'published' });
  const contact = await post('/api/v1/contacts', { name: 'Lan Customer', email: `lan-${suffix}@customer.example` });
  const conversation = await post('/api/v1/conversations', { subject: `Cable ${suffix}`, contact_id: contact.id });
  psql(`UPDATE conversations SET help_center_id='${hardware.id}' WHERE id='${conversation.id}'`);

  await page.goto(`${baseURL}/conversations/${conversation.id}`);
  const body = page.getByLabel('Message body').last();
  await expect(body).toBeEnabled();
  const articles = page.getByRole('button', { name: 'Articles' });
  const picker = page.getByRole('dialog', { name: 'Articles' });
  await articles.click();
  await picker.getByRole('option', { name: `Replace a cable ${suffix}` }).click();
  const [, address] = (await body.inputValue()).split('\n');
  expect(address).toBe(cable.url.replace('/a/', '/hardware/a/'));
  // The customer's browser opens it.
  const opened = await page.request.get(address);
  expect(opened.status()).toBe(200);
  expect(await opened.text()).toContain('Unplug it first.');

  await body.fill('');
  await articles.click();
  const other = picker.getByRole('option', { name: `Read an invoice ${suffix}` });
  await expect(other).toHaveAccessibleDescription('Inserts its text: not on this conversation’s help center.');
  await other.click();
  await expect(body).toHaveValue('The total is at the top.');
  expect((await page.request.get(invoice.url.replace('/a/', '/hardware/a/'))).status()).toBe(404);
});

// docs/user/help-center-requests.md "Articles for signed-in customers": an article for signed-in customers has a page
// only customers who signed in on the help center read. While no help center it is on takes Customer requests nobody
// can sign in: the editor says so and leads to that switch, and a reply takes the article's text. Once requests are on,
// the warning goes and a reply links the article. On the cloud server: turning requests on needs a server that sends mail.
const provider = new IdentityProvider();
test('knowledge base: an article for signed-in customers says nobody can read it until Customer requests is on, then a reply links it', async ({ page }) => {
  test.setTimeout(120_000);
  const baseURL = servers.cloud;
  const suffix = uniqueSuffix();
  expect((await signUp(page, provider, `owner-${suffix}@acme.example`, `e2e-members-${suffix}`)).status()).toBe(201);
  await page.setViewportSize({ width: 1280, height: 900 });
  const headers = { Origin: baseURL };
  expect((await page.request.put(`${baseURL}/api/v1/help-center`, { headers, data: { enabled: true, title: '', locale: 'en' } })).status()).toBe(200);
  const collection = await page.request.post(`${baseURL}/api/v1/kb/collections`, { headers, data: { name: 'Partners' } });
  expect(collection.status()).toBe(201);
  const title = `Distributor credit notes ${suffix}`;
  const created = await page.request.post(`${baseURL}/api/v1/kb/articles`, {
    headers, data: { collection_id: (await collection.json() as { id: string }).id, title, body_md: 'Credit notes show on your next invoice.', status: 'published', visibility: 'signed_in' },
  });
  expect(created.status()).toBe(201);
  const article = await created.json() as { id: string; url: string; visibility_warning: string | null };
  expect(article.visibility_warning).toMatch(/turn on Customer requests\.$/);

  // The editor: the choice is checked, its tip is beside its name, and the warning leads to the switch.
  await page.goto(`${baseURL}/knowledge/articles/${article.id}`);
  const box = page.getByRole('radiogroup', { name: 'Who can see this' });
  await expect(box.getByRole('radio', { name: /^Signed-in customers/ })).toBeChecked();
  await expect(box.getByRole('radio')).toHaveCount(4);
  await expect(box.getByRole('button', { name: 'About Signed-in customers', exact: true })).toBeVisible();
  const side = page.locator('.kb-visibility-box');
  await expect(side.locator('.warning-note')).toContainText(article.visibility_warning!);
  await expect(side.getByRole('link', { name: /^Open .+ settings$/ })).toHaveAttribute('href', '/knowledge/settings#help-center-requests-heading');

  // The list: Who can see keeps it, and its row says who.
  await page.goto(`${baseURL}/knowledge`);
  await page.getByRole('combobox', { name: 'Who can see', exact: true }).selectOption({ label: 'Signed-in customers' });
  await expect(page).toHaveURL(/visibility=signed_in/);
  const row = page.locator('li').filter({ hasText: title });
  await expect(row.getByText('Signed-in customers', { exact: true })).toBeVisible();

  const contact = await page.request.post(`${baseURL}/api/v1/contacts`, { headers, data: { name: 'Lan Customer', email: `lan-${suffix}@customer.example` } });
  expect(contact.status()).toBe(201);
  const conversation = await page.request.post(`${baseURL}/api/v1/conversations`, { headers, data: { subject: `Credit ${suffix}`, contact_id: (await contact.json() as { id: string }).id } });
  expect(conversation.status()).toBe(201);
  const { id } = await conversation.json() as { id: string };

  // Nobody can sign in yet: the reply takes the article's text.
  await page.goto(`${baseURL}/conversations/${id}`);
  const body = page.getByLabel('Message body').last();
  await expect(body).toBeEnabled();
  const articles = page.getByRole('button', { name: 'Articles' });
  await articles.click();
  const picker = page.getByRole('dialog', { name: 'Articles' });
  const option = picker.getByRole('option', { name: title });
  await expect(option).toHaveAccessibleDescription('Signed-in customers Inserts its text: this customer can’t sign in to read it.');
  await option.click();
  await expect(body).toHaveValue('Credit notes show on your next invoice.');
  await body.fill('');

  // Customer requests on (replies leave by the email channel): the reply links the article.
  expect((await page.request.put(`${baseURL}/api/v1/channels/email`, { headers, data: { support_address: `support-${suffix}@acme.example` } })).status()).toBe(200);
  const centers = await (await page.request.get(`${baseURL}/api/v1/help-centers`)).json() as { help_centers: Array<{ id: string; primary: boolean }> };
  const primary = centers.help_centers.find((center) => center.primary)!;
  expect((await page.request.patch(`${baseURL}/api/v1/help-centers/${primary.id}`, { headers, data: { request_form: true } })).status()).toBe(200);
  await articles.click();
  await expect(option).toHaveAccessibleDescription('Signed-in customers Links to a page the customer reads after signing in.');
  await option.click();
  await expect(body).toHaveValue(`${title}\n${article.url}`);

  await page.goto(`${baseURL}/knowledge/articles/${article.id}`);
  await expect(box.getByRole('radio', { name: /^Signed-in customers/ })).toBeChecked();
  await expect(side.locator('.warning-note')).toHaveCount(0);
});
