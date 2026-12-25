import type { SetupProgress, SetupStep, SetupStepKey, TokenPermission } from '../../api/schemas';
import { can } from '../../lib/can';
import type { Permissions } from '../../lib/can';

// The permissions a step's own screen needs, as in Settings: managing channels sets up email and the import,
// the AI drafts step reads the AI settings (ai_settings:read) and turns drafts on (ai_settings:update), saving reply
// targets is workspace:update; the invite step
// lists the invites and the roles (team:read) and creates one (team:invite). Answering the first email needs none
// beyond reading the inbox, and connecting an AI agent none: an app connected with OAuth acts as the person.
const stepPermissions: Partial<Record<SetupStepKey, TokenPermission[]>> = {
  email: ['channels:update'], import: ['channels:update'], ai_drafts: ['ai_settings:update', 'ai_settings:read'], reply_targets: ['workspace:update'], invite: ['team:invite', 'team:read'],
};

// mayTake is true when the person holds every permission the step's screen needs.
export const mayTake = (me: Permissions, key: SetupStepKey) => (stepPermissions[key] ?? []).every((needed) => can(me, needed));

// The offers: Try more in Quick start and on the plan. Every other step is in the plan only when the team's answers
// call for it (the server's plan, in its order: no import for email only, no invites for a team of one).
export const offerKeys: ReadonlySet<SetupStepKey> = new Set(['ai_drafts', 'reply_targets', 'agent']);

type Step = Pick<SetupStep, 'key' | 'state' | 'status'>;
export const stepIsDone = (step: Step) => step.status === 'done';
// A dismissed step counts as finished: the plan is complete without it, and it can be brought back.
export const stepIsSettled = (step: Step) => step.status === 'done' || step.status === 'dismissed';

// visibleSteps are the plan's steps in its order, then the offers, each one this person's roles let them take.
// A team that signed up to let AI agents work starts with connecting one (the step the server recommends).
export function visibleSteps(progress: SetupProgress, me: Permissions) {
  const plan = progress.plan.flatMap((key) => progress.steps.filter((step) => step.key === key));
  const offers = progress.steps.filter((step) => offerKeys.has(step.key));
  const first = progress.recommended === 'agent' ? offers.filter((step) => step.key === 'agent') : [];
  return [...first, ...plan, ...offers.filter((step) => !first.includes(step))].filter((step) => mayTake(me, step.key));
}

// canAnswerTest: a mailbox in this state takes the test message and sends its reply. One that is off or cannot send fails
// at one of the two; one whose inbound secret is not made yet does both.
export const canAnswerTest = (state: string, reason: string | null | undefined) => state === 'waiting' || state === 'working' || reason === 'no_inbound_secret';

// nothingToDo is a step this workspace cannot take here: AI drafts on a server without built-in AI and with no
// provider of the workspace's own. It is neither done nor to do, and is left out of the count.
export const nothingToDo = (step: Pick<SetupStep, 'key' | 'state'>) => step.key === 'ai_drafts' && step.state === 'unavailable';

// highlightedStep is the step to do next, the one Quick start highlights and the empty inbox offers: the first of the
// plan, then of Try more (left out once skipped), that is neither done, dismissed nor without anything to do here; the
// step the sign-up goal recommends comes first while it is open (the import for a team leaving a helpdesk, connecting
// an AI agent for a team that signed up to let AI agents work); a team inviting its people still starts with email.
export function highlightedStep(progress: SetupProgress | undefined, me: Permissions, skipped: boolean): SetupStepKey | undefined {
  if (!progress) return undefined;
  const steps = visibleSteps(progress, me);
  const shown = skipped ? steps.filter((step) => !offerKeys.has(step.key)) : steps;
  const open = shown.filter((step) => !stepIsSettled(step) && !nothingToDo(step));
  return (open.find((step) => step.key === progress.recommended && step.key !== 'invite') ?? open[0])?.key;
}

// quickStartCount counts what Quick start shows: every step this person takes, but one with nothing to do here and,
// once skipped, the offers; a dismissed step counts as done. setUpLeft is true while a plan step is still to do (the
// icon's amber dot). left is 0 once the plan is complete: Quick start is gone then.
export function quickStartCount(progress: SetupProgress, me: Permissions, skipped: boolean) {
  const counted = visibleSteps(progress, me).filter((step) => !nothingToDo(step) && (!skipped || !offerKeys.has(step.key)));
  const done = counted.filter(stepIsSettled).length;
  return { done, total: counted.length, left: progress.complete ? 0 : counted.length - done,
    setUpLeft: counted.some((step) => !offerKeys.has(step.key) && !stepIsSettled(step)) };
}

// The browser keeps a person's Skip these, per person, so a teammate on the same computer keeps their own.
const skippedKey = (agentId: string) => `colliedesk.quick-start.skipped.${agentId}`;
export function readSkipped(agentId: string): boolean {
  try { return localStorage.getItem(skippedKey(agentId)) === 'yes'; } catch { return false; }
}
export function storeSkipped(agentId: string, skipped: boolean) {
  try {
    if (skipped) localStorage.setItem(skippedKey(agentId), 'yes');
    else localStorage.removeItem(skippedKey(agentId));
  } catch { /* the choice holds for this visit */ }
}
