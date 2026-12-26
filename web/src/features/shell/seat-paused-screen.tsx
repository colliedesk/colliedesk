import { useMutation } from '@tanstack/react-query';
import { useEffect, useRef } from 'react';
import { api } from '../../api/client';
import { messages } from '../../messages';
import './locked.css';

// Only this screen says these, so they stay out of the first bundle.
const text = {
  seatPausedTitle: 'Your access is paused',
  seatPausedExplain: (plan: string) => `This workspace's ${plan} plan has more agents than it allows, so the most recently added agents are paused. Nothing was deleted. A workspace admin can deactivate agents or upgrade the plan to let you back in.`,
};

// SeatPausedScreen replaces the view of an agent paused because the workspace moved to a plan with
// fewer agents than it has. A paused admin may be the one who holds the billing account, so an admin
// can still open the billing portal to change the plan.
export function SeatPausedScreen({ plan, isAdmin, leaveTo, onSignOut }: { plan: string; isAdmin: boolean; leaveTo: (url: string) => void; onSignOut: () => void }) {
  // The billing portal is another site. The app passes leaveTo in, so lib/leave-to stays in the first bundle and the
  // sign-in and email setup chunks that use it do not split it into a chunk of its own.
  const portal = useMutation({ mutationFn: () => api.openBillingPortal(), onSuccess: (link) => leaveTo(link.url) });
  // A 402 can swap the inbox for this page; focus would stay on a removed node, so the heading takes it.
  const title = useRef<HTMLHeadingElement>(null);
  useEffect(() => title.current?.focus(), []);
  return (
    <main className="settings-page panel locked-screen">
      <header>
        <h1 ref={title} tabIndex={-1}>{text.seatPausedTitle}</h1>
        <p>{text.seatPausedExplain(plan)}</p>
      </header>
      {portal.isError && <p role="alert" className="error-copy">{messages.billingActionFailed}</p>}
      {isAdmin && <div className="button-row"><button type="button" className="primary-action" onClick={() => portal.mutate()}>{messages.manageBilling}</button></div>}
      <section className="settings-card" aria-labelledby="paused-leave-heading">
        <div className="section-heading"><h2 id="paused-leave-heading">{messages.signOut}</h2></div>
        <div className="settings-body"><div className="button-row"><button type="button" onClick={onSignOut}>{messages.signOut}</button></div></div>
      </section>
    </main>
  );
}
