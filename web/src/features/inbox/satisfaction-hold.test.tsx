import { render, screen } from '@testing-library/react';
import { expect, test, vi } from 'vitest';
import type { Conversation, Message, Satisfaction } from '../../api/schemas';
import { TimelinePanel } from './timeline-panel';

// While the rating chunk is on its way, nothing lands later and moves what is on screen: the header holds the mark's
// place with the same words, and the messages wait under the skeleton.
vi.mock('./satisfaction-part', async () => {
  const { lazyPart } = await import('../../ui/lazy-part');
  return { satisfactionPart: lazyPart(() => new Promise(() => {})) };
});

const conversationId = '11111111-1111-4111-8111-111111111111';
const rated: Satisfaction = { id: '44444444-4444-4444-8444-444444444444', state: 'rated', rating: 'bad', comment: 'Slow.', changed: false,
  created_at: '2026-11-20T09:00:00Z', due_at: '2026-11-20T10:00:00Z', sent_at: '2026-11-20T10:00:00Z', rated_at: '2026-11-21T10:00:00Z', expires_at: '2026-12-20T10:00:00Z',
  cancel_reason: null, cancelled_at: null, agent: null, message_id: '66666666-6666-4666-8666-666666666666' };
const message: Message = { reply_number: null, conversation_id: conversationId, author_agent_id: null, author_name: null, body_html: null, origin: null, attachments: [], cc: [],
  delivery: null, email: null, agent_token: null, ai_draft_id: null, ai_draft_outcome: null, ai_draft_source: null, drafted_by: null, agent_request_id: null,
  id: '22222222-2222-4222-8222-222222222222', kind: 'incoming', body: 'I was charged twice.', created_at: '2026-11-20T08:00:00Z' };
const conversation = (satisfaction: Satisfaction | null): Conversation => ({ latest_reply_number: 1, help_center: null, id: conversationId,
  contact_id: '88888888-8888-4888-8888-888888888888', contact_name: 'Ada', subject: 'Refund', status: 'resolved', priority: 'normal',
  assignee_id: null, tags: [], channel: 'email', origin: null, created_at: '2026-11-20T08:00:00Z', updated_at: '2026-11-20T08:00:00Z', satisfaction });

test('a rated conversation holds the mark’s place with its words and keeps the messages under the skeleton until its lines can be drawn', () => {
  const { container } = render(<TimelinePanel conversation={conversation(rated)} items={[message]} timezone="UTC" />);
  const held = container.querySelector('.timeline-meta .rating-mark');
  expect(held).toHaveTextContent('Rated Bad');
  expect(held).toHaveAttribute('aria-hidden', 'true');
  expect(screen.queryByText('I was charged twice.')).not.toBeInTheDocument();
});

test('a conversation never asked for a rating shows its messages at once', () => {
  render(<TimelinePanel conversation={conversation(null)} items={[message]} timezone="UTC" />);
  expect(screen.getByText('I was charged twice.')).toBeInTheDocument();
  expect(document.querySelector('.rating-mark')).toBeNull();
});


test('a rated help chat conversation also keeps its bubbles under the skeleton until its lines can be drawn', async () => {
  const { presenceViewPart } = await import('./presence-part');
  presenceViewPart.preload();
  await import('./presence-view');
  await presenceViewPart.ready();
  const line: Message = { ...message, channel_meta: { live: true } };
  const { container } = render(<TimelinePanel conversation={{ ...conversation(rated), channel: 'help_chat' }} items={[line]} timezone="UTC" />);
  expect(container.querySelector('.timeline-meta .rating-mark')).toHaveTextContent('Rated Bad');
  expect(screen.queryByText('I was charged twice.')).not.toBeInTheDocument();
  expect(container.querySelector('.chat-group')).toBeNull();
});
