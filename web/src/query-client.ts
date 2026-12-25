import { MutationCache, QueryCache, QueryClient } from '@tanstack/react-query';
import { NotFoundError, SeatPausedError, UnauthorizedError, WorkspaceLockedError } from './api/client';
import type { Me } from './api/schemas';

// createQueryClient builds the app's query cache. A 401 on any request means the session is gone
// (revoked, expired): the me query is refetched so the app shell switches to the signed-out state,
// even while an older successful me response is still cached. A 402 workspace_locked on any request
// means the trial or subscription ended: the cached me is marked locked so the app shows the locked
// screen at once; a 402 seat_paused marks it paused the same way. None of them is retried.
// retryQuery is the app's retry of a failed read; a page that takes more errors as answers wraps it
// (features/backtest/backtest-data.ts retryAnswered), so it never retries more than the app does.
export const retryQuery = (failures: number, error: Error) => !(error instanceof UnauthorizedError) && !(error instanceof WorkspaceLockedError) && failures < 1;

export function createQueryClient(): QueryClient {
  const client: QueryClient = new QueryClient({
    queryCache: new QueryCache({ onError: (error, query) => { signedOut(error, query.queryKey[0]); locked(error); paused(error); } }),
    mutationCache: new MutationCache({ onError: (error) => { signedOut(error); locked(error); paused(error); } }),
    defaultOptions: { queries: {
      staleTime: 15_000, retry: retryQuery,
    } },
  });
  // The one conversation or customer an address names takes a 404 as its answer (deleted, a wrong link, another
  // workspace's): the page says "not found" at once instead of after a second try.
  const retryLinked = (failures: number, error: Error) => !(error instanceof NotFoundError) && retryQuery(failures, error);
  client.setQueryDefaults(['conversations', 'one'], { retry: retryLinked });
  client.setQueryDefaults(['contact'], { retry: retryLinked });
  function signedOut(error: Error, key?: unknown) {
    if (!(error instanceof UnauthorizedError)) return;
    if (key !== 'me') { void client.invalidateQueries({ queryKey: ['me'] }); return; }
    // Signed out (sign out, revoked, expired): nothing of that workspace may show to whoever signs
    // in next in this tab. Only the instance's public configuration survives.
    client.removeQueries({ predicate: (query) => query.queryKey[0] !== 'me' && query.queryKey[0] !== 'public-config' });
  }
  function locked(error: Error) {
    if (!(error instanceof WorkspaceLockedError)) return;
    client.setQueryData<Me>(['me'], (me) => {
      // Without a plan object (billing off) nothing can lock; there is no trial end to show either.
      if (!me?.plan || me.plan.locked) return me;
      return { ...me, plan: { ...me.plan, plan: 'none', locked: true } };
    });
  }
  function paused(error: Error) {
    if (!(error instanceof SeatPausedError)) return;
    client.setQueryData<Me>(['me'], (me) => (!me?.plan || me.plan.seat_paused ? me : { ...me, plan: { ...me.plan, seat_paused: true } }));
  }
  return client;
}
