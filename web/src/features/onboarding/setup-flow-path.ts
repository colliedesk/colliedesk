import type { SetupStep, SetupStepKey } from '../../api/schemas';
import { nothingToDo } from './setup-steps';

type Step = Pick<SetupStep, 'key' | 'state' | 'status'>;

// The states in which the person's own part of a step is done. What follows is up to others or to time: the
// first customer email, an import running, a teammate accepting the invite.
const ownPartDone: Record<SetupStepKey, ReadonlySet<string>> = {
  email: new Set(['waiting', 'working']),
  import: new Set(['running', 'done']),
  ai_drafts: new Set(['on']),
  reply_targets: new Set(['on']),
  agent: new Set(['connected']),
  invite: new Set(['invited', 'joined']),
  saved_replies: new Set(['added']),
  // Tags are done at three: the step's status says so, not its state.
  tags: new Set(),
  first_reply: new Set(['sent']),
};

// A step the server reports begun (an import or a data move asked for) is the person's part done too, but for tags:
// one tag of three is a start, not the step.
export const ownPartIsDone = (step: Step) => step.status === 'done' || (step.status === 'running' && step.key !== 'tags') || ownPartDone[step.key].has(step.state);

export const stepPath = (key: SetupStepKey | 'done') => `/setup/${key}`;

// firstOpenStep is the plan's Start: the first step whose own part is not done, that is not dismissed and that has
// something to do here (AI drafts without any AI has none).
export const firstOpenStep = (steps: Step[]): SetupStepKey | undefined =>
  steps.find((step) => step.status !== 'dismissed' && !ownPartIsDone(step) && !nothingToDo(step))?.key;

// The address after a step (the summary after the last) and before it (none before the first).
export const nextPath = (steps: Step[], index: number) => stepPath(steps[index + 1]?.key ?? 'done');
export const previousPath = (steps: Step[], index: number) => (index > 0 ? stepPath(steps[index - 1].key) : undefined);
