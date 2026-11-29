import { useState } from 'react';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { z } from 'zod';
import { request, requestNoContent } from '../../api/client';
import type { Message } from '../../api/schemas';
import { formatDate, stampTitle, zoneSuffix } from '../../lib/format-date';
import { useHolds } from '../../lib/permissions-context';
import { HelpTip } from '../../ui/help-tip';
import { CheckCircleIcon, CheckIcon, CircleDotIcon, RotateCcwIcon, SparklesIcon, XIcon } from '../../ui/icons';
import type { AIDraft } from './ai-draft-api';
import type { AutoAnswerLine } from './timeline-panel';
import { autoAnswerMessages } from './auto-answer-messages';
import './auto-answer-marks.css';

// The auto-answer lines of the timeline, in a chunk of their own (auto-answer-part.ts): a conversation without a
// decided automatic draft never loads them.

const m = autoAnswerMessages.shadow;
const titleLimit = 28;
export const cutTitle = (title: string) => (title.length > titleLimit ? `${title.slice(0, titleLimit - 1)}…` : title);

// The articles of a candidate the gate kept back.
const notReady = (draft: AIDraft) => (draft.gate_snapshot?.articles ?? []).filter((article) => article.gate !== 'open');

// reason is why AI would not have sent the draft, in words, and the full title the words may have cut. An unknown
// code (a newer server) has no words: the line then says only that AI would not have sent it.
function reason(draft: AIDraft): { text: string; title?: string } | undefined {
  const code = draft.auto_send_excluded ?? '';
  if (code === 'article_not_ready') {
    const articles = notReady(draft);
    if (articles.length === 1) return { text: m.articleNotReady(cutTitle(articles[0].title)), title: articles[0].title };
    return articles.length > 1 ? { text: m.articlesNotReady(articles.length) } : undefined;
  }
  const text = m.reasons[code];
  return text ? { text } : undefined;
}

// Tip says how the mark works; first is the reason a short line leaves out.
function Tip({ draft, first }: { draft: AIDraft; first?: string }) {
  const titles = notReady(draft).map((article) => article.title).join(', ');
  const text = `${first ? `${m.wouldNot} ${first}. ` : ''}${m.tip}${titles ? m.notReady(titles) : ''}`;
  return <HelpTip label={m.about} text={text} link={{ href: '/settings/ai', label: m.seeReadiness }} />;
}

// ShadowMark is the line under the head of a reply a person sent from an automatic draft: what AI would have done.
export function ShadowMark({ draft }: { draft: AIDraft }) {
  const why = draft.would_auto_send ? undefined : reason(draft);
  const words = draft.would_auto_send ? m.would : why ? `${m.wouldNot} ${why.text}` : m.wouldNotShort;
  return <p className="message-shadow-mark"><SparklesIcon /><span title={why?.title}>{words}</span><Tip draft={draft} /></p>;
}

// ShadowDiscardEvent is the timeline line where a person discarded an automatic draft, at that time (in the viewer's
// zone). The line stays short (who, and whether AI would have sent it); the reason is first in the tip.
export function ShadowDiscardEvent({ draft, timezone }: { draft: AIDraft; timezone: string }) {
  const at = draft.decided_at ?? draft.created_at;
  const who = m.discarded(draft.decided_by_name ?? m.someone);
  const why = draft.would_auto_send ? undefined : reason(draft);
  return <p className="status-event shadow-event"><SparklesIcon /><span title={why?.title}>{`${who} · ${draft.would_auto_send ? m.would : m.wouldNotShort}`}</span>
    <Tip draft={draft} first={why?.text} />
    <time dateTime={at} title={stampTitle(at, timezone)}>{formatDate(at, timezone)}{zoneSuffix(at, timezone)}</time></p>;
}

const c = autoAnswerMessages.check;
const checkSchema = z.object({ draft_id: z.string().uuid(), verdict: z.enum(['right', 'wrong']), checked_by_name: z.string().nullable(), checked_at: z.string().datetime() });
const checkPath = (conversation: string, draft: string) => `/api/v1/conversations/${conversation}/ai-drafts/${draft}/check`;
const checkApi = {
  set: (conversation: string, draft: string, verdict: 'right' | 'wrong') => request(checkPath(conversation, draft), checkSchema, { method: 'PUT', body: JSON.stringify({ verdict }) }),
  clear: (conversation: string, draft: string) => requestNoContent(checkPath(conversation, draft), { method: 'DELETE' }),
};

// Puts the reply box in reply mode with the caret in it (the composer listens for this event).
const focusReply = () => window.dispatchEvent(new CustomEvent('colliedesk:insert-reply', { detail: { text: '' } }));

// onBack is the way back to the list where the thread replaces it (a phone); beside the list there is none to take.
export interface CheckNext { left: number; onNext: () => void; onBack?: () => void }

// AutoCheckLine is under a reply AI sent by itself: whether a person should check it, the check, and the way back.
// The check is the reply's label; Undo takes it back (DELETE), so no dialog asks first.
export function AutoCheckLine({ message, timezone, next }: { message: Message; timezone: string; next?: CheckNext }) {
  const auto = message.auto_answer;
  const client = useQueryClient();
  const canCheck = useHolds()('messages:send');
  const [anyway, setAnyway] = useState(false);
  const [said, setSaid] = useState('');
  const [checked, setChecked] = useState(false);
  const articles = auto?.articles ?? [];
  const stopped = articles.length === 1 ? `“${articles[0].title}”` : `${articles.length} articles`;
  const settle = async () => {
    await client.invalidateQueries({ queryKey: ['messages', message.conversation_id] });
    void client.invalidateQueries({ queryKey: ['auto-answer-readiness'] });
  };
  const save = useMutation({
    mutationFn: (verdict: 'right' | 'wrong' | null) => (verdict ? checkApi.set(message.conversation_id, auto!.draft_id, verdict).then(() => verdict)
      : checkApi.clear(message.conversation_id, auto!.draft_id).then(() => null)),
    onSuccess: async (verdict) => {
      setSaid(verdict === 'right' ? c.saidRight : verdict === 'wrong' ? c.saidWrong(stopped) : '');
      setChecked(verdict !== null);
      await settle();
    },
  });
  if (!auto) return null;
  const busy = save.isPending;
  const pressed = save.variables;
  const buttons = canCheck && <span className="message-auto-check-acts" role="group" aria-label={c.group}>
    <button type="button" disabled={busy} onClick={() => save.mutate('right')}>{busy && pressed === 'right' ? c.saving : c.right}</button>
    <button type="button" disabled={busy} onClick={() => save.mutate('wrong')}>{busy && pressed === 'wrong' ? c.saving : c.wrong}</button></span>;
  const undo = canCheck && <button type="button" className="link-button" disabled={busy} onClick={() => save.mutate(null)}>{busy ? c.saving : c.undo}</button>;
  const who = auto.checked_by_name ?? c.someone;
  let line;
  if (auto.verdict === 'right') {
    const at = auto.checked_at ?? message.created_at;
    line = <p className="message-auto-check" data-verdict="right"><CheckIcon /><span>{c.rightBy(who, formatDate(at, timezone))}</span>{undo}</p>;
  } else if (auto.verdict === 'wrong') {
    const first = articles[0];
    line = <div className="message-auto-check" data-verdict="wrong">
      <p data-quiet="consequence"><XIcon />{c.wrongBy(who)}{articles.length === 1 ? c.stoppedOne(articles[0].title) : c.stoppedMany(articles.length)}</p>
      {canCheck && <span className="message-auto-check-acts"><button type="button" className="link-button" onClick={focusReply}>{c.replyToCorrect}</button>
        {first && <a className="link-button" href={`/knowledge/articles/${first.id}`}>{c.editArticle}</a>}{undo}</span>}
    </div>;
  } else if (auto.check === 'not_needed' && !anyway) {
    line = <p className="message-auto-check"><span>{c.notPicked}</span><HelpTip label={c.sampledAbout} text={c.sampledTip} />
      {canCheck && <button type="button" className="link-button" onClick={() => setAnyway(true)}>{c.checkAnyway}</button>}</p>;
  } else {
    line = <p className="message-auto-check" data-verdict="none"><span><b>{c.toCheck}</b>{c.question}</span>
      <HelpTip label={c.about} text={c.tip} />{buttons}</p>;
  }
  return <div className="message-auto-check-box">
    {line}
    {save.isError && <p role="alert" className="error-copy">{c.failed}</p>}
    <span role="status" className="sr-only">{said}</span>
    {checked && next && <p className="message-auto-next">{next.left > 0
      ? <button type="button" className="link-button" onClick={next.onNext}>{c.next(next.left)}</button>
      : <>{c.allChecked}{next.onBack && <> <button type="button" className="link-button" onClick={next.onBack}>{c.backToList}</button></>}</>}</p>}
  </div>;
}

const e = autoAnswerMessages.events;

// AutoAnswerEvent is one line a reply AI sent leaves at its time: the Pending it set, what the customer answered, and the
// quiet resolve 7 days later. Reopen in the header (or the reply box) is the way back from each.
export function AutoAnswerEvent({ line, timezone }: { line: AutoAnswerLine; timezone: string }) {
  const auto = line.message.auto_answer;
  if (!auto) return null;
  let icon = <CircleDotIcon />;
  let words = e.pending;
  let title: string | undefined;
  if (line.kind === 'feedback' && auto.feedback === 'helped') { icon = <SparklesIcon />; words = e.helped; }
  if (line.kind === 'feedback' && auto.feedback === 'didnt') {
    icon = <RotateCcwIcon />;
    words = `${e.didnt}${auto.feedback_unassigned ? e.unassigned : ''}`;
    if (auto.feedback_changed_from === 'helped') title = e.changed;
  }
  if (line.kind === 'silent') { icon = <CheckCircleIcon />; words = e.silent; }
  return <p className="status-event auto-answer-event">{icon}<span title={title}>{words}</span>
    <time dateTime={line.at} title={stampTitle(line.at, timezone)}>{formatDate(line.at, timezone)}{zoneSuffix(line.at, timezone)}</time></p>;
}

// The rating lines share this chunk (satisfaction-part.ts).
export { RatingMark, SatisfactionLine, SurveyAfter, satisfactionPlaces } from './satisfaction-marks';
