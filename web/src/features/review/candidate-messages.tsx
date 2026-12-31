import { useQuery } from '@tanstack/react-query';
import { api } from '../../api/client';
import { formatDate } from '../../lib/format-date';
import { AttachmentList } from '../inbox/attachment-list';
import { PlainTextBody } from '../inbox/plain-text-body';
import { onlyFileMarks } from './chat-body';
import { reviewMessages as m } from './review-messages';

// How many of a conversation's last messages show on a card.
export const lastMessages = 4;

// CandidateMessages is what a conversation a card may join is about: its last public messages, pictures
// included, and a link to all of it.
export function CandidateMessages({ conversationID, name, timezone }: { conversationID: string; name: string; timezone: string }) {
  const query = useQuery({ queryKey: ['intake-candidate', conversationID], queryFn: () => api.messages(conversationID), staleTime: 20_000 });
  const shown = query.data?.items.filter((message) => message.kind !== 'note' && !message.notice_kind).slice(-lastMessages);
  return <div className="question-candidate-messages" aria-busy={query.isPending}>
    {query.isError && <p role="alert" className="error-copy">{m.candidateFailed} <button type="button" className="question-link" onClick={() => void query.refetch()}>{m.tryAgain}</button></p>}
    {shown && <ol aria-label={m.messagesOf(name)}>{shown.map((message) => <li key={message.id}>
      <p className="question-said-head"><strong>{message.kind === 'outgoing' ? message.author_name ?? m.theTeam : m.customer}</strong> · <time dateTime={message.created_at}>{formatDate(message.created_at, timezone)}</time></p>
      {message.body && !(message.attachments.length > 0 && onlyFileMarks(message.body)) && <PlainTextBody text={message.body} keepBreaks />}
      {message.attachments.length > 0 && <AttachmentList items={message.attachments} />}
    </li>)}</ol>}
    <a href={`/conversations/${conversationID}`} target="_blank" rel="noopener">{m.openInFull(name)}</a>
  </div>;
}
