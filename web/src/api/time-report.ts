import { z } from 'zod';
import { request } from './client';
import type { JsonResponse } from './schemas';

// Time by company is read in the Reports part, so its shape and calls are not in the first bundle.

const count = z.number().int().nonnegative();
const totals = { minutes: count, billable_minutes: count, entries: count, conversations: count };
const timeReportSchema = z.object({
  from: z.string().date(), to: z.string().date(), timezone: z.string(), total: z.object(totals),
  companies: z.array(z.object({ company: z.string().nullable(), ...totals })), companies_total: count,
}) satisfies z.ZodType<JsonResponse<'getTimeReport', 200>>;

export type TimeReport = z.infer<typeof timeReportSchema>;
export type TimeCompany = TimeReport['companies'][number];

export const timeReportApi = { get: (from: string, to: string) => request(`/api/v1/time-entries/report?from=${from}&to=${to}`, timeReportSchema) };

// timeCSV is the address of the days' entries, one line each: everyone's, one company's, or (null) those of customers without one.
export const timeCSV = (from: string, to: string, company?: string | null) =>
  `/api/v1/time-entries/export.csv?from=${from}&to=${to}${company === undefined ? '' : `&company=${encodeURIComponent(company ?? '')}`}`;
