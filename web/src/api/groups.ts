import { z } from 'zod';
import { json, request } from './client';
import type { RequestBody } from './client';
import { noContentSchema } from './schemas';
import type { Generated } from './schemas';

// Groups (#442) are read and written by the parts that draw them, so the first bundle carries none of their shape.

const member = z.object({ id: z.string(), name: z.string(), email: z.string(), active: z.boolean() });
const waiting = z.object({ external_id: z.string(), name: z.string(), email: z.string(), invited: z.boolean(), inactive_at_source: z.boolean() });
const groupSchema = z.object({
  id: z.string(), name: z.string(), description: z.string(), mine: z.boolean(), archived_at: z.string().nullable(), member_count: z.number().int(),
  members: z.array(member).nullable(), waiting: z.array(waiting).nullable(), open_conversations: z.number().int().nullable(),
  conversations: z.number().int().nullable(), imported_from: z.enum(['freshdesk']).nullable(), updated_at: z.string(),
}) satisfies z.ZodType<Generated<'Group'>>;
const listSchema = z.object({ items: z.array(groupSchema), limit: z.number().int() }) satisfies z.ZodType<Generated<'GroupList'>>;

export type Group = z.infer<typeof groupSchema>;
export type GroupList = z.infer<typeof listSchema>;
export type GroupMember = z.infer<typeof member>;
export type NewGroup = RequestBody<'createGroup'>;
export type GroupChange = RequestBody<'updateGroup'>;

// The query keys: the workspace's groups, archived ones included, and the same with their counts (Settings).
// The inbox names a group view from this cache, so it keeps the same key.
export const groupsKey = ['groups'] as const;

export const groupsApi = {
  list: () => request('/api/v1/groups', listSchema),
  listCounted: () => request('/api/v1/groups?counts=true', listSchema),
  create: (value: NewGroup, key: string) => request('/api/v1/groups', groupSchema, { method: 'POST', headers: { 'Idempotency-Key': key }, body: json<'createGroup'>(value) }),
  change: (id: string, value: GroupChange) => request(`/api/v1/groups/${id}`, groupSchema, { method: 'PATCH', body: json<'updateGroup'>(value) }),
  remove: (id: string) => request(`/api/v1/groups/${id}`, noContentSchema, { method: 'DELETE' }),
};

export const groupsQuery = { queryKey: groupsKey, queryFn: groupsApi.list };

// The groups in use, in the server's order (by name).
export const inUse = (groups: Group[] = []) => groups.filter((group) => !group.archived_at);
