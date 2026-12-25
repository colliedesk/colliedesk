import { fireEvent, render, screen, within } from '@testing-library/react';
import { beforeAll, expect, test, vi } from 'vitest';
import type { Conversation, Message, Satisfaction } from '../../api/schemas';
import { TimelinePanel } from './timeline-panel';
import { presenceViewPart } from './presence-part';
import { satisfactionPart } from './satisfaction-part';

// A conversation asked for a rating (docs/user/satisfaction.md): the header says the newest answer, and the timeline
// says each request where it happened, from its own chunk.
const conversationId = '11111111-1111-4111-8111-111111111111';
const base = { reply_number: null, conversation_id: conversationId, author_agent_id: null, author_name: null, body_html: null, origin: null,
  attachments: [], cc: [], delivery: null, email: null, agent_token: null, ai_draft_id: null, ai_draft_outcome: null, ai_draft_source: null, drafted_by: null, agent_request_id: null };
const survey: Satisfaction = { id: '44444444-4444-4444-8444-444444444444', state: 'sent', rating: null, comment: null, changed: false,
  created_at: '2026-11-20T09:00:00Z', due_at: '2026-11-20T10:00:00Z', sent_at: '2026-11-20T10:00:00Z', rated_at: null, expires_at: '2099-12-20T10:00:00Z',
  cancel_reason: null, cancelled_at: null, agent: { id: '99999999-9999-4999-8999-999999999999', name: 'Linh Nguyễn' }, message_id: '66666666-6666-4666-8666-666666666666' };
const question: Message = { ...base, id: '22222222-2222-4222-8222-222222222222', kind: 'incoming', body: 'I was charged twice.', created_at: '2026-11-20T08:00:00Z' };
const reply: Message = { ...base, id: '33333333-3333-4333-8333-333333333333', kind: 'outgoing', body: 'Refunded.', created_at: '2026-11-20T08:50:00Z' };
const request = (satisfaction: Satisfaction, id = survey.message_id ?? ''): Message => ({ ...base, id, kind: 'outgoing', notice_kind: 'satisfaction_survey',
  body: 'Your conversation “Refund” is resolved. How did we do?\n\nReply to this email if you still need help.', created_at: satisfaction.sent_at ?? satisfaction.due_at,
  delivery: { status: 'sent', simulated: false, attempts: 1, last_error: null, sent_at: satisfaction.sent_at }, satisfaction });
const later: Message = { ...base, id: '77777777-7777-4777-8777-777777777777', kind: 'incoming', body: 'Thanks', created_at: '2026-11-29T09:00:00Z' };
const conversation = (satisfaction: Satisfaction | null): Conversation => ({ latest_reply_number: 1, help_center: null, id: conversationId,
  contact_id: '88888888-8888-4888-8888-888888888888', contact_name: 'Ada Lovelace-Montgomery', subject: 'Refund', status: 'resolved', priority: 'normal',
  assignee_id: null, tags: [], channel: 'email', origin: null, created_at: '2026-11-20T08:00:00Z', updated_at: '2026-11-20T08:00:00Z', satisfaction });

beforeAll(async () => {
  presenceViewPart.preload();
  await import('./presence-view');
  await satisfactionPart.ready();
});

test('a request waiting to go says when, in the agent’s timezone, and the header shows no rating yet', () => {
  const waiting: Satisfaction = { ...survey, state: 'scheduled', sent_at: null, expires_at: null, message_id: null, due_at: '2026-11-20T10:00:00Z' };
  render(<TimelinePanel conversation={conversation(waiting)} items={[question, reply]} timezone="Europe/Berlin" />);
  expect(screen.getByText(/^Rating request goes to Ada Lovelace-Montgomery at /)).toHaveTextContent('Nov 20, 11:00 AM');
  expect(screen.getByRole('button', { name: 'About rating requests' })).toBeInTheDocument();
  expect(screen.queryByText(/^Rated /)).not.toBeInTheDocument();
});

test('a request sent is the channel’s message, named a rating request, and says how long its links work without showing them', () => {
  const notice = request(survey);
  render(<TimelinePanel conversation={{ ...conversation(survey), channel_ref: { id: 'c', type: 'email', name: 'Support email', enabled: true, deleted: false, replies_via: null } }}
    items={[question, reply, notice]} timezone="UTC" />);
  const article = screen.getAllByRole('article')[2];
  expect(within(article).getByText('Rating request · not a reply')).toBeInTheDocument();
  expect(within(article).getByText('Support email')).toBeInTheDocument();
  expect(within(article).getByText('No rating yet · the link works until Dec 20, 2099')).toBeInTheDocument();
  expect(within(article).getByRole('button', { name: 'About the links' })).toBeInTheDocument();
  expect(article.textContent).not.toMatch(/\/r\//);
});

test('a rating shows in the header as a mark and a word, opens its request, and the timeline keeps the comment’s lines', () => {
  const comment = 'The first reply came fast, thank you.\nBut the refund took 9 days.\n\nPlease fix the bank step.';
  const rated: Satisfaction = { ...survey, state: 'rated', rating: 'bad', comment, changed: true, rated_at: '2026-11-21T18:02:00Z' };
  render(<TimelinePanel conversation={conversation(rated)} items={[question, reply, request({ ...survey }), later]} timezone="UTC" />);
  const mark = screen.getByRole('link', { name: 'Ada Lovelace-Montgomery rated Bad on Nov 21 · open the rating' });
  expect(mark).toHaveTextContent('Rated Bad');
  expect(mark).toHaveAttribute('href', `#message-${survey.message_id}`);
  const target = document.getElementById(`message-${survey.message_id}`) as HTMLElement;
  target.scrollIntoView = vi.fn();
  fireEvent.click(mark);
  expect(target).toHaveFocus();
  // The conversation's newest request is fresher than its message: the line follows it, and the link line goes.
  expect(screen.getByText('Ada Lovelace-Montgomery rated Bad')).toBeInTheDocument();
  expect(screen.getByText('· changed from Good')).toBeInTheDocument();
  expect(screen.queryByText(/No rating yet/)).not.toBeInTheDocument();
  const block = document.querySelector('.satisfaction-comment') as HTMLElement;
  expect(block.textContent).toBe(comment);
  // The line stands before the customer's later message.
  const order = Array.from(document.querySelectorAll('.satisfaction-event, article')).map((node) => node.textContent ?? '');
  expect(order.findIndex((text) => text.includes('rated Bad'))).toBeLessThan(order.findIndex((text) => text.includes('Thanks')));
});

test('a long comment folds to four lines with Show more, and opens with Show less', () => {
  const rated: Satisfaction = { ...survey, state: 'rated', rating: 'good', comment: 'Line\n'.repeat(12), rated_at: '2026-11-21T18:02:00Z' };
  // jsdom lays nothing out: the clamped block reads as taller than its four lines.
  Object.defineProperty(HTMLElement.prototype, 'scrollHeight', { configurable: true, get: () => 240 });
  Object.defineProperty(HTMLElement.prototype, 'clientHeight', { configurable: true, get: () => 80 });
  try {
    render(<TimelinePanel conversation={conversation(rated)} items={[question, reply, request(rated)]} timezone="UTC" />);

    const more = screen.getByRole('button', { name: 'Show more' });
    expect(more).toHaveAttribute('aria-expanded', 'false');
    fireEvent.click(more);
    expect(screen.getByRole('button', { name: 'Show less' })).toHaveAttribute('aria-expanded', 'true');
    expect(document.querySelector('.satisfaction-comment')).not.toHaveAttribute('data-clamped');
    expect(screen.getByRole('link', { name: /rated Good/ })).toHaveTextContent('Rated Good');
  } finally {
    delete (HTMLElement.prototype as { scrollHeight?: number }).scrollHeight;
    delete (HTMLElement.prototype as { clientHeight?: number }).clientHeight;
  }
});

test('two requests each keep their answer; a cancelled newest one says why it was not sent', () => {
  const first: Satisfaction = { ...survey, state: 'rated', rating: 'good', rated_at: '2026-11-21T18:02:00Z' };
  const cancelled: Satisfaction = { ...survey, id: '55555555-5555-4555-8555-555555555555', state: 'cancelled', sent_at: null, expires_at: null, message_id: null,
    created_at: '2026-11-28T09:00:00Z', due_at: '2026-11-28T10:00:00Z', cancel_reason: 'reopened', cancelled_at: '2026-11-28T09:30:00Z' };
  render(<TimelinePanel conversation={conversation(cancelled)} items={[question, reply, request(first), later]} timezone="UTC" />);
  expect(screen.getByText('Ada Lovelace-Montgomery rated Good')).toBeInTheDocument();
  expect(screen.getByText('Rating request not sent: the conversation was reopened')).toBeInTheDocument();
  // The header follows the newest request, which has no rating.
  expect(screen.queryByRole('link', { name: /open the rating/ })).not.toBeInTheDocument();
});

test('a link that ended without an answer says so', () => {
  const ended: Satisfaction = { ...survey, expires_at: '2026-11-21T10:00:00Z' };
  render(<TimelinePanel conversation={conversation(ended)} items={[question, reply, request(ended)]} timezone="UTC" />);
  expect(screen.getByText('No rating · the link ended Nov 21')).toBeInTheDocument();
});

// A help chat conversation lays its chat lines out as bubbles (ChatTimeline, #124); the rating request is an email card
// among them, and its lines stand where they happened, as on an email conversation.
test('a help chat conversation keeps its rating request card, the link line under it and the rated line among the bubbles', () => {
  const chatLine = (id: string, kind: 'incoming' | 'outgoing', body: string, at: string): Message => ({ ...base, id, kind, body, created_at: at,
    ...(kind === 'incoming' ? { channel_meta: { live: true } } : { author_name: 'Linh Nguyễn', delivery: { status: 'sent', simulated: false, attempts: 1, last_error: null, sent_at: at, via: 'chat', via_reason: null } }) });
  const asked = chatLine('aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa', 'incoming', 'Where is my refund?', '2026-11-20T08:00:00Z');
  const answered = chatLine('bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb', 'outgoing', 'Refunded today.', '2026-11-20T08:00:30Z');
  const thanks = chatLine('cccccccc-cccc-4ccc-8ccc-cccccccccccc', 'incoming', 'Got it, thanks', '2026-11-29T09:00:00Z');
  const chat = { ...conversation(survey), channel: 'help_chat' } as Conversation;

  const { unmount } = render(<TimelinePanel conversation={chat} items={[asked, answered, request(survey)]} timezone="UTC" />);
  expect(document.querySelectorAll('.chat-group')).toHaveLength(2);
  const card = document.getElementById(`message-${survey.message_id}`) as HTMLElement;
  expect(within(card).getByText('Rating request · not a reply')).toBeInTheDocument();
  expect(screen.getByText('No rating yet · the link works until Dec 20, 2099')).toBeInTheDocument();
  unmount();

  const rated: Satisfaction = { ...survey, state: 'rated', rating: 'good', comment: 'Fast.', rated_at: '2026-11-21T18:02:00Z' };
  render(<TimelinePanel conversation={{ ...chat, satisfaction: rated }} items={[asked, answered, request(survey), thanks]} timezone="UTC" />);
  expect(screen.getByRole('link', { name: /rated Good/ })).toHaveTextContent('Rated Good');
  const order = Array.from(document.querySelectorAll('.satisfaction-event, article, .chat-line')).map((node) => node.textContent ?? '');
  const at = (words: string) => order.findIndex((text) => text.includes(words));
  expect(at('Rating request')).toBeLessThan(at('rated Good'));
  expect(at('rated Good')).toBeLessThan(at('Got it, thanks'));
});

test('a help chat conversation waiting to ask says so after its last bubble', () => {
  const line: Message = { ...base, id: 'dddddddd-dddd-4ddd-8ddd-dddddddddddd', kind: 'incoming', body: 'Bye', created_at: '2026-11-20T08:00:00Z', channel_meta: { live: true } };
  const waiting: Satisfaction = { ...survey, state: 'scheduled', sent_at: null, expires_at: null, message_id: null, created_at: '2026-11-20T09:00:00Z' };
  render(<TimelinePanel conversation={{ ...conversation(waiting), channel: 'help_chat' }} items={[line]} timezone="UTC" />);
  expect(document.querySelector('.chat-group')).not.toBeNull();
  expect(screen.getByText(/^Rating request goes to Ada Lovelace-Montgomery at /)).toBeInTheDocument();
});
