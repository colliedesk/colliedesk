import { z } from 'zod';
import { json, optionalJson, request } from '../../api/client';
import type { OptionalBody, RequestBody } from '../../api/client';
import type { Generated } from '../../api/schemas';
import { noContentSchema } from '../../api/schemas';
import { kbArticleSchema } from './kb-api';

// Knowledge gaps: what readers asked for and did not find, grouped by their words.

const kinds = ['search_no_result', 'vote_no', 'chat_handoff', 'chat_unanswered', 'recurring_topic', 'requested', 'draft_missing_info', 'auto_answer_handoff'] as const;
export const gapKinds = kinds;
const kindSchema = z.enum(kinds) satisfies z.ZodType<Generated<'KBGapSignalKind'>>;
const personSchema = z.object({ agent_id: z.string().uuid().nullable(), name: z.string() }) satisfies z.ZodType<Generated<'SavedReplyPerson'>>;
const gapSchema = z.object({
  id: z.string().uuid(), title: z.string(), status: z.enum(['open', 'fixed', 'dismissed']), kinds: z.array(kindSchema),
  askers: z.number().int(), recent_askers: z.number().int(), conversation_count: z.number().int(), first_seen: z.string().datetime(), last_seen: z.string().datetime(),
  fixed_by_article: z.object({ id: z.string().uuid(), title: z.string() }).nullable(), fixed_automatically: z.boolean(),
  status_changed_by: personSchema.nullable(), status_changed_at: z.string().datetime().nullable(),
}) satisfies z.ZodType<Generated<'KBGap'>>;
const signalSchema = z.object({ kind: kindSchema, text: z.string(), note: z.string().nullable(), created_at: z.string().datetime() }) satisfies z.ZodType<Generated<'KBGapSignal'>>;
const conversationSchema = z.object({ conversation_id: z.string().uuid(), display_ref: z.string(), subject: z.string() }) satisfies z.ZodType<Generated<'KBConversationRef'>>;
const detailSchema = gapSchema.extend({ signal_count: z.number().int(), signals: z.array(signalSchema), conversations: z.array(conversationSchema) }) satisfies z.ZodType<Generated<'KBGapDetail'>>;
// The offer of drafts after an import (#349): its topics, what drafting them costs, and how far a run got.
const importEstimateSchema = z.object({
  drafts: z.number().int(), cost_micro_usd: z.number().int().nullable(), per_draft_micro_usd: z.number().int().nullable(),
  input_tokens: z.number().int(), output_tokens: z.number().int(), billed_to: z.enum(['server', 'workspace']),
  allowance_left_micro_usd: z.number().int().nullable(), fits: z.number().int().nullable(),
}) satisfies z.ZodType<Generated<'KBImportDraftsEstimate'>>;
const importTopicSchema = z.object({
  rank: z.number().int(), gap_id: z.string().uuid(), title: z.string(), conversations: z.number().int(), askers: z.number().int(),
  status: z.enum(['pending', 'queued', 'drafted', 'skipped_covered', 'skipped_closed', 'failed']),
  article: z.object({ id: z.string().uuid(), title: z.string(), status: z.enum(['draft', 'published']) }).nullable(), error_code: z.string().nullable(),
}) satisfies z.ZodType<Generated<'KBImportDraftsTopic'>>;
const importDraftsSchema = z.object({
  id: z.string().uuid(), source_name: z.enum(['freshdesk', 'helpscout']), import_finished_at: z.string().datetime(),
  status: z.enum(['waiting', 'too_few', 'ready', 'running', 'done', 'stopped']), stop_reason: z.enum(['stopped', 'ai_allowance_reached']).nullable(),
  hidden: z.boolean(), conversations_read: z.number().int(), min_conversations: z.number().int(), topics: z.array(importTopicSchema),
  estimate: importEstimateSchema, ai: z.object({ on: z.boolean() }), collection_id: z.string().uuid().nullable(),
  started_at: z.string().datetime().nullable(), finished_at: z.string().datetime().nullable(),
  // chosen counts the topics of the newest start, ended those of them that ended; stopped_by is the person who pressed Stop (null when the server stopped it).
  chosen: z.number().int(), ended: z.number().int(), stopped_by: personSchema.nullable(),
}) satisfies z.ZodType<Generated<'KBImportDrafts'>>;
const pageSchema = z.object({ items: z.array(gapSchema), import_drafts: importDraftsSchema.nullable() });
const requestedSchema = z.object({ gap: gapSchema, created: z.boolean(), added_to_existing: z.boolean() }) satisfies z.ZodType<Generated<'KBArticleRequest'>>;

export type KBGap = z.infer<typeof gapSchema>;
export type KBGapKind = z.infer<typeof kindSchema>;
export type KBGapStatus = KBGap['status'];
export type KBArticleRequest = z.infer<typeof requestedSchema>;
export type KBImportDrafts = z.infer<typeof importDraftsSchema>;
export type KBImportDraftsTopic = z.infer<typeof importTopicSchema>;

export const gapsApi = {
  list: (status: KBGapStatus, kind: KBGapKind | undefined, signal?: AbortSignal) => {
    const query = new URLSearchParams({ status });
    if (kind) query.set('kind', kind);
    return request(`/api/v1/kb/gaps?${query}`, pageSchema, { signal });
  },
  get: (id: string) => request(`/api/v1/kb/gaps/${id}`, detailSchema),
  update: (id: string, value: RequestBody<'updateKBGap'>) =>
    request(`/api/v1/kb/gaps/${id}`, gapSchema, { method: 'PATCH', body: json<'updateKBGap'>(value) }),
  // draft has the AI write the missing article as a draft in the first collection; key names the press.
  draft: (id: string, key: string) =>
    request(`/api/v1/kb/gaps/${id}/draft`, kbArticleSchema, { method: 'POST', headers: { 'Idempotency-Key': key } }),
  // start opens an empty draft titled as the gap, beside the conversations that asked for it; no AI writes it.
  start: (id: string, key: string) =>
    request(`/api/v1/kb/gaps/${id}/article`, kbArticleSchema, { method: 'POST', headers: { 'Idempotency-Key': key } }),
  // similar lists the open gaps close to these words, closest first: the ones a request with them would join.
  similar: (words: string, signal?: AbortSignal) =>
    request(`/api/v1/kb/gaps?${new URLSearchParams({ similar: words })}`, pageSchema, { signal }),
  // ask files the conversation's request for an article; asking again with the same words changes nothing.
  ask: (conversationId: string, value: OptionalBody<'requestKBArticle'>) =>
    request(`/api/v1/conversations/${conversationId}/article-request`, requestedSchema, { method: 'POST', body: optionalJson<'requestKBArticle'>(value) }),
  withdraw: (conversationId: string) =>
    request(`/api/v1/conversations/${conversationId}/article-request`, noContentSchema, { method: 'DELETE' }),
  // startImportDrafts drafts the chosen topics of an import's offer at the cost the person read; key names the press.
  startImportDrafts: (id: string, value: RequestBody<'startKBImportDrafts'>, key: string) =>
    request(`/api/v1/kb/gaps/import-drafts/${id}/start`, importDraftsSchema, { method: 'POST', headers: { 'Idempotency-Key': key }, body: json<'startKBImportDrafts'>(value) }),
  // updateImportDrafts stops a run (the drafts written stay) or folds the offer to one line and back.
  updateImportDrafts: (id: string, value: RequestBody<'updateKBImportDrafts'>) =>
    request(`/api/v1/kb/gaps/import-drafts/${id}`, importDraftsSchema, { method: 'PATCH', body: json<'updateKBImportDrafts'>(value) }),
  // fromReply keeps a sent reply as a draft article, with the customer question beside it.
  fromReply: (conversationId: string, messageId: string, key: string) =>
    request(`/api/v1/conversations/${conversationId}/messages/${messageId}/article`, kbArticleSchema, { method: 'POST', headers: { 'Idempotency-Key': key } }),
};
