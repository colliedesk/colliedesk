import { useQuery } from '@tanstack/react-query';
import { Link } from '@tanstack/react-router';
import type { ReactNode } from 'react';
import { articleStats } from '../../api/kb-article-stats';

// ArticleStatsBox shows how much the article did in the last 30 days: the readers who opened it on the help
// center, the sent replies that linked it or used it as an AI source, and the requests opened from it (a help chat
// handed to the team, an email from its Still need help? link), each opening its conversation, and the requests it
// avoided (customers who said it answered them when it was suggested).

const m = {
  heading: 'Last 30 days',
  loading: 'Loading…',
  loadFailed: 'Could not load the views, replies and requests.',
  views: (n: number) => (n === 0 ? 'No views on the help center' : `${n} ${n === 1 ? 'view' : 'views'} on the help center`),
  uses: (n: number) => (n === 0 ? 'Not used in a reply' : `Used in ${n} ${n === 1 ? 'reply' : 'replies'}`),
  replies: 'Replies that used this article',
  more: (shown: number, total: number) => `The newest ${shown} of ${total} replies.`,
  requests: (n: number) => (n === 0 ? 'Led to no requests' : `Led to ${n} ${n === 1 ? 'request' : 'requests'}`),
  requestsList: 'Requests opened from this article',
  moreRequests: (shown: number, total: number) => `The newest ${shown} of ${total} requests.`,
  // Customers who pressed This answered my question when it was suggested while they wrote a request.
  requestsAvoided: (n: number) => (n === 0 ? 'Avoided no requests' : `Avoided ${n} ${n === 1 ? 'request' : 'requests'}`),
  via: { help_chat: 'Help chat', email: 'Email' },
};

type ConversationLink = (id: string, children: ReactNode) => ReactNode;
const openConversation: ConversationLink = (conversationId, children) => <Link to="/conversations/$conversationId" params={{ conversationId }}>{children}</Link>;

interface ArticleStatsProps { articleId: string; headingId: string; conversationLink?: ConversationLink }

export function ArticleStatsBox({ articleId, headingId, conversationLink = openConversation }: ArticleStatsProps) {
  const stats = useQuery({ queryKey: ['kb-article-stats', articleId], queryFn: () => articleStats(articleId) });
  const data = stats.data;
  return (
    <section className="kb-side-box kb-stats-box" aria-labelledby={headingId}>
      <h3 id={headingId}>{m.heading}</h3>
      {stats.isError && <small role="alert" className="error-copy">{m.loadFailed}</small>}
      {stats.isPending && <p className="kb-hint">{m.loading}</p>}
      {data && <>
        <p className="kb-side-status">{m.views(data.views)}</p>
        <p className="kb-side-status">{m.uses(data.uses)}</p>
        {data.replies.length > 0 && <ul className="kb-stats-replies" aria-label={m.replies}>
          {data.replies.map((reply) => <li key={reply.message_id}>{conversationLink(reply.conversation_id, <>{reply.display_ref} {reply.subject}</>)}</li>)}
        </ul>}
        {data.replies_total > data.replies.length && <p className="kb-hint">{m.more(data.replies.length, data.replies_total)}</p>}
        <p className="kb-side-status">{m.requests(data.requests_total)}</p>
        {data.requests.length > 0 && <ul className="kb-stats-replies" aria-label={m.requestsList}>
          {data.requests.map((request) => <li key={request.conversation_id}>{conversationLink(request.conversation_id, <>{request.display_ref} {request.subject}</>)}
            <span className="kb-stats-via">{m.via[request.via]}</span></li>)}
        </ul>}
        {data.requests_total > data.requests.length && <p className="kb-hint">{m.moreRequests(data.requests.length, data.requests_total)}</p>}
        <p className="kb-side-status">{m.requestsAvoided(data.requests_avoided)}</p>
      </>}
    </section>
  );
}
