import { expect, test } from '@playwright/test';
import type { Locator, Page } from '@playwright/test';
import { createWorkspace, servers, uniqueSuffix } from './support/cli';
import { redeemLink } from './support/browser';

// Send and resolve, then the next conversation (#269): working a queue is one action per conversation. Send and resolve
// (and Resolve with nothing unsent) opens the next conversation of the list in the same view, its row focused, the
// pane never blank meanwhile; the toast goes with it and Undo opens the resolved one again. A draft not sent stays,
// with Next conversation one press away; the last one of a list says so. A full page (more than 50) is what puts a
// conversation on the last row of a page with more pages behind it.
const baseURL = servers.mail;
const headers = { Origin: baseURL };

interface Desk { suffix: string; ids: Record<string, string> }

async function fullDesk(page: Page, count: number): Promise<Desk> {
  const suffix = uniqueSuffix();
  const support = `support-${suffix}@acme.example`;
  await redeemLink(page, createWorkspace(`Next ${suffix}`, `admin-${suffix}@acme.example`, baseURL));
  expect((await page.request.put(`${baseURL}/api/v1/channels/email`, { headers, data: { support_address: support } })).status()).toBe(200);
  const secret = (await (await page.request.post(`${baseURL}/api/v1/channels/email/secret`, { headers })).json() as { inbound_secret: string }).inbound_secret;
  const ids: Record<string, string> = {};
  // One after another, so Ticket 00 waited longest and heads the list.
  for (let n = 0; n < count; n += 1) {
    const subject = `Ticket ${String(n).padStart(2, '0')} ${suffix}`;
    const response = await page.request.post(`${baseURL}/api/v1/channels/email/inbound`, {
      headers: { 'Content-Type': 'message/rfc822', 'X-Colliedesk-Inbound-Secret': secret },
      data: Buffer.from([`From: Customer ${n} <c${n}-${suffix}@customer.example>`, `To: ${support}`, `Subject: ${subject}`,
        `Message-ID: <m${n}-${suffix}@customer.example>`, 'MIME-Version: 1.0', 'Content-Type: text/plain; charset=utf-8', '', `Question ${n} ${suffix}`].join('\r\n')),
    });
    expect(response.status()).toBe(200);
    ids[String(n).padStart(2, '0')] = (await response.json() as { conversation_id: string }).conversation_id;
  }
  return { suffix, ids };
}

const subjectOf = (desk: Desk, number: string) => `Ticket ${number} ${desk.suffix}`;
const list = (page: Page) => page.getByRole('region', { name: 'Conversation list' });
const rows = (page: Page) => list(page).locator('.conversation-row');
const row = (page: Page, subject: string) => list(page).getByRole('button', { name: new RegExp(subject) });
const timeline = (page: Page) => page.getByRole('region', { name: 'Timeline' });
const heading = (page: Page, subject: string) => timeline(page).getByRole('heading', { name: subject });
const composer = (page: Page) => page.getByLabel('Message body').last();
// Resolve in the header: a workspace that asks for ratings names that in the button.
const resolveButton = (page: Page) => timeline(page).getByRole('button', { name: /^Resolve( and ask the customer for a rating by email)?$/ });
const toast = (page: Page) => page.getByRole('group', { name: /resolved/i });
const statusOf = async (page: Page, id: string) => (await (await page.request.get(`${baseURL}/api/v1/conversations/${id}`)).json() as { status: string }).status;

// Watches the pane from now on: on every change of the page a conversation's heading, its timeline and the reply box are
// there, and the timeline never shows its loading skeleton (the next conversation's messages were asked for at the press).
async function watchPane(page: Page): Promise<void> {
  await page.evaluate(() => {
    const missing: string[] = [];
    (window as unknown as { missing: string[] }).missing = missing;
    const check = () => {
      if (!document.querySelector('section.timeline-panel .timeline-header h2')) missing.push('conversation');
      if (!document.querySelector('textarea[aria-label="Message body"]')) missing.push('reply box');
      if (document.querySelector('section.timeline-panel .loading-shape')) missing.push(`messages of ${document.querySelector('section.timeline-panel .timeline-header h2')?.textContent ?? '?'}`);
    };
    new MutationObserver(check).observe(document.body, { subtree: true, childList: true, characterData: true });
  });
}
async function expectNeverBlank(page: Page, what: string): Promise<void> {
  const missing = await page.evaluate(() => [...new Set((window as unknown as { missing: string[] }).missing)]);
  expect(missing, `${what}: what left the screen meanwhile`).toEqual([]);
}
const overlaps = async (a: Locator, b: Locator) => {
  const [one, two] = [(await a.boundingBox())!, (await b.boundingBox())!];
  return one.x < two.x + two.width && two.x < one.x + one.width && one.y < two.y + two.height && two.y < one.y + one.height;
};

test('send and resolve opens the next conversation in the same view; Undo, a kept draft, a full page and the last one', { tag: '@journey' }, async ({ page }) => {
  test.setTimeout(180_000);
  await page.setViewportSize({ width: 1440, height: 900 });
  // 55: after the resolves below, more than a page (50) is still open.
  const desk = await fullDesk(page, 55);

  // Ctrl/Cmd+Shift+Enter sends and resolves Ticket 00; Ticket 01, the row under it, opens with its row focused.
  await page.goto(`${baseURL}/`);
  await row(page, subjectOf(desk, '00')).click();
  await expect(heading(page, subjectOf(desk, '00'))).toBeVisible();
  await watchPane(page);
  await composer(page).fill(`Answered (${desk.suffix})`);
  await composer(page).press('ControlOrMeta+Shift+Enter');
  await expect(heading(page, subjectOf(desk, '01'))).toBeVisible();
  await expect(timeline(page).getByText(`Question 1 ${desk.suffix}`)).toBeVisible();
  await expectNeverBlank(page, 'Send and resolve');
  await expect.poll(() => statusOf(page, desk.ids['00'])).toBe('resolved');
  await expect(row(page, subjectOf(desk, '01'))).toBeFocused();
  // The toast went with it and names what was resolved, at the foot of the list, never over the focused row.
  await expect(toast(page)).toHaveAccessibleName(`Resolved: ${subjectOf(desk, '00')}`);
  await expect(list(page).getByRole('group', { name: /resolved/i })).toBeVisible();
  expect(await overlaps(toast(page), row(page, subjectOf(desk, '01'))), 'the toast covers the focused row').toBe(false);
  // Back in the history is the list, never the resolved conversation: the address was replaced.
  expect(new URL(page.url()).pathname).toBe(`/conversations/${desk.ids['01']}`);

  // Undo (Z) puts Ticket 00 back to Open and opens it again.
  await page.keyboard.press('z');
  await expect(heading(page, subjectOf(desk, '00'))).toBeVisible();
  await expect.poll(() => statusOf(page, desk.ids['00'])).toBe('open');
  // R starts a reply from the row's focus, as it does after J.
  await page.keyboard.press('r');
  await expect(composer(page)).toBeFocused();

  // Resolve in the header with nothing unsent: the next one opens.
  await watchPane(page);
  await resolveButton(page).click();
  await expect(heading(page, subjectOf(desk, '01'))).toBeVisible();
  await expectNeverBlank(page, 'Resolve');

  // Resolve with a draft not sent stays, keeps the draft, and offers Next conversation.
  await composer(page).fill('Half-written answer');
  await resolveButton(page).click();
  await expect(toast(page)).toContainText('Your draft is still here, not sent.');
  await expect(heading(page, subjectOf(desk, '01'))).toBeVisible();
  await expect(composer(page)).toHaveValue('Half-written answer');
  await toast(page).getByRole('button', { name: 'Next conversation' }).click();
  await expect(heading(page, subjectOf(desk, '02'))).toBeVisible();
  await expect(toast(page)).toHaveAccessibleName(`Resolved: ${subjectOf(desk, '01')}`);

  // The last row of a full page: the row that moves up from page 2 opens, not the one above it.
  await page.goto(`${baseURL}/`);
  await expect(list(page).getByRole('button', { name: 'Next page' })).toBeVisible();
  await expect(rows(page)).toHaveCount(50);
  const last = rows(page).last();
  const ticket = new RegExp(`Ticket \\d\\d ${desk.suffix}`);
  const aboveSubject = ((await rows(page).nth(-2).textContent()) ?? '').match(ticket)?.[0] ?? '';
  const lastSubject = ((await last.textContent()) ?? '').match(ticket)?.[0] ?? '';
  expect(lastSubject, 'the last row is a ticket of this desk').not.toBe('');
  await last.click();
  await expect(heading(page, lastSubject)).toBeVisible();
  await resolveButton(page).click();
  await expect(timeline(page).getByRole('heading', { name: lastSubject })).toHaveCount(0);
  await expect(timeline(page).getByRole('heading', { name: aboveSubject })).toHaveCount(0);
  await expect(rows(page).last()).toBeFocused();
  // The row that took the focus is the list's last: the list makes room at its end, so the toast never covers it.
  await expect(toast(page)).toBeVisible();
  expect(await overlaps(toast(page), rows(page).last()), 'the toast covers the focused last row').toBe(false);
  const slidIn = ((await rows(page).last().textContent()) ?? '').match(ticket)?.[0] ?? '';
  expect(slidIn, 'a row moved up from page 2').not.toBe('');
  await expect(heading(page, slidIn)).toBeVisible();

  // A view that keeps resolved ones (All): the conversation stays in the list, and the row under it opens.
  await page.goto(`${baseURL}/?status=all`);
  await expect(rows(page)).toHaveCount(50);
  const open = rows(page).nth(1);
  const underText = (await rows(page).nth(2).textContent()) ?? '';
  const underSubject = underText.match(ticket)?.[0] ?? '';
  await open.click();
  await resolveButton(page).click();
  await expect(heading(page, underSubject)).toBeVisible();

  // A list with one conversation left: it stays, and the toast says it was the last one.
  const tag = await (await page.request.post(`${baseURL}/api/v1/tags`, { headers, data: { name: `last ${desk.suffix}` } })).json() as { id: string };
  expect((await page.request.put(`${baseURL}/api/v1/conversations/${desk.ids['30']}/tags/${tag.id}`, { headers })).ok()).toBe(true);
  await page.goto(`${baseURL}/?tag=${tag.id}`);
  await row(page, subjectOf(desk, '30')).click();
  await resolveButton(page).click();
  await expect(toast(page)).toContainText('That was the last one in this list.');
  await expect(heading(page, subjectOf(desk, '30'))).toBeVisible();
});

test('on a phone, Send and resolve opens the next conversation, the toast sits above the reply box, and Back returns to the list', { tag: '@journey' }, async ({ page }) => {
  test.setTimeout(120_000);
  await page.setViewportSize({ width: 390, height: 844 });
  const desk = await fullDesk(page, 3);
  await page.goto(`${baseURL}/`);
  await row(page, subjectOf(desk, '00')).click();
  await expect(heading(page, subjectOf(desk, '00'))).toBeVisible();
  await watchPane(page);
  await composer(page).click();
  await composer(page).fill(`Answered (${desk.suffix})`);
  await page.getByRole('button', { name: 'Send and resolve' }).click();
  await expect(heading(page, subjectOf(desk, '01'))).toBeVisible();
  await expectNeverBlank(page, 'Send and resolve on a phone');
  // The heading of the conversation that opened has the focus: the list is not on the screen.
  await expect(heading(page, subjectOf(desk, '01'))).toBeFocused();
  // The toast lies in the flow above the reply box: never over Send or the newest message.
  await expect(toast(page)).toBeVisible();
  const newest = timeline(page).locator('article').last();
  expect(await overlaps(toast(page), newest), 'the toast covers the newest message').toBe(false);
  expect(await overlaps(toast(page), page.getByRole('button', { name: 'Send reply' })), 'the toast covers Send').toBe(false);
  // Back returns to the list, not to the resolved conversation.
  await timeline(page).getByRole('button', { name: 'Back to Inbox' }).click();
  await expect(list(page)).toBeVisible();
  expect(new URL(page.url()).pathname).toBe('/');
});
