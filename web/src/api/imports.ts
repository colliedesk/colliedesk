import { z } from 'zod';
import { request } from './client';
import type { RequestBody } from './client';
import type { Generated, JsonResponse } from './schemas';
import type { operations } from './generated';

// Imports load with their settings page, a lazy part, so their schemas and calls are not in the first bundle.

const nullableDate = z.string().datetime().nullable();
const accessSchema = z.enum(['readable', 'none', 'refused', 'unknown']) satisfies z.ZodType<Generated<'ImportAccess'>>;
export const importOptionsSchema = z.object({
  recent_days: z.number().int().optional(),
  include_personal_canned_responses: z.boolean().optional(),
  old_help_center_domain: z.string().optional(),
  keep_in_sync: z.boolean().optional(),
}) satisfies z.ZodType<Generated<'ImportOptions'>>;
// A Freshdesk portal and the help center its categories go to (server/internal/freshdesk/solutions-portals.go).
export const portalHelpCenterSchema = z.object({
  portal_id: z.number().int(), portal_name: z.string(), name_from_freshdesk: z.boolean(), categories: z.number().int(),
  help_center_id: z.string().uuid().optional(), help_center_name: z.string().optional(), handle: z.string().optional(), primary: z.boolean(),
  status: z.enum(['primary', 'created', 'existing', 'planned', 'over_limit', 'trashed', 'failed']),
}) satisfies z.ZodType<Generated<'ImportPortalHelpCenter'>>;
export type PortalHelpCenter = z.infer<typeof portalHelpCenterSchema>;
// The custom ticket fields of the account and what each becomes (#443).
const fieldKind = z.enum(['text', 'number', 'dropdown', 'date']);
const ticketFieldPreviewSchema = z.object({ label: z.string(), group: z.string(), type: z.string(), becomes: fieldKind.nullable(), required_on_close: z.boolean() }) satisfies z.ZodType<Generated<'ImportTicketFieldPreview'>>;
const ticketFieldsReportSchema = z.object({
  fields: z.array(z.object({
    name: z.string(), label: z.string(), group: z.string(), type: z.string(), field_id: z.string().nullable(), becomes: fieldKind, created: z.boolean(), required_on_close: z.boolean(),
    source: z.number().int(), imported: z.number().int(), kept_changed_here: z.number().int(), note: z.string(),
  })),
  not_mapped: z.array(z.object({ name: z.string(), label: z.string(), type: z.string(), tickets: z.number().int(), reason: z.string() })),
}) satisfies z.ZodType<Generated<'ImportTicketFieldsReport'>>;
// The groups of the account and what became of each (#442).
const ticketGroupsReportSchema = z.object({
  groups: z.array(z.object({
    external_id: z.string(), name: z.string(), group_id: z.string().nullable(), created: z.boolean(), tickets_source: z.number().int(), tickets_imported: z.number().int(),
    kept_changed_here: z.number().int(), members_source: z.number().int(), members_in: z.number().int(), members_waiting: z.number().int(), members_removed_here: z.number().int(), note: z.string(),
  })),
  missing_at_source: z.array(z.object({ external_id: z.string(), tickets: z.number().int() })),
}) satisfies z.ZodType<Generated<'ImportTicketGroupsReport'>>;
export type TicketGroupsReport = z.infer<typeof ticketGroupsReportSchema>;
export type TicketFieldPreview = z.infer<typeof ticketFieldPreviewSchema>;
export type TicketFieldsReport = z.infer<typeof ticketFieldsReportSchema>;
export const importPreviewSchema = z.object({
  domain: z.string(), account_id: z.number().int(), source: z.string(),
  agents: z.array(z.object({ id: z.number().int(), name: z.string(), email: z.string(), active: z.boolean() })),
  companies: z.number().int(), contacts: z.number().int().nullable(), tickets_outside_archive: z.number().int().nullable(),
  highest_listed_ticket_id: z.number().int(), archive: accessSchema, canned_responses: accessSchema, knowledge_base: accessSchema,
  ticket_fields_access: accessSchema.optional(), ticket_fields: z.array(ticketFieldPreviewSchema).optional(),
  groups_access: accessSchema.optional(), groups: z.array(z.object({ name: z.string(), members: z.number().int() })).optional(),
  help_centers: z.array(portalHelpCenterSchema).optional(),
  rate_limit_per_minute: z.number().int(), api_calls: z.number().int(), checked_at: z.string().datetime(),
}) satisfies z.ZodType<Generated<'ImportPreview'>>;
export const importProgressSchema = z.object({
  step: z.string(), done: z.number().int(), total: z.number().int(), rate_limit_until: z.string().datetime().optional(),
  api_calls: z.number().int(), eta_seconds: z.number().int().optional(), updated_at: z.string().datetime(),
}) satisfies z.ZodType<Generated<'ImportProgress'>>;
// The sync with Freshdesk of an import started with keep_in_sync (#98); null on any other import.
export const importSyncSchema = z.object({
  state: z.enum(['importing', 'on', 'running', 'paused', 'waiting_key', 'switching', 'switch_incomplete', 'switch_paused', 'switched', 'stopped']),
  last_synced_at: nullableDate, next_sync_at: nullableDate, changed_last_pass: z.number().int().nullable(), behind: z.number().int().nullable(),
  last_error_code: z.string().nullable(), last_error_message: z.string().nullable(), last_error_at: nullableDate,
  key_kept_since: nullableDate, switched_at: nullableDate, accepted_incomplete: z.boolean(),
}) satisfies z.ZodType<Generated<'ImportSync'>>;
export type ImportSync = z.infer<typeof importSyncSchema>;
export const importJobSchema = z.object({
  id: z.string().uuid(), kind: z.enum(['import', 'undo']), source: z.enum(['freshdesk']), domain: z.string(),
  account_source: z.string().nullable(), undo_of: z.string().uuid().nullable(),
  state: z.enum(['previewing', 'previewed', 'queued', 'running', 'retry_wait', 'waiting_key', 'syncing', 'sync_paused', 'finished', 'failed', 'cancelled', 'discarded']),
  phase: z.enum(['preview', 'recent', 'full', 'sync', 'switch', 'undo']), options: importOptionsSchema,
  preview: importPreviewSchema.nullable(), progress: importProgressSchema.nullable(),
  status: z.enum(['OK', 'FAILED', 'UNVERIFIED']).nullable(), error_code: z.string().nullable(), error_message: z.string().nullable(),
  imported_conversations: z.number().int().nullable(),
  has_key: z.boolean(), has_interim_report: z.boolean(), has_report: z.boolean(), cancel_requested: z.boolean(),
  next_run_at: nullableDate, created_by: z.string().uuid().nullable(), created_at: z.string().datetime(),
  started_at: nullableDate, finished_at: nullableDate, updated_at: z.string().datetime(),
  sync: importSyncSchema.nullable(),
}) satisfies z.ZodType<Generated<'ImportJob'>>;
export const importPersonSchema = z.object({
  external_id: z.string(), name: z.string(), email: z.string(), active: z.boolean(), linked_agent_id: z.string().uuid().nullable(),
  linked_by_email: z.boolean(), pending: z.boolean(), updated_at: z.string().datetime(),
}) satisfies z.ZodType<Generated<'ImportPerson'>>;
export const importPeopleSchema = z.object({ items: z.array(importPersonSchema) }) satisfies z.ZodType<JsonResponse<'listImportPeople', 200>>;
export type ImportPerson = z.infer<typeof importPersonSchema>;

export const importListSchema = z.object({ items: z.array(importJobSchema) }) satisfies z.ZodType<JsonResponse<'listImports', 200>>;

// The report is the importer's own JSON; the page reads the counts it shows and keeps the rest opaque.
const countSchema = z.object({ source: z.number(), imported: z.number(), failed: z.number() }).partial();
// links is the section on the old Freshdesk help center: where its addresses and the links inside
// imported content lead now (server/internal/freshdesk/report-links.go). help_center is the primary help center's
// address; help_centers lists each help center an old address or a link leads to (older reports have none).
const linksHelpCenterSchema = z.object({ help_center_id: z.string(), name: z.string(), address: z.string(), open: z.boolean(), redirected: z.number() }).partial().passthrough();
const linksSchema = z.object({
  status: z.string(), detail: z.array(z.string()).nullable().optional(), help_center: z.string(),
  help_centers: z.array(linksHelpCenterSchema).nullable().optional(),
  old_addresses: z.object({ found: z.number(), redirected: z.number() }).passthrough(),
  rewritten: z.object({ articles: z.number(), translations: z.number().optional(), saved_replies: z.number(), links: z.number() }),
  left: z.array(z.object({ entity: z.string(), freshdesk_id: z.string(), url: z.string(), reason: z.string() })).nullable().optional(),
}).passthrough();
// verification says, per total, whether Freshdesk's own count confirmed it; cause names the one plan limit behind a total
// that could not be confirmed (archive_refused: the plan does not allow the archive API).
const verificationSchema = z.object({ verified: z.boolean(), cause: z.string().optional() }).passthrough();
export const importReportSchema = z.object({
  status: z.string(),
  verification: z.object({ tickets: verificationSchema, contacts: verificationSchema, saved_replies: verificationSchema, knowledge_base: verificationSchema }).partial().optional(),
  interim: z.boolean().optional(),
  contacts: countSchema.optional(), tickets: countSchema.extend({ unresolved_ids: z.array(z.string()).nullable().optional() }).optional(),
  messages: countSchema.optional(), attachments: countSchema.optional(), time_entries: countSchema.optional(), saved_replies: countSchema.optional(),
  knowledge_base: z.object({ articles: countSchema.optional(), help_centers: z.array(portalHelpCenterSchema).nullable().optional() }).partial().optional(),
  missing: z.array(z.string()).nullable().optional(),
  failures: z.array(z.object({ entity: z.string(), freshdesk_id: z.string(), ticket_id: z.string().optional(), error: z.string() })).nullable().optional(),
  links: linksSchema.optional(),
  ticket_fields: ticketFieldsReportSchema.optional(),
  ticket_groups: ticketGroupsReportSchema.optional(),
}).passthrough();
// An undo's report says what it removed, with counts, not the import's report.
export const undoReportSchema = z.object({
  conversations: z.number(), contacts: z.number(),
  // Procedures AI suggested after this import: the ones moved to the trash, and the ones kept because they were edited or made live.
  suggested_procedures: z.number().optional(), kept_suggested_procedures: z.array(z.object({ name: z.string(), live: z.boolean() })).nullable().optional(),
  // Groups the import made that stay: the first 20 names and how many there are.
  kept_groups: z.array(z.string()).nullable().optional(), kept_groups_total: z.number().optional(),
}).passthrough();
// The report route answers either; the page reads it as the kind of its job.
const anyReportSchema = z.record(z.string(), z.unknown());

export type ImportJob = z.infer<typeof importJobSchema>;
export type ImportPreview = z.infer<typeof importPreviewSchema>;
export type ImportReport = z.infer<typeof importReportSchema>;
export type UndoReport = z.infer<typeof undoReportSchema>;
export type ImportLinks = z.infer<typeof linksSchema>;

// The switch's body is optional, so RequestBody does not name it.
type SwitchBody = NonNullable<operations['switchImport']['requestBody']>['content']['application/json'];
const json = <Operation extends 'previewImport' | 'setImportKey' | 'linkImportPerson' | 'setImportSyncPaused'>(value: RequestBody<Operation>): string => JSON.stringify(value);

export const importsApi = {
  list: () => request('/api/v1/imports', importListSchema),
  get: (id: string) => request(`/api/v1/imports/${id}`, importJobSchema),
  // submitKey names the press; oldHelpCenterDomain identifies the previous public host; keepInSync keeps the
  // workspace in sync with Freshdesk after the import, until the team switches.
  preview: (domain: string, apiKey: string, submitKey: string, oldHelpCenterDomain?: string, keepInSync = false) =>
    request('/api/v1/imports', importJobSchema, { method: 'POST', headers: { 'Idempotency-Key': submitKey }, body: json<'previewImport'>({ source: 'freshdesk', domain, api_key: apiKey,
      options: { keep_in_sync: keepInSync, ...(oldHelpCenterDomain ? { old_help_center_domain: oldHelpCenterDomain } : {}) } }) }),
  start: (id: string) => request(`/api/v1/imports/${id}/start`, importJobSchema, { method: 'POST' }),
  cancel: (id: string) => request(`/api/v1/imports/${id}/cancel`, importJobSchema, { method: 'POST' }),
  setKey: (id: string, apiKey: string) => request(`/api/v1/imports/${id}/key`, importJobSchema, { method: 'PUT', body: json<'setImportKey'>({ api_key: apiKey }) }),
  report: (id: string) => request(`/api/v1/imports/${id}/report`, anyReportSchema),
  undo: (id: string) => request(`/api/v1/imports/${id}/undo`, importJobSchema, { method: 'POST' }),
  // The sync with Freshdesk: pause or resume it, run a pass now, and end it when the team has switched.
  pauseSync: (id: string, paused: boolean) => request(`/api/v1/imports/${id}/sync`, importJobSchema, { method: 'PUT', body: json<'setImportSyncPaused'>({ paused }) }),
  // submitKey names the press, so a retried press runs one pass or one switch.
  syncNow: (id: string, submitKey: string) => request(`/api/v1/imports/${id}/sync`, importJobSchema, { method: 'POST', headers: { 'Idempotency-Key': submitKey } }),
  switch: (id: string, submitKey: string, acceptIncomplete = false) => request(`/api/v1/imports/${id}/switch`, importJobSchema,
    { method: 'POST', headers: { 'Idempotency-Key': submitKey }, body: JSON.stringify({ accept_incomplete: acceptIncomplete } satisfies SwitchBody) }),
  people: (id: string) => request(`/api/v1/imports/${id}/people`, importPeopleSchema),
  link: (id: string, externalId: string, agentId: string) =>
    request(`/api/v1/imports/${id}/people/${externalId}/link`, importPersonSchema, { method: 'PUT', body: json<'linkImportPerson'>({ agent_id: agentId }) }),
  unlink: (id: string, externalId: string) => request(`/api/v1/imports/${id}/people/${externalId}/link`, importPersonSchema, { method: 'DELETE' }),
};

// reportDownloadPath is the Markdown report as a file to save.
export const reportDownloadPath = (id: string) => `/api/v1/imports/${id}/report?format=markdown`;
