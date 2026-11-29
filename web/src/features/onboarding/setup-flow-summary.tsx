import type { RefObject } from 'react';
import type { SetupProgress, SetupStep } from '../../api/schemas';
import { CheckIcon } from '../../ui/icons';
import { flowMessages as m } from './setup-flow-messages';
import { ownPartIsDone, stepPath } from './setup-flow-path';
import { setupMessages } from './setup-messages';
import { nothingToDo, stepIsDone } from './setup-steps';
import { stepTitle } from './plan-words';
import { planMessages } from './setup-plan-messages';
import { useDismissStep } from './use-dismiss-step';

// The words for where a step stands: done, its own words while others or time finish it ("Importing") or when
// there is nothing to do here, or to do.
function stateWords(step: SetupStep) {
  if (stepIsDone(step)) return m.stateDone;
  if (nothingToDo(step)) return setupMessages.state.ai_drafts.unavailable;
  if (ownPartIsDone(step)) return (setupMessages.state[step.key] as Record<string, string>)[step.state] ?? m.stateTodo;
  return step.state === 'needs_attention' ? m.stateAttention : m.stateTodo;
}

// SetupSummary ends the flow: every step with where it stands, a way back to each one not done, the dismissed ones
// with Bring back, and the inbox.
export function SetupSummary({ steps, dismissed, progress, heading, canChange = true }: {
  steps: SetupStep[]; dismissed: SetupStep[]; progress: SetupProgress; heading: RefObject<HTMLHeadingElement | null>;
  // canChange: the person may bring a step back (workspace:update).
  canChange?: boolean;
}) {
  const dismiss = useDismissStep();
  const title = (step: SetupStep) => stepTitle(step, progress.answers);
  return <>
    <div className="setup-flow-title">
      <h1 ref={heading} tabIndex={-1}>{m.doneTitle}</h1>
      <p className="setup-flow-lead">{steps.every(stepIsDone) && dismissed.length === 0 ? m.doneAll : m.doneSome}</p>
    </div>
    <ul className="setup-flow-summary" aria-label={m.stepsLabel}>
      {steps.map((step) => {
        const done = stepIsDone(step);
        return <li key={step.key} data-state={done ? 'done' : ownPartIsDone(step) ? 'waiting' : 'todo'}>
          <span className="setup-flow-mark" aria-hidden="true">{done && <CheckIcon />}</span>
          {done ? <span className="setup-flow-summary-title">{title(step)}</span> : <a href={stepPath(step.key)}>{title(step)}</a>}
          <span className="setup-flow-summary-state">{stateWords(step)}</span>
        </li>;
      })}
      {dismissed.map((step) => <li key={step.key} data-state="dismissed">
        <span className="setup-flow-mark" aria-hidden="true" />
        <span className="setup-flow-summary-title">{title(step)}</span>
        <span className="setup-flow-summary-state">{planMessages.dismissed}{canChange && <>{' · '}
          <button type="button" className="link-action" disabled={dismiss.busy === step.key} onClick={() => dismiss.change(step.key, title(step), true)}>{planMessages.bringBack}</button></>}
        </span>
        {dismiss.failed?.key === step.key && <p role="alert" className="error-copy">{dismiss.failed.text}</p>}
      </li>)}
    </ul>
    <p className="sr-only" role="status">{dismiss.said}</p>
    <footer className="setup-flow-actions"><div className="setup-flow-buttons">
      <a className="button primary-action setup-flow-inbox" href="/">{m.openInbox}</a>
    </div></footer>
  </>;
}
