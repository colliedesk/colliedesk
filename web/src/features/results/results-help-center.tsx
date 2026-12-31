import { Fragment, useState } from 'react';
import type { ReactNode } from 'react';
import { useQuery } from '@tanstack/react-query';
import { articleStats } from '../../api/kb-article-stats';
import type { HelpCenterWindow } from '../../api/results';
import { HelpTip } from '../../ui/help-tip';
import { helpCenterMessages as m } from './results-help-center-messages';

// The help center next to the inbox: article views, the conversations customers opened, and the
// self-service score per week. Each number opens what it counts: the views their days, the requests
// the inbox, an article's uses the replies that used it, the requests it led to their conversations.

export interface HelpCenterLinks {
  // search, when set, keeps the inbox on one help center (help_center:hardware).
  requests: (range: { from: string; to: string }, children: ReactNode, search?: string) => ReactNode;
  article: (id: string, children: ReactNode) => ReactNode;
  conversation: (id: string, children: ReactNode) => ReactNode;
}

type Article = HelpCenterWindow['articles'][number];
type Range = { from: string; to: string };

// Days are calendar days in the workspace's timezone (YYYY-MM-DD): written as they are, never shifted.
export const formatDay = (value: string, weekday = false) => new Intl.DateTimeFormat('en', { month: 'short', day: 'numeric', timeZone: 'UTC', ...(weekday ? { weekday: 'short' } : {}) })
  .format(new Date(`${value}T00:00:00Z`));
const dayRange = (first: string, last: string) => `${formatDay(first)} – ${formatDay(last)}`;
const nextDay = (value: string) => new Date(Date.parse(`${value}T00:00:00Z`) + 86_400_000).toISOString().slice(0, 10);
const score = (value: number | null) => (value === null ? m.noRequests : value.toFixed(1));

type List = 'uses' | 'requests';

// ArticleList opens what one count of an article counts: the replies that used it or the conversations opened from it.
// Both read the article's stats for the window, one call for the two.
function ArticleList({ article, list, range, links }: { article: Article; list: List; range: Range; links: HelpCenterLinks }) {
  const stats = useQuery({ queryKey: ['kb-article-stats', article.id, range.from, range.to], queryFn: () => articleStats(article.id, range) });
  const uses = list === 'uses';
  if (stats.isError) return <p role="alert" className="error-copy">{uses ? m.repliesFailed : m.requestsFailed}</p>;
  if (!stats.data) return <p className="results-muted" role="status">{uses ? m.loadingReplies : m.loadingRequests}</p>;
  const items = uses
    ? stats.data.replies.map((reply) => ({ key: reply.message_id, id: reply.conversation_id, name: <>{reply.display_ref} {reply.subject}</>, detail: formatDay(reply.at.slice(0, 10)) }))
    : stats.data.requests.map((request) => ({ key: request.conversation_id, id: request.conversation_id, name: <>{request.display_ref} {request.subject}</>,
      detail: `${m.via[request.via]} · ${formatDay(request.at.slice(0, 10))}` }));
  const total = uses ? stats.data.replies_total : stats.data.requests_total;
  return <>
    <ul className="results-helpcenter-replies" aria-label={uses ? m.repliesOf(article.title) : m.requestsOf(article.title)}>
      {items.map((item) => <li key={item.key}>{links.conversation(item.id, item.name)}<span className="results-muted">{item.detail}</span></li>)}
    </ul>
    {total > items.length && <p className="results-muted">{uses ? m.moreReplies(items.length, total) : m.moreRequests(items.length, total)}</p>}
  </>;
}

// choice, where the workspace has two help centers, picks the one the section reads. suggestionsOff, when no help
// center and no web form suggests articles, is where to turn them on: the avoided tile says so instead of a bare 0.
export function ResultsHelpCenter({ help, links, choice, suggestionsOff }: { help: HelpCenterWindow; links: HelpCenterLinks; choice?: ReactNode; suggestionsOff?: string }) {
  const [daysOpen, setDaysOpen] = useState(false);
  // One list open at a time for the whole table: the replies or the requests of one article.
  const [open, setOpen] = useState<{ id: string; list: List }>();
  const first = help.days[0]?.day;
  const last = help.days[help.days.length - 1]?.day;
  const range: Range | undefined = first && last ? { from: first, to: nextDay(last) } : undefined;
  const busiest = Math.max(1, ...help.weeks.map((week) => week.requests));
  return <section className="results-card results-helpcenter" aria-labelledby="results-helpcenter">
    <header>
      <div className="heading-with-tip"><h2 id="results-helpcenter">{m.heading}</h2><HelpTip label={m.heading} text={m.how} /></div>
      {first && last && <p className="results-muted">{dayRange(first, last)}</p>}
      {choice}
    </header>
    <div className="results-helpcenter-grid">
      <div><p className="results-cell-title">{m.views}</p>
        <button type="button" className="results-number results-number-button" aria-expanded={daysOpen} onClick={() => setDaysOpen(!daysOpen)}>{help.views}</button></div>
      <div><p className="results-cell-title">{m.requests}</p>
        {links.requests({ from: help.from, to: help.to }, <span className="results-number">{help.requests}</span>)}
        <p className="results-muted">{m.requestsDetail}</p></div>
      <div><p className="results-cell-title">{m.avoided}</p><p className="results-number">{help.requests_avoided}</p>
        <p className="results-muted">{suggestionsOff ? <>{m.suggestionsOff} <a href={suggestionsOff}>{m.turnOn}</a></> : m.avoidedDetail}</p></div>
      <div><p className="results-cell-title">{m.score}</p><p className="results-number">{score(help.score)}</p>
        {help.score !== null && <p className="results-muted">{m.scoreDetail(help.views, help.requests)}</p>}</div>
    </div>
    {daysOpen && <table className="results-helpcenter-table" aria-label={m.viewsPerDay}>
      <thead><tr><th scope="col">{m.day}</th><th scope="col">{m.views}</th></tr></thead>
      <tbody>{help.days.map((day) => <tr key={day.day}><td>{formatDay(day.day, true)}</td><td>{day.views}</td></tr>)}</tbody>
    </table>}
    {help.weeks.length > 0 && <table className="results-helpcenter-table" aria-label={m.perWeek}>
      <thead><tr><th scope="col">{m.week}</th><th scope="col">{m.views}</th><th scope="col">{m.requests}</th><th scope="col">{m.avoided}</th><th scope="col">{m.score}</th></tr></thead>
      <tbody>{help.weeks.map((week) => <tr key={week.first_day}><td className="results-week">{dayRange(week.first_day, week.last_day)}</td><td>{week.views}</td>
        <td>{week.requests > 0 && <span className="results-week-track" aria-hidden="true"><span className="results-week-bar" style={{ width: `${(week.requests / busiest) * 100}%` }} /></span>}<span className="results-week-count">{week.requests}</span></td>
        <td>{week.requests_avoided}</td><td>{score(week.score)}</td></tr>)}</tbody>
    </table>}
    {help.articles.length === 0 ? <p className="results-muted">{m.noArticles}</p> : <table className="results-helpcenter-table results-helpcenter-articles" aria-label={m.articles}>
      <thead><tr><th scope="col">{m.article}</th><th scope="col">{m.views}</th><th scope="col">{m.helpful}</th><th scope="col">{m.usedInReplies}</th><th scope="col">{m.ledToRequests}</th><th scope="col">{m.avoided}</th></tr></thead>
      <tbody>{help.articles.map((article) => {
        const count = (list: List, n: number, label: string) => (n > 0 && range
          ? <button type="button" className="link-button" aria-label={label} aria-expanded={open?.id === article.id && open.list === list}
            onClick={() => setOpen(open?.id === article.id && open.list === list ? undefined : { id: article.id, list })}>{n}</button>
          : n);
        return <Fragment key={article.id}>
          <tr><td>{links.article(article.id, article.title)}</td><td><span className="results-narrow">{m.views}</span>{article.views}</td>
            <td><span className="results-narrow">{m.helpful}</span>{article.helpful_percent === null ? m.noVotes : m.helpfulOf(article.helpful_percent, article.helpful, article.votes)}</td>
            <td><span className="results-narrow">{m.usedInReplies}</span>{count('uses', article.uses, m.usesCount(article.uses, article.title))}</td>
            <td><span className="results-narrow">{m.ledToRequests}</span>{count('requests', article.requests_opened, m.requestsCount(article.requests_opened, article.title))}</td>
            <td><span className="results-narrow">{m.avoided}</span>{article.requests_avoided}</td></tr>
          {open?.id === article.id && range && <tr data-detail=""><td colSpan={6}><ArticleList article={article} list={open.list} range={range} links={links} /></td></tr>}
        </Fragment>;
      })}</tbody>
    </table>}
    {help.articles_total > help.articles.length && <p className="results-muted">{m.more(help.articles.length, help.articles_total)}</p>}
  </section>;
}
