import type { OnboardingAnswers, SetupProgress, SetupStep, SetupStepKey } from './api/schemas';

// Test helper: GET /api/v1/workspace/setup as the server answers it (#242), from each step's detailed state. A step's
// status follows its state as server/internal/store/setup-plan.go maps it; "dismissed" as a state is a step the team
// set aside (its state none), "needs_attention" an email channel that is off.
const doneState: Record<SetupStepKey, string> = {
  email: 'working', import: 'done', ai_drafts: 'on', reply_targets: 'on', agent: 'connected', invite: 'joined', saved_replies: 'added', tags: 'done', first_reply: 'sent',
};
const runningStates = new Set(['waiting', 'running', 'invited', 'some']);
const firstState: Partial<Record<SetupStepKey, string>> = { invite: 'alone' };

export const defaultPlan: SetupStepKey[] = ['email', 'import', 'invite', 'saved_replies', 'tags', 'first_reply'];
export const offers: SetupStepKey[] = ['ai_drafts', 'reply_targets', 'agent'];
export const noAnswers: OnboardingAnswers = { agent_count: null, current_tool: null, tickets_per_month: null, renewal_month: null, pain: null, answered_at: null };

export function setupStep(key: SetupStepKey, state = firstState[key] ?? 'none', extra: Partial<SetupStep> = {}): SetupStep {
  const dismissed = state === 'dismissed';
  const own = dismissed ? firstState[key] ?? 'none' : state;
  const status: SetupStep['status'] = dismissed ? 'dismissed' : doneState[key] === own ? 'done' : own === 'needs_attention' ? 'needs_attention' : runningStates.has(own) ? 'running' : 'not_started';
  // Tags have no state of their own beyond none and added: "some" and "done" are fewer than three and three.
  const shown = key === 'tags' && own !== 'none' ? 'added' : own;
  return { key, name: key, state: shown, detail: null, status, progress: key === 'tags' ? { done: own === 'done' ? 3 : own === 'some' ? 1 : 0, total: 3 } : null, ...extra };
}

export function setupProgress(states: Partial<Record<SetupStepKey, string>> = {}, options: Partial<Omit<SetupProgress, 'steps'>> & { keys?: SetupStepKey[] } = {}): SetupProgress {
  const { keys, ...rest } = options;
  const plan = rest.plan ?? defaultPlan;
  const steps = (keys ?? [...plan, ...offers]).map((key) => setupStep(key, states[key]));
  const complete = plan.every((key) => { const step = steps.find((item) => item.key === key); return !step || step.status === 'done' || step.status === 'dismissed'; });
  return {
    steps, plan, summary: null, answers: noAnswers, migration_request: null, complete, recommended: null, reply_target_presets: [],
    reply_target_hours: { kept: false, day_minutes: 540, hours: [] }, reply_target_suggestion: { preset: 'same_day', basis: 'no_history', median_first_reply_minutes: null }, ...rest,
  };
}
