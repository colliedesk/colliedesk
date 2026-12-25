import { z } from 'zod';
import { request, requestNoContent } from './client';
import type { Generated, JsonResponse } from './schemas';
import { aiSourceSchema } from '../features/inbox/ai-sources';

// AI backtests load with their own parts (features/backtest), never from the first bundle.

const date = z.string().datetime();
const count = z.number().int();
const id = z.string().uuid();
export const backtestScores = ['close', 'partly', 'off'] as const;
export const backtestCauses = ['missing_knowledge', 'needed_image', 'needed_lookup', 'needed_fix_status', 'other'] as const;
const score = z.enum(backtestScores);
const cause = z.enum(backtestCauses);
const knowledge = z.enum(['as_of_reply', 'current']);
const personSchema = z.object({ id, name: z.string() }) satisfies z.ZodType<Generated<'AIBacktestPerson'>>;
const modelSchema = z.object({ source: z.enum(['server', 'provider']), provider_id: id.nullable(), provider_label: z.string(), model: z.string() }) satisfies z.ZodType<Generated<'AIBacktestModel'>>;
const tallySchema = z.object({ close: count, partly: count, off: count }) satisfies z.ZodType<Generated<'AIBacktestTally'>>;
const tagTallySchema = tallySchema.extend({ tag_id: id.nullable(), name: z.string(), replayed: count }) satisfies z.ZodType<Generated<'AIBacktestTagTally'>>;
// The one source every sentence about a run counts from: the report, the Results card, the import line and the email.
export const backtestNeeds = ['code_change', 'lookup', 'knowledge', 'operation'] as const;
const need = z.enum(backtestNeeds);
// What came in: the run's sorting pass of the latest conversations (automated mail, and what the others needed).
const sortingSchema = z.object({
  state: z.enum(['queued', 'running', 'done', 'failed']), sort_size: count, sorted: count, failed: count, automated: count, marked_spam: count,
  removed: count, cost_micro_usd: count.nullable(),
  needs: z.object({ code_change: count, lookup: count, knowledge: count, operation: count }),
  types: z.object({ labelled: count, matched: count, by_type: z.array(z.object({ type: z.string(), labelled: count, matched: count })) }).nullable(),
  from_run: z.object({ id, created_at: date }).nullable(),
}) satisfies z.ZodType<Generated<'AIBacktestSorting'>>;
const countsSchema = z.object({ sampled: count, drafted: count, scored: count, failed: count, pending: count, removed: count, sorted: count, sort_size: count, sort_pending: count, no_procedure: count, pick_failed: count }) satisfies z.ZodType<Generated<'AIBacktestCounts'>>;

const procedureRefSchema = z.object({ id, name: z.string(), version: count });
// What one procedure came to in a run: how often AI chose it and how close the drafts written under it came.
const procedureTallySchema = tallySchema.extend({ id, name: z.string(), version: count, chosen: count, scored: count, needed_lookup: count, handed_off: count });

// waiting: a model of a comparison that runs once the one before it ended.
const runState = z.enum(['queued', 'running', 'waiting', 'finished', 'failed', 'cancelled', 'not_enough_replies']);
export const backtestSchema = z.object({
  id, state: runState, error_code: z.string().nullable(),
  trigger: z.enum(['import', 'manual']), knowledge, requested_size: count, counts: countsSchema,
  // auto_answer_gate: a check of the workspace for AI sending by itself (#281); only such a run opens auto-answer.
  // procedures: a try of procedures before they go live.
  purpose: z.enum(['backtest', 'auto_answer_gate', 'procedures']),
  procedures: z.array(procedureRefSchema), by_procedure: z.array(procedureTallySchema), procedure_sources_left_out: count,
  replies: z.object({ with_reply: count, resolved: count }), kb_left_out: count,
  draft: modelSchema, judge: modelSchema, grader_version: z.string(),
  estimate_micro_usd: count.nullable(), cost_micro_usd: count.nullable(), provider_cost: z.number().nullable(), seconds_per_draft: z.number().nullable(),
  requested_by: personSchema.nullable(), stopped_by: personSchema.nullable(),
  created_at: date, started_at: date.nullable(), finished_at: date.nullable(),
  totals: tallySchema, by_tag: z.array(tagTallySchema), by_cause: z.array(z.object({ cause, count })),
  by_type: z.array(tallySchema.extend({ type: z.string().nullable(), replayed: count })), sorting: sortingSchema.nullable(),
  // A comparison: the runs of one sample, one model each, in the order they run (a run alone is its own group).
  group_id: id, group_position: count, sample_of_run_id: id.nullable(),
  group: z.array(z.object({
    run_id: id, draft: modelSchema, state: runState, error_code: z.string().nullable(), scored: count, sample_size: count, totals: tallySchema, by_tag: z.array(tagTallySchema),
    cost_per_draft_micro_usd: count.nullable(), provider_cost_per_draft: z.number().nullable(), seconds_per_draft: z.number().nullable(), knowledge,
    started_at: date.nullable(), finished_at: date.nullable(),
  })),
  // A run again against the run it replayed, both counted on the conversations scored in both.
  before: z.object({ run_id: id, created_at: date, knowledge, kb_left_out: count, compared: count, totals: tallySchema, by_tag: z.array(tagTallySchema),
    after_totals: tallySchema, after_by_tag: z.array(tagTallySchema) }).nullable(),
}) satisfies z.ZodType<Generated<'AIBacktest'>>;
const listSchema = z.object({
  items: z.array(backtestSchema),
  // Why the first run after an import did not start by itself; null once one ran, or before an import.
  first_run: z.object({ reason: z.enum(['drafts_off', 'own_key', 'allowance_short']), import_finished_at: date }).nullable(),
}) satisfies z.ZodType<JsonResponse<'listAIBacktests', 200>>;

const estimateModelSchema = modelSchema.extend({ calls: count, micro_usd: count.nullable() });
export const estimateSchema = z.object({
  knowledge, purpose: z.enum(['backtest', 'auto_answer_gate', 'procedures']), skipped_checked: count,
  requested_size: count, sample_size: count, available: count, resolved: count, capped_to: count.nullable(),
  enough_replies: z.boolean(), min_replies: count,
  allowance_short: z.object({ needed_micro_usd: count, left_micro_usd: count, replays: count }).nullable(),
  calls: count, estimate_micro_usd: count.nullable(),
  recipients: z.array(z.object({ role: z.enum(['draft', 'judge', 'draft_and_judge']), source: z.enum(['server', 'provider']), provider_label: z.string(), model: z.string(),
    calls: count, micro_usd: count.nullable() })),
  allowance: z.object({ left_micro_usd: count, limit_micro_usd: count }).nullable(),
  minutes: count, draft: estimateModelSchema, judge: estimateModelSchema,
  sorting: z.object({ sort_size: count, considered: count, capped_to: count.nullable(), calls: count, micro_usd: count.nullable() }).nullable(),
  per_model: z.array(estimateModelSchema),
  sample_of: z.object({ id, created_at: date, sample_size: count, kept: count, knowledge }).nullable(),
  procedure_sources_left_out: count,
}) satisfies z.ZodType<Generated<'AIBacktestEstimate'>>;

const rowSchema = z.object({
  conversation_id: id, number: count.nullable(), subject: z.string(), tags: z.array(z.object({ id, name: z.string() })),
  state: z.enum(['queued', 'drafted', 'scored', 'failed', 'no_procedure']), procedure: procedureRefSchema.nullable(), handed_off: z.boolean(), score: score.nullable(), cause: cause.nullable(), similarity: z.number().nullable(),
  replay_at: date, error_code: z.string().nullable(),
}) satisfies z.ZodType<Generated<'AIBacktestRow'>>;
const rowPageSchema = z.object({ items: z.array(rowSchema), total: count, next_before: count.nullable() }) satisfies z.ZodType<Generated<'AIBacktestRowPage'>>;
const rowDetailSchema = rowSchema.extend({
  knowledge, draft_text: z.string().nullable(), real_reply_text: z.string().nullable(), agent: personSchema.nullable(),
  reason: z.string().nullable(), missing_info: z.string().nullable(), reply_needed: z.boolean().nullable(),
  warnings: z.array(z.object({ kind: z.string(), value: z.string() })), sources: z.array(aiSourceSchema), cost_micro_usd: count.nullable(),
  customer_messages: z.array(z.object({ text: z.string(), created_at: date })), text_cleared: z.boolean(),
  position: z.object({ index: count, total: count, prev_id: id.nullable(), next_id: id.nullable() }),
}) satisfies z.ZodType<Generated<'AIBacktestRowDetail'>>;

const sortedItemSchema = z.object({
  conversation_id: id, number: count.nullable(), subject: z.string(), state: z.enum(['queued', 'sorted', 'failed']), automated: z.boolean().nullable(),
  need: need.nullable(), type_expected: z.string().nullable(), type_guess: z.string().nullable(), reason: z.string().nullable(),
  error_code: z.string().nullable(), text_cleared: z.boolean(),
}) satisfies z.ZodType<Generated<'AIBacktestSortedItem'>>;
const sortedPageSchema = z.object({ items: z.array(sortedItemSchema), total: count, next_before: count.nullable() }) satisfies z.ZodType<Generated<'AIBacktestSortedPage'>>;

export type Backtest = z.infer<typeof backtestSchema>;
export type BacktestSorting = z.infer<typeof sortingSchema>;
export type BacktestNeed = z.infer<typeof need>;
export type BacktestSortedItem = z.infer<typeof sortedItemSchema>;
export type BacktestSortedPage = z.infer<typeof sortedPageSchema>;
// The sorted conversations' filters, as the address holds them: sorted as automated mail or for a person, a need, and
// whether the model's type matched the team's (unlabelled: no type set).
export interface BacktestSortedFilter { sorted?: 'automated' | 'person'; need?: BacktestNeed; match?: 'matched' | 'missed' | 'unlabelled' }
export type BacktestCounts = z.infer<typeof countsSchema>;
export type BacktestList = z.infer<typeof listSchema>;
export type BacktestFirstRun = NonNullable<BacktestList['first_run']>;
export type BacktestEstimate = z.infer<typeof estimateSchema>;
export type BacktestRow = z.infer<typeof rowSchema>;
export type BacktestRowPage = z.infer<typeof rowPageSchema>;
export type BacktestRowDetail = z.infer<typeof rowDetailSchema>;
export type BacktestScore = z.infer<typeof score>;
export type BacktestCause = z.infer<typeof cause>;
export type BacktestKnowledge = z.infer<typeof knowledge>;
// auto_answer: the replies as auto-answer reads them (#281): sendable as written, handed to a person, or wrong.
export const backtestAutoAnswerParts = ['sendable', 'handed', 'wrong'] as const;
export type BacktestAutoAnswerPart = (typeof backtestAutoAnswerParts)[number];
// procedure: a procedure's id, or in a try none (no procedure fitted) or failed (it could not choose).
export interface BacktestFilter { score?: BacktestScore; cause?: BacktestCause; tag?: string; auto_answer?: BacktestAutoAnswerPart; procedure?: string; handed_off?: boolean }
export type BacktestProcedureTally = z.infer<typeof procedureTallySchema>;
export type BacktestGroupEntry = Backtest['group'][number];
export interface BacktestModelInput { source: 'server' | 'provider'; provider_id?: string; model: string }
// drafts: two or three models compare on one sample; sample_of: run again on an ended run's conversations.
// purpose auto_answer_gate is "Run the replay" (#281): the server picks its 400 conversations, as of each reply, with the drafts'
// model; sample_size, knowledge, drafts and sample_of are left out then. procedures tries the procedures named.
export interface BacktestInput { sample_size?: number; knowledge?: BacktestKnowledge; drafts?: BacktestModelInput[]; sample_of?: string; purpose?: 'auto_answer_gate' | 'procedures'; procedures?: string[] }

const query = (values: Record<string, string | number | boolean | undefined>) => {
  const params = new URLSearchParams();
  for (const [key, value] of Object.entries(values)) if (value !== undefined && value !== '') params.set(key, String(value));
  const text = params.toString();
  return text ? `?${text}` : '';
};

export const backtestsApi = {
  list: () => request('/api/v1/ai/backtests', listSchema),
  get: (runId: string) => request(`/api/v1/ai/backtests/${encodeURIComponent(runId)}`, backtestSchema),
  estimate: (input: BacktestInput) => {
    const params = new URLSearchParams(query(input.purpose === 'auto_answer_gate' ? { purpose: input.purpose }
      : { purpose: input.purpose, sample_size: input.sample_size, knowledge: input.knowledge, sample_of: input.sample_of }).slice(1));
    for (const procedure of input.procedures ?? []) params.append('procedures', procedure);
    for (const draft of input.drafts ?? []) params.append('draft', `${draft.source}:${draft.provider_id ?? ''}:${draft.model}`);
    const text = params.toString();
    return request('/api/v1/ai/backtests/estimate' + (text ? `?${text}` : ''), estimateSchema);
  },
  // The person saw the estimate and confirmed it; the server refuses (409 backtest_estimate_changed) when it changed since.
  start: (input: BacktestInput & { estimate_micro_usd: number | null }, key: string) => request('/api/v1/ai/backtests', backtestSchema,
    { method: 'POST', headers: { 'Idempotency-Key': key }, body: JSON.stringify(input.purpose === 'auto_answer_gate'
      ? { purpose: input.purpose, estimate_micro_usd: input.estimate_micro_usd, confirm: true } : { ...input, confirm: true }) }),
  stop: (runId: string) => request(`/api/v1/ai/backtests/${encodeURIComponent(runId)}`, backtestSchema, { method: 'PATCH', body: JSON.stringify({ state: 'cancelled' }) }),
  remove: (runId: string) => requestNoContent(`/api/v1/ai/backtests/${encodeURIComponent(runId)}`, { method: 'DELETE' }),
  rows: (runId: string, filter: BacktestFilter, before?: number, limit = 50) =>
    request(`/api/v1/ai/backtests/${encodeURIComponent(runId)}/rows` + query({ ...filter, before, limit }), rowPageSchema),
  sorted: (runId: string, filter: BacktestSortedFilter, before?: number, limit = 50) =>
    request(`/api/v1/ai/backtests/${encodeURIComponent(runId)}/sorted` + query({
      automated: filter.sorted === undefined ? undefined : String(filter.sorted === 'automated'), need: filter.need, match: filter.match, before, limit,
    }), sortedPageSchema),
  row: (runId: string, conversationId: string, filter: BacktestFilter) =>
    request(`/api/v1/ai/backtests/${encodeURIComponent(runId)}/rows/${encodeURIComponent(conversationId)}` + query({ ...filter }), rowDetailSchema),
};
