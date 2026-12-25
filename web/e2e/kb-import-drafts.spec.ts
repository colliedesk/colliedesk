import { mkdtempSync } from 'node:fs';
import { createServer } from 'node:http';
import type { AddressInfo } from 'node:net';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { expect, test } from '@playwright/test';
import { colliedeskAsync, servers, uniqueSuffix } from './support/cli';
import { redeemLink } from './support/browser';
import { FakeFreshdesk, recentTopics } from './support/fake-freshdesk';
import { createWorkspaceWithSlug } from './support/workspace';

// #349: after a Freshdesk import, Knowledge gaps offers drafts for the questions the import's solved conversations
// asked most, with their cost read before one press drafts them; nothing is published by itself.
const baseURL = servers.main;
const apiKey = 'fd-e2e-key-never-printed';
const headers = { Origin: baseURL };

// draftModel stands in for the team's own OpenAI-compatible provider: each call writes one article.
async function draftModel() {
  let calls = 0;
  const server = createServer((request, response) => {
    request.resume();
    request.on('end', () => {
      calls += 1;
      const content = JSON.stringify({ title: `Answer ${calls}`, body_md: 'Open **Orders**, pick the order and press Refund.' });
      response.setHeader('Content-Type', 'application/json');
      response.end(JSON.stringify({ id: 'fake', model: 'llama-4-scout', choices: [{ message: { content }, finish_reason: 'stop' }], usage: { prompt_tokens: 900, completion_tokens: 120 } }));
    });
  });
  await new Promise<void>((resolve) => server.listen(0, '127.0.0.1', resolve));
  return { url: `http://127.0.0.1:${(server.address() as AddressInfo).port}/v1`, calls: () => calls, close: () => server.close() };
}

test('drafts after an import: Knowledge gaps offers the import\'s most asked questions with their cost, a person chooses three and drafts them in one press, and nothing is published', { tag: '@onboarding' }, async ({ page }) => {
  // The import, a worker tick to read its topics, then one AI task per draft (each waits for its conversations' index).
  test.setTimeout(300_000);
  const suffix = uniqueSuffix();
  const adminEmail = `alice-${suffix}@acme.example`;
  const workspace = createWorkspaceWithSlug(`Import Drafts ${suffix}`, adminEmail);
  const fake = new FakeFreshdesk({ apiKey, agentEmail: adminEmail, recentTopics: true });
  const model = await draftModel();
  await fake.start();
  try {
    await redeemLink(page, workspace.url);
    const provider = await page.request.post(`${baseURL}/api/v1/ai/providers`, { headers,
      data: { kind: 'openai_compatible', label: 'Office model', base_url: model.url, models: ['llama-4-scout'] } });
    expect(provider.status(), await provider.text()).toBe(201);
    const { id: providerID } = await provider.json() as { id: string };
    const slot = await page.request.put(`${baseURL}/api/v1/ai/slots/draft`, { headers, data: { source: 'provider', provider_id: providerID, enabled: true, default_level: 'suggest' } });
    expect(slot.status(), await slot.text()).toBe(200);
    const collection = await page.request.post(`${baseURL}/api/v1/kb/collections`, { headers, data: { name: 'Orders' } });
    expect(collection.status(), await collection.text()).toBe(201);
    const { id: collectionID } = await collection.json() as { id: string };

    const reportDir = mkdtempSync(join(tmpdir(), 'colliedesk-import-report-'));
    const imported = await colliedeskAsync(['import', 'freshdesk', '--workspace', workspace.slug, '--domain', 'acme.freshdesk.com', '--report-dir', reportDir],
      { tags: 'e2e', env: { ...fake.env(), FRESHDESK_API_KEY: apiKey } });
    expect(imported.status, imported.stderr).toBe(0);
    expect(imported.stdout).toContain('Status: OK');

    // The offer is the first thing on Knowledge gaps once the worker has read the import, without a reload.
    await page.setViewportSize({ width: 1280, height: 900 });
    await page.goto(`${baseURL}/knowledge/gaps`);
    const offer = page.getByRole('region', { name: /Draft articles for your most frequent questions/ });
    await expect(offer).toBeVisible({ timeout: 90_000 });
    const topics = offer.getByRole('list', { name: 'Topics' });
    await expect(topics.getByRole('checkbox')).toHaveCount(4, { timeout: 90_000 });
    // Most askers first; "Re:" and "Fwd:" never make a topic of their own.
    await expect(topics.getByRole('listitem')).toHaveText(recentTopics.map((title) => new RegExp(title)));
    await expect(offer.getByText(/^From your Freshdesk import · .* · [\d,]+ solved conversations$/)).toBeVisible();
    await expect(offer.getByText('Billed to your own AI provider.')).toBeVisible();
    await expect(offer.getByText(/About [\d,]+ tokens for 4 drafts/)).toBeVisible();

    // The person leaves the least asked topic out: the cost follows the choice.
    await topics.getByRole('checkbox', { name: new RegExp(recentTopics[3]) }).uncheck();
    await expect(offer.getByText('3 of 4 chosen')).toBeVisible();
    await expect(offer.getByText(/About [\d,]+ tokens for 3 drafts/)).toBeVisible();
    await expect(offer.getByText('Orders', { exact: true })).toBeVisible();
    // Adding the provider called the model once to check it; from here each call is one draft.
    const before = model.calls();
    await offer.getByRole('button', { name: 'Draft 3 articles', exact: true }).click();

    await expect(offer.getByRole('button', { name: 'Stop', exact: true })).toBeVisible();
    await expect(offer.locator('header').getByText('3 drafts ready to review', { exact: true })).toBeVisible({ timeout: 180_000 });
    expect(model.calls() - before).toBe(3);
    await expect(offer.getByText('Not chosen')).toHaveCount(1);
    const first = offer.getByRole('link', { name: recentTopics[0] });
    await expect(first).toHaveAttribute('href', /\/knowledge\/articles\//);

    // Review and publish opens the drafts of that collection; each names the conversations it was written from.
    await offer.getByRole('link', { name: 'Review and publish', exact: true }).click();
    await expect(page).toHaveURL(new RegExp(`/knowledge\\?status=draft&collection=${collectionID}`));
    const articles = await (await page.request.get(`${baseURL}/api/v1/kb/articles?collection_id=${collectionID}`)).json() as { items: Array<{ status: string }> };
    expect(articles.items.map((article) => article.status)).toEqual(['draft', 'draft', 'draft']);
    await page.goto(`${baseURL}/knowledge/gaps`);
    await offer.getByRole('link', { name: recentTopics[0] }).click();
    await expect(page.getByText('AI drafted it from these resolved conversations.')).toBeVisible();

    // A topic left out can be drafted later: the finished offer folds to one line, and opens again.
    await page.goto(`${baseURL}/knowledge/gaps`);
    await offer.getByRole('button', { name: 'Not now', exact: true }).click();
    const line = page.getByRole('region', { name: 'Drafts for your Freshdesk import' });
    await expect(line.getByText('3 drafts ready to review')).toBeVisible();
    await line.getByRole('button', { name: 'Show', exact: true }).click();
    await expect(offer).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth)).toBe(true);
  } finally {
    model.close();
    await fake.stop();
  }
});
