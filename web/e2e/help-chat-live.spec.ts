import { createServer } from 'node:http';
import type { AddressInfo } from 'node:net';
import { expect, test } from '@playwright/test';
import type { Page } from '@playwright/test';
import { servers, uniqueSuffix } from './support/cli';
import { redeemLink } from './support/browser';
import { createWorkspaceWithSlug } from './support/workspace';

// Help chat goes live in one step (#405, docs/user/help-chat.md): a team with published articles opens Settings →
// Help chat, tries the chat in the test chat beside the switch before anything is public, and turns it on with the one
// switch, which adds the help chat, turns AI chat on and publishes the help center that was still off. Undo puts
// back what it turned on; the same switch pauses the chat.

const baseURL = servers.main;
const headers = { Origin: baseURL };

interface ChatRequest { stream?: boolean; messages?: Array<{ role: string; content: unknown }> }

// chatModel stands in for the team's OpenAI-compatible provider: it answers with Markdown (bold) citing the first
// article the prompt offered, streamed for the customer's chat and whole for the test chat.
async function chatModel() {
  const server = createServer((request, response) => {
    let body = '';
    request.on('data', (chunk: Buffer) => { body += chunk.toString(); });
    request.on('end', () => {
      const chat = JSON.parse(body || '{}') as ChatRequest;
      const number = /number=\\?"(\d+)\\?"/.exec(JSON.stringify(chat.messages ?? []))?.[1] ?? '0';
      const answer = `Open **Settings** and choose Reset password [#${number}].`;
      if (!chat.stream) {
        response.setHeader('Content-Type', 'application/json');
        response.end(JSON.stringify({ id: 'fake', model: 'chat-model', choices: [{ message: { content: number === '0' ? 'ok' : answer }, finish_reason: 'stop' }],
          usage: { prompt_tokens: 5, completion_tokens: 1 } }));
        return;
      }
      response.setHeader('Content-Type', 'text/event-stream');
      for (const text of ['Open **Settings** and choose ', `Reset password [#${number}].`]) {
        response.write(`data: ${JSON.stringify({ id: 'fake', choices: [{ index: 0, delta: { content: text }, finish_reason: null }] })}\n\n`);
      }
      response.write(`data: ${JSON.stringify({ id: 'fake', choices: [{ index: 0, delta: {}, finish_reason: 'stop' }] })}\n\n`);
      response.write(`data: ${JSON.stringify({ id: 'fake', choices: [], usage: { prompt_tokens: 900, completion_tokens: 30 } })}\n\n`);
      response.end('data: [DONE]\n\n');
    });
  });
  await new Promise<void>((resolve) => server.listen(0, '127.0.0.1', resolve));
  return { url: `http://127.0.0.1:${(server.address() as AddressInfo).port}/v1`, close: () => server.close() };
}

async function call(page: Page, method: 'get' | 'post' | 'put', path: string, data?: unknown) {
  const response = await page.request[method](`${baseURL}${path}`, { headers, data });
  expect(response.ok(), `${method} ${path}: ${await response.text()}`).toBe(true);
  return response.json() as Promise<Record<string, unknown>>;
}

const aiChatOn = async (page: Page) => ((await call(page, 'get', '/api/v1/ai')).slots as Array<{ slot: string; enabled: boolean }>)
  .find((slot) => slot.slot === 'chat')?.enabled;
const helpCenterOn = async (page: Page) => (await call(page, 'get', '/api/v1/help-center')).enabled;

test('help chat goes live in one step: the admin opens Help chat, tests an answer with its source, turns it on, a customer is answered, Undo puts it all back, and the switch pauses it', { tag: '@journey' }, async ({ page, browser }) => {
  test.setTimeout(120_000);
  const model = await chatModel();
  try {
    await page.setViewportSize({ width: 1280, height: 820 });
    const suffix = uniqueSuffix();
    const workspace = createWorkspaceWithSlug(`E2E Help Chat Live ${suffix}`, `admin-${suffix}@chat.example`);
    await redeemLink(page, workspace.url);
    // A team that wrote its articles and chose its AI provider, with the help center still off, AI chat off and no
    // help chat yet: the state a new workspace is in.
    const collection = await call(page, 'post', '/api/v1/kb/collections', { name: 'Account' });
    await call(page, 'post', '/api/v1/kb/articles', { collection_id: collection.id, title: 'Reset your password', status: 'published',
      body_md: 'Open Settings and choose Reset password. The link works for 30 minutes.' });
    const provider = await call(page, 'post', '/api/v1/ai/providers', { kind: 'openai_compatible', label: 'Chat model', base_url: model.url, models: ['chat-model'] });
    await call(page, 'put', '/api/v1/ai/slots/chat', { source: 'provider', provider_id: provider.id, enabled: false });
    expect(await helpCenterOn(page)).toBe(false);
    const help = `${baseURL}/help/${workspace.slug}`;
    expect((await page.request.get(`${help}/chat`)).status()).toBe(404);

    // Step 1: Settings → Help chat, from the Settings menu.
    await page.goto(`${baseURL}/settings/general`);
    await page.getByRole('navigation', { name: 'Settings sections' }).getByRole('link', { name: 'Help chat', exact: true }).click();
    await expect(page).toHaveURL(`${baseURL}/settings/help-chat`);
    const control = page.getByRole('switch', { name: 'Customers can chat' });
    await expect(control).not.toBeChecked();
    await expect(page.getByText('Turning this on also turns on AI chat and publishes your help center: 1 article goes online.')).toBeVisible();
    await expect(page.getByRole('link', { name: /^Uses 1 published article from/ })).toBeVisible();

    // Before anything is public, the test chat answers from the article, cites it, and shows no Markdown marks.
    const pane = page.getByRole('complementary', { name: 'Test chat' });
    await pane.getByRole('group', { name: 'Suggested questions' }).getByRole('button', { name: 'Reset your password' }).click();
    await expect(pane.locator('.chat-bubble strong', { hasText: 'Settings' })).toBeVisible();
    await expect(pane.getByRole('list', { name: 'Learn more in these articles' })).toContainText('Reset your password');
    await expect(pane.getByRole('tabpanel', { name: 'Chat' })).not.toContainText('**');
    await pane.getByRole('button', { name: 'Talk to a person' }).click();
    await expect(pane.getByText('In a test, nothing is sent and no rating is kept.')).toBeVisible();
    expect(await aiChatOn(page)).toBe(false);
    expect(((await call(page, 'get', '/api/v1/conversations')).items as unknown[]).length).toBe(0);

    // Step 2: the switch. One call adds the help chat, turns AI chat on and publishes the help center.
    await control.check();
    await expect(page.getByText('Help chat is live')).toBeVisible();
    await expect(control).toBeChecked();
    expect(await aiChatOn(page)).toBe(true);
    expect(await helpCenterOn(page)).toBe(true);

    // A customer on the help center is answered by the chat.
    const customer = await browser.newPage();
    await customer.goto(`${help}/chat`);
    await customer.getByRole('textbox').first().fill('How do I reset my password?');
    await customer.keyboard.press('Enter');
    await expect(customer.locator('.a-body strong', { hasText: 'Settings' })).toBeVisible();
    await expect(customer.locator('.sources')).toContainText('Reset your password');
    await customer.close();

    // Undo puts back what turning it on changed: the chat, AI chat and the help center are off again.
    await page.getByRole('button', { name: 'Undo' }).click();
    await expect(control).not.toBeChecked();
    await expect.poll(() => aiChatOn(page)).toBe(false);
    expect(await helpCenterOn(page)).toBe(false);
    expect((await page.request.get(`${help}/chat`)).status()).toBe(404);

    // On again, then the same switch pauses it: only the chat goes off.
    await control.check();
    await expect(control).toBeChecked();
    await expect(page.getByRole('link', { name: 'Open the chat page ↗' })).toHaveAttribute('href', `${help}/chat`);
    await control.uncheck();
    await expect(page.getByText('Help chat is paused')).toBeVisible();
    await expect(page.getByText('Customers see no chat', { exact: true })).toBeVisible();
    expect((await page.request.get(`${help}/chat`)).status()).toBe(404);
    expect(await aiChatOn(page)).toBe(true);
    expect(await helpCenterOn(page)).toBe(true);
  } finally {
    model.close();
  }
});
