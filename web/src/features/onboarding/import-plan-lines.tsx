import { useQuery, useQueryClient } from '@tanstack/react-query';
import { lazy, Suspense, useState } from 'react';
import { api } from '../../api/client';
import { useCreateMutation } from '../../api/use-create';
import { can } from '../../lib/can';
import { formatMonthDay } from '../../lib/format-date';
import { billingMessages } from '../settings/billing-messages';
import { moveStepsMessages } from './move-steps-messages';
import { PlanLine, useBilling, useTrialExtends } from './plan-lines';

const m = moveStepsMessages.planLines;
// The form that asks us for the move is Plan and billing's own (settings/migration-dialog.tsx), loaded when opened.
const MigrationDialog = lazy(() => import('../settings/migration-dialog').then((module) => ({ default: module.MigrationDialog })));

interface ImportPlanLinesProps {
  // withTrial false leaves the 30-days line out, for a place that says it already (the inbox's start pane).
  withTrial?: boolean;
  // freshdeskAddress is the Freshdesk account of the latest import, which the request for the move starts with.
  freshdeskAddress?: string;
}

// ImportPlanLines are what the plan gives the import, beside it (Settings → Data, the setup flow, the inbox's start
// pane): the 30 days a first import adds to a trial, and the move Founding does for the team (Team 25: with the
// team). A paid plan's move is asked for here, in the same form as on Plan and billing; once asked, the line says
// when, in the viewer's timezone. A self-hosted server, another plan, a complimentary one or a move already done show
// none.
export function ImportPlanLines({ withTrial = true, freshdeskAddress }: ImportPlanLinesProps = {}) {
  const client = useQueryClient();
  const trialExtends = useTrialExtends();
  const { billing, foundingOnSale } = useBilling();
  const me = useQuery({ queryKey: ['me'], queryFn: api.me });
  const [asking, setAsking] = useState(false);
  const request = useCreateMutation({ create: api.requestMigration, onSuccess: () => client.invalidateQueries({ queryKey: ['billing'] }) });
  const paid = billing && !billing.complimentary && (billing.plan === 'founding' || billing.plan === 'team25') ? billing : undefined;
  // A paid plan's move is offered until a Freshdesk import has finished, as its row on Plan and billing.
  const setup = useQuery({ queryKey: ['setup'], queryFn: api.setupProgress, enabled: paid !== undefined && !paid.migration_requested_at });
  const imported = setup.data?.steps.some((step) => step.key === 'import' && step.state === 'done') ?? true;
  const mayAsk = can(me.data, 'billing:manage');
  const lines = [];
  if (withTrial && trialExtends) lines.push(<PlanLine key="trial" icon="clock">{m.trial30}</PlanLine>);
  if (paid?.migration_requested_at) {
    lines.push(<PlanLine key="requested" icon="hand">{m.moveRequested(formatMonthDay(paid.migration_requested_at, me.data?.timezone ?? 'UTC'))}</PlanLine>,
      <PlanLine key="answer">{billingMessages.migrationAnswer}</PlanLine>);
  } else if (paid && !imported) {
    const [words, action] = paid.plan === 'founding' ? [m.foundingPaid, m.requestMove] : [m.team25Paid, m.planIt];
    lines.push(<PlanLine key="paid" icon="hand">{words}{mayAsk && <>{' '}<button type="button" className="link-action" onClick={() => setAsking(true)}>{action}</button></>}</PlanLine>);
  } else if (!paid && foundingOnSale) {
    lines.push(<PlanLine key="founding" icon="hand">{m.founding} <a href="/settings/billing">{m.seeFounding}</a></PlanLine>);
  }
  if (lines.length === 0 && !asking) return null;
  return <>
    <div className="import-plan">{lines}</div>
    {asking && paid && <Suspense fallback={null}>
      {/* Here the person is on the import already, so the dialog's "Import it myself" link is left out. */}
      <MigrationDialog plan={paid.plan === 'founding' ? 'founding' : 'team25'} defaultAddress={freshdeskAddress} selfServe={false}
        onSend={(input) => request.mutateAsync(input)} onDismiss={() => setAsking(false)} />
    </Suspense>}
  </>;
}
