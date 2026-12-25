import { z } from 'zod';
import { request } from './client';
import type { RequestBody } from './client';
import { noContentSchema } from './schemas';
import type { Generated, JsonResponse } from './schemas';

// The lookup servers (MCP) AI reply drafts read customer data from. They load with the Lookups tab, a lazy part
// of its own, so their schemas and calls are in neither the first bundle nor the settings page.

const argumentSchema = z.object({ name: z.string(), type: z.string(), required: z.boolean() }) satisfies z.ZodType<Generated<'AILookupArgument'>>;
const toolSchema = z.object({
  name: z.string(), title: z.string().nullable(), description: z.string(), arguments: z.array(argumentSchema), read_only: z.boolean(),
  fingerprint: z.string(), allowed: z.boolean(), customer_argument: z.string().nullable(), any_customer: z.boolean(), changed_at: z.string().datetime().nullable(),
  // A reason a newer server sends is kept as blocked, so the tool is never offered as one to allow.
  blocked_reason: z.enum(['not_read_only', 'schema_unsupported', 'not_offered']).nullable().catch('schema_unsupported'),
}) satisfies z.ZodType<Generated<'AILookupTool'>>;
const serverSchema = z.object({
  id: z.string().uuid(), label: z.string(), url: z.string(), auth_kind: z.enum(['none', 'bearer', 'header']), header_name: z.string().nullable(),
  credential_hint: z.string().nullable(), enabled: z.boolean(), check_status: z.enum(['ok', 'failing']),
  check_error_code: z.enum(['timeout', 'unreachable', 'blocked_address', 'auth', 'invalid_response', 'too_large']).nullable().catch(null),
  checked_at: z.string().datetime(), created_at: z.string().datetime(), calls_30d: z.number().int(), failed_30d: z.number().int(), tools: z.array(toolSchema),
}) satisfies z.ZodType<Generated<'AILookupServer'>>;
const serverListSchema = z.object({
  servers: z.array(serverSchema), server_limit: z.number().int(), tool_limit: z.number().int(), allowed_tools: z.number().int(), can_store_credentials: z.boolean(),
}) satisfies z.ZodType<JsonResponse<'listAILookupServers', 200>>;
const callSchema = z.object({
  id: z.string().uuid(), server_label: z.string(), tool: z.string(), status: z.enum(['started', 'ok', 'error']),
  // An unknown code (a newer server) has no words of its own.
  error_code: z.enum(['timeout', 'unreachable', 'blocked_address', 'auth', 'invalid_response', 'too_large', 'tool_error', 'changed', 'other_customer',
    'budget_reached', 'limit_reached', 'tools_refused']).nullable().catch(null),
  sent: z.boolean(), automatic: z.boolean(), conversation_id: z.string().uuid().nullable(), conversation_ref: z.string().nullable(),
  started_at: z.string().datetime(), latency_ms: z.number().int().nullable(),
}) satisfies z.ZodType<Generated<'AILookupCall'>>;
const callListSchema = z.object({ items: z.array(callSchema), next_before: z.string().uuid().nullable() }) satisfies z.ZodType<JsonResponse<'listAILookupCalls', 200>>;

export type AILookupServer = z.infer<typeof serverSchema>;
export type AILookupServerList = z.infer<typeof serverListSchema>;
export type AILookupTool = z.infer<typeof toolSchema>;
export type AILookupCall = z.infer<typeof callSchema>;
export type AILookupServerInput = RequestBody<'addAILookupServer'>;
export type AILookupServerChange = RequestBody<'updateAILookupServer'>;

const json = <Operation extends 'addAILookupServer' | 'updateAILookupServer' | 'setAILookupServerCredential'>(value: RequestBody<Operation>): string => JSON.stringify(value);
const base = '/api/v1/ai/lookup-servers';
const one = (id: string) => `${base}/${encodeURIComponent(id)}`;

export const aiLookupApi = {
  list: () => request(base, serverListSchema),
  // key names the press (api/use-create.ts). The server is checked before it is saved: a 422 says why it could not be.
  add: (input: AILookupServerInput, key: string) =>
    request('/api/v1/ai/lookup-servers', serverSchema, { method: 'POST', headers: { 'Idempotency-Key': key }, body: json<'addAILookupServer'>(input) }),
  update: (id: string, change: AILookupServerChange) => request(one(id), serverSchema, { method: 'PATCH', body: json<'updateAILookupServer'>(change) }),
  setCredential: (id: string, credential: string) =>
    request(`${one(id)}/credential`, serverSchema, { method: 'PUT', body: json<'setAILookupServerCredential'>({ credential }) }),
  check: (id: string) => request(`${one(id)}/check`, serverSchema, { method: 'POST' }),
  remove: (id: string) => request(one(id), noContentSchema, { method: 'DELETE' }),
  // The newest lookups first; before (next_before of the page read) lists the older ones.
  calls: (before?: string) => request(`/api/v1/ai/lookup-calls?${new URLSearchParams({ limit: '20', ...(before ? { before } : {}) })}`, callListSchema),
};
