import { Fragment, useContext, useEffect, useId, useState } from 'react';
import { QueryClient, QueryClientContext, skipToken, useQuery } from '@tanstack/react-query';
import type { ReactNode } from 'react';
import type { Conversation, Message } from '../../api/schemas';
import { formatDate, formatListTime, stampTitle } from '../../lib/format-date';
import { useMinuteNow } from '../../lib/use-now';
import { Avatar } from '../../ui/avatar';
import { ChatIcon, CheckCircleIcon, ClockIcon, LockIcon, MailIcon } from '../../ui/icons';
import type { LiveChat } from './live-chats';
import { MarkdownBody } from './markdown-body';
import { PlainTextBody } from './plain-text-body';
import { liveChatsHeardAt, serverNow, useLiveChat } from './live-chat-store';
import './live-chat.css';
import { teamLink, teamRel } from '../kb/team-link';

// A help chat conversation as a chat (#124): the marks on the inbox list and the line under the open conversation's
// title say whether the visitor is waiting, here, typing or gone; the AI chat a hand-off carries is a summary card for
// the team, not the customer's words; the lines of a live chat are bubbles, grouped by sender within a minute, and the
// first email after them says the conversation went on by email. Part of the presence-view chunk.

const text = {
  waitingNow: 'Waiting now',
  waitingFor: (minutes: number) => (minutes < 60 ? `Waiting ${minutes} min` : `Waiting ${Math.floor(minutes / 60)} h`),
  waitingSince: (time: string) => `Waiting in the live chat since ${time}`,
  waitingWords: (minutes: number) => (minutes < 1 ? 'Waiting in the live chat now' : `Waiting in the live chat, ${minutes} ${minutes === 1 ? 'minute' : 'minutes'}`),
  live: 'Live',
  liveTip: 'Live chat: the visitor is on the page',
  isWaiting: (name: string, minutes: number) => `${name} is waiting in the chat · ${minutes < 1 ? 'now' : `${minutes} min`}`,
  isHere: (name: string) => `${name} is in the chat`,
  isTyping: (name: string) => `${name} is typing…`,
  answeredBy: (name: string) => ` · Answered by ${name}`,
  left: (name: string, minutes: number) => `${name} left ${minutes < 1 ? 'just now' : `${minutes} min ago`}`,
  ended: (time: string) => `Chat ended at ${time}`,
  byEmail: (email: string) => ` · Replies go by email to ${email}`,
  noEmail: ' · No email: replies reach only an open chat',
  summary: 'Help chat summary',
  helpChat: 'Help chat',
  onlyTeam: 'Only your team sees this',
  question: 'Question',
  article: 'Asked about',
  articles: 'Articles the AI gave',
  asked: (time: string) => `Asked for a person at ${time}`,
  show: (count: number) => `Show AI chat (${count} messages)`,
  hide: 'Hide AI chat',
  sinceLast: 'Since the last hand-off',
  customer: 'Customer',
  ai: 'AI',
  transcript: 'Open chat transcript',
  started: 'Live chat started',
  joined: (name: string) => `${name} joined the chat`,
  endedEvent: 'Chat ended',
  continued: 'Continued by email',
  inChat: 'In chat · not seen yet',
  seen: 'Seen in chat',
  notSeen: 'Not seen in chat · Sent by email',
  sentByEmail: 'Sent by email',
  sendingByEmail: 'Sending by email',
  notDelivered: 'Not delivered · no email',
  leftWithout: 'The visitor left without an email. Retry once they give one.',
  givenSince: 'The visitor has given an email since.',
  failed: 'Delivery failed',
  retry: 'Retry',
  reasons: { visitor_left: 'visitor left', files: 'has files', cc: 'has Cc', not_live: '', not_seen: '' } as Record<string, string>,
  teammate: 'A teammate',
  filesByEmail: 'Files or Cc send this reply by email.',
};

const minutesSince = (value: string | null | undefined, now: Date) => (value ? Math.max(0, Math.floor((now.getTime() - Date.parse(value)) / 60_000)) : 0);
const timeOf = (value: string, timezone: string) => formatListTime(value, timezone);

// LiveMark stands first on a row's excerpt line: Waiting 2 min while nobody answered the visitor, Live while someone
// did and the visitor is still on the page; nothing once they left. Words and an icon, never a colour.
export function LiveMark({ conversationId, timezone }: { conversationId: string; timezone: string }) {
  const chat = useLiveChat(conversationId);
  const now = useMinuteNow();
  if (!chat) return null;
  const waiting = chat.state === 'waiting' || (chat.state === 'email' && chat.visitor.here && !chat.answered_by);
  if (!waiting && !(chat.state === 'live' && chat.visitor.here)) return null;
  const since = chat.waiting_since ?? chat.requested_at;
  const minutes = minutesSince(since, now);
  return <>
    <span className="live-mark" data-state={waiting ? 'waiting' : 'live'} data-tip={waiting ? text.waitingSince(timeOf(since, timezone)) : text.liveTip} aria-hidden="true">
      <ChatIcon />{waiting ? (minutes < 1 ? text.waitingNow : text.waitingFor(minutes)) : text.live}</span>
    <span className="sr-only">{waiting ? text.waitingWords(minutes) : text.liveTip}. </span>
  </>;
}

// FilesGoByEmail stands under the reply box while the visitor is in the live chat and the reply carries files or
// copies, which a chat cannot: that reply goes by email.
export function FilesGoByEmail({ conversationId }: { conversationId: string }) {
  const chat = useLiveChat(conversationId);
  return chat?.visitor.here && chat.state !== 'ended' ? <p className="muted-copy">{text.filesByEmail}</p> : null;
}

// UnlessInLiveChat shows what it holds except while the conversation's visitor is in the live chat.
export function UnlessInLiveChat({ conversationId, children }: { conversationId: string; children: ReactNode }) {
  const chat = useLiveChat(conversationId);
  return chat && chat.state !== 'ended' && chat.visitor.here ? null : <>{children}</>;
}

// The trial refuses the email that would continue the chat: read from the conversation the inbox already holds, never
// asked for here. A screen drawn without the app's query client knows of none.
const noQueries = new QueryClient();
const useRefused = (id: string) => Boolean(useQuery<Conversation>({ queryKey: ['conversations', 'one', id], queryFn: skipToken },
  useContext(QueryClientContext) ?? noQueries).data?.trial_reply_refusal);

// LiveChatLine says under the open conversation's title where the visitor is, so the person knows before typing
// whether the reply goes into the chat or by email (or nowhere, without an address). Read out only when it changes.
export function LiveChatLine({ conversationId, timezone }: { conversationId: string; timezone: string }) {
  const chat = useLiveChat(conversationId);
  const refused = useRefused(conversationId);
  // While the visitor is here the line looks again every few seconds: typing fades, a chat that stopped asking is
  // gone, the minutes since they left count up, all without waiting for the server's next answer.
  const now = useSeconds(Boolean(chat && chat.state !== 'ended'));
  const line = chat ? sentence(fresh(chat, now.getTime()), timezone, now, refused) : undefined;
  // The minutes count up every minute; only a change of state is read out.
  const [said, setSaid] = useState<{ state?: string; words: string }>({ words: '' });
  if (line && line.state !== said.state) setSaid({ state: line.state, words: line.words });
  if (!line) return null;
  return <>
    <p className="live-line" data-state={line.state} data-urgent={line.urgent || undefined}>
      {line.state === 'typing' ? <span className="live-dots" aria-hidden="true"><i /><i /><i /></span> : line.icon}<span>{line.words}</span></p>
    <span className="sr-only" aria-live="polite">{said.words}</span>
  </>;
}

// The server counts a visitor here while their chat asked in the last 40 seconds, and says typing for a few seconds;
// between its answers the line ages what it heard by itself.
const hereFor = 40_000;
const typingFor = 6_000;
function fresh(chat: LiveChat, now: number): LiveChat {
  const typing = chat.visitor.typing && now - liveChatsHeardAt() < typingFor;
  // seen_at is the server's clock: compared with the server's time now, so a browser clock that is off says nothing wrong.
  const here = chat.visitor.here && (!chat.visitor.seen_at || serverNow() - Date.parse(chat.visitor.seen_at) < hereFor);
  return typing === chat.visitor.typing && here === chat.visitor.here ? chat : { ...chat, visitor: { ...chat.visitor, typing, here } };
}

const tickMs = 5_000;
// useSeconds draws again every 5 seconds while on, and returns the time of the drawing.
function useSeconds(on: boolean): Date {
  const [, setTick] = useState(0);
  useEffect(() => {
    if (!on) return;
    const timer = setInterval(() => setTick((tick) => tick + 1), tickMs);
    return () => clearInterval(timer);
  }, [on]);
  return new Date();
}

function sentence(chat: LiveChat, timezone: string, now: Date, refused: boolean) {
  const name = chat.contact.name;
  const answered = chat.answered_by ? text.answeredBy(chat.answered_by.name) : '';
  const after = refused ? '' : chat.contact.email ? text.byEmail(chat.contact.email) : text.noEmail;
  if (chat.state === 'ended') return { state: 'ended', icon: <CheckCircleIcon />, urgent: !chat.contact.email, words: text.ended(timeOf(chat.ended_at ?? chat.requested_at, timezone)) + after };
  if (!chat.visitor.here) return { state: 'left', icon: <ClockIcon />, urgent: !chat.contact.email, words: text.left(name, minutesSince(chat.visitor.seen_at ?? chat.requested_at, now)) + after };
  if (chat.visitor.typing) return { state: 'typing', icon: null, urgent: true, words: text.isTyping(name) + answered };
  if (!chat.answered_by) return { state: 'waiting', icon: <ChatIcon />, urgent: true, words: text.isWaiting(name, minutesSince(chat.waiting_since ?? chat.requested_at, now)) };
  return { state: 'here', icon: <ChatIcon />, urgent: false, words: text.isHere(name) + answered };
}

type Handoff = NonNullable<NonNullable<Message['channel_meta']>['handoff']>;

// handoffOf reads the AI chat a help chat hand-off carries, ignoring what is not the shape this app knows.
export function handoffOf(item: Message): Handoff | undefined {
  const handoff = item.kind === 'incoming' ? item.channel_meta?.handoff : undefined;
  return handoff && Array.isArray(handoff.turns) && Array.isArray(handoff.sources) ? handoff : undefined;
}

// HandoffSummary is the team's card above the customer's words: what they asked, the articles the AI gave, when
// they asked for a person, and the AI chat folded behind a button. A chat of one question and its answer is one
// line to unfold; a hand-off with no AI answer has nothing to show.
export function HandoffSummary({ item, timezone, conversationId }: { item: Message; timezone: string; conversationId: string }) {
  const handoff = handoffOf(item);
  const [open, setOpen] = useState(false);
  const turnsId = useId();
  if (!handoff || !handoff.turns.some((turn) => turn.from === 'ai')) return null;
  const count = handoff.turns.length;
  const toggle = <button type="button" className="message-event-row" aria-expanded={open} aria-controls={turnsId} onClick={() => setOpen(!open)}>
    <span className="message-event-chevron" aria-hidden="true">›</span>{open ? text.hide : text.show(count)}</button>;
  const turns = open && <ol className="handoff-turns" id={turnsId}>{handoff.since_last && <li className="handoff-since">{text.sinceLast}</li>}
    {handoff.turns.map((turn, index) => <li key={index}><b>{turn.from === 'ai' ? text.ai : text.customer}</b>
      {turn.from === 'ai' ? <MarkdownBody text={turn.text} /> : <PlainTextBody text={turn.text} keepBreaks />}</li>)}</ol>;
  if (count <= 2) return <div className="message-event handoff-one">{toggle}{turns}</div>;
  const sources = handoff.sources.filter((source) => source.title);
  return (
    <section className="message message-note handoff-summary" aria-label={text.summary}>
      <header className="message-meta"><Avatar name={text.helpChat} />
        <div className="message-byline"><span className="message-author">{text.summary}</span><span className="message-kind"><LockIcon />{text.onlyTeam}</span></div>
        <time dateTime={item.created_at} title={stampTitle(item.created_at, timezone)}>{formatDate(item.created_at, timezone)}</time></header>
      <dl>
        {handoff.question && <><dt>{text.question}</dt><dd>{handoff.question}</dd></>}
        {handoff.article && <><dt>{text.article}</dt><dd><a href={teamLink(handoff.article.url)} target="_blank" rel={teamRel}>{handoff.article.title}</a></dd></>}
        {sources.length > 0 && <><dt>{text.articles}</dt><dd><ul>{sources.map((source, index) => <li key={index}>
          {source.url ? <a href={teamLink(source.url)} target="_blank" rel={teamRel}>{source.title}</a> : source.title}</li>)}</ul></dd></>}
      </dl>
      <p className="asked">{text.asked(timeOf(item.created_at, timezone))}</p>
      <div className="handoff-foot">{toggle}<a href={`/settings/ai/conversations/${conversationId}/chat`}>{text.transcript}</a></div>
      {turns}
    </section>
  );
}

// ChatDeliveryStatus says where a help chat reply went: into the open chat (seen or not yet), by email and why, or
// nowhere because the visitor left without an address, with Retry once they gave one.
export function ChatDeliveryStatus({ item, onRetry }: { item: Message; onRetry?: (messageId: string) => void }) {
  const delivery = item.delivery;
  if (!delivery) return null;
  if (delivery.simulated) return <div className="message-envelope"><span className="badge badge-delivery-sent" title="Reached nobody: this is a sandbox">Sent (sandbox)</span></div>;
  const { status, via, via_reason: reason, reason_code: code } = delivery;
  const retry = delivery.retryable === true && <button type="button" className="link-action" onClick={() => onRetry?.(item.id)}>{text.retry}</button>;
  if (status === 'failed') {
    if (code === 'no_recipient') return <div className="message-envelope"><span className="badge badge-delivery-queued">{text.notDelivered}</span>
      <span className="delivery-reason">{delivery.retryable ? text.givenSince : text.leftWithout}</span>{retry}</div>;
    return <div className="message-envelope"><span className="badge badge-delivery-failed" title={delivery.last_error ?? undefined}>{text.failed}</span>
      {delivery.last_error && <span className="delivery-reason">{delivery.last_error}</span>}{delivery.retryable !== false && <button type="button" className="link-action" onClick={() => onRetry?.(item.id)}>{text.retry}</button>}</div>;
  }
  const words = via === 'chat' ? (status === 'sent' ? text.seen : text.inChat)
    : status !== 'sent' ? text.sendingByEmail : reason === 'not_seen' ? text.notSeen : text.sentByEmail;
  const why = via === 'email' && reason ? text.reasons[reason] : '';
  return <div className="message-envelope"><span className={`badge badge-delivery-${status === 'queued' && via === 'email' ? 'queued' : 'sent'}`}>{words}</span>
    {why && <span className="delivery-reason">{why}</span>}
    {status === 'sent' && delivery.last_error && <span className="delivery-reason">{delivery.last_error}</span>}</div>;
}

// A line of the live chat: the visitor's own (a live line, or the words of a hand-off that went on in the chat), or a
// reply that went into the chat.
const isChatLine = (item: Message) => item.channel_meta?.live === true || (item.kind === 'outgoing' && item.delivery?.via === 'chat');
const groupWithin = 60_000;

interface ChatTimelineProps {
  items: Message[];
  conversationId: string;
  // The customer's name, for their lines (a chat line carries no author of its own).
  contactName: string;
  timezone: string;
  // The timeline's own card for a message (email, note, notice), with what the timeline puts around it.
  card: (item: Message, index: number) => ReactNode;
  // What the timeline puts before and after the message at an index (a status line, a triage card).
  before: (index: number) => ReactNode;
  after: (index: number) => ReactNode;
  menu?: (item: Message) => ReactNode;
  onRetryDelivery?: (messageId: string) => void;
}

type Block = { kind: 'card'; index: number } | { kind: 'event'; key: string; icon: ReactNode; words: string; at: string }
  | { kind: 'group'; side: 'customer' | 'team'; name: string; indexes: number[] };

// ChatTimeline lays out a help chat conversation: chat lines as bubbles, every other message as its card.
export function ChatTimeline({ items, conversationId, contactName, timezone, card, before, after, menu, onRetryDelivery }: ChatTimelineProps) {
  const chat = useLiveChat(conversationId);
  const blocks = layout(items, chat, contactName);
  return <>{blocks.map((block) => {
    if (block.kind === 'card') {
      const item = items[block.index];
      return <Fragment key={item.id}>{handoffOf(item) && <HandoffSummary item={item} timezone={timezone} conversationId={conversationId} />}{card(item, block.index)}</Fragment>;
    }
    if (block.kind === 'event') return <p key={block.key} className="status-event">{block.icon}<span>{block.words}</span>
      <time dateTime={block.at} title={stampTitle(block.at, timezone)}>{timeOf(block.at, timezone)}</time></p>;
    const first = items[block.indexes[0]];
    const last = items[block.indexes[block.indexes.length - 1]];
    return <Fragment key={first.id}>
      {block.indexes.map((index) => <Fragment key={index}>{before(index)}</Fragment>)}
      {handoffOf(first) && <HandoffSummary item={first} timezone={timezone} conversationId={conversationId} />}
      <div className="chat-group" data-side={block.side} id={`message-${first.id}`}>
        <div className="chat-group-meta">{block.side === 'customer' && <Avatar name={block.name} size="xs" />}<strong>{block.name}</strong>
          <time dateTime={first.created_at} title={stampTitle(first.created_at, timezone)}>{timeOf(first.created_at, timezone)}</time>
          {block.side === 'team' && <Avatar name={block.name} size="xs" />}</div>
        {block.indexes.map((index) => {
          const item = items[index];
          return <div className="chat-line" key={item.id} id={item.id === first.id ? undefined : `message-${item.id}`} data-message-id={item.id}>
            <div className="chat-bubble" title={stampTitle(item.created_at, timezone)}>
              {item.kind === 'incoming' ? <PlainTextBody text={item.body} keepBreaks /> : <MarkdownBody text={item.body} />}
              <time className="sr-only" dateTime={item.created_at}>{formatDate(item.created_at, timezone)}</time></div>
            {menu?.(item)}</div>;
        })}
        {last.kind === 'outgoing' && <ChatDeliveryStatus item={last} onRetry={onRetryDelivery} />}
      </div>
      {block.indexes.map((index) => <Fragment key={index}>{after(index)}</Fragment>)}
    </Fragment>;
  })}</>;
}

function layout(items: Message[], chat: LiveChat | undefined, contactName: string): Block[] {
  let lastHandoff = -1;
  items.forEach((item, index) => { if (handoffOf(item)) lastHandoff = index; });
  // A hand-off's words are a chat line when the chat went on after it: a later line, or the live chat still on.
  const chatLike = items.map((item, index) => {
    if (isChatLine(item)) return true;
    if (!handoffOf(item)) return false;
    const next = items.slice(index + 1).find((later) => later.kind !== 'note');
    return next ? isChatLine(next) : index === lastHandoff && chat !== undefined && chat.state !== 'ended';
  });
  const blocks: Block[] = [];
  const joined = new Set<string>();
  let inChat = false;
  let group: Extract<Block, { kind: 'group' }> | undefined;
  items.forEach((item, index) => {
    if (!chatLike[index]) {
      group = undefined;
      // The first email after a stretch of chat says the conversation went on by email.
      if (inChat && item.kind !== 'note') {
        blocks.push({ kind: 'event', key: `email-${item.id}`, icon: <MailIcon />, words: text.continued, at: item.created_at });
        inChat = false;
      }
      blocks.push({ kind: 'card', index });
      return;
    }
    if (!inChat) blocks.push({ kind: 'event', key: `start-${item.id}`, icon: <ChatIcon />, words: text.started, at: item.created_at });
    inChat = true;
    const side = item.kind === 'incoming' ? 'customer' : 'team';
    const name = item.author_name ?? (side === 'team' ? text.teammate : chat?.contact.name ?? contactName);
    if (side === 'team' && !joined.has(name)) {
      joined.add(name);
      blocks.push({ kind: 'event', key: `joined-${item.id}`, icon: <ChatIcon />, words: text.joined(name), at: item.created_at });
      group = undefined;
    }
    const previous = group && items[group.indexes[group.indexes.length - 1]];
    // A hand-off (its summary stands above it) starts a group; so does a line more than a minute after the last.
    if (group && previous && group.side === side && group.name === name && !handoffOf(item)
      && Date.parse(item.created_at) - Date.parse(previous.created_at) <= groupWithin) {
      group.indexes.push(index);
      return;
    }
    group = { kind: 'group', side, name, indexes: [index] };
    blocks.push(group);
  });
  if (chat?.state === 'ended' && chat.ended_at) {
    const at = Date.parse(chat.ended_at);
    const place = blocks.findIndex((block) => block.kind !== 'event' && Date.parse(items[block.kind === 'card' ? block.index : block.indexes[0]].created_at) > at);
    const ended: Block = { kind: 'event', key: 'ended', icon: <CheckCircleIcon />, words: text.endedEvent, at: chat.ended_at };
    if (place === -1) blocks.push(ended); else blocks.splice(place, 0, ended);
  }
  return blocks;
}
