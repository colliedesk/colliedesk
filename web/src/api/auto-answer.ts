import { z } from 'zod';
import { request } from './client';
import { autoAnswerArticleGateSchema, autoAnswerWorkspaceGateSchema } from './auto-answer-gate';
import type { JsonResponse } from './schemas';

// Auto-answer readiness (Settings → AI & agents → Reply drafts): how close the workspace and each article an automatic
// draft cited are to letting AI send by itself. Loaded with the Settings → AI page.

const autoAnswerReadinessSchema = z.object({
  sender_check: z.object({ on: z.boolean(), reason: z.enum(['not_configured']).nullable().catch(null) }),
  // locked_reason: why drafts cannot go to Auto now, the first an admin fixes (null when they can).
  auto_send: z.object({ level_anywhere: z.boolean(), sent_today: z.number().int(), to_check: z.number().int(),
    locked_reason: z.enum(['sender_check', 'feedback_link', 'workspace_not_ready', 'gate_closed']).nullable().catch(null) }),
  measuring: z.boolean(), articles_max: z.number().int(),
  workspace: autoAnswerWorkspaceGateSchema, articles: z.array(autoAnswerArticleGateSchema),
}) satisfies z.ZodType<JsonResponse<'getAutoAnswerReadiness', 200>>;

export type AutoAnswerReadiness = z.infer<typeof autoAnswerReadinessSchema>;
export type AutoAnswerArticleGate = z.infer<typeof autoAnswerArticleGateSchema>;

export const autoAnswerApi = {
  readiness: () => request('/api/v1/ai/draft/readiness', autoAnswerReadinessSchema),
};
