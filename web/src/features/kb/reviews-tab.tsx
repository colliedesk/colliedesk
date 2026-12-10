import { queryOptions, useQuery } from '@tanstack/react-query';
import { useEffect, useState } from 'react';
import type { QueryClient } from '@tanstack/react-query';
import { kbApi } from './kb-api';
import { openForMeKey, reviewApi } from './review-api';
import { reviewMessages as r } from './review-messages';

// The three questions the Reviews tab asks, one definition each: the tab asks them as it draws, a route loader
// asks them ahead (prefetchReviewsTab), and both land in the same cache.
const waitingQuery = queryOptions({ queryKey: openForMeKey, queryFn: () => reviewApi.reviews({ state: 'open', reviewer: 'me' }), retry: false, staleTime: 30_000 });
const centerQuery = queryOptions({ queryKey: ['help-center'], queryFn: kbApi.helpCenter, retry: false, staleTime: 60_000 });
const collectionsQuery = queryOptions({ queryKey: ['kb-collections'], queryFn: kbApi.collections, retry: false, staleTime: 60_000 });

// An answer the tab waits for: decided once it came back, failed, or was never asked (the role may not read it).
interface Answer<T> { decided: boolean; data?: T }
export type ReviewsTabState = 'pending' | 'shown' | 'hidden';

// reviewsTabState decides the Reviews tab once, so it shows at its last place and no tab after it moves: shown needs
// the count its badge carries and the collections (the Articles tab's count comes with them and widens it), hidden
// needs every answer. A workspace where nothing requires approval and nothing waits does not show it; on the Reviews
// page itself it shows at once.
export function reviewsTabState(current: boolean, waiting: Answer<{ reviews: readonly unknown[] }>, center: Answer<{ require_approval: boolean }>,
  collections: Answer<{ items: readonly { require_approval: string }[] }>): ReviewsTabState {
  if (current) return 'shown';
  if (!waiting.decided || !collections.decided) return 'pending';
  const approval = center.data?.require_approval === true || (collections.data?.items ?? []).some((item) => item.require_approval === 'on');
  if ((waiting.data?.reviews.length ?? 0) > 0 || approval) return 'shown';
  return center.decided ? 'hidden' : 'pending';
}

// useReviewsTab asks what the Reviews tab needs, for a role that reads the knowledge base (reads, a role without it never asks).
export function useReviewsTab(current: boolean, holds: (permission: string) => boolean) {
  const reads = holds('kb_articles:read');
  const readsCenter = reads && holds('help_center:read');
  const waiting = useQuery({ ...waitingQuery, enabled: reads });
  const center = useQuery({ ...centerQuery, enabled: readsCenter });
  const collections = useQuery({ ...collectionsQuery, enabled: reads });
  // An answer still out after pendingLimitMs counts as answered with what is known: a hung request may move the row
  // once, it never keeps the tabs after Reviews hidden.
  const [late, setLate] = useState(false);
  // A disabled query stays pending: not asked counts as answered.
  const answer = <T,>(query: { isSuccess: boolean; isError: boolean; data?: T }, asked: boolean): Answer<T> => ({ decided: late || !asked || query.isSuccess || query.isError, data: query.data });
  const state = reads ? reviewsTabState(current, answer(waiting, true), answer(center, readsCenter), answer(collections, true)) : 'hidden';
  const waits = state === 'pending';
  useEffect(() => {
    if (!waits) return undefined;
    const timer = setTimeout(() => setLate(true), pendingLimitMs);
    return () => clearTimeout(timer);
  }, [waits]);
  return { state, count: waiting.data?.reviews.length ?? 0 };
}

// The tab row waits this long at most for the Reviews tab to be decided (useReviewsTab).
export const pendingLimitMs = 3_000;

// A route loader waits this long at most for the answers: a slow or hung request never holds up the page, which then
// draws with the Reviews tab undecided (its place kept, nothing moves), as on the first load.
export const prefetchWaitMs = 150;

// prefetchReviewsTab asks the same questions before a knowledge base page draws (its route loader), so moving inside
// the app finds them answered and the tab row draws once. It reads the session's permissions where the app keeps
// them (['me']), settles once answered or after prefetchWaitMs, and never rejects: a failed answer decides as well.
export async function prefetchReviewsTab(client: QueryClient): Promise<void> {
  const held = client.getQueryData<{ permissions?: readonly string[] }>(['me'])?.permissions;
  const holds = (permission: string) => held === undefined || held.includes(permission);
  if (!holds('kb_articles:read')) return;
  const asked = Promise.all([client.prefetchQuery(waitingQuery), holds('help_center:read') && client.prefetchQuery(centerQuery), client.prefetchQuery(collectionsQuery)]);
  await Promise.race([asked, new Promise((done) => { setTimeout(done, prefetchWaitMs); })]);
}

// ReviewsTab opens the Reviews page, with how many texts wait for me. Until it is decided it holds its place unseen
// (no badge) and out of reach; kb.css hides a [data-pending] tab.
export function ReviewsTab({ current, count, pending }: { current: boolean; count: number; pending: boolean }) {
  return <a href="/knowledge/reviews" aria-current={current ? 'page' : undefined} data-pending={pending || undefined} inert={pending || undefined}>{r.reviewsTab}
    {!pending && count > 0 && <span className="kb-review-badge"><span aria-hidden="true">{count.toLocaleString('en')}</span><span className="sr-only">, {r.waitingCount(count)}</span></span>}</a>;
}
