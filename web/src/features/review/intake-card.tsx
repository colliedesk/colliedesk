import { useState } from 'react';
import type { IntakeGathering, IntakeGatheringDetail } from '../../api/intake';
import { formatDate } from '../../lib/format-date';
import { PlainTextBody } from '../inbox/plain-text-body';
import { AIDecisionWhy } from './ai-decision-why';
import { AISuggestion } from './ai-suggestion';
import { onlyFileMarks } from './chat-body';
import { IntakeFiles } from './intake-files';
import { reviewMessages as m } from './review-messages';

interface IntakeCardProps {
  item: IntakeGathering;
  // detail is the card with its messages, loaded once the card is open.
  detail?: IntakeGatheringDetail;
  detailFailed?: boolean;
  onRetryDetail?: () => void;
  open: boolean;
  onToggle: () => void;
  timezone: string;
  channelName: (id: string) => string;
  agentName: (id: string | null) => string;
  // Resolves once the server saved it and rejects when it was not saved.
  onRequeue: () => Promise<unknown>;
}

const placeName = (item: IntakeGathering) => (item.place?.kind === 'group' ? m.groupPlace(item.place.name) : item.place?.kind === 'direct' ? m.directPlace : undefined);

function whoDecided(item: IntakeGathering, agentName: (id: string | null) => string) {
  if (item.decided_by === 'rules') return item.rules.basis === 'match' ? m.rulesMatch : m.rulesDefault;
  if (item.decided_by === 'ai') return m.ai;
  return agentName(item.decided_by_agent_id);
}

// IntakeCard is one decided gathering of the intake queue: what one customer wrote in one go on a chat channel,
// what happened and who decided, with Put back for a card set aside. One that waits is a QuestionCard.
export function IntakeCard({ item, detail, detailFailed, onRetryDetail, open, onToggle, timezone, channelName, agentName, onRequeue }: IntakeCardProps) {
  const headingId = `intake-${item.id}`;
  const [problem, setProblem] = useState<string>();
  const [busy, setBusy] = useState(false);
  const run = async (action: () => Promise<unknown>) => {
    setBusy(true);
    setProblem(undefined);
    try {
      await action();
    } catch {
      setProblem(m.failedAction);
    } finally {
      setBusy(false);
    }
  };
  const where = [placeName(item), channelName(item.channel_id)].filter(Boolean).join(' · ');
  return (
    <article className="intake-card" aria-labelledby={headingId} data-state={item.state}>
      <header className="intake-head">
        <div>
          <h3 id={headingId}>{item.sender.name ?? m.someone}</h3>
          <p className="muted-copy">{where}</p>
        </div>
        <span className="badge badge-intake-done">{item.state === 'ignored' && item.ignore_reason ? m.setAsideWhy(m.ignoreReasons[item.ignore_reason]) : m.outcome[item.state]}</span>
      </header>
      {/* A decided card whose messages a person took back out of their conversation keeps nothing to show. */}
      {!open && (item.item_count === 0 ? <p className="intake-preview muted-copy">{m.movedOut}</p>
        : !(item.files.length > 0 && onlyFileMarks(item.preview)) && <p className="intake-preview">{item.preview}</p>)}
      {!open && item.item_count > 0 && item.files.length > 0 && <IntakeFiles gatheringId={item.id} files={item.files} sender={item.sender.name ?? m.someone}
        at={item.opened_at} timezone={timezone} />}
      <p className="intake-meta muted-copy">
        <time dateTime={item.opened_at}>{formatDate(item.opened_at, timezone)}</time>
        {item.item_count > 0 && <span>{m.messagesCount(item.item_count)}</span>}
        <button type="button" className="intake-toggle" aria-expanded={open} onClick={onToggle}>{open ? m.hideMessages : m.showMessages}</button>
      </p>
      {/* Filed by the rules while AI only suggests: the suggestion shows, but the card is decided (move messages to change it). */}
      {item.state === 'applied' && item.suggestion && <AISuggestion suggestion={item.suggestion} />}
      <dl className="intake-decided">
        <dt>{m.decidedBy}</dt><dd><span>{whoDecided(item, agentName)}</span>{item.decided_at && <> · <time dateTime={item.decided_at}>{formatDate(item.decided_at, timezone)}</time></>}</dd>
        {item.fallback && <dd className="muted-copy">{m.fallback}</dd>}
        {item.decided_by === 'ai' && item.ai_decision && <dd className="intake-decided-why"><AIDecisionWhy decision={item.ai_decision} timezone={timezone} label={m.whyAI} /></dd>}
      </dl>
      {open && detailFailed && <p role="alert" className="error-copy">{m.detailFailed} <button type="button" className="link-action" onClick={onRetryDetail}>{m.tryAgain}</button></p>}
      {open && !detail && !detailFailed && <p role="status" className="muted-copy">{m.loading}</p>}
      {open && detail && <ol className="intake-items">
        {detail.items.map((entry) => <li key={entry.id} className="intake-item" data-role={entry.role}>
          <p className="intake-item-head"><strong>{entry.sender.name ?? m.someone}</strong> <time dateTime={entry.occurred_at}>{formatDate(entry.occurred_at, timezone)}</time></p>
          {entry.body && !(entry.files.length > 0 && onlyFileMarks(entry.body)) && <div className="intake-item-body"><PlainTextBody text={entry.body} keepBreaks /></div>}
          {entry.files.length > 0 && <IntakeFiles gatheringId={item.id} files={entry.files.map((file, index) => ({ ...file, item_id: entry.id, index }))}
            sender={entry.sender.name ?? m.someone} at={entry.occurred_at} timezone={timezone} />}
        </li>)}
      </ol>}
      {item.conversation_id && <p className="intake-conversation"><a href={`/conversations/${item.conversation_id}`}>{m.openConversation}</a>
        {item.conversation_ref && <span className="intake-conversation-ref">{item.conversation_ref}</span>}</p>}
      {item.state === 'ignored' && <div className="request-actions"><button type="button" disabled={busy} onClick={() => void run(onRequeue)}>{m.putBack}</button></div>}
      {problem && <p role="alert" className="error-copy">{problem}</p>}
    </article>
  );
}
