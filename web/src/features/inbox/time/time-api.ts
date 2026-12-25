import { z } from 'zod';
import { json, request } from '../../../api/client';
import type { RequestBody } from '../../../api/client';
import type { Generated, JsonResponse } from '../../../api/schemas';

// A conversation's time entries are checked here, in the part that draws them, so the first bundle carries none
// of their shape. The list itself is asked for in api/client.ts: it goes out with the open ticket.
const timeEntrySchema = z.object({
  id: z.string().uuid(), conversation_id: z.string().uuid(), agent_id: z.string().uuid().nullable(), agent_name: z.string(),
  minutes: z.number().int().nonnegative(), note: z.string(), billable: z.boolean(), executed_at: z.string().datetime(),
  updated_at: z.string().datetime().nullable(), token_label: z.string().nullable(), imported: z.boolean(), editable: z.boolean(),
}) satisfies z.ZodType<Generated<'TimeEntry'>>;
const timeEntryListSchema = z.object({ items: z.array(timeEntrySchema), deleted_count: z.number().int().nonnegative() }) satisfies z.ZodType<JsonResponse<'listTimeEntries', 200>>;

export type TimeEntry = z.infer<typeof timeEntrySchema>;
export type TimeEntryList = z.infer<typeof timeEntryListSchema>;
export type NewTimeEntry = RequestBody<'createTimeEntry'>;
export type TimeEntryChanges = RequestBody<'updateTimeEntry'>;

export const readTimeEntries = (answer: unknown) => timeEntryListSchema.parse(answer);

const entries = (conversationId: string) => `/api/v1/conversations/${conversationId}/time-entries`;

export const timeApi = {
  deleted: (conversationId: string) => request(`${entries(conversationId)}?deleted=true`, timeEntryListSchema),
  log: (conversationId: string, entry: NewTimeEntry, key: string) =>
    request(`/api/v1/conversations/${conversationId}/time-entries`, timeEntrySchema, { method: 'POST', headers: { 'Idempotency-Key': key }, body: json<'createTimeEntry'>(entry) }),
  update: (conversationId: string, entryId: string, changes: TimeEntryChanges) =>
    request(`${entries(conversationId)}/${entryId}`, timeEntrySchema, { method: 'PATCH', body: json<'updateTimeEntry'>(changes) }),
  remove: (conversationId: string, entryId: string) => request(`${entries(conversationId)}/${entryId}`, timeEntrySchema, { method: 'DELETE' }),
  restore: (conversationId: string, entryId: string) => request(`${entries(conversationId)}/${entryId}/restore`, timeEntrySchema, { method: 'POST' }),
};
