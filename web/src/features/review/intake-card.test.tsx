import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import type { ComponentProps } from 'react';
import { expect, test, vi } from 'vitest';
import { AGENT, CONVERSATION, DECISION, OTHER_CONVERSATION, candidate, detail, gathering, suggestion } from './intake.test.fixture';
import { IntakeCard } from './intake-card';

const decided = gathering({ state: 'created', review_reason: null, decided_by: 'agent', decided_by_agent_id: AGENT, conversation_id: CONVERSATION, decided_at: '2026-10-26T02:03:00Z' });

const props = (overrides: Partial<ComponentProps<typeof IntakeCard>> = {}): ComponentProps<typeof IntakeCard> => ({
  item: decided, open: false, onToggle: vi.fn(), timezone: 'UTC', channelName: () => 'Zalo HC Labs',
  agentName: (id) => (id === AGENT ? 'Ann Agent' : 'a teammate'),
  onRequeue: vi.fn().mockResolvedValue(undefined), ...overrides,
});

test('a card AI set aside can be put back', async () => {
  const handlers = props({ item: gathering({ state: 'ignored', review_reason: null, decided_by: 'ai', ignore_reason: null, decided_at: '2026-10-26T02:03:00Z' }) });
  render(<IntakeCard {...handlers} />);
  expect(screen.getByText('Set aside')).toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Put back in queue' }));
  expect(handlers.onRequeue).toHaveBeenCalledTimes(1);
  // While the call runs, a second press does nothing.
  expect(screen.getByRole('button', { name: 'Put back in queue' })).toBeDisabled();
  await waitFor(() => expect(screen.getByRole('button', { name: 'Put back in queue' })).toBeEnabled());
});

test('a decided card says what happened, who decided and links its conversation', () => {
  const { rerender } = render(<IntakeCard {...props({ item: gathering({ state: 'attached', review_reason: null, decided_by: 'rules', conversation_id: CONVERSATION, conversation_ref: 'CHD-2026-0004',
    rules: { action: 'attach', rule: 'quote', basis: 'match', target_conversation_id: CONVERSATION }, decided_at: '2026-10-26T02:03:00Z' }) })} />);
  expect(screen.getByText('Added to a conversation')).toBeInTheDocument();
  expect(screen.getByText('Rules · match')).toBeInTheDocument();
  expect(screen.getByRole('link', { name: 'Open the conversation' })).toHaveAttribute('href', `/conversations/${CONVERSATION}`);
  expect(screen.getByText('CHD-2026-0004')).toBeInTheDocument();
  rerender(<IntakeCard {...props({ item: gathering({ state: 'created', review_reason: null, decided_by: 'rules', fallback: true, conversation_id: CONVERSATION, decided_at: '2026-10-26T02:03:00Z' }) })} />);
  expect(screen.getByText('Rules · default')).toBeInTheDocument();
  expect(screen.getByText('Fallback: AI did not decide in time')).toBeInTheDocument();
  rerender(<IntakeCard {...props({ item: gathering({ state: 'ignored', review_reason: null, decided_by: 'agent', decided_by_agent_id: AGENT, ignore_reason: 'duplicate', decided_at: '2026-10-26T02:03:00Z' }) })} />);
  expect(screen.getByText('Ann Agent')).toBeInTheDocument();
  expect(screen.getByText('Set aside: Already reported')).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Put back in queue' })).toBeInTheDocument();
});

test('a card AI decided by itself says how sure it was, why, which model answered and when', () => {
  render(<IntakeCard {...props({ item: gathering({ state: 'created', review_reason: null, decided_by: 'ai', conversation_id: CONVERSATION, decided_at: '2026-10-26T02:03:00Z',
    ai_decision: { decision_id: DECISION, action: 'create', target_conversation_id: null, confidence: 0.85, runner_up_confidence: null,
      reason: 'A new printing problem, not the open scale one', model: 'z-ai/glm-5.3-flash', fallback_model: null, created_at: '2026-10-26T02:02:58Z' } }) })} />);
  expect(screen.getByText('AI')).toBeInTheDocument();
  const why = screen.getByRole('note', { name: 'Why AI decided it' });
  expect(why).toHaveTextContent('85% sure · z-ai/glm-5.3-flash');
  expect(why).not.toHaveTextContent('fallback');
  expect(why).toHaveTextContent('A new printing problem, not the open scale one');
});

test('messages that could not be loaded say so and can be asked again', () => {
  const onRetryDetail = vi.fn();
  render(<IntakeCard {...props({ open: true, detailFailed: true, onRetryDetail })} />);
  expect(screen.getByRole('alert')).toHaveTextContent('could not be loaded');
  fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
  expect(onRetryDetail).toHaveBeenCalled();
});

test('a chat message keeps the line breaks the customer typed, however long the line', () => {
  const body = 'The scale in the second warehouse stopped printing labels this morning\nwe restarted it';
  render(<IntakeCard {...props({ open: true, detail: detail({ items: [{ ...detail().items[0], body }] }) })} />);
  expect(document.querySelector('.intake-item-body')?.textContent).toBe(body);
});

test('a card the rules filed while AI only suggests shows the suggestion without Follow', () => {
  render(<IntakeCard {...props({ item: gathering({ state: 'applied', review_reason: null, decided_by: 'rules', conversation_id: CONVERSATION,
    decided_at: '2026-10-26T02:03:00Z', suggestion: suggestion() }) })} />);
  expect(screen.getByRole('group', { name: 'Suggested by AI' })).toHaveTextContent('Add to “Scale prints blank labels”');
  expect(screen.queryByRole('button', { name: 'Follow suggestion' })).not.toBeInTheDocument();
});

test('a decided card shows no suggestion', () => {
  render(<IntakeCard {...props({ item: gathering({ state: 'created', review_reason: null, decided_by: 'agent', decided_by_agent_id: AGENT, conversation_id: CONVERSATION,
    decided_at: '2026-10-26T02:03:00Z', suggestion: suggestion() }) })} />);
  expect(screen.queryByRole('group', { name: 'Suggested by AI' })).not.toBeInTheDocument();
});

test('a decided card whose messages were all moved out says so instead of an empty preview', () => {
  render(<IntakeCard {...props({ item: gathering({ state: 'attached', review_reason: null, decided_by: 'rules', conversation_id: CONVERSATION, item_count: 0, preview: '',
    sender: { kind: null, value: null, name: null }, decided_at: '2026-10-26T02:03:00Z' }) })} />);
  expect(screen.getByText('Its messages were moved out of this card.')).toBeInTheDocument();
  expect(screen.queryByText('0 messages')).not.toBeInTheDocument();
});

const ITEM = '88888888-8888-4888-8888-888888888888';

test('a card shows the picture and video a customer sent, and says why a file did not arrive', () => {
  render(<IntakeCard {...props({ item: gathering({ state: 'created', review_reason: null, decided_by: 'agent', preview: '[picture]', files: [
    { item_id: ITEM, index: 0, name: 'image-1', content_type: 'image/jpeg', status: 'stored', size: 55499, error: null },
    { item_id: ITEM, index: 1, name: 'video-1', content_type: 'video/mp4', status: 'stored', size: 65093, error: null },
    { item_id: ITEM, index: 2, name: 'video-2', content_type: 'video/mp4', status: 'failed', size: null, error: 'the file is larger than this channel accepts (27020613 bytes)' },
  ] }) })} />);
  const card = screen.getByRole('article', { name: 'Lan Nguyen' });
  const files = within(card).getByRole('list', { name: 'Files the customer sent' });
  const picture = within(files).getByRole('button', { name: /image-1/ }).querySelector('img');
  expect(picture).toHaveAttribute('src', `/api/v1/intake/gatherings/${gathering().id}/items/${ITEM}/files/0`);
  expect(within(files).getByRole('link', { name: /video-1/ })).toHaveAttribute('href', `/api/v1/intake/gatherings/${gathering().id}/items/${ITEM}/files/1`);
  expect(within(card).getByText('video-2 was not received: the file is larger than this channel accepts (27020613 bytes)')).toBeInTheDocument();
  // "[picture]" says nothing the picture does not.
  expect(within(card).queryByText('[picture]')).not.toBeInTheDocument();
});

test('an opened card shows each message\'s files where they were sent', () => {
  const entry = { ...detail().items[0], body: '[picture]', files: [{ name: 'image-1', content_type: 'image/png', status: 'stored', size: 10, error: null }] };
  render(<IntakeCard {...props({ open: true, detail: detail({ items: [entry] }) })} />);
  const picture = screen.getByRole('button', { name: /image-1/ }).querySelector('img');
  expect(picture).toHaveAttribute('src', `/api/v1/intake/gatherings/${gathering().id}/items/${entry.id}/files/0`);
  expect(screen.queryByText('[picture]', { selector: '.intake-item *' })).not.toBeInTheDocument();
});
