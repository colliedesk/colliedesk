import { z } from 'zod';
import { json, request } from './client';
import type { RequestBody } from './client';
import { noContentSchema } from './schemas';
import type { Generated, JsonResponse } from './schemas';

// Outbound webhooks (#336) are read and written by the parts that draw them, so the first bundle carries
// none of their shape.

const eventType = z.enum(['conversation.created', 'conversation.assigned', 'conversation.status_changed', 'conversation.customer_replied']);
const status = z.enum(['queued', 'sent', 'failed', 'not_sent']);
const webhookSchema = z.object({
  id: z.string(), name: z.string(), url: z.string(), events: z.array(eventType), include_message: z.boolean(), enabled: z.boolean(),
  off_reason: z.enum(['person', 'failing', 'gone', 'restored']).nullable(), off_at: z.string().nullable(), last_success_at: z.string().nullable(),
  failing_since: z.string().nullable(), waiting: z.number().int(), updated_at: z.string(),
}) satisfies z.ZodType<Generated<'Webhook'>>;
const listSchema = z.object({ items: z.array(webhookSchema), limit: z.number().int(), can_store_secrets: z.boolean() }) satisfies z.ZodType<Generated<'WebhookList'>>;
const attemptSchema = z.object({
  at: z.string(), code: z.number().int().nullable(), error: z.enum(['timeout', 'unreachable', 'blocked_address', 'tls', 'redirect', 'internal']).nullable(), ms: z.number().int(),
}) satisfies z.ZodType<Generated<'WebhookAttempt'>>;
const deliverySchema = z.object({
  id: z.string(), event_id: z.string(), type: z.string(), conversation: z.object({ id: z.string(), ref: z.string() }).nullable(), status,
  reason: z.enum(['exhausted', 'gone', 'turned_off', 'workspace_locked', 'expired', 'restored']).nullable(), attempts: z.number().int(), log: z.array(attemptSchema),
  next_attempt_at: z.string().nullable(), body: z.string().nullable(), created_at: z.string(),
}) satisfies z.ZodType<Generated<'WebhookDelivery'>>;

// A secret is answered once: a repeat of the same key comes back without it.
const createdSchema = z.object({ webhook: webhookSchema, secret: z.string().optional() });
const rotatedSchema = z.object({ secret: z.string().optional(), old_secret_until: z.string() });
const testSchema = z.object({ delivery: deliverySchema }) satisfies z.ZodType<JsonResponse<'testWebhook', 201>>;
const pageSchema = z.object({ items: z.array(deliverySchema), page: z.number().int(), has_more: z.boolean() }) satisfies z.ZodType<JsonResponse<'listWebhookDeliveries', 200>>;
const queuedSchema = z.object({ queued: z.number().int() }) satisfies z.ZodType<JsonResponse<'resendWebhookDeliveries', 201>>;

export type Webhook = z.infer<typeof webhookSchema>;
export type WebhookList = z.infer<typeof listSchema>;
export type WebhookEventType = z.infer<typeof eventType>;
export type WebhookDelivery = z.infer<typeof deliverySchema>;
export type WebhookAttempt = z.infer<typeof attemptSchema>;
export type DeliveryStatus = z.infer<typeof status>;
export type NewWebhook = RequestBody<'createWebhook'>;
export type WebhookChange = RequestBody<'updateWebhook'>;
export type Resend = RequestBody<'resendWebhookDeliveries'>;
export type CreatedWebhook = z.infer<typeof createdSchema>;
export type RotatedSecret = z.infer<typeof rotatedSchema>;

export const webhooksKey = ['webhooks'] as const;
export const deliveriesKey = (id: string) => ['webhook-deliveries', id] as const;

const path = '/api/v1/webhooks';

export const webhooksApi = {
  list: () => request(path, listSchema),
  create: (value: NewWebhook, key: string) => request(path, createdSchema, { method: 'POST', headers: { 'Idempotency-Key': key }, body: json<'createWebhook'>(value) }),
  change: (id: string, value: WebhookChange) => request(`${path}/${id}`, webhookSchema, { method: 'PATCH', body: json<'updateWebhook'>(value) }),
  remove: (id: string) => request(`${path}/${id}`, noContentSchema, { method: 'DELETE' }),
  rotate: (id: string, key: string) => request(`${path}/${id}/secret`, rotatedSchema, { method: 'POST', headers: { 'Idempotency-Key': key } }),
  test: (id: string, key: string) => request(`${path}/${id}/test`, testSchema, { method: 'POST', headers: { 'Idempotency-Key': key } }),
  deliveries: (id: string, { status: wanted, page = 1 }: { status?: DeliveryStatus[]; page?: number }) => {
    const query = [wanted && `status=${wanted.join(',')}`, page > 1 && `page=${page}`].filter(Boolean).join('&');
    return request(`${path}/${id}/deliveries${query ? `?${query}` : ''}`, pageSchema);
  },
  resend: (id: string, value: Resend, key: string) => request(`${path}/${id}/deliveries/resend`, queuedSchema, { method: 'POST', headers: { 'Idempotency-Key': key }, body: json<'resendWebhookDeliveries'>(value) }),
};
