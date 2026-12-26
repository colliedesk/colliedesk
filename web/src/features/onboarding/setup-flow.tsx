import { useEffect, useId, useRef, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { api } from '../../api/client';
import { can } from '../../lib/can';
import type { SetupStepKey } from '../../api/schemas';
import { messages } from '../../messages';
import { useDismissibleTooltips } from '../shell/app-shell';
import { FlowProgress, SetupFlowFrame } from './setup-flow-frame';
import { flowMessages as m } from './setup-flow-messages';
import { nextPath, ownPartIsDone, previousPath } from './setup-flow-path';
import { StepBody } from './setup-flow-steps';
import { FlowActions } from './setup-flow-actions';
import type { FlowMoves } from './setup-flow-actions';
import { AIDraftsStep } from './setup-ai-drafts-step';
import { ReplyTargetsStep } from './setup-reply-targets-step';
import { SetupSummary } from './setup-flow-summary';
import { setupMessages } from './setup-messages';
import { mayTake, visibleSteps } from './setup-steps';
import { stepTitle } from './plan-words';
import { PlanLoading, SetupPlan } from './setup-plan';
import { AboutTeam } from './about-team';
import { planMessages } from './setup-plan-messages';
import './setup-flow.css';

// While the flow is open the server's progress is read again this often: what others finish (the first email,
// an import) moves the steps on, as a save on this screen does at once.
const pollMs = 5000;

// About your team is one screen at /setup/about/agents; the others were a screen each and open the same one.
const aboutAddresses: ReadonlySet<string> = new Set(['agents', 'tool', 'tickets', 'renewal', 'pain']);

export interface SetupFlowRouteProps {
  // step is the address's step: a step key, done for the summary, or nothing for /setup (the plan). about is the
  // end of /setup/about/<…>, edit true when it was opened from the plan's Edit answers.
  step?: string;
  about?: string;
  edit?: boolean;
  navigate: (href: string, replace?: boolean) => void;
}

// SetupFlowRoute is the setup, one step per screen, each done in place: Continue once the person's own part is
// done, "I'll do this later" to move on anyway, Back, and a summary at the end. The steps and their order are the
// server's (the sign-up goal's first); a person gets only the steps their roles may take.
export function SetupFlowRoute({ step, about, edit = false, navigate }: SetupFlowRouteProps) {
  useDismissibleTooltips();
  const me = useQuery({ queryKey: ['me'], queryFn: api.me });
  const setup = useQuery({ queryKey: ['setup'], queryFn: api.setupProgress, refetchInterval: pollMs });
  // The same steps as the inbox's setup guide: each one the person's roles may take. admin is managing channels,
  // which the email setup and the first reply's link to it need.
  const admin = can(me.data, 'channels:update');
  // The flow goes through the plan's steps and the offers, each one the person's roles may take, but those dismissed.
  // A dismissed step still opens from its own address (its name on the plan links there); Next and Back pass it over.
  const steps = me.data && setup.data ? visibleSteps(setup.data, me.data).filter((item) => item.status !== 'dismissed' || item.key === step) : undefined;
  const index = steps && step ? steps.findIndex((item) => item.key === step) : -1;
  // About your team is the workspace's to answer (workspace:update): without it the address opens the plan.
  const asking = step === 'about' && about !== undefined && aboutAddresses.has(about) && can(me.data, 'workspace:update');
  const known = step === undefined || step === 'done' || index >= 0 || asking;
  // A step this person cannot take, a dismissed one, an unknown question or none opens the plan.
  useEffect(() => {
    if (steps && !known) navigate('/setup', true);
  }, [steps, known, navigate]);
  // Each screen starts at its title, so a screen reader says where the person is.
  const heading = useRef<HTMLHeadingElement>(null);
  const loaded = Boolean(steps);
  useEffect(() => { heading.current?.focus(); }, [step, about, loaded]);
  const missingID = useId();
  // Skipping the forwarding inside the email setup is the person's part too: the way on opens, as "I'll do this later" does.
  const [emailSetAside, setEmailSetAside] = useState(false);

  // A check that fails after the steps loaded keeps them on screen, with what the person typed or was shown
  // once (an invite link); only a flow that never loaded says so.
  if ((me.isError && !me.data) || (setup.isError && !setup.data)) return <SetupFlowFrame me={me.data}>
    <p role="alert" className="error-copy">{m.loadFailed}{' '}
      <button type="button" className="link-action" onClick={() => { void me.refetch(); void setup.refetch(); }}>{messages.tryAgain}</button></p>
  </SetupFlowFrame>;
  if (!steps || !known || !me.data || !setup.data) return <SetupFlowFrame me={me.data} busy>{step === undefined && <PlanLoading />}</SetupFlowFrame>;
  if (step === undefined) return <SetupFlowFrame me={me.data}><SetupPlan progress={setup.data} me={me.data} heading={heading} navigate={navigate} /></SetupFlowFrame>;
  if (asking) return <SetupFlowFrame me={me.data}><AboutTeam progress={setup.data} edit={edit} timezone={me.data.timezone} navigate={navigate} heading={heading} /></SetupFlowFrame>;
  if (step === 'done') return <SetupFlowFrame me={me.data}><SetupSummary steps={steps}
    dismissed={visibleSteps(setup.data, me.data).filter((item) => item.status === 'dismissed')} progress={setup.data} heading={heading} canChange={can(me.data, 'workspace:update')} /></SetupFlowFrame>;

  const current = steps[index];
  const stepKey: SetupStepKey = current.key;
  const ready = ownPartIsDone(current) || (stepKey === 'email' && emailSetAside);
  const answers = setup.data.answers;
  // The import of a help desk Colliedesk moves for the team (not Freshdesk) is a request, sent on its screen.
  const moved = stepKey === 'import' && (answers.current_tool === 'helpscout' || answers.current_tool === 'zendesk' || answers.current_tool === 'other') ? answers.current_tool : undefined;
  const missing = ready ? undefined : moved ? planMessages.importMissing : (m.missing[stepKey] as Record<string, string>)[current.state];
  const next = nextPath(steps, index);
  const back = previousPath(steps, index);
  const following = steps[index + 1];
  const moves: FlowMoves = { back, later: next, next: () => navigate(next), nextLabel: following ? m.next(stepTitle(following, answers)) : m.finish };
  const importState = steps.find((item) => item.key === 'import')?.state;
  return <SetupFlowFrame me={me.data}>
    <FlowProgress steps={steps} current={index} />
    <div className="setup-flow-title">
      {setup.data?.recommended === stepKey && <span className="setup-flow-recommended">{setupMessages.recommended}</span>}
      <h1 ref={heading} tabIndex={-1}>{m.heading[stepKey] ?? stepTitle(current, answers)}</h1>
      <p className="setup-flow-lead">{(moved && planMessages.importLead[moved]) ?? m.lead[stepKey]}</p>
    </div>
    {/* AI drafts and reply targets have a main button of their own (Turn on AI drafts, Use Same day). */}
    {stepKey === 'ai_drafts' ? <AIDraftsStep state={current.state} workspace={me.data.workspace.name} moves={moves} />
      : stepKey === 'reply_targets' && setup.data ? <ReplyTargetsStep state={current.state} setup={setup.data} zone={me.data.workspace.timezone} importState={importState} moves={moves} />
      : <>
        <div className="setup-flow-body"><StepBody step={stepKey} moved={moved} progress={setup.data} me={me.data} ready={ready} admin={admin} canInvite={mayTake(me.data, 'invite')} canRevoke={can(me.data, 'team:revoke')} timezone={me.data.timezone} navigate={navigate} onEmailSetAside={setEmailSetAside} /></div>
        {/* The moves between steps. The main button names the step it opens: the email setup inside has a Continue
            of its own, for its own parts. */}
        <FlowActions back={back} later={next} missing={missing ? { id: missingID, text: missing } : undefined}
          primary={<button type="button" className="primary-action" disabled={!ready} aria-describedby={missing ? missingID : undefined} onClick={moves.next}>{moves.nextLabel}</button>} />
      </>}
  </SetupFlowFrame>;
}
