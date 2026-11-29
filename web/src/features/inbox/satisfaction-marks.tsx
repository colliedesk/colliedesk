import { useLayoutEffect, useRef, useState } from 'react';
import type { MouseEvent } from 'react';
import type { Conversation, Message, Satisfaction } from '../../api/schemas';
import { formatDate, formatListTime, formatMonthDay, stampTitle, zoneSuffix } from '../../lib/format-date';
import { HelpTip } from '../../ui/help-tip';
import { messages } from '../../messages';
import { BanIcon, CheckIcon, ClockIcon, Icon } from '../../ui/icons';
import './satisfaction-marks.css';

// The rating lines of the timeline, in a chunk of their own (satisfaction-part.ts): a conversation never asked for a
// rating never loads them. Ratings are a mark and a word, never a colour alone (docs/internals/design.md).

const ThumbUpIcon = () => <Icon><path d="M7 10v12" /><path d="M15 5.9 14 10h5.8a2 2 0 0 1 1.9 2.6l-2.3 7A2 2 0 0 1 17.5 21H4a2 2 0 0 1-2-2v-7a2 2 0 0 1 2-2h2.8a2 2 0 0 0 1.8-1.1L12 2a3.1 3.1 0 0 1 3 3.9Z" /></Icon>;
const ThumbDownIcon = () => <Icon><path d="M17 14V2" /><path d="M9 18.1 10 14H4.2a2 2 0 0 1-1.9-2.6l2.3-7A2 2 0 0 1 6.5 3H20a2 2 0 0 1 2 2v7a2 2 0 0 1-2 2h-2.8a2 2 0 0 0-1.8 1.1L12 22a3.1 3.1 0 0 1-3-3.9Z" /></Icon>;

export const satisfactionMessages = {
  ratedMarkName: (contact: string, rating: 'good' | 'bad', day: string) => `${contact} rated ${rating === 'good' ? 'Good' : 'Bad'} on ${day} · open the rating`,
  goesAt: (contact: string, at: string) => `Rating request goes to ${contact} at ${at}`,
  aboutRequests: 'rating requests',
  requestsTip: 'It goes an hour after resolving, by email. Reopening, Undo or turning ratings off in Settings cancels it.',
  noRatingYet: (until: string) => `No rating yet · the link works until ${until}`,
  noRating: (ended: string) => `No rating · the link ended ${ended}`,
  aboutLinks: 'the links',
  linksTip: 'The email has a Good and a Bad link for this customer. They are left out here so no one on the team can rate for them.',
  rated: (contact: string, rating: 'good' | 'bad') => `${contact} rated ${rating === 'good' ? 'Good' : 'Bad'}`,
  changedFrom: (rating: 'good' | 'bad') => ` · changed from ${rating === 'good' ? 'Bad' : 'Good'}`,
  showMore: 'Show more',
  showLess: 'Show less',
  notSent: (reason: string) => `Rating request not sent: ${reason}`,
  reasons: { reopened: 'the conversation was reopened', turned_off: 'ratings were turned off', not_asked: 'it no longer qualified' } as Record<string, string>,
  notSentShort: 'Rating request not sent',
  aboutNotAsked: 'why it was not sent',
  notAskedTip: 'When it was due, the conversation no longer qualified: a rating was asked in the last 7 days, the customer has no email address, or it is in Spam.',
};
const m = satisfactionMessages;

function Stamp({ at, timezone }: { at: string; timezone: string }) {
  return <time dateTime={at} title={stampTitle(at, timezone)}>{formatDate(at, timezone)}{zoneSuffix(at, timezone)}</time>;
}

// The request waits an hour after the resolve: the line says when it goes, in the agent's timezone, and never counts down.
export function ScheduledLine({ satisfaction, contact, timezone }: { satisfaction: Satisfaction; contact: string; timezone: string }) {
  return <p className="status-event satisfaction-event"><ClockIcon /><span>{m.goesAt(contact, formatListTime(satisfaction.due_at, timezone))}</span>
    <HelpTip label={m.aboutRequests} text={m.requestsTip} /><Stamp at={satisfaction.created_at} timezone={timezone} /></p>;
}

// A request reopening, Undo or turning ratings off cancelled before it went.
export function CancelledLine({ satisfaction, timezone }: { satisfaction: Satisfaction; timezone: string }) {
  const reason = satisfaction.cancel_reason ? m.reasons[satisfaction.cancel_reason] : undefined;
  return <p className="status-event satisfaction-event"><BanIcon /><span>{reason ? m.notSent(reason) : m.notSentShort}</span>
    {satisfaction.cancel_reason === 'not_asked' && <HelpTip label={m.aboutNotAsked} text={m.notAskedTip} />}
    <Stamp at={satisfaction.cancelled_at ?? satisfaction.due_at} timezone={timezone} /></p>;
}

// Under the rating request the timeline shows: how long the customer can answer. Its links are never shown to the team.
// The conversation carries the newest request fresher than its message when both name it.
export function SurveyAfter({ message, latest, timezone, now = new Date() }: { message: Message; latest?: Satisfaction; timezone: string; now?: Date }) {
  const satisfaction = message.satisfaction && latest?.id === message.satisfaction.id ? latest : message.satisfaction;
  if (satisfaction?.state !== 'sent' || !satisfaction.expires_at) return null;
  const day = formatMonthDay(satisfaction.expires_at, timezone, now);
  const ended = Date.parse(satisfaction.expires_at) <= now.getTime();
  return <p className="message-survey-after"><span>{ended ? m.noRating(day) : m.noRatingYet(day)}</span>
    {!ended && <HelpTip label={m.aboutLinks} text={m.linksTip} />}</p>;
}

// The customer's answer at its time, and what they wrote: their own words, plain text, line breaks kept, four lines
// until Show more.
export function RatedLine({ satisfaction, contact, timezone }: { satisfaction: Satisfaction; contact: string; timezone: string }) {
  const { rating, rated_at: at } = satisfaction;
  if (!rating || !at) return null;
  return <div className="satisfaction-rated">
    <p className="status-event satisfaction-event" data-rating={rating}>{rating === 'good' ? <ThumbUpIcon /> : <ThumbDownIcon />}
      <span>{m.rated(contact, rating)}{satisfaction.changed && <span className="changed">{m.changedFrom(rating)}</span>}</span>
      <Stamp at={at} timezone={timezone} /></p>
    {satisfaction.comment && <Comment id={`rating-comment-${satisfaction.id}`} text={satisfaction.comment} />}
  </div>;
}

function Comment({ id, text }: { id: string; text: string }) {
  const block = useRef<HTMLParagraphElement>(null);
  const [open, setOpen] = useState(false);
  const [long, setLong] = useState(false);
  // Show more only when the four lines hide some of it: measured clamped, again when the width changes.
  useLayoutEffect(() => {
    const node = block.current;
    if (!node || open) return;
    const measure = () => setLong(node.scrollHeight > node.clientHeight + 1);
    measure();
    if (typeof ResizeObserver === 'undefined') return;
    const watch = new ResizeObserver(measure);
    watch.observe(node);
    return () => watch.disconnect();
  }, [open, text]);
  return <div className="satisfaction-comment-box">
    <p ref={block} className="satisfaction-comment" id={id} data-clamped={open ? undefined : ''}>{text}</p>
    {(long || open) && <button type="button" className="link-button" aria-expanded={open} aria-controls={id} onClick={() => setOpen(!open)}>
      {open ? m.showLess : m.showMore}</button>}
  </div>;
}

// satisfactionPlaces puts each rating line where it happened: the customer's answer to each request sent (on its
// message), and the newest request while it waits or once it was cancelled, each before the first message after it.
export type SatisfactionLineAt = { kind: 'scheduled' | 'cancelled' | 'rated'; at: string; satisfaction: Satisfaction };
export function satisfactionPlaces(items: Message[], latest: Satisfaction | undefined) {
  const lines: SatisfactionLineAt[] = [];
  const sent = new Set<string>();
  for (const item of items) {
    const own = item.notice_kind === 'satisfaction_survey' ? item.satisfaction : undefined;
    if (!own) continue;
    sent.add(own.id);
    const survey = latest?.id === own.id ? latest : own;
    if (survey.state === 'rated' && survey.rated_at) lines.push({ kind: 'rated', at: survey.rated_at, satisfaction: survey });
  }
  if (latest && !sent.has(latest.id)) {
    if (latest.state === 'scheduled') lines.push({ kind: 'scheduled', at: latest.created_at, satisfaction: latest });
    if (latest.state === 'cancelled') lines.push({ kind: 'cancelled', at: latest.cancelled_at ?? latest.due_at, satisfaction: latest });
  }
  const places = new Map<number, SatisfactionLineAt[]>();
  for (const line of lines) {
    const next = items.findIndex((item) => Date.parse(item.created_at) > Date.parse(line.at));
    const index = next === -1 ? items.length : next;
    places.set(index, [...(places.get(index) ?? []), line]);
  }
  return places;
}

export function SatisfactionLine({ line, contact, timezone }: { line: SatisfactionLineAt; contact: string; timezone: string }) {
  if (line.kind === 'rated') return <RatedLine satisfaction={line.satisfaction} contact={contact} timezone={timezone} />;
  if (line.kind === 'scheduled') return <ScheduledLine satisfaction={line.satisfaction} contact={contact} timezone={timezone} />;
  return <CancelledLine satisfaction={line.satisfaction} timezone={timezone} />;
}

// The customer's newest rating, in the header at every width: a mark and a word, a link to the request it answers.
export function RatingMark({ conversation, timezone }: { conversation: Conversation; timezone: string }) {
  const rated = conversation.satisfaction;
  if (rated?.state !== 'rated' || !rated.rating || !rated.rated_at) return null;
  const target = rated.message_id ? `message-${rated.message_id}` : undefined;
  const name = m.ratedMarkName(conversation.contact_name, rated.rating, formatMonthDay(rated.rated_at, timezone));
  // The request's message takes the focus, so the keyboard goes on from the rating.
  const open = (event: MouseEvent) => {
    const node = target && document.getElementById(target);
    if (!node) return;
    event.preventDefault();
    node.scrollIntoView({ block: 'center' });
    node.focus({ preventScroll: true });
  };
  return <a className="rating-mark" data-rating={rated.rating} href={target ? `#${target}` : undefined} aria-label={name} data-tip={name} onClick={open}>
    {rated.rating === 'good' && <CheckIcon />}{messages.ratedMark(rated.rating)}</a>;
}
