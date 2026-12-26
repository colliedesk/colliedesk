import { useId } from 'react';
import type { RefObject } from 'react';
import { useQuery } from '@tanstack/react-query';
import { api } from '../../api/client';
import type { Me, SetupProgress, SetupStep } from '../../api/schemas';
import { can } from '../../lib/can';
import { CheckCircleIcon, CheckIcon } from '../../ui/icons';
import { SkeletonLine } from '../../ui/skeleton';
import { RowMenu } from '../settings/row-menu';
import { MoveMyData } from './move-my-data';
import { stepTitle, stepWords } from './plan-words';
import { firstOpenStep, stepPath } from './setup-flow-path';
import { planMessages as p } from './setup-plan-messages';
import { setupMessages } from './setup-messages';
import { canAnswerTest, nothingToDo, offerKeys, stepIsSettled, visibleSteps } from './setup-steps';
import { useStepTime } from './step-time';
import { useDismissStep } from './use-dismiss-step';
import { useTestMessage } from './use-test-message';
import { messages } from '../../messages';
import './setup-plan.css';

// The marks of a step: an empty ring (to do), dashed (running), a danger ring with "!" (attention), the ok disc with
// a tick (done), a dash (dismissed). The words beside it always say the same, so colour is never alone.
const Dash = () => <svg width="10" height="10" viewBox="0 0 10 10" aria-hidden="true"><path d="M1.5 5h7" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" /></svg>;
const Bang = () => <svg width="10" height="10" viewBox="0 0 10 10" aria-hidden="true"><path d="M5 2v3.6M5 7.8v.1" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" /></svg>;
export function StepMark({ status }: { status: SetupStep['status'] }) {
  return <span className="setup-flow-mark" aria-hidden="true">{status === 'done' ? <CheckIcon /> : status === 'dismissed' ? <Dash /> : status === 'needs_attention' ? <Bang /> : null}</span>;
}

interface PlanRowProps {
  step: SetupStep;
  progress: SetupProgress;
  timezone: string;
  next: boolean;
  // main: Start is the page's filled button; it is a plain one while the test message is.
  main: boolean;
  dismiss: ReturnType<typeof useDismissStep>;
  // canChange: the person may set steps aside (workspace:update); without it the row has no menu.
  canChange: boolean;
}

// PlanRow is one step: its mark, its name (the link to its screen) with where it stands, the minutes it takes or
// Start for the next one, and a menu to dismiss it or bring it back. A done step has no menu.
function PlanRow({ step, progress, timezone, next, main, dismiss, canChange }: PlanRowProps) {
  const stateID = useId();
  const stepTime = useStepTime();
  const title = stepTitle(step, progress.answers);
  const dismissed = step.status === 'dismissed';
  const busy = dismiss.busy === step.key;
  const href = stepPath(step.key);
  return <li className="plan-step" data-status={step.status} data-next={next || undefined} data-step={step.key} aria-busy={busy || undefined}>
    <StepMark status={step.status} />
    <span className="plan-step-text"><a href={href} aria-describedby={stateID}>{title}</a><span id={stateID} className="plan-step-state">{stepWords(step, progress, timezone)}</span></span>
    {next ? <span className="plan-step-end"><a className={main ? 'button primary-action' : 'button'} href={href} aria-label={p.startStep(title)}>{p.start}</a></span>
      : step.status === 'not_started' ? <span className="plan-step-end plan-step-time">{stepTime(step.key)}</span> : <span className="plan-step-end" />}
    {step.status === 'done' || !canChange ? <span /> : <RowMenu label={title} items={[{ key: dismissed ? 'restore' : 'dismiss', label: dismissed ? p.bringBack : p.dismiss,
      onSelect: () => dismiss.change(step.key, title, dismissed) }]} />}
    {dismiss.failed?.key === step.key && <p role="alert" className="error-copy alert-line">{dismiss.failed.text}</p>}
  </li>;
}

// TryReply sends the person a test message to answer: the first thing on the plan until a reply went out.
function TryReply({ navigate }: { navigate: (href: string) => void }) {
  const { send, pending, failed } = useTestMessage(navigate);
  const title = useId();
  return <section className="plan-try" aria-labelledby={title}>
    <div><h2 id={title}>{p.tryReply}</h2><p className="muted-copy">{messages.sendTestMessageHint}</p></div>
    <button type="button" className="primary-action" disabled={pending} onClick={send}>{messages.sendTestMessage}</button>
    {failed && <p role="alert" className="error-copy">{failed}</p>}
  </section>;
}

// SetupPlan is /setup: the answers said back, how far the plan is, its steps in order with Start on the next one,
// Move my data for me while the history is still to move, then the offers (Try more) and the way to the inbox.
export function SetupPlan({ progress, me, heading, navigate }: { progress: SetupProgress; me: Me; heading: RefObject<HTMLHeadingElement | null>; navigate: (href: string) => void }) {
  const dismiss = useDismissStep();
  const config = useQuery({ queryKey: ['public-config'], queryFn: api.config });
  const steps = visibleSteps(progress, me);
  const plan = steps.filter((step) => !offerKeys.has(step.key));
  const offers = steps.filter((step) => offerKeys.has(step.key) && !nothingToDo(step));
  const next = firstOpenStep(plan);
  const done = plan.filter((step) => step.status === 'done').length;
  const dismissed = plan.filter((step) => step.status === 'dismissed').length;
  const importStep = plan.find((step) => step.key === 'import');
  // The move is offered while the history is still to move (or once asked for, to show it), on a server with billing;
  // an import running or done takes it away.
  const moving = importStep && config.data?.billing.enabled === true && importStep.status !== 'done' && importStep.state !== 'running'
    && (progress.migration_request !== null || importStep.status === 'not_started' || importStep.status === 'needs_attention');
  // The test message is for the first reply still to come.
  const tryReply = plan.some((step) => step.key === 'first_reply' && !stepIsSettled(step)) && progress.steps.some((step) => step.key === 'email' && canAnswerTest(step.state, step.detail));
  const timezone = me.timezone;
  const { answered_at: _seen, ...answers } = progress.answers;
  const answered = progress.summary !== null || Object.values(answers).some((answer) => answer !== null);
  // Dismissing a step and the About your team answers are the workspace's (workspace:update): a person without it
  // gets neither, instead of a press that can only fail.
  const canChange = can(me, 'workspace:update');
  const row = (step: SetupStep) => <PlanRow key={step.key} step={step} progress={progress} timezone={timezone} next={step.key === next} main={!tryReply} dismiss={dismiss} canChange={canChange} />;
  return <>
    <div className="setup-flow-title">
      <h1 ref={heading} tabIndex={-1}>{p.title}</h1>
      {/* The summary leaves out what hurts most: any answer opens Edit answers, so each can be changed and cleared. */}
      <div className="plan-summary">{answered
        ? <>{progress.summary && <p className="setup-flow-lead">{progress.summary}</p>}{canChange && <a className="link-action" href="/setup/about/agents?edit=1">{p.editAnswers}</a>}</>
        : canChange && <><p className="setup-flow-lead">{p.empty}</p><a className="link-action" href="/setup/about/agents">{p.answerQuestions}</a></>}</div>
    </div>
    {tryReply && <TryReply navigate={navigate} />}
    {progress.complete ? <p className="plan-complete" role="status"><CheckCircleIcon /><span>{p.complete}</span></p>
      : <div className="plan-progress"><span className="setup-count">{p.progress(done + dismissed, plan.length, dismissed)}</span>
        <div className="setup-segments" role="progressbar" aria-label={p.progressLabel} aria-valuemin={0} aria-valuemax={plan.length} aria-valuenow={done + dismissed}>
          {plan.map((step) => <span key={step.key} data-done={step.status === 'done' || undefined} />)}
        </div></div>}
    <ol className="plan-steps" aria-label={p.stepsLabel}>{plan.map(row)}</ol>
    {moving && <MoveMyData progress={progress} canRequest={can(me, 'billing:manage')} canAnswer={canChange} timezone={timezone} />}
    {offers.length > 0 && <section className="plan-group" aria-labelledby="plan-try-more"><h2 id="plan-try-more">{p.tryMore}</h2><ol className="plan-steps">{offers.map(row)}</ol></section>}
    <p className="sr-only" role="status">{dismiss.said}</p>
    <footer className="setup-flow-actions"><div className="setup-flow-buttons">
      <a className={`button setup-flow-inbox${progress.complete ? ' primary-action' : ''}`} href="/">{p.openInbox}</a>
    </div></footer>
  </>;
}

// PlanLoading holds the plan's place while it loads: six rows as tall as the real ones, so nothing jumps.
export function PlanLoading() {
  return <>
    <div className="setup-flow-title"><h1>{p.title}</h1><SkeletonLine width="60%" /></div>
    <ol className="plan-steps" aria-busy="true">{Array.from({ length: 6 }, (_, index) => <li key={index} className="plan-step"><span className="setup-flow-mark" />
      <span className="plan-step-text"><SkeletonLine width="50%" /><SkeletonLine width="70%" /></span><span /><span /></li>)}</ol>
  </>;
}
