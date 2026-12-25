import { z } from 'zod';
import { json, request } from './client';
import type { RequestBody } from './client';
import { noContentSchema, roleRefSchema } from './schemas';
import type { Generated, JsonResponse } from './schemas';

// Invites load with the pages that use them (Settings → Members, the setup flow and the import's people), so their
// schemas and calls are in neither the first bundle nor the sign-in page.

const nullableDate = z.string().datetime().nullable();
export const inviteSchema = z.object({
  // Emails are plain strings: the server checks an address, and one it kept must not make the list unreadable.
  id: z.string().uuid(), email: z.string(), roles: z.array(roleRefSchema), created_by_email: z.string(),
  created_at: z.string().datetime(), expires_at: z.string().datetime(), used_at: nullableDate, revoked_at: nullableDate,
  state: z.enum(['sending', 'sent', 'not_sent', 'link_made', 'opened', 'joined', 'expired', 'revoked']),
  sent_at: nullableDate, opened_at: nullableDate, send_error: z.enum(['refused', 'gave_up', 'inviter_changed']).nullable(),
}) satisfies z.ZodType<Generated<'Invite'>>;
export const inviteListSchema = z.object({ items: z.array(inviteSchema), can_email: z.boolean(), seats_left: z.number().int().nullable() }) satisfies z.ZodType<JsonResponse<'listInvites', 200>>;
// A repeat of the same press (200) answers the invite without its one-time link.
export const inviteCreatedSchema = z.object({ invite: inviteSchema, url: z.string().url().optional() }) satisfies z.ZodType<JsonResponse<'createInvite', 201> | JsonResponse<'createInvite', 200>>;
const itemSchema = z.object({
  input: z.string(), email: z.string().nullable(),
  outcome: z.enum(['invited', 'already_invited', 'already_member', 'deactivated', 'invalid_email', 'no_seat', 'email_limit']),
  message: z.string(), invite: inviteSchema.nullable(), url: z.string().url().nullable(),
  member: z.object({ id: z.string().uuid(), role_ids: z.array(z.string().uuid()).nullable() }).nullable(),
});
export const inviteBatchSchema = z.object({ delivery: z.enum(['email', 'link']), items: z.array(itemSchema), seats_left: z.number().int().nullable() }) satisfies z.ZodType<JsonResponse<'createInvites', 201> | JsonResponse<'createInvites', 200>>;
export const inviteResentSchema = z.object({ invite: inviteSchema, url: z.string().url().nullable() }) satisfies z.ZodType<JsonResponse<'resendInvite', 201> | JsonResponse<'resendInvite', 200>>;
export type InviteBatch = z.infer<typeof inviteBatchSchema>;
export type InviteBatchItem = z.infer<typeof itemSchema>;
export type InviteResent = z.infer<typeof inviteResentSchema>;
export type InviteDelivery = InviteBatch['delivery'];
export type InviteList = z.infer<typeof inviteListSchema>;

export const invitesApi = {
  list: () => request('/api/v1/auth/invites', inviteListSchema),
  bulk: (body: RequestBody<'createInvites'>, key: string) => request('/api/v1/auth/invites/bulk', inviteBatchSchema, { method: 'POST', headers: { 'Idempotency-Key': key }, body: json<'createInvites'>(body) }),
  // create is the one-address route: the sign-in link of someone already a member goes through it.
  create: (email: string, roleIds: string[], key: string) => request('/api/v1/auth/invites', inviteCreatedSchema, { method: 'POST', headers: { 'Idempotency-Key': key }, body: json<'createInvite'>({ email, ...(roleIds.length > 0 ? { role_ids: roleIds } : {}) }) }),
  resend: (id: string, delivery: InviteDelivery, key: string) => request(`/api/v1/auth/invites/${id}/resend`, inviteResentSchema, { method: 'POST', headers: { 'Idempotency-Key': key }, body: JSON.stringify({ delivery }) }),
  // request, not requestNoContent: a refused revoke (409 invite_joined) says why.
  revoke: (id: string) => request(`/api/v1/auth/invites/${id}`, noContentSchema, { method: 'DELETE' }),
};
