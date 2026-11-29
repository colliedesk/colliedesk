import { useEffect, useId, useRef } from 'react';
import type { ReactNode } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import type { SetupProgress, SetupStepKey } from '../../api/schemas';
import { preloadSetupStep } from './setup-flow-part';
import { track } from '../../lib/product-analytics';
import { setupMessages } from './setup-messages';
import { highlightedStep, nothingToDo, offerKeys, quickStartCount, stepIsDone, stepIsSettled, visibleSteps } from './setup-steps';
import { can } from '../../lib/can';
import type { Permissions } from '../../lib/can';
import { RowMenu } from '../settings/row-menu';
import { stepTitle, stepWords } from './plan-words';
import { planMessages } from './setup-plan-messages';
import { useDismissStep } from './use-dismiss-step';
import './setup-checklist.css';
import { frameMessages } from '../shell/frame-messages';

// Each step is done on its screen of the setup flow.
const target = (step: SetupStepKey) => `/setup/${step}`;

interface SetupChecklistProps {
  progress: SetupProgress;
  // me holds the permissions that decide which steps this person takes.
  me: Permissions;
  workspaceName: string;
  // timezone dates a data move asked for ("Requested on Dec 2").
  timezone?: string;
  // skipped leaves Try more out; onSkip asks for it (true) or brings it back (false).
  skipped?: boolean;
  onSkip: (skipped: boolean) => void;
}

// The success disc with a tick, for a finished step.
const DoneMark = () => <svg viewBox="0 0 24 24" width="16" height="16" aria-hidden="true">
  <circle cx="12" cy="12" r="10" fill="currentColor" />
  <path d="m7.5 12.5 3 3 6-6.5" fill="none" stroke="var(--on-accent)" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" />
</svg>;

function Group({ title, action, children }: { title: string; action?: ReactNode; children: ReactNode }) {
  const id = useId();
  return <section className="quick-start-group" aria-labelledby={id}>
    <div className="quick-start-group-head"><h3 id={id}>{title}</h3>{action}</div>
    <ol>{children}</ol>
  </section>;
}

// SetupChecklist is what Quick start opens: how far the workspace is ("2 of 6" and a bar of one segment per step),
// the way to the whole plan, then Set up (the plan's steps, which the team's answers call for) and Try more (the two
// offers and an AI agent), which the person may skip. The server orders the steps; this only drops the ones the
// person's roles cannot take. Done steps are ticked and struck through, dismissed ones quiet with Bring back in their
// menu; the next one to do is highlighted.
export function SetupChecklist({ progress, me, workspaceName, timezone = 'UTC', skipped = false, onSkip }: SetupChecklistProps) {
  const client = useQueryClient();
  const dismiss = useDismissStep();
  // Setting a step aside is the workspace's (workspace:update): without it a row has no menu.
  const canChange = can(me, 'workspace:update');
  const steps = visibleSteps(progress, me);
  const setUp = steps.filter((step) => !offerKeys.has(step.key));
  const tryMore = steps.filter((step) => offerKeys.has(step.key));
  const { done, total } = quickStartCount(progress, me, skipped);
  const shown = skipped ? setUp : [...setUp, ...tryMore];
  const next = highlightedStep(progress, me, skipped);

  // A step that turns done while this is on screen is reported once; what was done on arrival is not.
  const seenDone = useRef<Set<SetupStepKey>>(undefined);
  useEffect(() => {
    const now = new Set(steps.filter(stepIsDone).map((step) => step.key));
    if (seenDone.current) {
      for (const key of now) if (!seenDone.current.has(key)) track('onboarding_step_completed', { step: key });
    }
    seenDone.current = now;
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [progress, me]);

  const row = (step: (typeof steps)[number]) => {
    const finished = stepIsDone(step);
    const dismissed = step.status === 'dismissed';
    const idle = nothingToDo(step);
    const title = stepTitle(step, progress.answers);
    return (
      <li key={step.key} className="checklist-step" data-state={finished ? 'done' : dismissed ? 'dismissed' : idle ? 'none' : 'todo'} data-step={step.key}
        aria-busy={dismiss.busy === step.key || undefined}>
        <span className="setup-mark" aria-hidden="true">{finished && <DoneMark />}</span>
        <a href={target(step.key)} className={step.key === next ? 'primary-action' : undefined} onClick={() => track('onboarding_step_started', { step: step.key })}
          onPointerEnter={() => preloadSetupStep(client, step.key)} onFocus={() => preloadSetupStep(client, step.key)}>
          <span className="setup-title">{title}</span>
          <span className="setup-state" data-attention={step.status === 'needs_attention' || undefined}>
            {progress.recommended === step.key && !stepIsSettled(step) && <><b>{setupMessages.recommended}</b>{' · '}</>}
            {stepWords(step, progress, timezone)}
          </span>
        </a>
        {!stepIsSettled(step) && !idle ? <span className="setup-time">{setupMessages.time[step.key]}</span> : <span />}
        {finished || !canChange ? <span /> : <RowMenu label={title} items={[{ key: dismissed ? 'restore' : 'dismiss', label: dismissed ? planMessages.bringBack : planMessages.dismiss,
          onSelect: () => dismiss.change(step.key, title, dismissed) }]} />}
        {dismiss.failed?.key === step.key && <p role="alert" className="error-copy checklist-alert">{dismiss.failed.text}</p>}
      </li>
    );
  };
  const offered = tryMore.some((step) => !nothingToDo(step));
  return <>
    <header className="quick-start-head">
      <div className="quick-start-title"><h2>{frameMessages.getReady(workspaceName)}</h2><span className="setup-count">{setupMessages.progress(done, total)}</span></div>
      <div className="setup-segments" role="progressbar" aria-label={setupMessages.progressLabel} aria-valuemin={0} aria-valuemax={total} aria-valuenow={done}>
        {Array.from({ length: total }, (_, index) => <span key={index} data-done={index < done || undefined} />)}
      </div>
      <a href="/setup" className="link-action quick-start-plan">{planMessages.openPlan}</a>
    </header>
    <div className="quick-start-body">
      {setUp.length > 0 && <Group title={setupMessages.setUp}>{setUp.map(row)}</Group>}
      <Group title={setupMessages.tryMore} action={offered && <button type="button" className="link-action quick-start-skip" onClick={() => onSkip(!skipped)}>
        {skipped ? setupMessages.unskip : setupMessages.skip}</button>}>
        {!skipped && tryMore.map(row)}
      </Group>
      <p className="sr-only" role="status">{dismiss.said}</p>
    </div>
  </>;
}
