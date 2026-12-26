import { useCallback, useContext, useSyncExternalStore } from 'react';
import { QueryClientContext } from '@tanstack/react-query';
import type { Conversation } from '../../api/schemas';

// useHeldConversation is the open conversation as the inbox last read it, and draws again when that changes. It
// looks at the cache and never becomes a reader of it: a second useQuery with skipToken puts its missing reader on
// the shared query, and the next refresh fails with "Missing queryFn". Without the app's query client it is undefined.
export function useHeldConversation(id: string): Conversation | undefined {
  const cache = useContext(QueryClientContext)?.getQueryCache();
  const subscribe = useCallback((changed: () => void) => cache?.subscribe(changed) ?? (() => undefined), [cache]);
  return useSyncExternalStore(subscribe, () => cache?.find<Conversation>({ queryKey: ['conversations', 'one', id] })?.state.data);
}
