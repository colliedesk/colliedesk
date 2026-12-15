import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Link } from '@tanstack/react-router';
import { useEffect, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import { useCreateMutation } from '../../api/use-create';
import { formatDay } from '../../lib/format-date';
import { useHolds } from '../../lib/permissions-context';
import { conflictsApi, type KBArticleConflicts } from './conflicts-api';
import { conflictsMessages as m } from './conflicts-messages';

// ArticleConflictsBox shows the sent replies the small model found to contradict the article: what each
// said, who sent it, the model's reason and, for a member who may read it, its conversation. An editor
// clears the flag once the article is fixed or the replies were wrong. The box tells the editor how many stay open
// each time the server says so (a clear, or the replies read again after someone cleared them elsewhere); at none the
// editor takes it away.

type ConversationLink = (id: string, children: ReactNode) => ReactNode;
const openConversation: ConversationLink = (conversationId, children) => <Link to="/conversations/$conversationId" params={{ conversationId }}>{children}</Link>;

interface ArticleConflictsProps {
  articleId: string; timezone: string; headingId: string; conversationLink?: ConversationLink;
  // onOpenChange gets the open flags the server answered; cleared says a member pressed Clear on this page.
  onOpenChange: (open: number, cleared: boolean) => void;
}

export function ArticleConflictsBox({ articleId, timezone, headingId, conversationLink = openConversation, onOpenChange }: ArticleConflictsProps) {
  const holds = useHolds();
  const client = useQueryClient();
  const queryKey = ['kb-article-conflicts', articleId];
  // Read on every opening, cached or not: the box waits for an answer read since it opened (below), so a fresh cached
  // copy, which React Query would not read again, would leave it loading.
  const conflicts = useQuery({ queryKey, queryFn: () => conflictsApi.conflicts(articleId), refetchOnMount: 'always' });
  // pressed: the next answer is this member's clear, so the editor says so and moves the focus.
  const pressed = useRef(false);
  // One key per press: a double press or a retry after a failure clears once.
  const clear = useCreateMutation<KBArticleConflicts>({
    create: (_none, key) => conflictsApi.clear(articleId, key),
    onSuccess: (answer) => {
      // An answer with the count already shown changes nothing, so it must not mark a later refetch as this press.
      pressed.current = answer.open !== client.getQueryData<KBArticleConflicts>(queryKey)?.open;
      client.setQueryData(queryKey, answer);
    },
  });
  // Only replies read since the box opened count: replies cached from an earlier clear would hide a new flag, also when
  // the read fails (React Query keeps the cached copy then). A failed refetch after a good read keeps that read.
  const [openedAt] = useState(() => client.getQueryState(queryKey)?.dataUpdatedAt ?? 0);
  const data = conflicts.dataUpdatedAt > openedAt ? conflicts.data : undefined;
  const answered = data?.open;
  useEffect(() => {
    if (answered === undefined) return;
    const cleared = pressed.current;
    pressed.current = false;
    onOpenChange(answered, cleared);
  }, [answered, onOpenChange]);
  const open = data !== undefined && data.open > 0;
  return (
    <section className="kb-side-box kb-conflicts-box" data-open="true" aria-labelledby={headingId}>
      <h3 id={headingId}>{m.open}</h3>
      {conflicts.isError && <small role="alert" className="error-copy">{m.loadFailed}</small>}
      {!data && !conflicts.isError && <p className="kb-hint">{m.loading}</p>}
      {data && <>
        {open && <><p className="kb-side-status">{m.count(data.open)}</p><p className="kb-hint">{m.next}</p></>}
        {data.conflicts.length > 0 && <ul className="kb-conflict-list" aria-label={m.replies}>
          {data.conflicts.map((row) => (
            <li key={row.id} data-cleared={row.cleared_at ? 'true' : undefined}>
              <q className="kb-conflict-reply">{row.reply.excerpt}</q>
              <span className="kb-hint">{m.sentBy(row.reply.author?.name, formatDay(row.reply.sent_at, timezone))}</span>
              <span className="kb-conflict-reason">{row.reason}</span>
              {row.reply.conversation && conversationLink(row.reply.conversation.id,
                <>{row.reply.conversation.display_ref} {row.reply.conversation.subject}</>)}
            </li>
          ))}
        </ul>}
        {open && holds('kb_articles:update') && <button type="button" disabled={clear.isPending} onClick={() => clear.mutate()}>{m.clear}</button>}
        {clear.isError && <small role="alert" className="error-copy">{m.clearFailed}</small>}
      </>}
    </section>
  );
}
