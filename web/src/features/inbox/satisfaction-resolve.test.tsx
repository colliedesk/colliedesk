import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { fireEvent, render as renderPage, screen, waitFor, within } from '@testing-library/react';
import type { ReactElement } from 'react';
import { beforeAll, expect, onTestFinished, test, vi } from 'vitest';
import type { Conversation, Satisfaction } from '../../api/schemas';
import { InboxPage } from './inbox-page';
import { presenceViewPart } from './presence-part';

// Resolving an email conversation of a workspace that asks for ratings (docs/user/satisfaction.md) tells the customer
// by email an hour later: the header names it, a quiet way is offered, and the toast says when it goes.
const email: Conversation = { latest_reply_number: 1, help_center: null,
  id: '11111111-1111-4111-8111-111111111111', contact_id: '22222222-2222-4222-8222-222222222222', contact_name: 'Ada Lovelace', subject: 'Refund for order 1042',
  status: 'open', priority: 'normal', assignee_id: null, tags: [], channel: 'email', origin: null, created_at: '2026-11-06T02:05:00Z', updated_at: '2026-11-06T02:05:00Z',
  may_tell_customer: true, status_notices: ['resolved', 'closed'], rating_on: ['resolved', 'closed'], chat_notices: [],
};
const scheduled: Satisfaction = { id: '44444444-4444-4444-8444-444444444444', state: 'scheduled', rating: null, comment: null, changed: false,
  created_at: '2026-11-06T14:42:00Z', due_at: '2026-11-06T15:42:00Z', sent_at: null, rated_at: null, expires_at: null, cancel_reason: null, cancelled_at: null,
  agent: null, message_id: null };
const render = (page: ReactElement) => renderPage(page, { wrapper: ({ children }) => <QueryClientProvider client={new QueryClient()}>{children}</QueryClientProvider> });
const header = () => within(screen.getByRole('region', { name: 'Timeline' }));

beforeAll(async () => {
  presenceViewPart.preload();
  await import('./presence-view');
});

test('Resolve and tell names the rating request, and the toast says when it goes in the agent’s timezone', async () => {
  vi.useFakeTimers({ shouldAdvanceTime: true, now: new Date('2026-11-06T14:42:00Z') });
  onTestFinished(() => { vi.useRealTimers(); });
  const onSetStatus = vi.fn().mockResolvedValue({ ...email, status: 'resolved', satisfaction: scheduled });
  render(<InboxPage conversations={[email]} selected={email} onSetStatus={onSetStatus} timezone="UTC" />);
  const button = header().getByRole('button', { name: 'Resolve and ask the customer for a rating by email' });
  expect(button).toHaveTextContent('Resolve and tell');
  fireEvent.click(button);
  expect(onSetStatus).toHaveBeenCalledWith(email.id, 'resolved', undefined);
  expect(await screen.findByRole('group', { name: /resolved/i })).toHaveTextContent('Conversation resolved. Ada Lovelace gets a rating request at 3:42 PM.');
});

test('the arrow offers a resolve that asks nothing, and its toast names no rating request', async () => {
  const onSetStatus = vi.fn().mockResolvedValue(undefined);
  render(<InboxPage conversations={[email]} selected={email} onSetStatus={onSetStatus} />);
  const quiet = within(screen.getByRole('group', { name: 'More ways to resolve' })).getByRole('button', { name: /Resolve without telling the customer/ });
  expect(quiet).toHaveTextContent('No rating request');
  fireEvent.click(quiet);
  expect(onSetStatus).toHaveBeenCalledWith(email.id, 'resolved', { notify: false });
  const toast = await screen.findByRole('group', { name: /resolved/i });
  expect(toast).toHaveTextContent('Conversation resolved.');
  expect(toast).not.toHaveTextContent('rating');
});

test('Undo of a resolve that asked for a rating says the request is cancelled before the toast closes', async () => {
  const onSetStatus = vi.fn().mockResolvedValueOnce({ ...email, status: 'resolved', satisfaction: scheduled }).mockResolvedValue(undefined);
  const { rerender } = render(<InboxPage conversations={[email]} selected={email} onSetStatus={onSetStatus} />);
  fireEvent.click(header().getByRole('button', { name: 'Resolve and ask the customer for a rating by email' }));
  const toast = await screen.findByRole('group', { name: /resolved/i });
  const resolved = { ...email, status: 'resolved' as const };
  rerender(<InboxPage conversations={[resolved]} selected={resolved} onSetStatus={onSetStatus} />);
  fireEvent.click(within(toast).getByRole('button', { name: 'Undo' }));
  expect(onSetStatus).toHaveBeenLastCalledWith(email.id, 'open', { notify: false });
  rerender(<InboxPage conversations={[email]} selected={email} onSetStatus={onSetStatus} />);
  // The same toast now names what Undo did.
  await waitFor(() => expect(screen.getByRole('group', { name: 'Back to Open. The rating request is cancelled.' })).toBeInTheDocument());
  expect(within(screen.getByRole('group', { name: /rating request is cancelled/ })).queryByRole('button', { name: 'Undo' })).not.toBeInTheDocument();
});

test('a help chat answered by email names both: its chat tells and the email asks for a rating', async () => {
  const both = { ...email, channel: 'help_chat', chat_notices: ['resolved' as const],
    channel_ref: { id: '12121212-1212-4212-8212-121212121212', type: 'help_chat', name: 'Website chat', enabled: true, deleted: false, replies_via: null } };
  render(<InboxPage conversations={[both]} selected={both} onSetStatus={vi.fn().mockResolvedValue({ ...both, status: 'resolved', satisfaction: scheduled })} />);
  expect(within(screen.getByRole('group', { name: 'More ways to resolve' })).getByRole('button', { name: /Resolve without telling the customer/ })).toHaveTextContent('No message, no rating request');
  fireEvent.click(header().getByRole('button', { name: 'Resolve, tell the customer on Website chat and ask for a rating by email' }));
  expect(await screen.findByRole('group', { name: /resolved/i })).toHaveTextContent('Conversation resolved. Website chat told the customer. Ada Lovelace gets a rating request at');
});

test('a conversation that asks no rating keeps the plain Resolve with no arrow', () => {
  const plain = { ...email, may_tell_customer: false, status_notices: [], rating_on: undefined, chat_notices: undefined };
  render(<InboxPage conversations={[plain]} selected={plain} onSetStatus={vi.fn()} />);
  expect(header().getByRole('button', { name: 'Resolve' })).toBeInTheDocument();
  expect(screen.queryByLabelText('More ways to resolve')).not.toBeInTheDocument();
});

test('Send and resolve on the first reply names the rating request the server scheduled, though the conversation asked none before', async () => {
  const unanswered = { ...email, may_tell_customer: false, status_notices: [], rating_on: undefined, chat_notices: undefined };
  const onSetStatus = vi.fn().mockResolvedValue({ ...unanswered, status: 'resolved', satisfaction: scheduled });
  render(<InboxPage conversations={[unanswered]} selected={unanswered} onSetStatus={onSetStatus} onMessage={vi.fn().mockResolvedValue(undefined)} />);
  fireEvent.change(screen.getByLabelText('Message body'), { target: { value: 'Refunded today' } });
  fireEvent.click(screen.getByRole('button', { name: 'Send and resolve' }));
  expect(await screen.findByRole('group', { name: /resolved/i })).toHaveTextContent(/Conversation resolved\. Ada Lovelace gets a rating request at /);
});

test('an answer that scheduled nothing names no rating request, whatever the conversation said before', async () => {
  const onSetStatus = vi.fn().mockResolvedValue({ ...email, status: 'resolved', satisfaction: null });
  render(<InboxPage conversations={[email]} selected={email} onSetStatus={onSetStatus} />);
  fireEvent.click(header().getByRole('button', { name: 'Resolve and ask the customer for a rating by email' }));
  const toast = await screen.findByRole('group', { name: /resolved/i });
  expect(toast).toHaveTextContent('Conversation resolved.');
  expect(toast).not.toHaveTextContent('rating');
});
