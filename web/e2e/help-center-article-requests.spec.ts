import { createServer } from 'node:http';
import type { AddressInfo } from 'node:net';
import { expect, test } from '@playwright/test';
import type { APIRequestContext } from '@playwright/test';
import { servers, uniqueSuffix } from './support/cli';
import { redeemLink } from './support/browser';
import { createWorkspaceWithSlug } from './support/workspace';

// Articles that lead to requests (#347, docs/user/results.md): a reader who still needs help after an article asks the
// help chat from its Still need help? step and hands the chat to the team. Results shows the article led to one
// request, and the number opens that conversation. A second hand-off of the same chat is still one request.

const baseURL = servers.main;
const headers = { Origin: baseURL };

interface ChatRequest { stream?: boolean; messages?: Array<{ role: string; content: unknown }> }

// chatModel stands in for the team's OpenAI-compatible provider, as in ai-chat.spec.ts: it answers citing the first
// article the prompt offered, streamed for the customer's chat and whole for the provider check.
async function chatModel() {
  const server = createServer((request, response) => {
    let body = '';
    request.on('data', (chunk: Buffer) => { body += chunk.toString(); });
    request.on('end', () => {
      const chat = JSON.parse(body || '{}') as ChatRequest;
      if (!chat.stream) {
        response.setHeader('Content-Type', 'application/json');
        response.end(JSON.stringify({ id: 'fake', model: 'chat-model', choices: [{ message: { content: 'ok' }, finish_reason: 'stop' }], usage: { prompt_tokens: 5, completion_tokens: 1 } }));
        return;
      }
      const number = /number=\\?"(\d+)\\?"/.exec(JSON.stringify(chat.messages ?? []))?.[1] ?? '0';
      response.setHeader('Content-Type', 'text/event-stream');
      response.write(`data: ${JSON.stringify({ id: 'fake', choices: [{ index: 0, delta: { content: `Orders ship in 2 days [#${number}].` }, finish_reason: null }] })}\n\n`);
      response.write(`data: ${JSON.stringify({ id: 'fake', choices: [{ index: 0, delta: {}, finish_reason: 'stop' }] })}\n\n`);
      response.write(`data: ${JSON.stringify({ id: 'fake', choices: [], usage: { prompt_tokens: 900, completion_tokens: 30 } })}\n\n`);
      response.end('data: [DONE]\n\n');
    });
  });
  await new Promise<void>((resolve) => server.listen(0, '127.0.0.1', resolve));
  return { url: `http://127.0.0.1:${(server.address() as AddressInfo).port}/v1`, close: () => server.close() };
}

test('articles that lead to requests: a reader asks the help chat from an article\'s Still need help?, hands it to the team, and Results shows the article led to one request that opens the conversation', { tag: '@journey' }, async ({ page, browser }) => {
  test.setTimeout(180_000);
  const model = await chatModel();
  try {
    const suffix = uniqueSuffix();
    const workspace = createWorkspaceWithSlug(`E2E Requests ${suffix}`, `admin-${suffix}@requests.example`);
    await redeemLink(page, workspace.url);
    const call = async (request: APIRequestContext, method: 'post' | 'put', path: string, data: unknown, status: number) => {
      const response = await request[method](`${baseURL}${path}`, { headers, data });
      expect(response.status(), `${method} ${path}: ${await response.text()}`).toBe(status);
      return response.json() as Promise<{ id: string }>;
    };
    await call(page.request, 'put', '/api/v1/help-center', { enabled: true, title: 'Requests Help', locale: 'en' }, 200);
    const collection = await call(page.request, 'post', '/api/v1/kb/collections', { name: 'Orders' }, 201);
    await call(page.request, 'post', '/api/v1/kb/articles', { collection_id: collection.id, title: 'Shipping times', status: 'published',
      body_md: 'Orders ship in 2 days. Pack them before noon.' }, 201);
    const provider = await call(page.request, 'post', '/api/v1/ai/providers', { kind: 'openai_compatible', label: 'Chat model', base_url: model.url, models: ['chat-model'] }, 201);
    await call(page.request, 'put', '/api/v1/ai/slots/chat', { source: 'provider', provider_id: provider.id, enabled: true }, 200);
    await call(page.request, 'post', '/api/v1/channels', { type: 'help_chat', config: { greeting: 'Hi! Ask about your orders.' } }, 201);

    // The reader, in a browser of their own: the article, then Still need help? → ask the chat about it.
    const reader = await browser.newContext();
    const customer = await reader.newPage();
    await customer.goto(`${baseURL}/help/${workspace.slug}/a/1-shipping-times`);
    const still = customer.getByRole('region', { name: 'Still need help?' });
    await still.locator('a.still-help-ask').click();
    await expect(customer).toHaveURL(/\/chat\?article=1/);
    await customer.getByLabel('Your question').fill('My order did not ship after 2 days');
    await customer.getByLabel('Your question').press('Enter');
    await expect(customer.locator('.turn').last().locator('.a-body')).toContainText('Orders ship in 2 days');
    await customer.getByRole('button', { name: 'Talk to a person' }).first().click();
    await customer.getByLabel('Email').fill('reader@customer.example');
    await customer.getByRole('button', { name: /^Send to / }).click();
    await expect(customer.locator('.note-ok')).toContainText('Reference #');
    await reader.close();

    // The team: Results › Help center, the article's row says it led to one request, and the number opens it.
    await page.setViewportSize({ width: 1280, height: 900 });
    await page.goto(`${baseURL}/results`);
    const help = page.getByRole('region', { name: 'Help center' });
    const articles = help.getByRole('table', { name: 'Articles' });
    await expect(articles.getByRole('columnheader', { name: 'Led to requests', exact: true })).toBeVisible();
    const count = articles.getByRole('button', { name: '1 request from Shipping times', exact: true });
    await expect(count).toHaveText('1');
    await count.click();
    await expect(count).toHaveAttribute('aria-expanded', 'true');
    const list = help.getByRole('list', { name: 'Requests opened from Shipping times', exact: true });
    await expect(list.getByRole('listitem')).toHaveCount(1);
    await expect(list.getByRole('listitem')).toContainText('Help chat ·');
    await list.getByRole('link', { name: /Help chat: My order did not ship after 2 days/ }).click();
    await expect(page).toHaveURL(/\/conversations\/[0-9a-f-]{36}/);
    await expect(page.getByRole('heading', { name: /My order did not ship after 2 days/ }).first()).toBeVisible();

    // The editor's Last 30 days box lists it too, under its own line.
    await page.goto(`${baseURL}/knowledge`);
    await page.getByRole('link', { name: 'Shipping times' }).first().click();
    const box = page.getByRole('region', { name: 'Last 30 days' });
    await expect(box.getByText('Led to 1 request', { exact: true })).toBeVisible();
    await expect(box.getByRole('list', { name: 'Requests opened from this article' }).getByText('Help chat', { exact: true })).toBeVisible();
  } finally {
    model.close();
  }
});
