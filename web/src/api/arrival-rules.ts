import { z } from 'zod';
import { request } from './client';
import type { RequestBody } from './client';
import { prioritySchema, statusSchema } from './schemas';
import type { Generated, JsonResponse } from './schemas';

// Arrival rules load with Settings → Rules, a chunk of its own, so their schemas and calls are not in the first bundle.

const nullableDate = z.string().datetime().nullable();
const named = z.object({ id: z.string().uuid(), name: z.string() });
export const arrivalRuleConditionSchema = z.object({ field: z.enum(['from', 'from_domain', 'to', 'subject', 'body']), value: z.string() }) satisfies z.ZodType<Generated<'ArrivalRuleCondition'>>;
export const arrivalRuleSchema = z.object({
  id: z.string().uuid(), name: z.string(), enabled: z.boolean(), position: z.number().int(), match: z.enum(['all', 'any']),
  conditions: z.array(arrivalRuleConditionSchema),
  actions: z.object({
    assignee: z.object({ id: z.string().uuid(), name: z.string(), active: z.boolean() }).nullable(),
    tags: z.array(named), priority: prioritySchema.nullable(), status: statusSchema.nullable(),
  }),
  matched_count: z.number().int().nonnegative(), last_matched_at: nullableDate, last_error: z.string().nullable(), last_error_at: nullableDate,
  // A warning a newer server adds is left out, not a failed list.
  warnings: z.array(z.string()).transform((items) => items.filter((item): item is 'agent_inactive' | 'no_actions' => item === 'agent_inactive' || item === 'no_actions')),
  created_at: z.string().datetime(), updated_at: z.string().datetime(), deleted_at: nullableDate, purges_at: nullableDate,
  deleted_by: z.object({ agent_id: z.string().uuid().nullable(), name: z.string() }).nullable(),
}) satisfies z.ZodType<Generated<'ArrivalRule'>>;
export const arrivalRuleListSchema = z.object({ items: z.array(arrivalRuleSchema) }) satisfies z.ZodType<JsonResponse<'listArrivalRules', 200>>;
export type ArrivalRule = z.infer<typeof arrivalRuleSchema>;
export type ArrivalRuleCondition = Generated<'ArrivalRuleCondition'>;
export type ArrivalRuleInput = RequestBody<'createArrivalRule'>;
export type ArrivalRuleChange = RequestBody<'updateArrivalRule'>;

const json = <Operation extends 'createArrivalRule' | 'updateArrivalRule'>(value: RequestBody<Operation>): string => JSON.stringify(value);
const at = (id: string) => `/api/v1/rules/${encodeURIComponent(id)}`;

export const arrivalRulesApi = {
  list: () => request('/api/v1/rules', arrivalRuleListSchema),
  trash: () => request('/api/v1/rules/trash', arrivalRuleListSchema),
  create: (value: ArrivalRuleInput, key: string) => request('/api/v1/rules', arrivalRuleSchema, { method: 'POST', headers: { 'Idempotency-Key': key }, body: json<'createArrivalRule'>(value) }),
  update: (id: string, value: ArrivalRuleChange) => request(at(id), arrivalRuleSchema, { method: 'PATCH', body: json<'updateArrivalRule'>(value) }),
  // The answer is the rule as it went to the trash; restore brings it back to its place.
  remove: (id: string) => request(at(id), arrivalRuleSchema, { method: 'DELETE' }),
  restore: (id: string) => request(`${at(id)}/restore`, arrivalRuleSchema, { method: 'POST' }),
};
