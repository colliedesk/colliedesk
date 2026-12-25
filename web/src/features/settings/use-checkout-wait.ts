import { useEffect, useState } from 'react';
import { checkoutOpenedAfter } from './checkout-pending';

// The provider can confirm a payment after the person has left the page the checkout sent them back to. So the
// return is kept for the workspace, for every tab: until the plan changes, or for an hour, the pages that sell
// a plan say the payment is being confirmed and sell nothing. Only a return from a paid checkout writes it.
const key = (workspace: string) => `colliedesk.checkout-wait.${workspace}`;
const maxWaitMs = 60 * 60_000;

// markedAt is when the return was marked, 0 for never.
function markedAt(workspace: string): number {
  try {
    return Number(window.localStorage.getItem(key(workspace))) || 0;
  } catch {
    // Storage is blocked: only the address says that the person came back.
    return 0;
  }
}

// live: the wait is on. spent: it was waited for its hour, so a reload of the address that still says
// checkout=success does not start another; only a checkout opened since does.
function read(workspace: string) {
  const at = markedAt(workspace);
  const live = at > 0 && Date.now() - at < maxWaitMs;
  return { live, spent: at > 0 && !live && !checkoutOpenedAfter(at) };
}

// useCheckoutWait says whether the plan is waited for: the address says the checkout sent the person back, or it
// did within the last hour. workspace is undefined until known; plan until billing is read.
export function useCheckoutWait(returned: boolean, workspace: string | undefined, plan: string | undefined): boolean {
  // Kept while the page is open: the address drops checkout=success on the first click inside it, and the mark
  // goes as soon as the plan is there, which is still to be said.
  const [cameBack, setCameBack] = useState(returned);
  if (returned && !cameBack) setCameBack(true);
  const [mark, setMark] = useState<ReturnType<typeof read>>();
  if (mark === undefined && workspace) setMark(read(workspace));
  useEffect(() => {
    if (!workspace) return;
    // Another tab came back from the checkout while this one was open.
    const look = () => { if (read(workspace).live) setMark({ live: true, spent: false }); };
    window.addEventListener('storage', look);
    return () => window.removeEventListener('storage', look);
  }, [workspace]);
  const paid = plan !== undefined && plan !== 'trial' && plan !== 'none';
  useEffect(() => {
    if (!workspace) return;
    try {
      if (paid) window.localStorage.removeItem(key(workspace));
      else {
        // A reload of the address does not start the hour again.
        const { live, spent } = read(workspace);
        if (returned && !live && !spent) window.localStorage.setItem(key(workspace), String(Date.now()));
      }
    } catch { /* storage refused: the wait lasts as long as the page */ }
  }, [workspace, paid, returned]);
  return mark?.live === true || (cameBack && mark?.spent !== true);
}
