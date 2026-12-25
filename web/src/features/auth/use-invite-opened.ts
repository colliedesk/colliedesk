import { useEffect } from 'react';
import { requestNoContent } from '../../api/client';
import { isRealAction, realActions } from './real-action';

// It is public and keyed by the link's token. The call is here, not in api/invites.ts: the sign-in page loads this file and
// needs none of the invite list's schemas.
const reportOpened = (token: string) => requestNoContent('/api/v1/auth/invite-opened', { method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ token }) });

// useInviteOpened tells the team that a person opened their invite (Members shows "Opened"): once, at the first thing they
// do on the page. A report that fails changes nothing for them.
export function useInviteOpened(token: string, pending: boolean) {
  useEffect(() => {
    if (!pending) return undefined;
    const stop = () => { for (const name of realActions) window.removeEventListener(name, seen, true); };
    function seen(event: Event) {
      if (!isRealAction(event)) return;
      stop();
      void reportOpened(token).catch(() => undefined);
    }
    for (const name of realActions) window.addEventListener(name, seen, { capture: true, passive: true });
    return stop;
  }, [token, pending]);
}
