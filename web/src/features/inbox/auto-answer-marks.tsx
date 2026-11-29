import { formatDate, stampTitle, zoneSuffix } from '../../lib/format-date';
import { HelpTip } from '../../ui/help-tip';
import { SparklesIcon } from '../../ui/icons';
import type { AIDraft } from './ai-draft-api';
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
