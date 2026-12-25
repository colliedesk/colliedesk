import { z } from 'zod';
import { aiSourceSchema } from './ai-sources';
import { request } from '../../api/client';
import { autoAnswerArticleGateSchema, autoAnswerWorkspaceGateSchema } from '../../api/auto-answer-gate';
import type { Generated, JsonResponse } from '../../api/schemas';

// AI reply drafts load with their part of the reply box, so their schemas and calls are not in the first bundle.

const nullableDate = z.string().datetime().nullable();
// What AI read from the workspace's lookup servers while writing the draft. Only the type is here: this file is in
// the first bundle, and the block that shows the lookups loads with the draft panel.
export type AIDraftLookup = Generated<'AIDraftLookup'>;
// The procedure fields (#825) pass through unread here, typed by the contract: only the lazy draft parts show them.
const draftShape = z.object({
  id: z.string().uuid(), conversation_id: z.string().uuid(), status: z.enum(['queued', 'running', 'ready', 'failed', 'cancelled']),
  // written: words someone (usually an agent token) left for a person to send, shown even while AI drafts are off.
  source: z.enum(['ai', 'written']), cc: z.array(z.string()).nullable(),
  written_by: z.object({ token_label: z.string().nullable(), agent_name: z.string() }).nullable(),
  // Files left with a written draft: only the team sees them until a person sends the draft with them.
  files: z.array(z.object({ id: z.string().uuid(), filename: z.string(), content_type: z.string(), size: z.number().int().nonnegative(), created_at: z.string().datetime() })),
  error_code: z.string().nullable(), prompt: z.string(), text: z.string().nullable(), missing_info: z.string().nullable(),
  sources: z.array(aiSourceSchema),
  lookups: z.array(z.unknown() as z.ZodType<AIDraftLookup>),
  warnings: z.array(z.object({ kind: z.enum(['email', 'number', 'name', 'script', 'placeholder', 'link', 'unverified_customer']), value: z.string() })),
  model: z.string().nullable(), outcome: z.enum(['sent_unchanged', 'sent_edited', 'discarded', 'superseded', 'expired', 'auto_sent']).nullable(),
  similarity: z.number().nullable(), sent_message_id: z.string().uuid().nullable(), requested_by_agent_id: z.string().uuid().nullable(),
  automatic: z.boolean(), answers_message_id: z.string().uuid().nullable(), reply_needed: z.boolean().nullable(),
  created_at: z.string().datetime(), ready_at: nullableDate, decided_at: nullableDate,
  decided_by_name: z.string().nullable(), restored_at: nullableDate,
  // Auto-answer, measured once a person decided (null before, so it never sways them): whether AI would have sent this
  // automatic draft by itself, why not, and the gate at the time. An unknown reason from a newer server is kept.
  auto_send_candidate: z.boolean().nullable(), would_auto_send: z.boolean().nullable(),
  auto_send_excluded: z.string().nullable() as z.ZodType<Generated<'AIDraft'>['auto_send_excluded']>,
  gate_snapshot: z.object({ at: z.string().datetime(), workspace: autoAnswerWorkspaceGateSchema, articles: z.array(autoAnswerArticleGateSchema) }).nullable(),
  // AI sends by itself: when the held reply goes unless someone stops it, and why and by whom it stopped.
  auto_send_at: nullableDate, auto_send_stopped_at: nullableDate,
  // Only the type lists the reasons (the first bundle carries this file): one without words shows no line.
  auto_send_stopped_reason: z.string().nullable() as z.ZodType<Generated<'AIDraft'>['auto_send_stopped_reason']>,
  auto_send_stopped_by_name: z.string().nullable(),
}).loose() satisfies z.ZodType<Omit<Generated<'AIDraft'>, 'procedure' | 'procedure_pick' | 'procedure_chosen_by'>>;
export type AIDraft = Generated<'AIDraft'>;
export const aiDraftSchema = draftShape as unknown as z.ZodType<AIDraft>;
const aiDraftListSchema = z.object({ items: z.array(aiDraftSchema), next_before: z.string().uuid().nullable() }) satisfies z.ZodType<JsonResponse<'listAIDrafts', 200>>;

const base = (conversation: string) => `/api/v1/conversations/${conversation}/ai-drafts`;

export const aiDraftApi = {
  // A page of drafts, newest first; before (next_before of the page read) lists the older ones.
  list: (conversation: string, before?: string) => request(`${base(conversation)}${before ? `?${new URLSearchParams({ before })}` : ''}`, aiDraftListSchema),
  // wait holds the answer up to that many seconds while the draft is written.
  get: (conversation: string, id: string, wait = 0, signal?: AbortSignal) => request(`${base(conversation)}/${id}${wait ? `?wait=${wait}` : ''}`, aiDraftSchema, { signal }),
  create: (conversation: string, prompt: string) => request(base(conversation), aiDraftSchema, { method: 'POST', body: JSON.stringify({ prompt }) }),
  discard: (conversation: string, id: string) => request(`${base(conversation)}/${id}/discard`, aiDraftSchema, { method: 'POST' }),
  // Stops the reply AI holds to send by itself: Stop, or a person taking the draft (used_or_discarded) before it goes in the box.
  stopAutoSend: (conversation: string, id: string, reason: 'stopped' | 'used_or_discarded' = 'stopped') =>
    request(`${base(conversation)}/${id}/auto-send/stop`, aiDraftSchema, { method: 'POST', body: JSON.stringify({ reason }) }),
  // Brings an earlier written draft back above the reply box, with its files.
  restore: (conversation: string, id: string) => request(`${base(conversation)}/${id}/restore`, aiDraftSchema, { method: 'POST' }),
};

// Where a file of a draft downloads from.
export const draftFileHref = (draft: AIDraft, file: string) => `${base(draft.conversation_id)}/${draft.id}/files/${file}`;

// The written drafts that wait on a conversation for a person to send.
export const waitingWritten = (drafts: AIDraft[] | undefined) => (drafts ?? []).filter((draft) => draft.source === 'written' && draft.status === 'ready' && draft.outcome === null);

// The earlier written drafts a person can bring back: replaced, expired or discarded, text still kept.
export const earlierWritten = (drafts: AIDraft[] | undefined) => (drafts ?? []).filter((draft) => draft.source === 'written' && draft.status === 'ready'
  && (draft.outcome === 'superseded' || draft.outcome === 'expired' || draft.outcome === 'discarded') && draft.text !== null);

export const writing = (draft: AIDraft | undefined) => draft?.status === 'queued' || draft?.status === 'running';

// The automatic drafts a person decided on, which the timeline marks with what AI would have done: sent (on the
// reply), or discarded by a person. A discard on resolve, a newer draft and expiry carry no mark, nor does a draft
// the server has not measured (null until a person decided).
export const decidedAutomatic = (drafts: AIDraft[] | undefined) => (drafts ?? []).filter((draft) => draft.automatic && draft.source === 'ai'
  && draft.would_auto_send !== null && (draft.outcome === 'sent_unchanged' || draft.outcome === 'sent_edited'
    || (draft.outcome === 'discarded' && draft.decided_by_name !== null)));

// A reply AI holds to send by itself: written, undecided, not stopped. Past its time it is still held until the worker
// sends it or records why not, so Use draft and Discard still stop it first.
export const heldAutoSend = (draft: AIDraft | undefined) => draft !== undefined && draft.status === 'ready' && draft.outcome === null
  && draft.auto_send_at !== null && draft.auto_send_stopped_at === null;
