import { useState } from 'react';
import type { ReactNode } from 'react';
import { useQuery } from '@tanstack/react-query';
import { api } from '../../../api/client';
import { importsApi } from '../../../api/imports';
import { dayGroup, formatListTime } from '../../../lib/format-date';
import { trialDaysLeft } from '../../../lib/trial-days';
import { useNow } from '../../../lib/use-now';
import { ClockIcon } from '../../../ui/icons';
import { SkeletonLine } from '../../../ui/skeleton';
import { billingMessages } from '../../settings/billing-messages';
import { freshdeskAgentCount } from '../../settings/freshdesk-agents';
import { fitLine, isGreyed } from '../../settings/plan-fit-line';
import { readPlanIntent } from '../../settings/plan-intent';
import { agentsOf, planCardsFor, priceFor } from '../../settings/plan-options';
import type { PlanCard, PlanId } from '../../settings/plan-options';
import { recommendPlan } from '../../settings/plan-recommendation';
import { historyMessages as m } from './history-messages';
import { KeepWorkspaceDialog } from './keep-workspace-dialog';

// The most agents a plan holds; a larger team writes to us.
const largestPlan = agentsOf('team25');

export interface TrialPlan { plan: string; trial_ends_at: string; admins?: string[] }

// HistoryPlan is the decision beside the conclusion: the plan that fits this team, and Keep this workspace.
export function HistoryPlan({ plan, canBill, timezone }: { plan: TrialPlan; canBill: boolean; timezone: string }) {
  const billing = useQuery({ queryKey: ['billing'], queryFn: api.billing, enabled: canBill });
  const imports = useQuery({ queryKey: ['imports'], queryFn: importsApi.list, enabled: canBill });
  const founding = useQuery({ queryKey: ['founding'], queryFn: api.foundingSlots, enabled: canBill, staleTime: 60_000 });
  const now = useNow(timezone);
  const [open, setOpen] = useState(false);
  if (canBill && (billing.isPending || imports.isLoading)) {
    return <section className="results-card history-card history-plan" aria-busy="true">
      <p className="sr-only" role="status">{m.plan.loading}</p>
      <div aria-hidden="true"><SkeletonLine width="70%" /><SkeletonLine width="40%" /><SkeletonLine width="90%" /></div>
    </section>;
  }
  const trial = plan.plan === 'trial' && <p className="history-trial"><ClockIcon /><span>{dayGroup(plan.trial_ends_at, timezone, now) === 'today'
    ? m.plan.endsToday(formatListTime(plan.trial_ends_at, timezone, now)) : m.plan.daysLeft(trialDaysLeft(plan.trial_ends_at, now))}</span></p>;
  const frame = (title: string, body: ReactNode, action?: ReactNode) => <section className="results-card history-card history-plan" aria-labelledby="history-plan">
    {trial}
    <div className="history-offer"><h2 id="history-plan">{title}</h2>{body}</div>
    {action}
  </section>;
  const seeAll = <a href="/settings/billing" className="button">{m.plan.seeAll}</a>;
  if (!canBill) return frame(m.plan.keep, <p>{billingMessages.billingAdminsOnly(plan.admins ?? [])}</p>);
  if (!billing.data) return frame(m.plan.failed, <p>{m.loadFailedBody}</p>, <button type="button" onClick={() => void billing.refetch()}>{m.tryAgain}</button>);

  const { checkout_plans: sellable, checkout_refusals: refusals, usage } = billing.data;
  const seats = usage.agents + usage.pending_invites;
  const cards = planCardsFor(sellable, refusals, undefined, seats);
  if (cards.length === 0) return frame(m.plan.keep, null, seeAll);
  const recommendation = recommendPlan({ offer: cards.map((card): PlanId => card.id), intent: readPlanIntent(),
    freshdeskAgents: imports.data ? freshdeskAgentCount(imports.data.items) : undefined, seats });
  const { size } = recommendation;
  if (size.count > largestPlan) {
    return frame(m.plan.large, <p>{size.source === 'freshdesk' ? billingMessages.fitFreshdesk(size.count) : billingMessages.fitSeats(size.count)}
      {m.plan.emailUs}<a href={`mailto:${billingMessages.supportEmail}`} className="history-link">{billingMessages.supportEmail}</a>{m.plan.largeTail}</p>);
  }
  const card = cards.find((entry) => entry.id === recommendation.plan) ?? cards[0];
  const price = priceFor(card, 'monthly');
  const fit = fitLine(card, recommendation, price.refusal);
  if (isGreyed(card, recommendation, price.refusal)) return frame(card.name, <p>{fit}</p>, seeAll);

  const places = founding.data?.open && founding.data.taken !== null ? Math.max(0, founding.data.slots - founding.data.taken) : undefined;
  const note = (entry: PlanCard['prices'][number]) => [entry.note, card.id === 'founding' && places !== undefined ? billingMessages.placesLeft(places) : undefined].filter(Boolean).join(' · ');
  const yearly = card.prices.find((entry) => entry.interval === 'yearly' && entry.plan !== price.plan);
  return <>
    {frame(card.name, <>
      <p className="history-price"><strong>{price.amount}</strong> {price.per}</p>
      <p>{yearly ? m.plan.orYearly(yearly.amount) : note(price)}</p>
      {fit && <p className="history-fit" id="history-fit">{fit}</p>}
    </>, <button type="button" className="primary-action" aria-haspopup="dialog" aria-describedby={fit ? 'history-fit' : undefined} onClick={() => setOpen(true)}>{m.plan.keep}</button>)}
    {open && <KeepWorkspaceDialog card={card} fit={fit} note={note} storageBytes={usage.storage_bytes} onClose={() => setOpen(false)} />}
  </>;
}
