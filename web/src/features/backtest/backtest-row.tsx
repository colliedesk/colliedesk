import { useEffect, useRef } from 'react';
import type { ReactNode } from 'react';
import type { BacktestRowDetail } from '../../api/backtests';
import { AISources } from '../inbox/ai-sources';
import { HelpTip } from '../../ui/help-tip';
import { SkeletonLine } from '../../ui/skeleton';
import { formatDate } from '../../lib/format-date';
import { composing, isTyping } from '../../lib/typing-target';
import { backtestMessages as m } from './backtest-messages';
import { ScoreMark } from './backtest-report';

// One replayed conversation side by side: what the customer wrote before the reply, the AI's draft, what the agent
// sent, and why it was scored so. J and K step through the rows the list's filters keep.
export interface BacktestRowProps {
  row?: BacktestRowDetail;
  loading: boolean;
  gone: boolean;
  failed: boolean;
  // locked: the person may see the backtest but not read the drafts' text (no messages:read).
  locked: boolean;
  onRetry: () => void;
  timezone: string;
  back: (children: ReactNode, className: string) => ReactNode;
  onStep: (conversationId: string) => void;
}

export function BacktestRowView({ row, loading, gone, failed, locked, onRetry, timezone, back, onStep }: BacktestRowProps) {
  const title = useRef<HTMLHeadingElement>(null);
  const previous = row?.position.prev_id ?? null;
  const next = row?.position.next_id ?? null;
  // A move to another row puts the focus on its subject, so a screen reader hears it.
  const shown = row?.conversation_id;
  useEffect(() => { if (shown) title.current?.focus({ preventScroll: true }); }, [shown]);
  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (event.defaultPrevented || event.altKey || event.ctrlKey || event.metaKey || event.shiftKey || isTyping(event.target) || composing(event)) return;
      const to = event.key === 'j' ? next : event.key === 'k' ? previous : null;
      if (!to) return;
      event.preventDefault();
      onStep(to);
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [next, previous, onStep]);
  const backLink = back(<>‹ {m.back}</>, 'bt-back');
  if (locked) {
    return <main className="settings-page bt-pair-page">{backLink}<section className="results-card results-state"><h2>{m.pairLockedTitle}</h2>
      <p>{m.pairLockedHelp}</p>{back(m.back, 'button')}</section></main>;
  }
  if (gone) {
    return <main className="settings-page bt-pair-page">{backLink}<section className="results-card results-state"><h2>{m.rowGone}</h2>
      <p>{m.rowGoneHelp}</p>{back(m.back, 'button')}</section></main>;
  }
  if (failed) {
    return <main className="settings-page bt-pair-page">{backLink}<section className="results-card results-state" role="alert"><h2>{m.loadFailed}</h2>
      <p>{m.loadFailedHelp}</p><button type="button" onClick={onRetry}>{m.retry}</button></section></main>;
  }
  if (loading || !row) {
    return <main className="settings-page bt-pair-page" aria-busy="true">{backLink}
      <div className="bt-skeleton results-card"><p role="status" className="sr-only">{m.loading}</p><SkeletonLine width="40%" /><SkeletonLine width="90%" /><SkeletonLine width="75%" /></div></main>;
  }
  const cleared = row.text_cleared;
  return <main className="settings-page bt-pair-page">
    {backLink}
    <header className="bt-pair-head">
      <div>
        <h1 ref={title} tabIndex={-1}>{row.subject}</h1>
        <p className="bt-meta">
          {row.number !== null && <span className="ref">#{row.number}</span>}
          {row.tags.length > 0 && <span>{row.tags.map((tag) => tag.name).join(', ')}</span>}
          <span>{m.replayedAsOf(formatDate(row.replay_at, timezone))}</span>
          <span>{row.knowledge === 'as_of_reply' ? m.knowledgeThenShort : m.knowledgeNowShort}</span>
          <a href={`/conversations/${row.conversation_id}`} target="_blank" rel="noopener">{m.openConversation}</a>
        </p>
      </div>
      <div className="bt-step">
        <span>{m.step(row.position.index, row.position.total)}</span>
        <button type="button" className="icon-button" aria-label={m.stepPrevious} aria-keyshortcuts="K" data-tip={`${m.stepPrevious} (K)`} disabled={!previous}
          onClick={() => previous && onStep(previous)}>‹</button>
        <button type="button" className="icon-button" aria-label={m.stepNext} aria-keyshortcuts="J" data-tip={`${m.stepNext} (J)`} disabled={!next}
          onClick={() => next && onStep(next)}>›</button>
      </div>
    </header>
    {/* The customer's words open by default (a draft is judged against them); each message apart, with its time. */}
    {row.customer_messages.length > 0 && <details className="bt-customer" open>
      <summary>{m.customerWrote(row.customer_messages.length)}</summary>
      <ol className="bt-customer-list">{row.customer_messages.map((message, index) => <li key={`${message.created_at}-${index}`}>
        <time dateTime={message.created_at}>{formatDate(message.created_at, timezone)}</time>
        <p className="bt-text">{cleared && !message.text ? m.textGone : message.text}</p></li>)}</ol>
    </details>}
    <div className="bt-pair">
      <section className="bt-col" aria-labelledby="bt-draft-h">
        <h2 id="bt-draft-h">{m.aiDraft}</h2>
        <div className="bt-draft">
          {cleared ? <p className="bt-gone">{m.textGone}</p>
            : row.state === 'failed' ? <p className="error-copy">{m.draftFailed(row.error_code ?? 'failed')}</p>
              : row.draft_text === null ? <p className="bt-gone">{row.state === 'no_procedure' ? m.procedures.noneDraft : m.notWritten}</p> : <p className="bt-text">{row.draft_text}</p>}
          {!cleared && row.missing_info && <p className="bt-draft-signal"><strong>{m.askedFor}</strong> {row.missing_info}</p>}
          {!cleared && row.warnings.length > 0 && <p className="bt-draft-signal"><strong>{m.warnings}</strong> {row.warnings.map((warning) => warning.value).join(', ')}</p>}
        </div>
      </section>
      <section className="bt-col" aria-labelledby="bt-sent-h">
        <h2 id="bt-sent-h">{m.agentSent(row.agent?.name ?? null)}</h2>
        <div className="bt-sent">{row.real_reply_text === null || (cleared && !row.real_reply_text) ? <p className="bt-gone">{m.textGone}</p> : <p className="bt-text">{row.real_reply_text}</p>}</div>
      </section>
      <aside className="bt-aside" aria-label={m.aside.score}>
        <section><h3>{m.aside.score}</h3>{row.score ? <ScoreMark score={row.score} large />
          : <p>{row.state === 'failed' ? m.notScored(row.error_code ?? 'failed') : row.state === 'no_procedure' ? m.procedures.none : m.notReplayedStopped}</p>}</section>
        {row.cause && <section><h3>{m.aside.why}</h3><p>{m.cause[row.cause]}</p></section>}
        {row.reason && <section><div className="heading-with-tip"><h3>{m.aside.reason}</h3><HelpTip label={m.aside.reason} text={m.reasonTip} /></div>
          <p className="bt-reason">{row.reason}</p></section>}
        {row.similarity !== null && <section><div className="heading-with-tip"><h3>{m.aside.match}</h3><HelpTip label={m.aside.match} text={m.matchTip} /></div>
          <p>{Math.round(row.similarity * 100)}%</p></section>}
        <section><AISources sources={row.sources} empty={m.noSources} layout="list" /></section>
        {row.cost_micro_usd !== null && <section><h3>{m.aside.cost}</h3><p>{m.rowCost(m.usd(row.cost_micro_usd))}</p></section>}
      </aside>
    </div>
  </main>;
}
