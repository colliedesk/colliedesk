import { z } from 'zod';
import { json, request } from './client';
import type { RequestBody } from './client';
import { noContentSchema } from './schemas';
import type { Generated } from './schemas';

// A team's own fields (#443) are read and written by the parts that draw them, so the first bundle carries none of
// their shape.

const fieldType = z.enum(['text', 'number', 'dropdown', 'date']);
const option = z.object({ id: z.string(), label: z.string(), archived: z.boolean() });
const fieldSchema = z.object({
  id: z.string(), name: z.string(), type: fieldType, required_on_close: z.boolean(), position: z.number().int(), archived_at: z.string().nullable(),
  options: z.array(option), conversations: z.number().int().nullable(), imported_from: z.enum(['freshdesk']).nullable(), updated_at: z.string(),
}) satisfies z.ZodType<Generated<'ConversationField'>>;
const listSchema = z.object({ items: z.array(fieldSchema), limit: z.number().int() }) satisfies z.ZodType<Generated<'ConversationFieldList'>>;

const named = z.object({ id: z.string(), name: z.string(), type: fieldType });
const valueSchema = z.object({
  field: named.extend({ required_on_close: z.boolean(), archived: z.boolean() }),
  value: z.string().nullable(), option_id: z.string().nullable(), source: z.enum(['person', 'token', 'import']).nullable(),
  updated_at: z.string().nullable(), updated_by_name: z.string().nullable(),
}) satisfies z.ZodType<Generated<'ConversationFieldValue'>>;
const valuesSchema = z.object({ items: z.array(valueSchema), missing_to_close: z.array(named) }) satisfies z.ZodType<Generated<'ConversationFieldValues'>>;

export type FieldType = z.infer<typeof fieldType>;
export type FieldOption = z.infer<typeof option>;
export type ConversationField = z.infer<typeof fieldSchema>;
export type FieldList = z.infer<typeof listSchema>;
export type FieldValue = z.infer<typeof valueSchema>;
export type FieldValues = z.infer<typeof valuesSchema>;
export type NamedField = z.infer<typeof named>;
export type NewField = RequestBody<'createConversationField'>;
export type FieldChange = RequestBody<'updateConversationField'>;

// The query keys: the definitions of the workspace, and one conversation's values.
export const fieldsKey = ['conversation-fields'] as const;
export const valuesKey = (conversationId: string) => ['conversation-field-values', conversationId] as const;

const path = '/api/v1/conversation-fields';

export const fieldsApi = {
  // Active and archived, without counts: what the inbox needs to draw and filter.
  list: () => request(path, listSchema),
  // Settings counts the conversations holding each.
  listCounted: () => request(`${path}?counts=true`, listSchema),
  values: (conversationId: string) => request(`/api/v1/conversations/${conversationId}/fields`, valuesSchema),
  create: (value: NewField, key: string) => request(path, fieldSchema, { method: 'POST', headers: { 'Idempotency-Key': key }, body: json<'createConversationField'>(value) }),
  change: (id: string, value: FieldChange) => request(`${path}/${id}`, fieldSchema, { method: 'PATCH', body: json<'updateConversationField'>(value) }),
  remove: (id: string) => request(`${path}/${id}`, noContentSchema, { method: 'DELETE' }),
};
