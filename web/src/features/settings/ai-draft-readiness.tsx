import { useId, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { formatMonthDay } from '../../lib/format-date';
import { HelpTip } from '../../ui/help-tip';
import { SkeletonLine } from '../../ui/skeleton';
import { autoAnswerApi } from '../../api/auto-answer';
import type { AutoAnswerArticleGate, AutoAnswerReadiness } from '../../api/auto-answer';
import { aiMessages } from './ai-messages';

const m = aiMessages.draftReadiness;
// shownFirst is how many articles the list shows before Show all.
const shownFirst = 10;

// WorkspaceRow is the workspace's gate: the check of AI on its past conversations when it has imported history, or
// nothing to earn without one (each article earns it on its own).
function WorkspaceRow({ workspace, timezone }: { workspace: AutoAnswerReadiness['workspace']; timezone: string }) {
  const replay = workspace.replay;
  if (workspace.source === 'none' && !workspace.has_import) {
    return <li className="gate-ws" data-gate="open">{m.wsNone}<span className="gate-state">{m.wsNoneRest}</span></li>;
  }
  if (replay && workspace.gate === 'open') {
    return <li className="gate-ws" data-gate="open">{m.wsChecked(replay.drafted)}<span className="gate-state">{m.wsOn(replay.model, formatMonthDay(replay.finished_at, timezone))}</span>
      <span className="gate-nums">{m.nums(replay.drafted, replay.sendable, replay.handed, replay.wrong)}</span></li>;
  }
  return <li className="gate-ws" data-gate="closed">{m.wsNeedsCheck}<span className="gate-state">{m.wsComing}</span></li>;
}

// A reset by a customer or a person's check is the one to look at first (newest first), then the article closest to
// its 10, then the ready ones by most sent.
const resetByPeople = (article: AutoAnswerArticleGate) => article.since_reason === 'didnt' || article.since_reason === 'check_wrong';
const byNeed = (a: AutoAnswerArticleGate, b: AutoAnswerArticleGate) => Number(resetByPeople(b)) - Number(resetByPeople(a))
  || (resetByPeople(a) ? Date.parse(b.since ?? '') - Date.parse(a.since ?? '') : 0)
  || Number(a.gate === 'open') - Number(b.gate === 'open') || b.sent_as_written - a.sent_as_written || a.number - b.number;

// ArticleRow is two lines at every width: the title (a link to the article), then its count of drafts sent as written
// and why it last started over. Review article sits on its own row after a reset people caused.
function ArticleRow({ article, workspaceOpen, timezone }: { article: AutoAnswerArticleGate; workspaceOpen: boolean; timezone: string }) {
  const href = `/knowledge/articles/${article.id}`;
  const open = article.gate === 'open';
  const gate = !open || !article.public ? 'closed' : workspaceOpen ? 'open' : 'waiting';
  const since = article.since ? formatMonthDay(article.since, timezone) : '';
  let state;
  // A team-only article is listed with what it counts, but AI never sends from it.
  if (!article.public) state = m.teamOnly;
  else if (open) state = workspaceOpen ? m.articleReady(article.sent_as_written) : m.articleWaits(article.sent_as_written);
  else if (article.since_reason === 'didnt') state = <>{m.articleOf(article.sent_as_written, article.needed)}{m.sinceDidnt(since)}</>;
  else if (article.since_reason === 'check_wrong') state = <>{m.articleOf(article.sent_as_written, article.needed)}{m.sinceWrong(since)}</>;
  else if (article.since_reason === 'edited') state = <>{m.articleOf(article.sent_as_written, article.needed)}{m.sinceEdited(since)}</>;
  else if (article.from_gap) state = <>{m.articleOf(article.sent_as_written, article.needed)}{m.fromGap}</>;
  else state = m.articleOf(article.sent_as_written, article.needed);
  return <li data-gate={gate}><a href={href}>{article.title}</a><span className="gate-state"><span>{state}</span>
    {!open && resetByPeople(article) && <a href={href} aria-label={m.reviewArticleOf(article.title)}>{m.reviewArticle}</a>}</span></li>;
}

// DraftReadiness lists, read-only, how close AI is to sending replies by itself: the workspace's gate first, then each
// article an AI draft cited. Everyone who reads AI settings sees the same list.
export function DraftReadiness({ timezone = 'UTC' }: { timezone?: string }) {
  const id = useId();
  const [all, setAll] = useState(false);
  const readiness = useQuery({ queryKey: ['auto-answer-readiness'], queryFn: autoAnswerApi.readiness });
  const data = readiness.data;
  const articles = data ? [...data.articles].sort(byNeed) : [];
  const shown = all ? articles : articles.slice(0, shownFirst);
  let body;
  if (readiness.isPending) {
    body = <div className="ai-draft-readiness-loading"><SkeletonLine width="70%" /><SkeletonLine width="45%" /><span role="status" className="sr-only">{m.loading}</span></div>;
  } else if (readiness.isError || !data) {
    body = <p role="alert" className="error-copy">{m.failed} <button type="button" className="link-button" onClick={() => void readiness.refetch()}>{m.tryAgain}</button></p>;
  } else if (!data.measuring && articles.length === 0) {
    body = <p className="muted-copy">{m.off}</p>;
  } else {
    body = <>
      <ul className="gate-list" aria-labelledby={id}>
        {!data.sender_check.on && <li className="gate-ws" data-gate="closed"><span>{m.senderOff} <a href={aiMessages.autoLearnMore.href} target="_blank" rel="noreferrer">{m.learnMore}</a></span></li>}
        {data.auto_send.locked_reason === 'feedback_link' && <li className="gate-ws" data-gate="closed"><span>{m.feedbackOff} <a href={aiMessages.autoFeedbackLearnMore.href} target="_blank" rel="noreferrer">{m.learnMore}</a></span></li>}
        <WorkspaceRow workspace={data.workspace} timezone={timezone} />
        {shown.map((article) => <ArticleRow key={article.id} article={article} workspaceOpen={data.workspace.gate === 'open'} timezone={timezone} />)}
      </ul>
      {articles.length === 0 && <p className="muted-copy">{m.none}</p>}
      {!all && articles.length > shownFirst && <button type="button" className="link-button" onClick={() => setAll(true)}>{m.showAll(articles.length)}</button>}
    </>;
  }
  return <section className="ai-draft-readiness" aria-labelledby={id}>
    <div className="ai-draft-readiness-head"><strong id={id}>{m.heading}</strong><HelpTip label={m.heading} text={m.help} /></div>
    {body}
  </section>;
}
