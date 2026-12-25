import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen } from '@testing-library/react';
import { expect, test } from 'vitest';
import type { Conversation, Message } from '../../api/schemas';
import { TimelinePanel } from './timeline-panel';

// The lines a reply AI sent leaves on the timeline (#281 PR 3): the Pending it set, the customer's one-tap answer, and the
// quiet resolve, each at its time.

const conversation = '11111111-1111-4111-8111-111111111111';
const draftID = '44444444-4444-4444-8444-444444444444';
const base = { reply_number: null, conversation_id: conversation, author_agent_id: null, author_name: null, body_html: null, origin: null, attachments: [], cc: [],
  delivery: null, email: null, agent_token: null, drafted_by: null, agent_request_id: null };
const asked: Message = { ...base, id: '22222222-2222-4222-8222-222222222222', kind: 'incoming', body: 'My printer jams.', created_at: '2026-11-20T10:00:00Z',
  ai_draft_id: null, ai_draft_outcome: null, ai_draft_source: null };
type AutoAnswer = NonNullable<Message['auto_answer']>;
const sent = (auto: Partial<AutoAnswer> = {}): Message => ({ ...base, id: '33333333-3333-4333-8333-333333333333', kind: 'outgoing', body: 'Open tray two.',
  created_at: '2026-11-20T10:05:00Z', ai_draft_id: draftID, ai_draft_outcome: 'auto_sent', ai_draft_source: 'ai',
  auto_answer: { draft_id: draftID, check: 'not_needed', verdict: null, checked_by_name: null, checked_at: null, articles: [], feedback: null, feedback_at: null,
    feedback_changed_from: null, feedback_unassigned: false, resolution: null, resolved_at: null, ...auto } });
const later: Message = { ...asked, id: '55555555-5555-4555-8555-555555555555', body: 'Thanks!', created_at: '2026-11-21T09:00:00Z' };

const show = (items: Message[], conversationOf?: Partial<Conversation>) => render(<QueryClientProvider client={new QueryClient()}>
  <TimelinePanel items={items} timezone="UTC" conversation={conversationOf as Conversation | undefined} /></QueryClientProvider>);

const order = () => [...document.querySelectorAll('.timeline-stack > article, .timeline-stack > .status-event')]
  .map((node) => (node.tagName === 'ARTICLE' ? `message:${node.textContent?.includes('Thanks!') ? 'later' : node.textContent?.includes('Open tray') ? 'ai' : 'asked'}` : node.querySelector('span')?.textContent));

test('a reply AI sent sets the conversation to Pending, said right after the reply', async () => {
  show([asked, sent()]);
  expect(await screen.findByText('Set to Pending after AI’s reply')).toBeVisible();
  expect(order()).toEqual(['message:asked', 'message:ai', 'Set to Pending after AI’s reply']);
});

test('the customer’s answer is a line at its time: helped, or reopened and unassigned', async () => {
  const { unmount } = show([asked, sent({ feedback: 'helped', feedback_at: '2026-11-20T12:00:00Z' }), later]);
  expect(await screen.findByText('The customer said AI’s answer helped')).toBeVisible();
  expect(order()).toEqual(['message:asked', 'message:ai', 'Set to Pending after AI’s reply', 'The customer said AI’s answer helped', 'message:later']);
  unmount();
  show([asked, sent({ feedback: 'didnt', feedback_at: '2026-11-20T12:00:00Z', feedback_changed_from: 'helped', feedback_unassigned: true })]);
  const line = await screen.findByText('Reopened: the customer said AI’s answer did not help · unassigned');
  expect(line).toHaveAttribute('title', 'Changed from helped');
});

test('seven quiet days resolve it, said at that time, and the last status line does not say it twice', async () => {
  show([asked, sent({ resolution: 'silent', resolved_at: '2026-11-27T10:05:00Z' })],
    { id: conversation, subject: 'Printer', status: 'resolved', last_status_change: { to: 'resolved', at: '2026-11-27T10:05:00Z', by: 'auto_answer_silent' } } as Partial<Conversation>);
  expect(await screen.findByText('Resolved: no reply from the customer for 7 days after AI’s answer')).toBeVisible();
  // Pending and the quiet resolve: the conversation's last status line (the same resolve) is not drawn again.
  expect(document.querySelectorAll('.status-event')).toHaveLength(2);
});
