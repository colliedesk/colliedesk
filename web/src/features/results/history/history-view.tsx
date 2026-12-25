import { useState } from 'react';
import type { ReactNode } from 'react';
import { useQuery } from '@tanstack/react-query';
import { api } from '../../../api/client';
import { resultsApi } from '../../../api/results';
import { historyComputing } from '../../../api/results-history';
import type { ResultsHistory } from '../../../api/results-history';
import { can } from '../../../lib/can';
import { messages } from '../../../messages';
import { SkeletonLine } from '../../../ui/skeleton';
import { billingMessages } from '../../settings/billing-messages';
import { readPendingCheckout } from '../../settings/checkout-pending';
import { PaymentConfirming } from '../../settings/payment-confirming';
import { HistoryConclusion } from './history-conclusion';
import type { HistoryAccess } from './history-conclusion';
import { hasMeasured, HistoryMeasured } from './history-measured';
import { historyMessages as m } from './history-messages';
import { HistoryPlan } from './history-plan';
import { HistoryProofs } from './history-proofs';
import { HistoryQuestions } from './history-questions';
import { HistorySwitch, switchDone } from './history-switch';
import type { SwitchAccess } from './history-switch';
import '../../backtest/backtest-entry.css';
import '../../settings/purchase.css';
import '../../onboarding/move-steps.css';
import './history.css';

export interface HistoryViewProps {
  history?: ResultsHistory;
  failed: boolean;
  onRetry: () => void;
  // confirming: back from the checkout, the payment provider has not confirmed the plan yet.
  confirming: boolean;
  // paid: back from the checkout, and the provider has confirmed it.
  paid: boolean;
  onCheckAgain: () => void;
}

// Without an imported history there is nothing to add up: the one step is the import.
function NothingYet({ state, canImport }: { state: 'none' | 'failed'; canImport: boolean }) {
  const words = state === 'failed' ? m.failed : m.none;
  return <section className="results-card results-state">
    <h2>{words.heading}</h2><p>{words.body}</p>
    {canImport ? <a href="/settings/data" className="button primary-action">{words.action}</a>
      : <p className="results-muted">{state === 'failed' ? m.adminImports : m.none.admin}</p>}
  </section>;
}

export function HistoryView({ history, failed, onRetry, confirming, paid, onCheckAgain }: HistoryViewProps) {
  const me = useQuery({ queryKey: ['me'], queryFn: api.me });
  // The team's times in the old help desk, and whether this server sends email.
  const results = useQuery({
    queryKey: ['results'], queryFn: () => resultsApi.get(), enabled: history !== undefined,
    refetchInterval: (query) => (query.state.data?.baseline_state === 'computing' ? 3_000 : false),
  });
  const plan = me.data?.plan;
  const trialLike = plan?.plan === 'trial' || plan?.plan === 'none';
  const setup = useQuery({ queryKey: ['setup'], queryFn: api.setupProgress, enabled: !trialLike && can(me.data, 'conversations:read') });
  // Judged once, when the view opens: the list stays where it is while its last step is being done.
  const [doneAtOpen, setDoneAtOpen] = useState<boolean>();
  if (doneAtOpen === undefined && history) setDoneAtOpen(switchDone(history.switch.steps));
  const computing = history !== undefined && historyComputing(history);
  const [wasComputing, setWasComputing] = useState(false);
  if (computing && !wasComputing) setWasComputing(true);

  if (!history || !me.data) {
    return failed ? <section className="results-card results-state" role="alert">
      <h2>{m.loadFailed}</h2><p>{m.loadFailedBody}</p><button type="button" onClick={onRetry}>{m.tryAgain}</button>
    </section> : <div className="history-top" data-alone>
      <section className="results-card history-card" aria-busy="true">
        <p className="sr-only" role="status">{m.loading}</p>
        <div aria-hidden="true"><SkeletonLine width="60%" /><SkeletonLine width="45%" /><SkeletonLine /><SkeletonLine /></div>
      </section>
    </div>;
  }

  const user = me.data;
  const access: HistoryAccess & SwitchAccess = {
    share: can(user, 'results:share'), import: can(user, 'imports:run'), backtest: can(user, 'ai_settings:update'), knowledge: can(user, 'kb_articles:read'),
    team: can(user, 'team:read'), helpCenter: can(user, 'help_center:read'), channels: can(user, 'channels:read'), billing: can(user, 'billing:manage'),
  };
  // The server can say so a moment before the session does: confirming until the session has the plan.
  const waiting = confirming || (paid && trialLike);
  const confirmed = paid && !waiting && plan != null;
  const canEmail = results.data?.weekly_email?.can_send;
  const nothing = history.state === 'none' || history.state === 'failed';
  const measured = history.measured && hasMeasured(history.measured) ? history.measured : null;
  const selfHosted = user.plan === null;

  const measuredCard = measured && <HistoryMeasured history={history} measured={measured} canShare={access.share} timezone={user.workspace.timezone} />;
  const conclusion = <HistoryConclusion history={history} access={access} emails={access.share && canEmail === true}
    replaceNote={!trialLike && !measured} timezone={user.timezone} />;
  const sum = measuredCard || <div className="history-top" data-alone>{conclusion}</div>;
  const steps = (collapsed: boolean) => <HistorySwitch history={history} access={access} collapsed={collapsed} founding={plan?.plan === 'founding'}
    emails={canEmail !== false} timezone={user.timezone} workspaceTimezone={user.workspace.timezone}
    renewalMonth={setup.data?.answers?.renewal_month} focusHeading={confirmed} />;
  const proofs = <HistoryProofs history={history} results={results.data} access={access}
    failed={results.isError} onRetry={() => void results.refetch()} />;
  const questions = <HistoryQuestions history={history} access={access} />;

  let body: ReactNode;
  if (trialLike || waiting) {
    body = nothing ? <NothingYet state={history.state as 'none' | 'failed'} canImport={access.import} /> : <>
      {waiting || !plan ? <div className="history-top" data-alone>{conclusion}</div>
        : <div className="history-top">{conclusion}<HistoryPlan plan={plan} canBill={access.billing} timezone={user.timezone} /></div>}
      {proofs}{questions}
    </>;
  } else if (nothing) {
    body = <>{steps(false)}{measuredCard}</>;
  } else if (selfHosted) {
    body = <>{sum}{steps(doneAtOpen === true)}{proofs}{questions}</>;
  } else {
    body = doneAtOpen ? <>{sum}{steps(true)}{questions}</> : <>{steps(false)}{sum}{questions}</>;
  }

  return <>
    {waiting && <PaymentConfirming plan={readPendingCheckout()} onCheckAgain={onCheckAgain} />}
    {confirmed && <p className="results-notice" role="status">{billingMessages.checkoutConfirmed(messages.plans[plan.plan as keyof typeof messages.plans])}</p>}
    {body}
    <p role="status" className="sr-only">{wasComputing && !computing ? m.ready : ''}</p>
  </>;
}
