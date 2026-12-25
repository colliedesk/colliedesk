import type { SetupProgress, SetupStep } from '../../api/schemas';
import { formatMonthDay } from '../../lib/format-date';
import { planMessages as p } from './setup-plan-messages';
import { setupMessages } from './setup-messages';

// stepTitle is a step as the plan names it: the import after the help desk the team uses, the invite with the
// number of teammates it gave (the same names the server gives, server/internal/store/setup-plan.go).
export function stepTitle(step: Pick<SetupStep, 'key'>, answers: SetupProgress['answers']): string {
  if (step.key === 'import') {
    const tool = answers.current_tool;
    return tool === 'freshdesk' || tool === 'helpscout' || tool === 'zendesk' || tool === 'other' ? p.importTitle[tool] : p.importTitle.unknown;
  }
  if (step.key === 'invite' && answers.agent_count !== null && answers.agent_count > 1) {
    return answers.agent_count === 2 ? p.inviteOne : p.inviteMany(answers.agent_count - 1);
  }
  return setupMessages.title[step.key];
}

// stepWords say where a step stands under its name: Done, Dismissed, Needs attention, how many teammates joined,
// a data move asked for, or the step's own words for its state.
export function stepWords(step: SetupStep, progress: Pick<SetupProgress, 'answers' | 'migration_request'>, timezone: string): string {
  if (step.status === 'done') return p.done;
  if (step.status === 'dismissed') return p.dismissed;
  if (step.status === 'needs_attention') return p.attention;
  if (step.key === 'invite' && step.progress && progress.answers.agent_count !== null && step.status === 'running') return p.joined(step.progress.done, step.progress.total);
  if (step.key === 'import' && step.state !== 'running' && progress.migration_request) return p.requested(formatMonthDay(progress.migration_request.requested_at, timezone));
  return (setupMessages.state[step.key] as Record<string, string>)[step.state] ?? '';
}
