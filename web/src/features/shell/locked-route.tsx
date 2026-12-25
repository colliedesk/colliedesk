import { useEffect } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '../../api/client';
import type { Billing, Me } from '../../api/schemas';
import { readPendingCheckout } from '../settings/checkout-pending';
import { ExportAllData } from '../settings/export-all-data';
import { readPlanIntent } from '../settings/plan-intent';
import { useCheckout } from '../settings/use-checkout';
import { useCheckoutWait } from '../settings/use-checkout-wait';
import { can } from '../../lib/can';
import { LockedScreen } from './locked-screen';
import { SeatPausedScreen } from './seat-paused-screen';
import { messages } from '../../messages';
import { TrialEmailsSetting } from '../settings/trial-emails-setting';

// While the payment provider confirms a new subscription the plan is still free; poll briefly (as billing does).
const confirmPollMs = 2000;

const unpaid = (plan: string | undefined) => plan === 'trial' || plan === 'none';

// LockedRoute is the whole view of a locked workspace, or of an agent whose seat is paused (paused). It stays out of the
// first bundle: few people ever see it.
export function LockedRoute({ me, paused, leaveTo, onSignOut }: { me: Me; paused: boolean; leaveTo: (url: string) => void; onSignOut: () => void }) {
  return paused && me.plan
    ? <SeatPausedScreen plan={messages.plans[me.plan.plan]} isAdmin={can(me, 'billing:manage')} leaveTo={leaveTo} onSignOut={onSignOut} />
    : <LockedPlan me={me} />;
}

// Only admins read billing and may pay or export.
function LockedPlan({ me }: { me: Me }) {
  const client = useQueryClient();
  const isAdmin = can(me, 'billing:read');
  // The trial emails choice, where the server sends them: an email after the trial links here to stop them.
  const trialEmails = useQuery({ queryKey: ['public-config'], queryFn: api.config }).data?.features?.trial_emails?.enabled === true;
  // The checkout comes back to an address of Billing, which a still locked workspace shows as this screen.
  const returned = new URLSearchParams(window.location.search).get('checkout') === 'success';
  const waits = useCheckoutWait(returned, isAdmin ? me.workspace.id : undefined, client.getQueryData<Billing>(['billing'])?.plan);
  const billing = useQuery({
    queryKey: ['billing'], queryFn: api.billing, enabled: isAdmin,
    refetchInterval: (query) => (waits && unpaid(query.state.data?.plan) ? confirmPollMs : false),
  });
  // The plan arrived: the session is read again, which opens the workspace without a reload.
  const paid = waits && billing.data !== undefined && !unpaid(billing.data.plan);
  useEffect(() => { if (paid) void client.invalidateQueries({ queryKey: ['me'] }); }, [paid, client]);
  const confirming = waits ? { plan: readPendingCheckout(), onCheckAgain: () => { void billing.refetch(); void client.invalidateQueries({ queryKey: ['me'] }); } } : undefined;
  const founding = useQuery({ queryKey: ['founding'], queryFn: api.foundingSlots, enabled: isAdmin, staleTime: 60_000 });
  const placesLeft = founding.data?.open && founding.data.taken !== null ? Math.max(0, founding.data.slots - founding.data.taken) : undefined;
  const { start, retry, starting, failed, openPortal, portalFailed } = useCheckout();
  // The session is gone once the call succeeds; refetching me switches the shell to the signed-out state.
  const signOut = useMutation({ mutationFn: api.logout, onSuccess: () => client.invalidateQueries({ queryKey: ['me'] }) });
  return <LockedScreen isAdmin={isAdmin} confirming={confirming} trialEmails={trialEmails ? <TrialEmailsSetting on={me.trial_emails} instant={false} /> : undefined} billing={billing.data} adminNames={me.plan?.admins} placesLeft={placesLeft} preferredPlan={readPlanIntent()}
    checkoutFailed={failed || portalFailed} starting={starting} signOutFailed={signOut.isError}
    exportAction={<ExportAllData />} onCheckout={start} onRetryCheckout={retry} onManage={() => openPortal()} onSignOut={() => signOut.mutate()} />;
}
