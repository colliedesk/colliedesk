import { useId, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { formatMonthDay } from '../../lib/format-date';
import { HelpTip } from '../../ui/help-tip';
import { SkeletonLine } from '../../ui/skeleton';
import { autoAnswerApi } from '../../api/auto-answer';
import type { AutoAnswerArticleGate, AutoAnswerWorkspace } from '../../api/auto-answer';
import { XIcon } from '../../ui/icons';
import { Part } from '../../ui/lazy-part';
import { backtestPart } from '../backtest/backtest-part';
import { aiMessages } from './ai-messages';

const m = aiMessages.draftReadiness;
// shownFirst is how many articles the list shows before Show all.
const shownFirst = 10;

// The 400 past conversations a check replays (fewer when the workspace has fewer left).
const checkSize = 400;

export interface ReadinessAccess { isAdmin: boolean; readsRows: boolean }

// GateNumbers are the four numbers of a check, each a link to those replayed conversations; a 0 is plain text (there
// is nothing to open), and so is every number without conversations:read.
export function GateNumbers({ replay, readsRows }: { replay: NonNullable<AutoAnswerWorkspace['replay']>; readsRows: boolean }) {
  const parts = [['drafted', replay.drafted], ['sendable', replay.sendable], ['handed', replay.handed], ['wrong', replay.wrong]] as const;
  return <span className="gate-nums">{parts.map(([part, n], index) => {
    const word = m.numWords[part];
    const text = part === 'wrong' && n > 0 ? <span className="gate-wrong"><XIcon />{`${n} ${word}`}</span> : `${n} ${word}`;
    const query = part === 'drafted' ? '' : `?auto_answer=${part}`;
    return <span key={part}>{index > 0 && ' · '}{readsRows && n > 0
      ? <a href={`/results/backtest/${replay.run_id}${query}#rows`} aria-label={m.openNumber(n, word)}>{text}</a> : text}</span>;
  })}{readsRows && <> <a href={`/results/backtest/${replay.run_id}`}>{m.seeTheRun}</a></>}</span>;
}

// WorkspaceRow is the workspace's gate: without imported history (or too little of it) nothing to earn, each article
// earns it on its own; with it, the check of AI on past conversations, and what to do next in each of its states.
function WorkspaceRow({ workspace, timezone, access, onCheck }: { workspace: AutoAnswerWorkspace; timezone: string; access: ReadinessAccess; onCheck: () => void }) {
  const replay = workspace.replay;
  const missing = workspace.missing[0];
  const on = (at: string | null) => (at ? formatMonthDay(at, timezone) : '');
  const button = (label: string, aria?: string) => access.isAdmin
    && <button type="button" className="gate-start" aria-label={aria} onPointerEnter={backtestPart.preload} onFocus={backtestPart.preload} onClick={onCheck}>{label}</button>;
  // Past conversations ran out (fewer than 300 left to check): AI does not send until enough new ones are resolved to
  // check again; a check with wrong answers says so below, with its numbers.
  if (workspace.history_used_up && workspace.gate === 'closed' && missing !== 'replay_wrong') {
    return <li className="gate-ws" data-gate="closed">{replay ? m.wsUsedUp(replay.drafted, workspace.needed, replay.wrong) : m.wsNeedsCheck}
      {replay && <><span className="gate-state">{m.wsOn(replay.model, on(replay.finished_at))}</span><GateNumbers replay={replay} readsRows={access.readsRows} /></>}
      <p className="gate-next" data-quiet="state">{m.wsRecheckOnly(workspace.resolved_to_recheck)}</p></li>;
  }
  if (workspace.source === 'none' && (!workspace.has_import || workspace.gate === 'open')) {
    return <li className="gate-ws" data-gate="open">{m.wsNone}<span className="gate-state">{m.wsNoneRest}</span></li>;
  }
  if (replay && workspace.gate === 'open') {
    return <li className="gate-ws" data-gate="open">{m.wsChecked(replay.drafted)}<span className="gate-state">{m.wsOn(replay.model, on(replay.finished_at))}</span>
      <GateNumbers replay={replay} readsRows={access.readsRows} /></li>;
  }
  if (replay && replay.finished_at === null) {
    return <li className="gate-ws" data-gate="closed">{m.wsChecking}<span className="gate-state"><a href={`/results/backtest/${replay.run_id}`}>{m.openTheRun}</a></span></li>;
  }
  if (replay && missing === 'replay_wrong') {
    return <li className="gate-ws" data-gate="closed"><span>{m.wsPrefix}<span className="gate-wrong"><XIcon />{m.wrongCount(replay.wrong)}</span>{m.wsWrongRest(replay.drafted)}</span>
      <span className="gate-state">{m.wsOn(replay.model, on(replay.finished_at))}</span><GateNumbers replay={replay} readsRows={access.readsRows} />
      {workspace.resolved_to_recheck > 0 ? <p className="gate-next" data-quiet="state">{m.wsRecheck(workspace.resolved_to_recheck)}</p>
        : <><p className="gate-next" data-quiet="state">{m.wsNext}</p>{button(m.checkAnother(checkSize))}</>}</li>;
  }
  if (replay && missing === 'replay_too_few') {
    return <li className="gate-ws" data-gate="closed">{m.wsTooFew(replay.drafted, workspace.needed)}<span className="gate-state">{m.wsOn(replay.model, on(replay.finished_at))}</span>
      <GateNumbers replay={replay} readsRows={access.readsRows} />{button(m.checkAnother(checkSize))}</li>;
  }
  if (replay && missing === 'replay_model') {
    const now = workspace.drafts_model ?? '';
    return <li className="gate-ws" data-gate="closed">{m.wsModel(replay.model, now)}<span className="gate-state"><span>{m.wsModelRest(replay.drafted, on(replay.finished_at))}</span>
      {access.readsRows && <a href={`/results/backtest/${replay.run_id}`}>{m.seeTheRun}</a>}</span>{button(m.runForModel, m.runForModelOf(now))}</li>;
  }
  return <li className="gate-ws" data-gate="closed">{m.wsNeedsCheck}<span className="gate-state">{access.isAdmin ? m.wsCheckAdmin : m.wsCheckAgent}</span>{button(m.checkAI(checkSize))}</li>;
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
export function DraftReadiness({ timezone = 'UTC', access = { isAdmin: false, readsRows: false } }: { timezone?: string; access?: ReadinessAccess }) {
  const id = useId();
  const [all, setAll] = useState(false);
  // The check on past conversations starts from #99's run dialog, in its own chunk.
  const [checking, setChecking] = useState(false);
  const client = useQueryClient();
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
        <WorkspaceRow workspace={data.workspace} timezone={timezone} access={access} onCheck={() => setChecking(true)} />
        {shown.map((article) => <ArticleRow key={article.id} article={article} workspaceOpen={data.workspace.gate === 'open'} timezone={timezone} />)}
      </ul>
      {articles.length === 0 && <p className="muted-copy">{m.none}</p>}
      {!all && articles.length > shownFirst && <button type="button" className="link-button" onClick={() => setAll(true)}>{m.showAll(articles.length)}</button>}
    </>;
  }
  return <section className="ai-draft-readiness" aria-labelledby={id}>
    <div className="ai-draft-readiness-head"><strong id={id}>{m.heading}</strong><HelpTip label={m.heading} text={m.help} /></div>
    {body}
    {checking && <Part part={backtestPart} render={({ BacktestDialog }) => <BacktestDialog gate timezone={timezone} onClose={() => setChecking(false)}
      onStarted={() => { setChecking(false); void client.invalidateQueries({ queryKey: ['auto-answer-readiness'] }); }}
      openRun={(children) => <a href="/results/backtest">{children}</a>} addProvider={null} pickDrafts={null} />} />}
  </section>;
}
