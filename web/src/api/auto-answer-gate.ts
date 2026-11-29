import { z } from 'zod';
import type { Generated } from './schemas';

// The auto-answer gate (docs/user/ai.md › Would AI have sent it?) of the workspace and of one knowledge base article.
// An AI draft carries it (gate_snapshot), so these schemas are in the first bundle; the readiness call is not
// (auto-answer.ts). The workspace's gate is a check of AI on past conversations when it has imported history; an
// article's is 10 drafts from it sent as written since its count last started.

const replayProofSchema = z.object({
  run_id: z.string().uuid(), model: z.string(), finished_at: z.string().datetime(),
  drafted: z.number().int(), sendable: z.number().int(), handed: z.number().int(), wrong: z.number().int(),
}) satisfies z.ZodType<Generated<'AutoAnswerReplayProof'>>;

export const autoAnswerWorkspaceGateSchema = z.object({
  source: z.enum(['replay', 'none']), has_import: z.boolean(), needed: z.number().int(), replay: replayProofSchema.nullable(),
  gate: z.enum(['open', 'closed']), missing: z.array(z.enum(['replay'])),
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
