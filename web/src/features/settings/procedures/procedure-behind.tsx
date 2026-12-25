import { useInfiniteQuery } from '@tanstack/react-query';
import { aiProcedureApi } from '../../../api/ai-procedures';
import type { AIProcedure, AIProcedureOutcome } from '../../../api/ai-procedures';
import { formatDay } from '../../../lib/format-date';
import { Sheet } from '../../../ui/sheet';
import { SkeletonLine } from '../../../ui/skeleton';
import { procedureMessages as m } from './procedure-messages';

export interface Behind { procedure: AIProcedure; what: AIProcedureOutcome; count: number }

const words: Record<AIProcedureOutcome, (n: number) => [string, string]> = {
  all: (n) => [m.drafts(n), m.behindDrafts],
  sent: () => [m.sent, m.behindSent],
  corrected: () => [m.corrected, m.behindCorrected],
  handed_off: () => [m.handed, m.behindHanded],
  resolved: () => [m.resolved, m.behindResolved],
};

// The conversations behind one number of a procedure.
export function ProcedureBehind({ behind, timezone, onClose }: { behind: Behind; timezone: string; onClose: () => void }) {
  const { procedure, what, count } = behind;
  const [noun, definition] = words[what](count);
  const pages = useInfiniteQuery({
    queryKey: ['ai-procedure-drafts', procedure.id, what],
    queryFn: ({ pageParam }) => aiProcedureApi.drafts(procedure.id, what, pageParam),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => last.next_before ?? undefined,
  });
  const items = pages.data?.pages.flatMap((page) => page.items);
  return (
    <Sheet title={m.behindTitle(procedure.name, count, noun)} onClose={onClose} closeLabel={m.close}
      footer={<><span /><button type="button" onClick={onClose}>{m.done}</button></>}>
      <p className="muted-copy">{definition}</p>
      {pages.isError ? <p role="alert" className="error-copy">{m.actionFailed}</p>
        : !items ? <SkeletonLine width="60%" />
          : items.length === 0 ? <p className="empty-copy">{m.behindEmpty}</p>
            : <ul className="pr-behind">{items.map((item) => <li key={item.draft_id}>
              <a href={`/conversations/${item.conversation_id}`}>{item.subject}</a>
              <small>{[item.number === null ? '' : `#${item.number}`, m.behindVersion(item.version), formatDay(item.ready_at, timezone)].filter(Boolean).join(' · ')}</small>
            </li>)}</ul>}
      {pages.hasNextPage && <button type="button" onClick={() => void pages.fetchNextPage()}>{m.showOlder}</button>}
    </Sheet>
  );
}
