import { useEffect, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '../../../api/client';
import type { Billing } from '../../../api/schemas';
import { useCheckoutWait } from '../../settings/use-checkout-wait';

// While the payment provider confirms a new subscription the plan is still free; poll briefly (as billing does).
const confirmPollMs = 2000;

const unpaid = (plan: string | undefined) => plan === 'trial' || plan === 'none';

// useCheckoutReturn is the results page the checkout sends the browser back to: confirming until the plan is there,
// then the session and the history are read again, since a paid plan changes both. workspace is left out for a
// member who cannot bill.
export function useCheckoutReturn(returned: boolean, workspace: string | undefined) {
  const client = useQueryClient();
  // Read from the cache: the wait decides whether billing is asked, and the answer ends the wait.
  const known = client.getQueryData<Billing>(['billing'])?.plan;
  const [dismissed, setDismissed] = useState(false);
  const waits = useCheckoutWait(returned, workspace, known) && !dismissed && workspace !== undefined;
  const billing = useQuery({
    queryKey: ['billing'], queryFn: api.billing, enabled: waits,
    refetchInterval: (query) => (waits && unpaid(query.state.data?.plan) ? confirmPollMs : false),
  });
  const confirming = waits && unpaid(billing.data?.plan);
  const paid = waits && billing.data !== undefined && !unpaid(billing.data.plan);
  useEffect(() => {
    if (!paid) return;
    void client.invalidateQueries({ queryKey: ['me'] });
    void client.invalidateQueries({ queryKey: ['results-history'] });
  }, [paid, client]);
  const { refetch } = billing;
  // checking: whether the payment is still to be confirmed is not known yet.
  return { checking: waits && billing.isPending, confirming, paid, checkAgain: () => void refetch(), dismiss: () => setDismissed(true) };
}
