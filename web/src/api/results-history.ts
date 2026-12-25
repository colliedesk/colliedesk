import { z } from 'zod';
import { json, request } from './client';
import type { RequestBody } from './client';
import type { JsonResponse } from './schemas';

// "In your history" (docs/user/results.md) loads with the results page, never in the first bundle.

const date = z.string().datetime();
const count = z.number().int();
const hours = z.number().nullable();
const historyCountSchema = z.object({ count, result: z.string() });
const historyCount = historyCountSchema.nullable();
const progress = z.object({ done: count, total: count }).nullable();
const measuredLine = z.object({ count, result: z.string(), hours });
const sourceName = z.enum(['Freshdesk', 'Help Scout']);
const window = z.object({ from: date, to: date, days: count });

export const resultsHistorySchema = z.object({
  state: z.enum(['none', 'failed', 'computing', 'ready']),
  source_name: sourceName.nullable(),
  snapshot_id: z.string().uuid().nullable(),
  computed_at: date.nullable(),
  window: window.nullable(),
  minutes: z.object({ value: z.number().nullable(), from: z.enum(['time_entries', 'typed']).nullable(), measured: z.number().nullable(), sample: historyCount }),
  articles: z.object({ state: z.enum(['computing', 'ready', 'too_few', 'import_again']), progress, tickets: historyCount, tickets_a_month: count.nullable(), hours_a_month: hours, uncovered: historyCount }),
  drafts: z.object({
    state: z.enum(['none', 'computing', 'ready', 'too_few']), stopped: z.boolean(), progress, backtest_id: z.string().uuid().nullable(),
    scored: historyCount, close: historyCount, partly: historyCount, off: historyCount, close_percent: count.nullable(), tickets: historyCount, tickets_a_month: count.nullable(), hours_a_month: hours,
  }),
  hours_a_month: hours,
  totals: z.object({ tickets: historyCount, questions: count.nullable(), repeat_tickets: historyCount, drafts_ready: count.nullable(), articles_still_asked: count.nullable(), still_asked_tickets: historyCount }),
  questions: z.array(z.object({
    id: z.string().uuid(), title: z.string().nullable(), tickets: count, share_percent: count, replayed: count, close: count, state: z.enum(['article', 'published', 'draft', 'none']),
    article: z.object({ id: z.string().uuid(), title: z.string(), status: z.enum(['draft', 'published']) }).nullable(), result: z.string(),
  })),
  questions_total: count,
  measured: z.object({
    drafts_sent_unchanged: measuredLine, auto_answered: measuredLine,
    requests_avoided: z.object({ count, hours, from: date, to: date }),
    hours,
  }).nullable(),
  switch: z.object({
    steps: z.array(z.object({
      key: z.enum(['import', 'answers', 'invite', 'domain', 'email', 'cancel']), status: z.enum(['done', 'todo', 'running', 'skipped']),
      detail: z.enum(['skipped_by_team', 'too_few', 'no_offer', 'import_failed']).nullable(), count: count.nullable(), url: z.string().nullable(),
    })),
    renews_on: z.string().date().nullable(), cancelled_at: date.nullable(),
  }),
}) satisfies z.ZodType<JsonResponse<'getResultsHistory', 200>>;

export type ResultsHistory = z.infer<typeof resultsHistorySchema>;
export type HistoryUpdate = RequestBody<'updateResultsHistory'>;

// historyComputing is true while a part is still being worked out, so the page asks again.
export const historyComputing = (history: ResultsHistory) => history.state === 'computing' || history.articles.state === 'computing' || history.drafts.state === 'computing';

export const resultsHistoryApi = {
  get: () => request('/api/v1/results/history', resultsHistorySchema),
  update: (change: HistoryUpdate) => request('/api/v1/results/history', resultsHistorySchema, { method: 'PATCH', body: json<'updateResultsHistory'>(change) }),
};
