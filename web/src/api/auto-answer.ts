import { z } from 'zod';
import { request } from './client';
import { autoAnswerArticleGateSchema, autoAnswerWorkspaceGateSchema, replayProofSchema } from './auto-answer-gate';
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

// A run of #99 as auto-answer reads it: its four numbers, whether it is a check at all, and whether it decides or opens the gate.
const autoAnswerReplaySchema = replayProofSchema.extend({
  needed: z.number().int(), not_a_gate: z.enum(['', 'backtest', 'knowledge', 'not_finished']), decides: z.boolean(), opens: z.boolean(),
  workspace: autoAnswerWorkspaceGateSchema,
}) satisfies z.ZodType<JsonResponse<'getAIBacktestAutoAnswer', 200>>;

export type AutoAnswerReplay = z.infer<typeof autoAnswerReplaySchema>;
export type AutoAnswerWorkspace = AutoAnswerReadiness['workspace'];

export const autoAnswerApi = {
  readiness: () => request('/api/v1/ai/draft/readiness', autoAnswerReadinessSchema),
  replay: (runId: string) => request(`/api/v1/ai/backtests/${encodeURIComponent(runId)}/auto-answer`, autoAnswerReplaySchema),
};
