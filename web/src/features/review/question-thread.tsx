import { useState } from 'react';
import type { ChatItem, IntakeGatheringDetail } from '../../api/intake';
import { formatDate, formatDay, formatShortDate } from '../../lib/format-date';
import { PlainTextBody } from '../inbox/plain-text-body';
import { onlyFileMarks } from './chat-body';
import { IntakeFiles } from './intake-files';
import { reviewMessages as m } from './review-messages';

type Part = 'earlier' | 'new' | 'between' | 'after';
interface Said { key: string; part: Part; entries: ChatItem[] }

// Messages one person sent within these minutes read as one, under one name.
const together = 5 * 60_000;
// The earlier messages shown before a press, and how many of the card's own before the rest folds.
const earlierShown = 2;
const newShown = 5;

const at = (item: ChatItem) => new Date(item.occurred_at).getTime();
const sameSender = (a: ChatItem, b: ChatItem) => a.role === b.role && a.sender.value === b.sender.value && a.sender.name === b.sender.name;

// saidAround puts the card's messages and what was said around them in the order they were said.
function saidAround(card: IntakeGatheringDetail) {
  const own = new Set(card.items.map((item) => item.id));
  const first = Math.min(...card.items.map(at));
  const last = Math.max(...card.items.map(at));
  const part = (item: ChatItem): Part => (own.has(item.id) ? 'new' : at(item) < first ? 'earlier' : at(item) > last ? 'after' : 'between');
  // The sort is stable: within one instant what came before the card stays before it, and what came after, after.
  return [...card.context.filter((item) => at(item) <= first), ...card.items, ...card.context.filter((item) => at(item) > first)]
    .sort((a, b) => at(a) - at(b)).map((item) => ({ item, part: part(item) }));
}

function group(messages: { item: ChatItem; part: Part }[]): Said[] {
  const said: Said[] = [];
  for (const { item, part } of messages) {
    const open = said.at(-1);
    const previous = open?.entries.at(-1);
    if (open && previous && open.part === part && sameSender(previous, item) && at(item) - at(previous) <= together) open.entries.push(item);
    else said.push({ key: item.id, part, entries: [item] });
  }
  return said;
}

// QuestionThread is what a person reads to decide a card: every message on it, in order, between what was said
// before and after in the same chat (greyed).
export function QuestionThread({ card, timezone, agentName }: { card: IntakeGatheringDetail; timezone: string; agentName: (id: string | null) => string }) {
  const [allEarlier, setAllEarlier] = useState(false);
  const [allNew, setAllNew] = useState(false);
  const messages = saidAround(card);
  const earlier = messages.filter((entry) => entry.part === 'earlier');
  const core = messages.filter((entry) => entry.part === 'new' || entry.part === 'between');
  const after = messages.filter((entry) => entry.part === 'after');
  const hidesEarlier = !allEarlier && earlier.length > earlierShown;
  const folded = allNew ? 0 : Math.max(0, core.length - newShown);
  // A message of the card's day needs only its time; one of another day carries its date.
  const day = formatDay(card.opened_at, timezone);
  const stamp = (value: string) => (formatDay(value, timezone) === day ? formatShortDate(value, timezone, new Date(value)) : formatDate(value, timezone));
  const row = ({ key, part, entries }: Said) => {
    const [head] = entries;
    const name = head.sender.name ?? (head.agent_id ? agentName(head.agent_id) : m.someone);
    return <li key={key} className="question-said" data-part={part}>
      <p className="question-said-head"><strong>{name}</strong>{head.role === 'staff' && <> · {m.staff}</>} · <time dateTime={head.occurred_at}>{stamp(head.occurred_at)}</time>
        {part === 'earlier' && <> · {m.earlier}</>}{part === 'after' && <> · {m.after}</>}</p>
      {entries.map((entry) => <div key={entry.id} className="question-said-body">
        {/* Only the card's own files can be read here (docs/user/review.md); another message says what it carried. */}
        {part === 'new' && entry.files.length > 0 && <IntakeFiles gatheringId={card.id} files={entry.files.map((file, index) => ({ ...file, item_id: entry.id, index }))}
          sender={name} at={entry.occurred_at} timezone={timezone} />}
        {entry.body ? !(part === 'new' && entry.files.length > 0 && onlyFileMarks(entry.body)) && <PlainTextBody text={entry.body} keepBreaks />
          : part !== 'new' && entry.files.length > 0 && <p>{entry.files.map((file) => file.name).join(', ')}</p>}
      </div>)}
    </li>;
  };
  return <div className="question-thread">
    {hidesEarlier && <button type="button" className="question-link" onClick={() => setAllEarlier(true)}>{m.showEarlier}</button>}
    <ol className="question-messages" aria-label={m.messages}>
      {group([...(hidesEarlier ? earlier.slice(-earlierShown) : earlier), ...core.slice(0, core.length - folded)]).map(row)}
      {folded > 0 && <li className="question-fold"><button type="button" className="question-link" onClick={() => setAllNew(true)}>{m.showMoreMessages(folded)}</button></li>}
      {group(after).map(row)}
    </ol>
  </div>;
}
