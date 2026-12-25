import { z } from 'zod';
import type { Generated } from './schemas';

// The auto-answer gate (docs/user/ai.md › Would AI have sent it?) of the workspace and of one knowledge base article.
// An AI draft carries it (gate_snapshot), so these schemas are in the first bundle; the readiness call is not
// (auto-answer.ts). The workspace's gate is a check of AI on past conversations when it has imported history; an
// article's is 10 drafts from it sent as written since its count last started.

export const replayProofSchema = z.object({
  run_id: z.string().uuid(), model: z.string(), judge_model: z.string(), finished_at: z.string().datetime().nullable(),
  drafted: z.number().int(), sendable: z.number().int(), handed: z.number().int(), wrong: z.number().int(),
  needs_action: z.number().int(), needs_actions: z.boolean(),
}) satisfies z.ZodType<Generated<'AutoAnswerReplayProof'>>;

export const autoAnswerWorkspaceGateSchema = z.object({
  source: z.enum(['replay', 'none']), has_import: z.boolean(), needed: z.number().int(), replay: replayProofSchema.nullable(),
  drafts_model: z.string().nullable(), history_used_up: z.boolean(),
  // resolved_to_recheck: how many more conversations must be resolved before a check can run again, after a check with
  // wrong answers used up the past conversations (0 otherwise).
  resolved_to_recheck: z.number().int(),
  gate: z.enum(['open', 'closed']), missing: z.array(z.enum(['replay', 'replay_model', 'replay_wrong', 'replay_too_few'])),
}) satisfies z.ZodType<Generated<'AutoAnswerWorkspaceGate'>>;

export const autoAnswerArticleGateSchema = z.object({
  id: z.string().uuid(), number: z.number().int(), title: z.string(), sent_as_written: z.number().int(), needed: z.number().int(),
  since: z.string().datetime().nullable(), since_reason: z.enum(['edited', 'check_wrong', 'didnt']).nullable(),
  gate: z.enum(['open', 'closed']), missing: z.array(z.enum(['sent_as_written'])),
  // public: false is a team-only article (or one left out of AI): listed, but AI never sends from it.
  public: z.boolean(),
  // An article that fixed a knowledge gap: drafts use it at once, and it sends only once it earned its own 10.
  from_gap: z.boolean(),
}) satisfies z.ZodType<Generated<'AutoAnswerArticleGate'>>;
