import { expect, test } from '@playwright/test';
import type { Browser, Frame, Page } from '@playwright/test';
import { redeemLink } from './support/browser';
import { createWorkspace, servers, uniqueSuffix } from './support/cli';
import { IdentityProvider } from './support/identity-provider';
import { waitForMail } from './support/mailpit';
import { signUp } from './support/signup';
import { aSite, openWidget } from './support/site';

// Live chat (#124, docs/user/help-chat.md "Answer live"): a visitor on the company's own site asks for a person
// in the help chat's widget, a person of the team answers in the inbox while the visitor is there, and once the
// visitor leaves the next reply goes by email. The mail and cloud servers count a visitor as gone 6 s after their
// chat last asked and email a reply the chat did not show after 10 s (playwright.config.ts, liveWindows), so
// nothing here sleeps for the shipped 40 s and 2 minutes. These servers have no AI provider: the chat opens on
// Talk to a person (AI answers off).

const provider = new IdentityProvider();

interface Desk { widget: string; channel: string }

// aLiveDesk turns the workspace's help center on with a help chat channel for site, then has the admin turn
// Answer live on from Settings → Help chat: the Hands over row, then its switch.
async function aLiveDesk(page: Page, baseURL: string, site: string, support: string): Promise<Desk> {
  const headers = { Origin: baseURL };
  const call = async (method: 'post' | 'put', path: string, data: unknown, status: number) => {
    const response = await page.request[method](`${baseURL}${path}`, { headers, data });
    expect(response.status(), `${method} ${path}: ${await response.text()}`).toBe(status);
    return response.json() as Promise<{ id: string }>;
  };
  await call('put', '/api/v1/help-center', { enabled: true, title: 'Shop Help', locale: 'en' }, 200);
  const center = await (await page.request.get(`${baseURL}/api/v1/help-center`)).json() as { url: string };
  // Replies go on by email once the visitor leaves: the workspace's support address sends them.
  await call('put', '/api/v1/channels/email', { support_address: support }, 200);
  const channel = await call('post', '/api/v1/channels', { type: 'help_chat', config: { greeting: 'Hi! We are here.', suggestions: [], widget_origins: [site] } }, 201);
  // The channel's old address opens Settings → Help chat on it (#405); Answer live is in its Hands over row.
  await page.goto(`${baseURL}/settings/channels/${channel.id}`);
  await expect(page).toHaveURL(`${baseURL}/settings/help-chat?channel=${channel.id}`);
  await page.getByRole('button', { name: /^Hands over/ }).click();
  const live = page.getByRole('switch', { name: /^Answer live on / });
  await expect(live).not.toBeChecked();
  const saved = page.waitForResponse((response) => response.request().method() === 'PATCH' && response.url().endsWith(`/api/v1/channels/${channel.id}`));
  await live.check();
  expect((await saved).status()).toBe(200);
  await expect(page.getByText('Saved', { exact: true }).first()).toBeVisible();
  await expect(live).toBeChecked();
  return { widget: `${center.url.replace(/\/$/, '')}/chat/widget.js`, channel: channel.id };
}

// The visitor's side: open the widget on the site, write, and give an email in the card the chat asks with.
async function visitorAsks(browser: Browser, site: string, question: string, email: string) {
  const visitor = await browser.newPage();
  await visitor.goto(site);
  const chat = await openWidget(visitor);
  await chat.getByRole('textbox', { name: 'Your message' }).fill(question);
  await chat.getByRole('button', { name: 'Send message' }).click();
  await expect(chat.locator('.bot').filter({ hasText: /Connecting you with the .* team\./ })).toBeVisible();
  await chat.getByRole('textbox', { name: /^Email/ }).fill(email);
  await chat.getByRole('button', { name: 'Send', exact: true }).click();
  await expect(chat.locator('.bot').filter({ hasText: `If you leave, the reply comes by email to ${email}.` })).toBeVisible();
  return { visitor, chat };
}

// reply writes in the open conversation's reply box and sends it.
async function reply(page: Page, text: string) {
  await page.getByLabel('Message body').last().fill(text);
  await page.getByRole('button', { name: 'Send reply' }).click();
}

// within2s measures from now until check passes, and fails past 2 seconds: the time the journey promises.
async function within2s(check: () => Promise<void>): Promise<number> {
  const started = Date.now();
  await check();
  const took = Date.now() - started;
  expect(took, 'delivered within 2 s').toBeLessThanOrEqual(2_000);
  return took;
}

async function openWaitingChat(page: Page, baseURL: string, question: string) {
  await page.goto(baseURL);
  const row = page.getByRole('button', { name: new RegExp(question.slice(0, 20)) });
  // The list marks the visitor waiting in the live chat.
  await expect(row.locator('.live-mark')).toHaveText(/Waiting (now|\d+ min)/, { timeout: 30_000 });
  await row.click();
  await expect(page.locator('.live-line')).toHaveText(/is waiting in the chat/);
}

async function agentSeesInChat(chat: Frame, text: string) {
  await expect(chat.locator('p.p').filter({ hasText: text })).toBeVisible({ timeout: 2_000 });
}

test('live chat: a visitor asks for a person, an agent answers live in the inbox, the visitor leaves and the next reply arrives by email', { tag: '@journey' }, async ({ page, browser }) => {
  test.setTimeout(180_000);
  const baseURL = servers.mail;
  const suffix = uniqueSuffix();
  const site = await aSite();
  try {
    const workspace = createWorkspace(`Live Desk ${suffix}`, `admin-${suffix}@shop.example`, baseURL);
    await redeemLink(page, workspace);
    const desk = await aLiveDesk(page, baseURL, site.origin, `support-${suffix}@shop.example`);
    site.show(desk.widget, desk.channel);
    // The agent's inbox is open: someone of the team is around, so the visitor waits for a person.
    await page.goto(baseURL);
    const customer = `visitor-${suffix}@customer.example`;
    const question = `My parcel ${suffix} has not arrived`;
    const { visitor, chat } = await visitorAsks(browser, site.origin, question, customer);

    await openWaitingChat(page, baseURL, question);
    // The agent answers; the visitor reads it in the widget without reloading, within 2 s.
    const first = `Hi! Checking parcel ${suffix} now.`;
    await reply(page, first);
    const toVisitor = await within2s(() => agentSeesInChat(chat, first));
    await expect(chat.locator('.event-line').filter({ hasText: /joined$/ })).toBeVisible();
    const timeline = page.getByRole('region', { name: /timeline/i });
    await expect(timeline.locator('.chat-group[data-side="team"]').getByText(first)).toBeVisible();
    await expect(timeline.getByText(/^(In chat · not seen yet|Seen in chat)$/)).toBeVisible();
    await expect(timeline.getByText('Seen in chat')).toBeVisible({ timeout: 15_000 });

    // The visitor writes back; the agent reads it in the open timeline within 2 s.
    const back = `Thanks, the tracking says ${suffix} is stuck.`;
    await chat.getByRole('textbox', { name: 'Your message' }).fill(back);
    const sent = Date.now();
    await chat.getByRole('button', { name: 'Send message' }).click();
    await expect(timeline.locator('.chat-group[data-side="customer"]').getByText(back)).toBeVisible({ timeout: 2_000 });
    const toAgent = Date.now() - sent;
    expect(toAgent).toBeLessThanOrEqual(2_000);
    const measured = `agent → visitor ${toVisitor} ms, visitor → agent ${toAgent} ms`;
    test.info().annotations.push({ type: 'delivery', description: measured });
    console.log(`live chat delivery: ${measured}`);

    // The visitor closes the page: the line under the title says the next reply goes by email.
    await visitor.close();
    await expect(page.locator('.live-line')).toContainText(`· Replies go by email to ${customer}`, { timeout: 30_000 });
    const later = `Your parcel ${suffix} is back on its way.`;
    await reply(page, later);
    const mail = await waitForMail(customer, 30_000, suffix);
    expect(mail.text).toContain(later);
    // The email threads with the conversation: the same subject and a reference to it.
    expect(mail.subject).toMatch(/^Re: /);
    expect(mail.headers['Message-Id']?.[0] ?? mail.headers['Message-ID']?.[0]).toMatch(/^<[^<>@\s]+@[^<>\s]+>$/);
    await expect(timeline.getByText('Continued by email')).toBeVisible();
    await expect(timeline.getByRole('article').filter({ hasText: later }).getByText('Sent by email')).toBeVisible({ timeout: 30_000 });
  } finally {
    site.close();
  }
});

test('live chat on a trial: the reply in the chat is delivered, and the email after the visitor leaves is refused with the trial reason', { tag: '@journey' }, async ({ page, browser }) => {
  test.setTimeout(180_000);
  const baseURL = servers.cloud;
  const suffix = uniqueSuffix();
  const site = await aSite();
  try {
    const adminEmail = `owner-${suffix}@shop.example`;
    const signup = await signUp(page, provider, adminEmail, `e2e-live-trial-${suffix}`);
    expect(signup.status()).toBe(201);
    await page.goto(baseURL);
    const desk = await aLiveDesk(page, baseURL, site.origin, `support-${suffix}@shop.example`);
    site.show(desk.widget, desk.channel);
    await page.goto(baseURL);
    const customer = `visitor-${suffix}@customer.example`;
    const question = `Trial parcel ${suffix} is late`;
    const { visitor, chat } = await visitorAsks(browser, site.origin, question, customer);

    await openWaitingChat(page, baseURL, question);
    // A trial may answer in the chat: nothing leaves by email.
    const first = `Hi! Looking at ${suffix}.`;
    await reply(page, first);
    await agentSeesInChat(chat, first);

    // Once the visitor left, the next reply would go by email to an address nobody verified: the trial refuses it.
    // The conversation says so before the reply is written, and never that replies go by email.
    await visitor.close();
    await expect(page.locator('.live-line')).toContainText(/ left /, { timeout: 30_000 });
    // As soon as the page knows the visitor left, not at the inbox's next 20-second read.
    await expect(page.getByRole('status').filter({ hasText: 'This customer typed their email address' })).toBeVisible({ timeout: 5_000 });
    await expect(page.locator('.live-line')).not.toContainText('Replies go by email');
    const later = `Following up on ${suffix} by email.`;
    await page.getByLabel('Message body').last().fill(later);
    await expect(page.getByRole('button', { name: 'Send reply' })).toBeDisabled();
    const refused = await page.request.post(`${baseURL}/api/v1/conversations/${new URL(page.url()).pathname.split('/').at(-1)}/messages`,
      { headers: { Origin: baseURL }, data: { kind: 'outgoing', body: later } });
    expect(refused.status()).toBe(403);
    expect(await refused.text()).toContain('This customer typed their email address');
  } finally {
    site.close();
  }
});
