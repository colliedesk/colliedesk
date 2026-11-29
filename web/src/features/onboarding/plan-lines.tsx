import { useQuery } from '@tanstack/react-query';
import type { ReactNode } from 'react';
import { api } from '../../api/client';
import { can } from '../../lib/can';
import { useBillingShown } from '../billing/billing-shown';
import { ClockIcon, HandIcon } from '../../ui/icons';
import './move-steps.css';

// PlanLine is one neutral line of what the plan gives an import: grey words with a quiet icon, never a chip. A line
// without an icon continues the one above it, its words under the words above.
export function PlanLine({ icon, children }: { icon?: 'clock' | 'hand'; children: ReactNode }) {
  return <p className={icon ? 'plan-line' : 'plan-line plan-line-more'}>{icon === 'clock' ? <ClockIcon /> : icon === 'hand' ? <HandIcon /> : null}<span>{children}</span></p>;
}

// useTrialExtends: a trial that no import has extended yet; the first finished import makes it 30 days.
export function useTrialExtends(): boolean {
  const me = useQuery({ queryKey: ['me'], queryFn: api.me });
  return me.data?.plan?.plan === 'trial' && !me.data.plan.trial_extended;
}

// useBilling reads what billing says for an admin who sees Plan and billing (billing:read): the plan, and for a team
// that has not paid whether Founding still has places. The same queries as Plan and billing, so they share its cache.
// Anyone else, a server without billing, a read still on its way or a refused one gets nothing, so no line shows.
export function useBilling() {
  const me = useQuery({ queryKey: ['me'], queryFn: api.me });
  const config = useQuery({ queryKey: ['public-config'], queryFn: api.config });
  const shown = useBillingShown(can(me.data, 'billing:read'));
  const enabled = config.data?.billing.enabled === true;
  const billing = useQuery({ queryKey: ['billing'], queryFn: api.billing, enabled: shown });
  const unpaid = billing.data?.plan === 'trial' || billing.data?.plan === 'none';
  const founding = useQuery({ queryKey: ['founding'], queryFn: api.foundingSlots, enabled: shown && enabled && unpaid, staleTime: 60_000 });
  const foundingOpen = Boolean(founding.data?.open && founding.data.taken !== null && founding.data.slots - founding.data.taken > 0);
  return { billing: shown ? billing.data : undefined, foundingOnSale: shown && enabled && unpaid && foundingOpen };
}
