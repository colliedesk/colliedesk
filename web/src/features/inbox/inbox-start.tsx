import { useQueryClient } from '@tanstack/react-query';
import { useRef, useState } from 'react';
import type { SetupProgress, SetupStepKey } from '../../api/schemas';
import type { Permissions } from '../../lib/can';
import { track } from '../../lib/product-analytics';
import { messages } from '../../messages';
import { UsersIcon } from '../../ui/icons';
import { ImportPlanLines } from '../onboarding/import-plan-lines';
import { MoveSteps } from '../onboarding/move-steps';
import { moveStepsMessages } from '../onboarding/move-steps-messages';
import { PlanLine, useTrialExtends } from '../onboarding/plan-lines';
import { preloadSetupStep } from '../onboarding/setup-flow-part';
import { stepPath } from '../onboarding/setup-flow-path';
import { setupMessages } from '../onboarding/setup-messages';
import { mayTake, stepIsDone, visibleSteps } from '../onboarding/setup-steps';
import { useStepTime } from '../onboarding/step-time';
import { planMessages } from '../onboarding/setup-plan-messages';
import { inboxStartMessages as m } from './inbox-start-messages';
import './inbox-start.css';

export interface InboxStartProps {
  // The setup progress and the session: the inbox shows the pane only once both are read.
  setup: SetupProgress;
  me: Permissions;
  // step is the step to do next (highlightedStep), the one Quick start highlights; none when every step is done.
  step?: SetupStepKey;
  // admins names who can connect email and import, where the plan says them (Colliedesk Cloud).
  admins?: readonly string[];
  // Sends the person a test message on the default email channel; only where the workspace has one.
  onTestMessage?: () => Promise<unknown>;
}

// InboxStart is the centre pane of a brand-new workspace: the next step with its one primary button, the other way in,
// the path off Freshdesk when that step is the import, and the test message. Someone who cannot connect email or
// import is told who can, and answers the test message instead.
export function InboxStart({ setup, me, step, admins, onTestMessage }: InboxStartProps) {
  const client = useQueryClient();
  const trialExtends = useTrialExtends();
  const stepTime = useStepTime();
  const [testing, setTesting] = useState(false);
  const [testFailed, setTestFailed] = useState<string>();
  const testInFlight = useRef(false);
  const sendTest = () => {
    if (testInFlight.current) return;
    testInFlight.current = true;
    setTesting(true);
    setTestFailed(undefined);
    onTestMessage?.().catch((error: unknown) => setTestFailed(error instanceof Error && !error.message.startsWith('API ') ? error.message : messages.testMessageFailed))
      .finally(() => { testInFlight.current = false; setTesting(false); });
  };
  const testButton = (primary: boolean) => onTestMessage && <button type="button" className={primary ? 'primary-action' : undefined} disabled={testing} onClick={sendTest}>{messages.sendTestMessage}</button>;
  const testError = testFailed && <p role="alert" className="error-copy">{testFailed}</p>;
  // The test message as the one thing to do: for someone who cannot connect email, and once no step is left.
  const testStep = (heading: string) => <div className="inbox-start-next">
    <p className="inbox-start-label">{m.nextStep}</p>
    <h2>{heading}</h2>
    <p className="inbox-start-lead">{onTestMessage ? messages.sendTestMessageHint : m.waitingForEmail}</p>
    {onTestMessage && <div className="inbox-start-actions">{testButton(true)}<span className="inbox-start-time">{setupMessages.time.first_reply}</span></div>}
    {testError}
  </div>;

  if (!mayTake(me, 'email')) {
    return <section className="inbox-start" aria-label={messages.getStarted}>
      {testStep(onTestMessage ? setupMessages.title.first_reply : m.nothingYet)}
      <p className="plan-line inbox-start-ask"><UsersIcon /><span>{admins && admins.length > 0 ? m.askAdmins(admins) : m.askAdmin}</span></p>
    </section>;
  }
  if (!step) return <section className="inbox-start" aria-label={messages.getStarted}>{testStep(m.nothingYet)}</section>;

  // The other way in, offered while its step is still to do: email beside the import, the import beside email.
  const open = (key: SetupStepKey) => visibleSteps(setup, me).some((item) => item.key === key && !stepIsDone(item));
  // A team that named Help Scout, Zendesk or another help desk (About your team, #242) has its import moved for it:
  // the step goes by the server's name for it ("Import from Help Scout"), never the Freshdesk words or path.
  const tool = setup.answers?.current_tool;
  const moved = tool === 'helpscout' || tool === 'zendesk' || tool === 'other' ? tool : undefined;
  const importName = setup.steps.find((item) => item.key === 'import')?.name;
  const named = moved && importName ? importName : undefined;
  const title = (step === 'import' && named) || m.heading[step] || setupMessages.title[step];
  // Under the title, the step's state in Quick start's words once it has begun (waiting for the first email, needs
  // attention, importing); before that, what the step does.
  const words: Record<string, string> = setupMessages.state[step];
  const state = setup.steps.find((item) => item.key === step)?.state;
  const begunWords = state && state !== 'none' ? words[state] : undefined;
  // Email and the import, once begun, are opened to see how they go, not started again: their own words, and no
  // minutes left to spend. Another step keeps its button and time in every state.
  const begun = begunWords !== undefined ? m.begunAction[step] : undefined;
  const lead = (begun && begunWords) || (step === 'import' && moved && planMessages.importLead[moved]) || m.lead[step] || words.none || Object.values(words)[0];
  const trialLine = trialExtends && (step === 'import' || step === 'email') && <PlanLine icon="clock">{moveStepsMessages.planLines.trial30}</PlanLine>;
  const go = () => preloadSetupStep(client, step);
  return <section className="inbox-start" aria-label={messages.getStarted}>
    <div className="inbox-start-next">
      <p className="inbox-start-label">{m.nextStep}</p>
      <h2>{title}</h2>
      <p className="inbox-start-lead">{lead}</p>
      <div className="inbox-start-actions">
        <a className="button primary-action" href={stepPath(step)} onClick={() => track('onboarding_step_started', { step })} onPointerEnter={go} onFocus={go}>
          {begun ?? ((step === 'import' && named) || setupMessages.emptyInboxAction[step] || setupMessages.title[step])}</a>
        {!begun && stepTime(step) && <span className="inbox-start-time">{stepTime(step)}</span>}
      </div>
      {step === 'import' && <>
        {trialLine}
        {open('email') && <p className="inbox-start-other"><a href={stepPath('email')}>{m.orEmail}</a></p>}
      </>}
      {step === 'email' && <>
        {open('import') && <div className="inbox-start-other">
          <p><a href={stepPath('import')}>{named ?? m.orImport}</a></p>
          {!named && <p className="inbox-start-hint">{m.gradual} <a href={moveStepsMessages.learnMoreURL} target="_blank" rel="noopener noreferrer">{m.learnMore}</a></p>}
        </div>}
        {trialLine}
      </>}
    </div>
    {/* The path off Freshdesk, with what the plan gives the move; the 30 days are said above already. */}
    {step === 'import' && !named && <MoveSteps foot={<ImportPlanLines withTrial={false} />} />}
    {onTestMessage && <div className="inbox-start-foot">
      <div className="button-row">{testButton(false)}</div>
      <p>{messages.sendTestMessageHint}</p>
      {testError}
    </div>}
  </section>;
}
