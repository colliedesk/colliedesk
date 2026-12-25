import { afterEach, expect, test, vi } from 'vitest';
import { historyComputing, resultsHistoryApi, resultsHistorySchema } from './results-history';
import { historyFixture } from '../features/results/history/history-fixtures';
import { sharedResultsSchema } from './results';

afterEach(() => vi.unstubAllGlobals());

function answer(body: unknown) {
  const fetch = vi.fn(async () => new Response(JSON.stringify(body), { status: 200 }));
  vi.stubGlobal('fetch', fetch);
  return fetch;
}

test('reads a history with every part', () => {
  expect(resultsHistorySchema.parse(historyFixture())).toEqual(historyFixture());
});

test('get reads the history', async () => {
  const fetch = answer(historyFixture());
  await expect(resultsHistoryApi.get()).resolves.toMatchObject({ state: 'ready' });
  expect(fetch).toHaveBeenCalledWith('/api/v1/results/history', expect.anything());
});

test('update sends only what changes', async () => {
  const fetch = answer(historyFixture());
  await resultsHistoryApi.update({ minutes_per_reply: null });
  expect(fetch).toHaveBeenCalledWith('/api/v1/results/history', expect.objectContaining({ method: 'PATCH', body: '{"minutes_per_reply":null}' }));
});

test('a history is computing while any part is', () => {
  expect(historyComputing(historyFixture())).toBe(false);
  expect(historyComputing(historyFixture({ state: 'computing' }))).toBe(true);
  expect(historyComputing(historyFixture({ drafts: { ...historyFixture().drafts, state: 'computing' } }))).toBe(true);
  expect(historyComputing(historyFixture({ articles: { ...historyFixture().articles, state: 'computing' } }))).toBe(true);
});

test('a share link carries the history totals, or null', () => {
  const shared = { workspace_name: 'Acme', computed_at: null, baseline_from: null, baseline_import_status: null, current: null, baseline: null, hours_saved: {} };
  const history = {
    source_name: 'Freshdesk', window: { from: '2026-07-01T00:00:00Z', to: '2026-09-29T00:00:00Z', days: 90 }, minutes: { value: 12 }, hours_a_month: 21.4,
    articles: { tickets_a_month: 40, hours_a_month: 8 }, drafts: { tickets_a_month: 70, hours_a_month: 13.4, close_percent: 61 },
    totals: { tickets: 620, questions: 12, repeat_tickets: 240, drafts_ready: 5, articles_still_asked: 2 },
  };
  expect(sharedResultsSchema.parse({ ...shared, history }).history).toEqual(history);
  expect(sharedResultsSchema.parse({ ...shared, history: null }).history).toBeNull();
});
