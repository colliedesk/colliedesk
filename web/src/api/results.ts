import { z } from 'zod';
import { request } from './client';
import type { JsonResponse } from './schemas';

// The results page loads as its own lazy part, so its schemas and calls are not in the first bundle.

const date = z.string().datetime();
const range = z.object({ from: date, to: date });
const count = z.number().int();
const seconds = count.nullable();
// Customer ratings of the window (docs/user/results.md "Customer satisfaction"): the requests sent in it and the last
// answers to them. A share link sends no by_agent; an older server sends no block.
const ratingCounts = { asked: count, rated: count, good: count, bad: count, rate: z.number().nullable() };
const satisfactionWindowSchema = z.object({
  ...ratingCounts, response_rate: z.number().nullable(),
  by_agent: z.array(z.object({ ...ratingCounts, active: z.boolean(), agent: z.object({ id: z.string().uuid(), name: z.string() }).nullable() })),
});
export type ResultsSatisfaction = z.infer<typeof satisfactionWindowSchema>;
const resultsWindowSchema = z.object({
  created: range, resolved_created: range, available_on: date.nullable(),
  first_response: z.object({ median_seconds: seconds, p90_seconds: seconds, answered: count, waiting: count }),
  resolution: z.object({ median_seconds: seconds, resolved: count, unresolved: count, without_resolve_time: count }).nullable(),
  reopened: z.object({ rate: z.number().nullable(), reopened: count, resolutions: count }).nullable(),
  volume: z.object({ count, from: date, days: z.number(), per_week: z.number().nullable() }),
  handle: z.object({ median_minutes: count.nullable(), conversations: count }).nullable(),
  satisfaction: satisfactionWindowSchema.nullable().optional().catch(null),
  ai: z.object({
    sent_unchanged: count, sent_edited: count, discarded: count, conversations_sent_unchanged: count,
    // Auto-answer in shadow: only on the team's page (a share link leaves it out).
    shadow: z.object({
      from: date, to: date, timezone: z.string(), measuring: z.boolean(), eligible: count, would_send: count, right: count, wrong: count, unlabelled: count,
      precision: z.number().nullable(), coverage: z.number().nullable(),
      days: z.array(z.object({ date: z.string().date(), eligible: count, would_send: count, right: count, wrong: count })),
    }).optional(),
    // Auto-answer live: replies AI sent by itself and their checks (the team's page only).
    auto_answer: z.object({
      from: date, to: date, timezone: z.string(), on: z.boolean(), questions: count, sent: count, checked_right: count, checked_wrong: count, to_check: count,
      precision: z.number().nullable(), confirmed: count, helped: count, silent: count, didnt: count, coverage: z.number().nullable(), cost_per_resolution_micro_usd: count.nullable(),
      since_start: z.object({
        started_at: date, from: z.enum(['workspace', 'import']), timezone: z.string(), day: count, of: count, target: z.number(), questions: count, confirmed: count,
        awaiting: count, needed_person: count, coverage: z.number().nullable(),
        days: z.array(z.object({ day: count, date: z.string().date(), questions: count, confirmed: count, awaiting: count, needed_person: count,
          coverage: z.number().nullable(), final: z.boolean(), final_on: z.string().date() })),
      }).nullable(),
      days: z.array(z.object({ date: z.string().date(), questions: count, sent: count, checked_right: count, checked_wrong: count, confirmed: count })),
    }).optional(),
  }).nullable(),
});
const snapshotSchema = z.object({
  id: z.string().uuid(), computed_at: date, measured_at: date, history_since: date.optional(), source: z.string().optional(),
  import_status: z.enum(['OK', 'FAILED', 'UNVERIFIED', '']).optional(), import_cause: z.literal('archive_refused').optional(), end: date.optional(), stats_read: count.optional(),
  windows: z.object({ '30d': resultsWindowSchema, '7d': resultsWindowSchema }),
});
const hoursSavedSchema = z.object({ hours: z.number(), conversations: count, median_handle_minutes: count }).nullable();
// The help center block is read live: article views next to the conversations opened, per week and per article.
const day = z.string().date();
const helpCenterWindowSchema = z.object({
  from: date, to: date, views: count, requests: count, requests_avoided: count, score: z.number().nullable(),
  weeks: z.array(z.object({ from: date, to: date, first_day: day, last_day: day, views: count, requests: count, requests_avoided: count, score: z.number().nullable() })),
  days: z.array(z.object({ day, views: count, requests: count, requests_avoided: count })),
  articles: z.array(z.object({ id: z.string().uuid(), number: count, title: z.string(), views: count, helpful: count, votes: count, helpful_percent: count.nullable(), uses: count, requests_opened: count, requests_avoided: count })),
  articles_total: count,
});
const helpCenterSchema = z.object({ timezone: z.string(), windows: z.object({ '30d': helpCenterWindowSchema, '7d': helpCenterWindowSchema }) });
export const resultsSchema = z.object({
  help_center: helpCenterSchema,
  current: snapshotSchema.nullable(), baseline: snapshotSchema.nullable(), baseline_state: z.enum(['none', 'computing', 'ready']),
  hours_saved: z.object({ '30d': hoursSavedSchema.optional(), '7d': hoursSavedSchema.optional() }),
  error: z.object({ message: z.string(), at: date }).nullable(),
  weekly_email: z.object({ subscribed: z.boolean(), can_send: z.boolean(), next_at: date, timezone: z.string() }).nullable(),
}) satisfies z.ZodType<JsonResponse<'getResults', 200>>;
const shareLinkSchema = z.object({ created_at: date, created_by_name: z.string().nullable(), last_viewed_at: date.nullable() });
export const shareLinkStateSchema = z.object({ link: shareLinkSchema.nullable() }) satisfies z.ZodType<JsonResponse<'getResultsShareLink', 200>>;
const shareLinkCreatedSchema = z.object({ link: shareLinkSchema, url: z.string() }) satisfies z.ZodType<JsonResponse<'createResultsShareLink', 201>>;
const sharedSideSchema = z.object({ measured_at: date, windows: z.object({ '30d': resultsWindowSchema, '7d': resultsWindowSchema }) });
// The totals of "In your history" on a share link: numbers only, never an id, a title or a plan.
const sharedPart = { tickets_a_month: count.nullable(), hours_a_month: z.number().nullable() };
const sharedHistorySchema = z.object({
  source_name: z.enum(['Freshdesk', 'Help Scout']), window: z.object({ from: date, to: date, days: count }), minutes: z.object({ value: z.number().nullable() }),
  hours_a_month: z.number().nullable(), articles: z.object(sharedPart), drafts: z.object({ ...sharedPart, close_percent: count.nullable() }),
  totals: z.object({ tickets: count.nullable(), questions: count.nullable(), repeat_tickets: count.nullable(), drafts_ready: count.nullable(), articles_still_asked: count.nullable() }),
});
export const sharedResultsSchema = z.object({
  history: sharedHistorySchema.nullable(),
  workspace_name: z.string(), computed_at: date.nullable(), baseline_from: z.enum(['freshdesk', 'helpscout']).nullable(),
  baseline_import_status: z.enum(['OK', 'UNVERIFIED']).nullable(),
  current: sharedSideSchema.nullable(), baseline: sharedSideSchema.nullable(),
  hours_saved: z.object({ '30d': hoursSavedSchema.optional(), '7d': hoursSavedSchema.optional() }),
}) satisfies z.ZodType<JsonResponse<'getSharedResults', 200>>;
// The team report (docs/user/results.md "Team report"): a period of whole days in the workspace's timezone, its totals,
// one row per team member and one per tag. Read from facts refreshed every minute; ready is false until counted once.
const reportDuration = z.object({ median_seconds: seconds, p90_seconds: seconds });
const reportNumbers = { created: count, answered: count, waiting: count, first_response: reportDuration, resolved: count, resolution: reportDuration };
const named = z.object({ id: z.string().uuid(), name: z.string() });
// One call answers one group (group=agent: total and by_agent; group=tag: by_tag and tags_total), so each stays fast.
const reportPeriod = {
  from: day, to: day, timezone: z.string(), starts_at: date, ends_at: date, resolved_from: date, updated_at: date.nullable(), ready: z.boolean(),
};
export const reportSchema = z.object({
  ...reportPeriod, group: z.literal('agent'),
  total: z.object(reportNumbers),
  by_agent: z.array(z.object({ ...reportNumbers, agent: named.nullable(), active: z.boolean() })),
}) satisfies z.ZodType<JsonResponse<'getResultsReport', 200>>;
export const tagReportSchema = z.object({
  ...reportPeriod, group: z.literal('tag'),
  by_tag: z.array(z.object({ ...reportNumbers, tag: named.nullable() })),
  tags_total: count,
}) satisfies z.ZodType<JsonResponse<'getResultsReport', 200>>;
export type ResultsReport = z.infer<typeof reportSchema>;
export type TagReport = z.infer<typeof tagReportSchema>;
export type ReportRow = ResultsReport['by_agent'][number] | TagReport['by_tag'][number];
export type ReportGroup = 'agent' | 'tag';
type ReportOf<G extends ReportGroup> = G extends 'agent' ? ResultsReport : TagReport;
const reportSchemas: { [G in ReportGroup]: z.ZodType<ReportOf<G>> } = { agent: reportSchema, tag: tagReportSchema };
// reportCSV is the address of the report's CSV for the same days: a link the browser downloads with the session.
export const reportCSV = (from: string, to: string) => `/api/v1/results/report/export.csv?from=${from}&to=${to}`;
const weeklySchema = z.object({ weekly: z.boolean() }) satisfies z.ZodType<JsonResponse<'setResultsEmail', 200>>;

export type Results = z.infer<typeof resultsSchema>;
export type ResultsSnapshot = z.infer<typeof snapshotSchema>;
export type ResultsWindow = z.infer<typeof resultsWindowSchema>;
export type HelpCenterWindow = z.infer<typeof helpCenterWindowSchema>;
export type WindowKey = '30d' | '7d';
export type ShareLink = z.infer<typeof shareLinkSchema>;
export type SharedResults = z.infer<typeof sharedResultsSchema>;

export const resultsApi = {
  // helpCenterID narrows the help center block to one help center; the other numbers stay the workspace's.
  get: (helpCenterID?: string) => request(helpCenterID ? `/api/v1/results?help_center_id=${encodeURIComponent(helpCenterID)}` : '/api/v1/results', resultsSchema),
  shareLink: () => request('/api/v1/results/share-link', shareLinkStateSchema),
  createShareLink: () => request('/api/v1/results/share-link', shareLinkCreatedSchema, { method: 'POST' }),
  revokeShareLink: () => request('/api/v1/results/share-link', shareLinkStateSchema, { method: 'DELETE' }),
  // The team report's days in one group: agent (total and the team members) or tag (the first 200 tags and how many in all).
  report: <G extends ReportGroup>(from: string, to: string, group: G) =>
    request(`/api/v1/results/report?from=${from}&to=${to}&group=${group}`, reportSchemas[group]),
  setWeekly: (weekly: boolean) => request('/api/v1/agents/me/results-email', weeklySchema, { method: 'PATCH', body: JSON.stringify({ weekly }) }),
};

// sharedResults reads what a share link shows. A link turned off or replaced answers 404: null.
export async function sharedResults(token: string): Promise<SharedResults | null> {
  const response = await fetch('/api/v1/results/shared', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ token }) });
  if (response.status === 404) return null;
  if (!response.ok) throw new Error(`API ${response.status}`);
  return sharedResultsSchema.parse(await response.json());
}
