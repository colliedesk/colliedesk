import { z } from 'zod';
import { json, request } from './client';
import type { RequestBody } from './client';
import type { Generated } from './schemas';
import { statusSchema } from './schemas';

// The intake queue of chat channels (docs/user/review.md). It loads with the Review page, a lazy part,
// so its schemas and calls are not in the first bundle.

const uuid = z.string().uuid();
const date = z.string().datetime();

const chatSenderSchema = z.object({ kind: z.string().nullable(), value: z.string().nullable(), name: z.string().nullable() }) satisfies z.ZodType<Generated<'ChatSender'>>;

export const chatItemSchema = z.object({
  id: uuid, thread_id: uuid, direction: z.enum(['in', 'out']), role: z.enum(['customer', 'staff', 'bot']),
  sender: chatSenderSchema, contact_id: uuid.nullable(), agent_id: uuid.nullable(), is_other_customer: z.boolean(), body: z.string(),
  external_id: z.string().nullable(), quote_external_id: z.string().nullable(), message_id: uuid.nullable(),
  disposition: z.enum(['unresolved', 'gathering', 'conversation', 'pending_review', 'not_request', 'staff', 'bot', 'archived']),
  disposition_reason: z.string().nullable(), occurred_at: date,
  files: z.array(z.object({ name: z.string(), content_type: z.string(), status: z.string(), size: z.number().int().nullable(), error: z.string().nullable() })),
  linked: z.boolean(),
  link_reason: z.enum(['opened', 'gathered', 'command', 'ai', 'agent', 'reopen', 'reply', 'import']).nullable(),
  // A notice sent where no conversation is; an older server sends nothing.
  delivery_status: z.enum(['queued', 'sent', 'failed']).nullable().optional(),
}) satisfies z.ZodType<Generated<'ChatItem'>>;

const deciderSchema = z.enum(['rules', 'ai', 'agent']);
const ignoreReasonSchema = z.enum(['chat', 'handled_in_chat', 'duplicate', 'other']);
const replyKindSchema = z.enum(['substantive', 'acknowledgement']);

const intakeSuggestionSchema = z.object({
  decision_id: uuid, action: z.enum(['create', 'attach', 'ignore']), target_conversation_id: uuid.nullable(), target_subject: z.string().nullable(),
  target_status: statusSchema.nullable(), runner_up_conversation_id: uuid.nullable(), runner_up_subject: z.string().nullable(), runner_up_confidence: z.number().nullable(),
  confidence: z.number().nullable(), command: z.string().nullable(), subject: z.string().nullable(), reply_kind: replyKindSchema.nullable(),
  ignore_reason: ignoreReasonSchema.nullable(), reason: z.string().nullable(),
  not_applied_reason: z.enum(['level_suggest', 'below_threshold', 'too_old', 'credential', 'person_first', 'target_changed', 'lane_blocked', 'gate_closed', 'limit', 'error',
    'several_candidates', 'no_content', 'other_customers']),
  reads_whole_card: z.boolean(), created_at: date,
}) satisfies z.ZodType<Generated<'IntakeSuggestion'>>;

// What AI decided by itself of a card: how sure, why, the model asked and the one that answered.
export const intakeAIDecisionSchema = z.object({
  decision_id: uuid, action: z.enum(['create', 'attach', 'ignore']), target_conversation_id: uuid.nullable(), confidence: z.number().nullable(),
  runner_up_confidence: z.number().nullable(), reason: z.string().nullable(), model: z.string().nullable(), fallback_model: z.string().nullable(), created_at: date,
}) satisfies z.ZodType<Generated<'IntakeAIDecision'>>;

export const intakeGatheringSchema = z.object({
  id: uuid, channel_id: uuid, scope: z.string(), thread_id: uuid.nullable(), lane_key: z.string(), contact_id: uuid.nullable(),
  state: z.enum(['deciding', 'review', 'created', 'attached', 'ignored', 'applied', 'cancelled']),
  review_reason: z.enum(['no_command', 'ai_unsure', 'ai_unavailable', 'too_old', 'credential', 'target_changed', 'lane_blocked', 'requeued', 'gate_closed', 'ai_suggests']).nullable(),
  rules: z.object({ action: z.enum(['create', 'attach', 'review', 'archive']), rule: z.string(), basis: z.enum(['match', 'default']), target_conversation_id: uuid.nullable() }),
  conversation_id: uuid.nullable(), decided_by: deciderSchema.nullable(), decided_at: date.nullable(), decided_by_agent_id: uuid.nullable(),
  ignore_reason: ignoreReasonSchema.nullable(), fallback: z.boolean(), opened_at: date, closed_at: date, decide_by: date.nullable(),
  requeued_at: date.nullable(), requeued_by_agent_id: uuid.nullable(), item_count: z.number().int(), sender: chatSenderSchema,
  place: z.object({ kind: z.enum(['direct', 'group']), name: z.string().nullable() }).nullable(), preview: z.string(),
  suggestion: intakeSuggestionSchema.nullable(), ai_decision: intakeAIDecisionSchema.nullable(), conversation_ref: z.string().nullable(),
  // The card's first files, so a picture or a video shows without opening it.
  files: z.array(z.object({ item_id: uuid, index: z.number().int().nonnegative(), name: z.string(), content_type: z.string(), status: z.string(),
    size: z.number().int().nullable(), error: z.string().nullable() })),
}) satisfies z.ZodType<Generated<'IntakeGathering'>>;

export const intakeDecisionSchema = z.object({
  id: uuid, decider: z.enum(['ai', 'agent']), basis: z.enum(['model', 'person']), action: z.enum(['create', 'attach', 'ignore', 'review']),
  target_conversation_id: uuid.nullable(), runner_up_conversation_id: uuid.nullable(), runner_up_confidence: z.number().nullable(),
  command: z.string().nullable(), subject: z.string().nullable(), reply_kind: replyKindSchema.nullable(),
  confidence: z.number().nullable(), reason: z.string().nullable(), applied: z.boolean(), not_applied_reason: z.string().nullable(),
  ignore_reason: ignoreReasonSchema.nullable(), fallback: z.boolean(), corrects_decision_id: uuid.nullable(),
  follows_decision_id: uuid.nullable(), error_code: z.string().nullable(), model: z.string().nullable(), fallback_model: z.string().nullable(), agent_id: uuid.nullable(), via_token: z.boolean(), created_at: date,
}) satisfies z.ZodType<Generated<'IntakeDecision'>>;

export const intakeCandidateSchema = z.object({
  conversation_id: uuid, subject: z.string(), status: statusSchema, contact_id: uuid, contact_name: z.string(), channel_id: uuid.nullable(),
  updated_at: date, resolved: z.boolean(), conversation_ref: z.string().nullable(), assignee_id: uuid.nullable(), assignee_name: z.string().nullable(),
  message_count: z.number().int(), last_message: z.object({ body: z.string(), from_team: z.boolean(), at: date }).nullable(),
}) satisfies z.ZodType<Generated<'IntakeCandidate'>>;

export const intakeGatheringDetailSchema = intakeGatheringSchema.extend({
  items: z.array(chatItemSchema), decisions: z.array(intakeDecisionSchema), candidates: z.array(intakeCandidateSchema), commands: z.array(z.string()),
  // What was said around the card, and the team's last answer after it, while it is to be decided.
  context: z.array(chatItemSchema), team_reply: z.object({ name: z.string().nullable(), at: date, customer_wrote_since: z.boolean() }).nullable(),
}) satisfies z.ZodType<Generated<'IntakeGatheringDetail'>>;

const intakeGatheringPageSchema = z.object({ items: z.array(intakeGatheringSchema), next_cursor: z.string().nullable() }) satisfies z.ZodType<Generated<'IntakeGatheringPage'>>;
const intakeGatheringDetailPageSchema = z.object({ items: z.array(intakeGatheringDetailSchema), next_cursor: z.string().nullable() }) satisfies z.ZodType<Generated<'IntakeGatheringDetailPage'>>;

export const intakeStatsSchema = z.object({
  days: z.number().int(), gatherings: z.number().int(), by_state: z.record(z.string(), z.number().int()), decided_by: z.record(z.string(), z.number().int()),
  fallback: z.number().int(), ai_decisions: z.number().int(), ai_corrected: z.number().int(),
}) satisfies z.ZodType<Generated<'IntakeStats'>>;

export type ChatItem = z.infer<typeof chatItemSchema>;
export type IntakeGathering = z.infer<typeof intakeGatheringSchema>;
export type IntakeGatheringDetail = z.infer<typeof intakeGatheringDetailSchema>;
export type IntakeDecision = z.infer<typeof intakeDecisionSchema>;
export type IntakeCandidate = z.infer<typeof intakeCandidateSchema>;
export type IntakeSuggestion = z.infer<typeof intakeSuggestionSchema>;
export type IntakeAIDecision = z.infer<typeof intakeAIDecisionSchema>;
export type IntakeStats = z.infer<typeof intakeStatsSchema>;
export type IntakeDecideInput = RequestBody<'decideIntakeGathering'>;
export type IntakeIgnoreReason = z.infer<typeof ignoreReasonSchema>;
export type IntakeListState = 'review' | 'ignored' | 'decided';
export interface IntakeListQuery { state: IntakeListState; decided_by?: 'rules' | 'ai' | 'agent'; channel_id?: string; scope?: string; cursor?: string }

const query = (values: object) => {
  const search = new URLSearchParams();
  for (const [key, value] of Object.entries(values)) if (typeof value === 'string' && value !== '') search.set(key, value);
  return search.toString();
};

export const intakeApi = {
  list: (filter: IntakeListQuery) => request(`/api/v1/intake/gatherings?${query(filter)}`, intakeGatheringPageSchema),
  // Cards with their detail, ten a page: what a person reads to decide them.
  listDetailed: (filter: IntakeListQuery) => request(`/api/v1/intake/gatherings?${query({ ...filter, detail: 'true' })}`, intakeGatheringDetailPageSchema),
  get: (id: string) => request(`/api/v1/intake/gatherings/${id}`, intakeGatheringDetailSchema),
  // A decision takes the key of its press (Idempotency-Key, from api/use-create): a repeat answers the first.
  decide: (id: string, input: IntakeDecideInput, key: string) => request(`/api/v1/intake/gatherings/${id}/decide`, intakeGatheringDetailSchema,
    { method: 'POST', headers: { 'Idempotency-Key': key }, body: json<'decideIntakeGathering'>(input) }),
  requeue: (id: string, key: string) => request(`/api/v1/intake/gatherings/${id}/requeue`, intakeGatheringDetailSchema, { method: 'POST', headers: { 'Idempotency-Key': key } }),
  stats: (channelID?: string) => request(`/api/v1/intake/stats?${query({ channel_id: channelID, days: '7' })}`, intakeStatsSchema),
};
