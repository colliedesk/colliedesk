import { useEffect } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { aiDraftApi, writing } from './ai-draft-api';
import type { AIDraft } from './ai-draft-api';

const longPoll = 20;

// useWaitedDraft follows one draft while it is written: one request waits for it (up to 20 s), which the
// server answers as soon as it ends, and the next starts when it returns. The draft lands in the
// conversation's list too. A failed read stops the loop, or starts it again after retryAfter. The server
// answers a wait when the draft ends, not at each lookup: a screen that lists them waits a shorter time.
export function useWaitedDraft(conversationId: string, id: string | undefined, initial: AIDraft | undefined,
  { retryAfter = false, wait = longPoll }: { retryAfter?: number | false; wait?: number } = {}) {
  const client = useQueryClient();
  const current = useQuery({
    queryKey: ['ai-draft', conversationId, id], enabled: Boolean(id),
    // The signal gives the held request up when nobody waits for it, so they never pile up.
    queryFn: ({ signal }) => aiDraftApi.get(conversationId, id!,
      writing(client.getQueryData<AIDraft>(['ai-draft', conversationId, id]) ?? initial) ? wait : 0, signal),
    // A refused read must not repeat at once.
    initialData: initial,
    refetchInterval: (query) => (query.state.status === 'error' ? retryAfter : writing(query.state.data) ? 1 : false), refetchOnWindowFocus: false,
  });
  // Only what was read since this screen came to the draft goes in the list: a copy kept from an earlier
  // visit can be older (still queued when the list says it runs), and would move the wait to another draft.
  const changed = current.isFetchedAfterMount && !current.isError ? current.data : undefined;
  useEffect(() => {
    if (!changed) return;
    client.setQueryData<{ items: AIDraft[]; next_before: string | null }>(['ai-drafts', conversationId], (list) =>
      list && { ...list, items: list.items.map((item) => (item.id === changed.id ? changed : item)) });
  }, [client, conversationId, changed]);
  return current;
}
