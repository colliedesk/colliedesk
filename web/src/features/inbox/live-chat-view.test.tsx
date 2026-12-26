import { QueryClient, QueryClientProvider, useQuery } from '@tanstack/react-query';
import { act, fireEvent, render, screen, within, waitFor } from '@testing-library/react';
import { afterEach, beforeAll, beforeEach, expect, test, vi } from 'vitest';
import type { Conversation, Message } from '../../api/schemas';
import { ConversationList } from './conversation-list';
import { OriginValues } from './fields/conversation-fields';
import { setLiveChats } from './live-chat-store';
import type { LiveChat } from './live-chats';
import { presenceViewPart } from './presence-part';
import { markdownPart } from './markdown-body';
import { LiveChatLine, UnlessInLiveChat } from './presence-view';
import { TimelinePanel } from './timeline-panel';

// The app side of a live chat (#124), at the components the inbox draws: the list's mark, the line under the open
// conversation's title, the hand-off summary card, chat bubbles and where each reply went.

const conversationId = '11111111-1111-4111-8111-111111111111';
const base = { reply_number: null, conversation_id: conversationId, author_agent_id: null, author_name: null, body_html: null, origin: null,
  attachments: [], cc: [], delivery: null, email: null, agent_token: null, ai_draft_id: null, ai_draft_outcome: null, ai_draft_source: null, drafted_by: null, agent_request_id: null };
let next = 0;
const uuid = () => `22222222-2222-4222-8222-${String(++next).padStart(12, '0')}`;
const visitorLine = (body: string, at: string, meta: Message['channel_meta'] = { live: true }): Message => ({ ...base, id: uuid(), kind: 'incoming', body, created_at: at, channel_meta: meta });
const reply = (body: string, at: string, delivery: Partial<NonNullable<Message['delivery']>> = {}): Message => ({
  ...base, id: uuid(), kind: 'outgoing', body, created_at: at, author_name: 'Linh Tran', author_agent_id: '33333333-3333-4333-8333-333333333333',
  delivery: { status: 'sent', simulated: false, attempts: 1, last_error: null, sent_at: at, via: 'chat', via_reason: null, ...delivery },
});
const handoff = {
  question: 'The reset link in the email expired before I could use it.', article: null, since_last: false,
  sources: [{ title: 'Reset your password', url: 'https://help.example/articles/reset' }, { title: 'Change your email', url: 'https://help.example/articles/email' }],
  turns: [{ from: 'customer' as const, text: 'How do I reset my password?' }, { from: 'ai' as const, text: 'Open **Settings** and choose Reset password.' },
    { from: 'customer' as const, text: 'The link expired.' }, { from: 'ai' as const, text: 'You can talk to a person.' }],
};

const chat = (extra: Partial<LiveChat> = {}): LiveChat => ({
  conversation_id: conversationId, number: 42, subject: 'The reset link expired', channel_id: '44444444-4444-4444-8444-444444444444',
  contact: { id: '55555555-5555-4555-8555-555555555555', name: 'Ana Nguyen', email: 'ana@example.com' }, state: 'waiting',
  requested_at: '2026-11-29T10:00:00Z', waiting_since: '2026-11-29T10:00:00Z', answered_by: null, answered_at: null, ended_at: null,
  visitor: { here: true, typing: false, seen_at: '2026-11-29T10:01:50Z' }, latest_reply_number: 0, lines: [], ...extra,
});

const conversation = (extra: Partial<Conversation> = {}) => ({
  id: conversationId, subject: 'The reset link expired', contact_name: 'Ana Nguyen', contact_id: '55555555-5555-4555-8555-555555555555', channel: 'help_chat',
  status: 'open', priority: 'normal', assignee_id: null, tags: [], created_at: '2026-11-29T10:00:00Z', updated_at: '2026-11-29T10:00:00Z',
  latest_customer_message: { excerpt: 'The reset link in the email expired', created_at: '2026-11-29T10:00:00Z' }, ...extra,
}) as unknown as Conversation;

beforeAll(async () => {
  presenceViewPart.preload();
  markdownPart.preload();
  await import('./presence-view');
  await import('./markdown-render');
});
beforeEach(() => { vi.useFakeTimers({ toFake: ['Date'] }); vi.setSystemTime(new Date('2026-11-29T10:02:10Z')); });
afterEach(() => { act(() => setLiveChats([])); vi.useRealTimers(); });

test('the list marks a waiting visitor in minutes, a live one, and nobody who left', () => {
  const list = (live: LiveChat) => {
    act(() => setLiveChats([live]));
    return render(<ConversationList items={[conversation()]} timezone="UTC" page={1} hasNextPage={false} />);
  };
  let view = list(chat());
  expect(view.container.querySelector('.live-mark')).toHaveTextContent('Waiting 2 min');
  expect(view.container.querySelector('.live-mark')).toHaveAttribute('data-state', 'waiting');
  expect(view.container.querySelector('.live-mark')).toHaveAttribute('data-tip', 'Waiting in the live chat since 10:00 AM');
  expect(screen.getByText('Waiting in the live chat, 2 minutes.', { exact: false })).toHaveClass('sr-only');
  view.unmount();
  view = list(chat({ waiting_since: '2026-11-29T10:01:40Z' }));
  expect(view.container.querySelector('.live-mark')).toHaveTextContent('Waiting now');
  view.unmount();
  view = list(chat({ state: 'live', waiting_since: null, answered_by: { id: '33333333-3333-4333-8333-333333333333', name: 'Linh Tran' } }));
  expect(view.container.querySelector('.live-mark')).toHaveTextContent('Live');
  view.unmount();
  view = list(chat({ state: 'live', visitor: { here: false, typing: false, seen_at: '2026-11-29T10:00:30Z' } }));
  expect(view.container.querySelector('.live-mark')).toBeNull();
  // The excerpt stays after the mark.
  expect(view.container.querySelector('.row-excerpt')).toHaveTextContent('The reset link in the email expired');
});

test('says the visitor is here, typing, left with the email, or ended', () => {
  const linh = { id: '33333333-3333-4333-8333-333333333333', name: 'Linh Tran' };
  const line = (live: LiveChat) => {
    act(() => setLiveChats([live]));
    const view = render(<LiveChatLine conversationId={conversationId} timezone="UTC" />);
    const words = view.container.querySelector('.live-line');
    const urgent = words?.hasAttribute('data-urgent');
    view.unmount();
    return { words: words?.textContent, urgent };
  };
  expect(line(chat())).toEqual({ words: 'Ana Nguyen is waiting in the chat · 2 min', urgent: true });
  expect(line(chat({ state: 'live', answered_by: linh, visitor: { here: true, typing: true, seen_at: null } }))).toEqual({ words: 'Ana Nguyen is typing… · Answered by Linh Tran', urgent: true });
  expect(line(chat({ state: 'live', answered_by: linh, visitor: { here: false, typing: false, seen_at: '2026-11-29T09:59:00Z' } })))
    .toEqual({ words: 'Ana Nguyen left 3 min ago · Replies go by email to ana@example.com', urgent: false });
  expect(line(chat({ state: 'live', answered_by: linh, contact: { ...chat().contact, email: null }, visitor: { here: false, typing: false, seen_at: '2026-11-29T09:59:00Z' } })))
    .toEqual({ words: 'Ana Nguyen left 3 min ago · No email: replies reach only an open chat', urgent: true });
  expect(line(chat({ state: 'ended', ended_at: '2026-11-29T10:01:00Z', contact: { ...chat().contact, email: null } })))
    .toEqual({ words: 'Chat ended at 10:01 AM · No email: replies reach only an open chat', urgent: true });
});

test('it does not say replies go by email while the trial refuses them', async () => {
  const client = new QueryClient();
  act(() => setLiveChats([chat({ state: 'live', visitor: { here: false, typing: false, seen_at: '2026-11-29T09:59:00Z' } })]));
  render(<QueryClientProvider client={client}><LiveChatLine conversationId={conversationId} timezone="UTC" /></QueryClientProvider>);
  const line = () => document.querySelector('.live-line')?.textContent;
  expect(line()).toBe('Ana Nguyen left 3 min ago · Replies go by email to ana@example.com');
  act(() => { client.setQueryData(['conversations', 'one', conversationId], { id: conversationId, trial_reply_refusal: { code: 'trial_outbound_restricted' } }); });
  await waitFor(() => expect(line()).toBe('Ana Nguyen left 3 min ago'));
  act(() => { client.setQueryData(['conversations', 'one', conversationId], { id: conversationId, trial_reply_refusal: null }); });
  await waitFor(() => expect(line()).toBe('Ana Nguyen left 3 min ago · Replies go by email to ana@example.com'));
});

test('the parts that only look at the open conversation leave it readable: it is read again at once when a visitor leaves', async () => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } });
  const key = ['conversations', 'one', conversationId];
  const read = vi.fn(async () => ({ id: conversationId, trial_reply_refusal: null }));
  function Page() { useQuery({ queryKey: key, queryFn: read }); return null; }
  act(() => setLiveChats([chat()]));
  const parts = (count: number) => <QueryClientProvider client={client}><Page />{count > 0 && <LiveChatLine conversationId={conversationId} timezone="UTC" />}
    {count > 1 && <OriginValues id={conversationId} />}</QueryClientProvider>;
  const view = render(parts(0));
  await waitFor(() => expect(read).toHaveBeenCalledTimes(1));
  for (const count of [1, 2]) {
    view.rerender(parts(count));
    // The line draws by itself between two draws of the page.
    act(() => setLiveChats([chat({ visitor: { here: true, typing: count === 1, seen_at: null } })]));
    await act(async () => { await client.invalidateQueries({ queryKey: key }); });
    expect(client.getQueryState(key)?.error).toBeNull();
    expect(read).toHaveBeenCalledTimes(1 + count);
  }
});

test('the line ages by itself between answers: typing fades, a visitor who stopped asking has left, the minutes count up', async () => {
  vi.useFakeTimers({ toFake: ['Date', 'setInterval', 'clearInterval'] });
  vi.setSystemTime(new Date('2026-11-29T10:02:10Z'));
  const linh = { id: '33333333-3333-4333-8333-333333333333', name: 'Linh Tran' };
  act(() => setLiveChats([chat({ state: 'live', answered_by: linh, visitor: { here: true, typing: true, seen_at: '2026-11-29T10:02:05Z' } })]));
  render(<LiveChatLine conversationId={conversationId} timezone="UTC" />);
  expect(document.querySelector('.live-line')).toHaveTextContent('Ana Nguyen is typing… · Answered by Linh Tran');
  act(() => { vi.advanceTimersByTime(10_000); });
  expect(document.querySelector('.live-line')).toHaveTextContent('Ana Nguyen is in the chat · Answered by Linh Tran');
  act(() => { vi.advanceTimersByTime(40_000); });
  expect(document.querySelector('.live-line')).toHaveTextContent('Ana Nguyen left just now · Replies go by email to ana@example.com');
  act(() => { vi.advanceTimersByTime(60_000); });
  expect(document.querySelector('.live-line')).toHaveTextContent('Ana Nguyen left 1 min ago');
});

test('a browser clock that runs ahead of the server never shows a visitor who is here as gone', () => {
  vi.useFakeTimers({ toFake: ['Date', 'setInterval', 'clearInterval'] });
  // This browser runs 5 minutes ahead: the server's now is 10:02:10, its own 10:07:10.
  vi.setSystemTime(new Date('2026-11-29T10:07:10Z'));
  act(() => setLiveChats([chat({ visitor: { here: true, typing: false, seen_at: '2026-11-29T10:02:05Z' } })], '2026-11-29T10:02:10Z'));
  render(<LiveChatLine conversationId={conversationId} timezone="UTC" />);
  expect(document.querySelector('.live-line')).toHaveTextContent(/is waiting in the chat/);
});

test('names who answered', () => {
  act(() => setLiveChats([chat({ state: 'live', answered_by: { id: '33333333-3333-4333-8333-333333333333', name: 'Bartholomew Montgomery-Fitzgerald Ashworth III' } })]));
  render(<LiveChatLine conversationId={conversationId} timezone="UTC" />);
  expect(document.querySelector('.live-line')).toHaveTextContent('Ana Nguyen is in the chat · Answered by Bartholomew Montgomery-Fitzgerald Ashworth III');
  expect(document.querySelector('[aria-live="polite"]')).toHaveTextContent('Ana Nguyen is in the chat');
});

test('the article the customer asked from opens on the help center as the team\'s preview, not as a reader\'s view', () => {
  const words = visitorLine('The reset link in the email expired before I could use it.', '2026-11-29T10:00:00Z',
    { handoff: { ...handoff, article: { title: 'Reset your password', url: 'https://help.example/a/7-reset-your-password' } } });
  render(<TimelinePanel conversation={conversation()} items={[words]} timezone="UTC" />);
  const card = screen.getByRole('region', { name: 'Help chat summary' });
  const article = within(card).getByText('Asked about').nextElementSibling!;
  const link = within(article as HTMLElement).getByRole('link', { name: 'Reset your password' });
  expect(link).toHaveAttribute('href', 'https://help.example/a/7-reset-your-password?colliedesk_team=1');
  expect(link).toHaveAttribute('rel', 'noopener');
});

test('the summary note shows the question and articles and folds the AI chat', () => {
  const words = visitorLine('The reset link in the email expired before I could use it.', '2026-11-29T10:00:00Z', { handoff });
  render(<TimelinePanel conversation={conversation()} items={[words]} timezone="UTC" />);
  const card = screen.getByRole('region', { name: 'Help chat summary' });
  expect(within(card).getByText('Only your team sees this')).toBeInTheDocument();
  expect(within(card).getByText('Question').nextElementSibling).toHaveTextContent(handoff.question);
  // The articles the AI cited open on the help center as the team's preview, not as a reader's view.
  const cited = within(card).getByRole('link', { name: 'Reset your password' });
  expect(cited).toHaveAttribute('href', 'https://help.example/articles/reset?colliedesk_team=1');
  expect(cited).toHaveAttribute('rel', 'noopener');
  expect(within(card).getByText('Asked for a person at 10:00 AM')).toBeInTheDocument();
  const toggle = within(card).getByRole('button', { name: 'Show AI chat (4 messages)' });
  expect(toggle).toHaveAttribute('aria-expanded', 'false');
  expect(card.querySelector('.handoff-turns')).toBeNull();
  fireEvent.click(toggle);
  expect(within(card).getByRole('button', { name: 'Hide AI chat' })).toHaveAttribute('aria-expanded', 'true');
  const turns = card.querySelectorAll('.handoff-turns li');
  expect([...turns].map((turn) => turn.querySelector('b')?.textContent)).toEqual(['Customer', 'AI', 'Customer', 'AI']);
  // The AI's markdown is not shown raw.
  expect(turns[1].textContent).not.toContain('**');
  // The customer's words are their own message, not the transcript.
  expect(screen.getAllByText(handoff.question).length).toBeGreaterThanOrEqual(2);
});

test('a chat of one question is one line to unfold, and a hand-off without the AI has no summary', () => {
  const one = visitorLine('Asked for a person', '2026-11-29T10:00:00Z', { handoff: { ...handoff, turns: handoff.turns.slice(0, 2) } });
  const { unmount } = render(<TimelinePanel conversation={conversation()} items={[one]} timezone="UTC" />);
  expect(screen.queryByRole('region', { name: 'Help chat summary' })).toBeNull();
  expect(screen.getByRole('button', { name: 'Show AI chat (2 messages)' })).toBeInTheDocument();
  unmount();
  const none = visitorLine('Hello?', '2026-11-29T10:00:00Z', { handoff: { ...handoff, question: null, sources: [], turns: [] } });
  render(<TimelinePanel conversation={conversation()} items={[none]} timezone="UTC" />);
  expect(screen.queryByRole('button', { name: /Show AI chat/ })).toBeNull();
});

test('a chat conversation shows bubbles and switches to cards at the first email', () => {
  const items = [
    visitorLine('The reset link expired.', '2026-11-29T10:00:00Z', { handoff }),
    visitorLine('Can someone send a new one?', '2026-11-29T10:00:30Z'),
    reply('Hi Ana! The link lasts 30 minutes.', '2026-11-29T10:01:00Z'),
    reply('I just sent you a new one.', '2026-11-29T10:01:20Z', { status: 'queued', sent_at: null }),
    reply('In case it did not arrive, here is what to check.', '2026-11-29T10:20:00Z', { via: 'email', via_reason: 'visitor_left' }),
  ];
  render(<TimelinePanel conversation={conversation()} items={items} timezone="UTC" />);
  const groups = document.querySelectorAll('.chat-group');
  expect([...groups].map((group) => [group.getAttribute('data-side'), group.querySelectorAll('.chat-bubble').length])).toEqual([['customer', 2], ['team', 2]]);
  expect(groups[1].querySelector('.chat-group-meta')).toHaveTextContent('Linh Tran');
  // A visitor's line carries no author: the group is named after the contact.
  expect(groups[0].querySelector('.chat-group-meta strong')).toHaveTextContent('Ana Nguyen');
  // Where the last reply of the group went sits under it.
  expect(within(groups[1] as HTMLElement).getByText('In chat · not seen yet')).toBeInTheDocument();
  expect([...document.querySelectorAll('.status-event')].map((line) => line.querySelector('span')?.textContent)).toEqual(['Live chat started', 'Linh Tran joined the chat', 'Continued by email']);
  // The email reply is a card again, saying why it went by email.
  const card = screen.getByRole('article');
  expect(card).toHaveTextContent('In case it did not arrive');
  expect(within(card).getByText('Sent by email')).toBeInTheDocument();
  expect(within(card).getByText('visitor left')).toBeInTheDocument();
});

test('a reply nobody could receive says so, and offers Retry once the visitor gave an email', () => {
  const onRetry = vi.fn();
  const lost = reply('Are you still there?', '2026-11-29T10:05:00Z', { status: 'failed', via: 'email', reason_code: 'no_recipient', retryable: false, sent_at: null });
  const { unmount } = render(<TimelinePanel conversation={conversation()} items={[lost]} timezone="UTC" onRetryDelivery={onRetry} />);
  expect(screen.getByText('Not delivered · no email')).toBeInTheDocument();
  expect(screen.getByText('The visitor left without an email. Retry once they give one.')).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Retry' })).toBeNull();
  unmount();
  render(<TimelinePanel conversation={conversation()} items={[{ ...lost, delivery: { ...lost.delivery!, retryable: true } }]} timezone="UTC" onRetryDelivery={onRetry} />);
  fireEvent.click(screen.getByRole('button', { name: 'Retry' }));
  expect(onRetry).toHaveBeenCalledWith(lost.id);
});

test('a reply seen in the chat, or emailed after two minutes unseen, says so', () => {
  const seen = reply('Hi!', '2026-11-29T10:01:00Z');
  const late = reply('Hello?', '2026-11-29T10:03:00Z', { via: 'email', via_reason: 'not_seen' });
  render(<TimelinePanel conversation={conversation()} items={[seen, late]} timezone="UTC" />);
  expect(screen.getByText('Seen in chat')).toBeInTheDocument();
  expect(screen.getByText('Not seen in chat · Sent by email')).toBeInTheDocument();
});

test('the mailbox line under the reply box waits while the visitor is in the live chat', () => {
  const hint = () => render(<UnlessInLiveChat conversationId={conversationId}><p>mailbox</p></UnlessInLiveChat>);
  act(() => setLiveChats([chat()]));
  let view = hint();
  expect(view.queryByText('mailbox')).toBeNull();
  view.unmount();
  act(() => setLiveChats([chat({ visitor: { here: false, typing: false, seen_at: '2026-11-29T10:00:00Z' } })]));
  view = hint();
  expect(view.getByText('mailbox')).toBeInTheDocument();
  view.unmount();
  act(() => setLiveChats([]));
  expect(hint().getByText('mailbox')).toBeInTheDocument();
});
