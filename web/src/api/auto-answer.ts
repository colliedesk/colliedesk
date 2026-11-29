import { z } from 'zod';
import { request } from './client';
import { autoAnswerArticleGateSchema, autoAnswerWorkspaceGateSchema } from './auto-answer-gate';
import type { JsonResponse } from './schemas';

// Auto-answer readiness (Settings → AI & agents → Reply drafts): how close the workspace and each article an automatic
// draft cited are to letting AI send by itself. Loaded with the Settings → AI page.

const autoAnswerReadinessSchema = z.object({
  measuring: z.boolean(), articles_max: z.number().int(),
  workspace: autoAnswerWorkspaceGateSchema, articles: z.array(autoAnswerArticleGateSchema),
}) satisfies z.ZodType<JsonResponse<'getAutoAnswerReadiness', 200>>;

export type AutoAnswerReadiness = z.infer<typeof autoAnswerReadinessSchema>;
export type AutoAnswerArticleGate = z.infer<typeof autoAnswerArticleGateSchema>;

export const autoAnswerApi = {
  readiness: () => request('/api/v1/ai/draft/readiness', autoAnswerReadinessSchema),
};
