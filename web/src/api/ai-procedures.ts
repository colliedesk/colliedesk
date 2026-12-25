import { z } from 'zod';
import { request } from './client';
import type { RequestBody } from './client';
import { noContentSchema } from './schemas';
import type { Generated, JsonResponse } from './schemas';

// Procedures (#825): how the team handles a kind of request, for AI to follow. They load with their lazy parts (the
// Procedures tab, the draft panel, the backtest dialog), so their schemas and calls are not in the first bundle.

const date = z.string().datetime();
const count = z.number().int();
const id = z.string().uuid();

const toolSchema = z.object({
  server_id: id, server_label: z.string(), tool: z.string(), title: z.string().nullable(), available: z.boolean(),
  // A reason a newer server sends reads as turned off in Lookups.
  unavailable_reason: z.enum(['server_removed', 'server_off', 'tool_off', 'tool_gone']).nullable().catch('tool_off'),
}) satisfies z.ZodType<Generated<'AIProcedureTool'>>;
const changeShape = {
  version: count, kind: z.enum(['create', 'edit', 'delete', 'restore', 'undelete']), restored_from_version: count.nullable(),
  changed_by: z.object({ agent_id: id.nullable(), name: z.string() }).nullable(),
  token: z.object({ id: id.nullable(), label: z.string() }).nullable(), created_at: date,
};
// A kind a newer server adds reads as a number to check, so the list still loads.
const warningKind = z.enum(['email', 'number', 'name', 'link', 'placeholder', 'script']).catch('number');
const sourceSchema = z.object({ conversation_id: id, number: count, subject: z.string().nullable(), resolved_at: date }) satisfies z.ZodType<Generated<'AIProcedureSource'>>;
const textShape = { name: z.string(), use_when: z.string(), steps: z.string(), hand_off_when: z.string(), tools: z.array(toolSchema) };
export const procedureSchema = z.object({
  id, ...textShape, version: count, live_version: count.nullable(),
  numbers_30d: z.object({ drafts: count, sent: count, corrected: count, handed_off: count, resolved: count, cost_micro_usd: count.nullable() }),
  last_replay: z.object({ run_id: id, version: count, at: date, used_for: count, scored: count }).nullable(),
  last_change: z.object(changeShape).nullable(),
  created_at: date, updated_at: date, deleted_at: date.nullable(), purges_at: date.nullable(),
  // A suggestion AI wrote from past conversations: what it repeats from them and which they were.
  origin: z.enum(['person', 'history']), needs_confirmation: z.boolean(), warnings: z.array(z.object({ kind: warningKind, value: z.string() })), source_conversations: z.array(sourceSchema),
}) satisfies z.ZodType<Generated<'AIProcedure'>>;
const estimateSchema = z.object({
  conversations: count, available: count, min_conversations: count, enough: z.boolean(), max_suggestions: count, calls: count, estimate_micro_usd: count.nullable(),
  billed_to: z.enum(['server', 'workspace']), provider_label: z.string(), model: z.string(), allowance_left_micro_usd: count.nullable(), allowance_short: z.boolean(), minutes: count,
}) satisfies z.ZodType<Generated<'AIProcedureSuggestionEstimate'>>;
const runSchema = z.object({
  id, state: z.enum(['queued', 'running', 'finished', 'failed', 'cancelled', 'too_few']), trigger: z.enum(['import', 'manual']), conversations: count, conversations_read: count,
  kinds: count, written: count, error_code: z.string().nullable(), estimate_micro_usd: count.nullable(), cost_micro_usd: count.nullable(), minutes_left: count.nullable(),
  requested_by: z.object({ agent_id: id.nullable(), name: z.string() }).nullable(), created_at: date, finished_at: date.nullable(),
}) satisfies z.ZodType<Generated<'AIProcedureSuggestionRun'>>;
const listSchema = z.object({ items: z.array(procedureSchema), limit: count, live_limit: count, suggestion: runSchema.nullable() }) satisfies z.ZodType<Generated<'AIProcedureList'>>;
const versionSchema = z.object({ ...changeShape, ...textShape }) satisfies z.ZodType<Generated<'AIProcedureVersion'>>;
const versionPageSchema = z.object({ items: z.array(versionSchema), next_before_version: count.nullable() }) satisfies z.ZodType<JsonResponse<'listAIProcedureVersions', 200>>;
const behindSchema = z.object({
  draft_id: id, conversation_id: id, number: count.nullable(), subject: z.string(), version: count,
  result: z.enum(['sent', 'corrected', 'waiting', 'unused']), handed_off: z.boolean(), resolved: z.boolean(), ready_at: date,
}) satisfies z.ZodType<Generated<'AIProcedureDraft'>>;
const behindPageSchema = z.object({ items: z.array(behindSchema), next_before: id.nullable() }) satisfies z.ZodType<Generated<'AIProcedureDraftPage'>>;

export type AIProcedure = z.infer<typeof procedureSchema>;
export type AIProcedureList = z.infer<typeof listSchema>;
export type AIProcedureTool = z.infer<typeof toolSchema>;
export type AIProcedureVersion = z.infer<typeof versionSchema>;
export type AIProcedureDraft = z.infer<typeof behindSchema>;
export type AIProcedureDraftPage = z.infer<typeof behindPageSchema>;
export type AIProcedureInput = RequestBody<'createAIProcedure'>;
export type AIProcedureChange = RequestBody<'updateAIProcedure'>;
export type AIProcedureSuggestionEstimate = z.infer<typeof estimateSchema>;
export type AIProcedureSuggestionRun = z.infer<typeof runSchema>;
export type AIProcedureSuggestionInput = RequestBody<'startAIProcedureSuggestions'>;
export type AIProcedureOutcome = 'all' | 'sent' | 'corrected' | 'handed_off' | 'resolved';

const base = '/api/v1/ai/procedures';
const one = (procedureId: string) => `${base}/${encodeURIComponent(procedureId)}`;

export const aiProcedureApi = {
  list: (trash = false) => request(`${base}${trash ? '?trash=true' : ''}`, listSchema),
  get: (procedureId: string) => request(one(procedureId), procedureSchema),
  // key names the press (api/use-create.ts).
  create: (input: AIProcedureInput, key: string) =>
    request('/api/v1/ai/procedures', procedureSchema, { method: 'POST', headers: { 'Idempotency-Key': key }, body: JSON.stringify(input) }),
  update: (procedureId: string, change: AIProcedureChange) => request(one(procedureId), procedureSchema, { method: 'PATCH', body: JSON.stringify(change) }),
  remove: (procedureId: string, updatedAt: string) => request(`${one(procedureId)}?${new URLSearchParams({ updated_at: updatedAt })}`, noContentSchema, { method: 'DELETE' }),
  restore: (procedureId: string, updatedAt: string, key: string) => request(`/api/v1/ai/procedures/${encodeURIComponent(procedureId)}/restore`, procedureSchema,
    { method: 'POST', headers: { 'Idempotency-Key': key }, body: JSON.stringify({ updated_at: updatedAt }) }),
  versions: (procedureId: string, before?: number) => request(`${one(procedureId)}/versions${before ? `?before_version=${before}` : ''}`, versionPageSchema),
  restoreVersion: (procedureId: string, version: number, updatedAt: string, key: string) => request(`/api/v1/ai/procedures/${encodeURIComponent(procedureId)}/versions/${version}/restore`, procedureSchema,
    { method: 'POST', headers: { 'Idempotency-Key': key }, body: JSON.stringify({ updated_at: updatedAt }) }),
  suggestionEstimate: () => request(`${base}/suggestions/estimate`, estimateSchema),
  // key names the press (api/use-create.ts).
  suggest: (input: AIProcedureSuggestionInput, key: string) =>
    request('/api/v1/ai/procedures/suggestions', runSchema, { method: 'POST', headers: { 'Idempotency-Key': key }, body: JSON.stringify(input) }),
  stopSuggestions: (runId: string) => request(`${base}/suggestions/${encodeURIComponent(runId)}`, runSchema, { method: 'PATCH', body: JSON.stringify({ state: 'cancelled' }) }),
  drafts: (procedureId: string, outcome: AIProcedureOutcome, before?: string) =>
    request(`${one(procedureId)}/drafts?${new URLSearchParams({ outcome, ...(before ? { before } : {}) })}`, behindPageSchema),
};
