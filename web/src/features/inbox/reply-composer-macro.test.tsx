import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { ReactNode } from 'react';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeAll, expect, test, vi } from 'vitest';
import type { Generated, SavedReply } from '../../api/schemas';
import { noActions } from '../../lib/on-send';
import { PermissionsContext } from '../../lib/permissions-context';
import { json, serve } from '../kb/kb.test.fixture';
import { ReplyComposer, replyPickersPart } from './reply-composer';
import { draftPrefix } from './reply-draft-storage';

// A saved reply with actions (#117, spec §4): picked, it adds its text and a chip; the actions run once the reply is
// sent, with the id of that reply, and the toast that says so offers Undo.
beforeAll(async () => {
  replyPickersPart.preload();
  await import('./reply-pickers');
  await new Promise((resolve) => setTimeout(resolve, 0));
});
afterEach(() => { vi.unstubAllGlobals(); localStorage.clear(); });

const conversation = '33333333-3333-4333-8333-333333333333';
const me = '44444444-4444-4444-8444-444444444444';
const message = '77777777-7777-4777-8777-777777777777';
const refundTag = { id: '55555555-5555-4555-8555-555555555551', name: 'refund' };
const reply = (id: string, title: string, body: string, actions = noActions): SavedReply => ({
  id, title, body, actions, created_by_agent_id: null, created_at: '2026-10-15T00:00:00Z', updated_at: '2026-10-15T00:00:00Z', last_change: null,
});
const refund = reply('11111111-1111-4111-8111-111111111111', 'Refund approved', 'Your refund is approved.', { ...noActions, status: 'resolved', assignee: 'me', add_tags: [refundTag] });
const courier = reply('22222222-2222-4222-8222-222222222222', 'Courier delay', 'The courier is late.', { ...noActions, priority: 'high' });
const plain = reply('66666666-6666-4666-8666-666666666666', 'Thanks', 'Thanks!');

const application = (fields: Partial<Generated<'SavedReplyApplication'>> = {}): Generated<'SavedReplyApplication'> => ({
  id: '88888888-8888-4888-8888-888888888888', conversation_id: conversation, saved_reply: { id: refund.id, title: refund.title }, reply_text: refund.body,
  message_id: message, message: null,
  applied: { status: { from: 'open', to: 'resolved' }, priority: null, assignee: { from: null, to: { agent_id: me, name: 'Lan Pham' } }, added_tags: [refundTag], removed_tags: [] },
  skipped: [], applied_by: { agent_id: me, name: 'Lan Pham' }, token: null, created_at: '2026-12-17T09:00:00Z', undone_at: null, undone_by: null, kept: [],
  conversation: { status: 'resolved', priority: 'normal', assignee: { agent_id: me, name: 'Lan Pham' }, tags: [refundTag] }, ...fields,
});

const applyPath = (id = refund.id) => `POST /api/v1/conversations/${conversation}/saved-replies/${id}/apply`;
const pick = (title: string) => {
  fireEvent.click(screen.getByRole('button', { name: 'Saved replies' }));
  fireEvent.click(screen.getByRole('option', { name: title }));
};
const box = () => screen.getByLabelText('Message body') as HTMLTextAreaElement;

test('the picker says what a reply with actions does on send; a plain reply has no such line', () => {
  render(<ReplyComposer savedReplies={[refund, plain]} macroFor={conversation} />);
  fireEvent.click(screen.getByRole('button', { name: 'Saved replies' }));
  expect(screen.getByRole('option', { name: 'Refund approved' })).toHaveAccessibleDescription('On send: Sets Resolved · Assigns to me · Adds refund');
  expect(screen.getByRole('option', { name: 'Thanks' })).not.toHaveAttribute('aria-describedby');
});

test('picking it inserts the text and a chip, changes nothing yet; Send sends the reply, then applies its actions with that reply', async () => {
  const calls = serve({
    [applyPath()]: () => json(200, application()),
    [`GET /api/v1/conversations/${conversation}`]: () => json(404),
  });
  const onSubmit = vi.fn().mockResolvedValue({ id: message });
  render(<ReplyComposer savedReplies={[refund]} macroFor={conversation} agentId={me} onSubmit={onSubmit} onResolve={vi.fn()} />);
  pick('Refund approved');
  expect(box().value).toBe('Your refund is approved.');
  const chip = screen.getByRole('group', { name: 'Actions of Refund approved, on send: Sets Resolved · Assigns to me · Adds refund' });
  expect(chip).toHaveTextContent('On send:Sets Resolved · Assigns to me · Adds refund');
  expect(screen.getByText('Inserted Refund approved. Its actions run when you send.')).toBeInTheDocument();
  // The macro sets a status: Send reply already resolves, so Send and resolve is not offered.
  expect(screen.queryByRole('button', { name: 'Send and resolve' })).not.toBeInTheDocument();
  expect(calls).toHaveLength(0);
  fireEvent.click(screen.getByRole('button', { name: 'Send reply' }));
  expect(onSubmit).toHaveBeenCalledWith('outgoing', 'Your refund is approved.');
  await waitFor(() => expect(calls.filter((call) => call.method === 'POST')).toHaveLength(1));
  expect(calls[0].body).toEqual({ message_id: message });
  expect(calls[0].headers['Idempotency-Key']).toMatch(/^[\x21-\x7e]{1,200}$/);
  const toast = await screen.findByRole('group', { name: 'Applied Refund approved' });
  expect(toast).toHaveTextContent('Resolved · Assigned to you · Added refund.');
  expect(screen.queryByRole('group', { name: /^Actions of/ })).not.toBeInTheDocument();
});

test('a macro without a status keeps Send and resolve: the reply goes, then its actions, then Resolved', async () => {
  const order: string[] = [];
  serve({ [applyPath(courier.id)]: () => { order.push('apply'); return json(200, application({ saved_reply: { id: courier.id, title: courier.title },
    applied: { status: null, priority: { from: 'normal', to: 'high' }, assignee: null, added_tags: [], removed_tags: [] } })); } });
  const onSubmit = vi.fn(async () => { order.push('reply'); return { id: message }; });
  const onResolve = vi.fn(async () => { order.push('resolve'); });
  render(<ReplyComposer savedReplies={[courier]} macroFor={conversation} onSubmit={onSubmit} onResolve={onResolve} />);
  pick('Courier delay');
  fireEvent.click(screen.getByRole('button', { name: 'Send and resolve' }));
  await waitFor(() => expect(order).toEqual(['reply', 'apply', 'resolve']));
  expect(await screen.findByRole('group', { name: 'Applied Courier delay' })).toHaveTextContent('High priority.');
});

test('with all the text deleted the button applies the actions alone; no reply is sent', async () => {
  const calls = serve({ [applyPath()]: () => json(200, application({ message_id: null })), [`GET /api/v1/conversations/${conversation}`]: () => json(404) });
  const onSubmit = vi.fn();
  render(<ReplyComposer savedReplies={[refund]} macroFor={conversation} onSubmit={onSubmit} />);
  pick('Refund approved');
  fireEvent.change(box(), { target: { value: '' } });
  fireEvent.keyDown(box(), { key: 'Enter', ctrlKey: true });
  await waitFor(() => expect(calls).toHaveLength(1));
  expect(calls[0].body).toEqual({});
  expect(onSubmit).not.toHaveBeenCalled();
  expect(await screen.findByRole('group', { name: 'Applied Refund approved' })).toBeInTheDocument();
});

test('the primary reads Apply actions while the box holds only the chip', () => {
  render(<ReplyComposer savedReplies={[refund]} macroFor={conversation} />);
  pick('Refund approved');
  fireEvent.change(box(), { target: { value: '' } });
  expect(screen.getByRole('button', { name: 'Apply actions' })).toBeEnabled();
});

test('the × takes the actions off and keeps the text; a second macro replaces the first', () => {
  render(<ReplyComposer savedReplies={[refund, courier]} macroFor={conversation} />);
  pick('Refund approved');
  pick('Courier delay');
  expect(screen.getByText('Actions of Courier delay replace those of Refund approved.')).toBeInTheDocument();
  expect(screen.getAllByRole('group', { name: /^Actions of/ })).toHaveLength(1);
  fireEvent.click(screen.getByRole('button', { name: 'Remove the actions of Courier delay' }));
  expect(screen.queryByRole('group', { name: /^Actions of/ })).not.toBeInTheDocument();
  expect(box().value).toContain('The courier is late.');
  expect(box()).toHaveFocus();
});

test('a private note never runs the actions: the chip waits for the reply', async () => {
  const calls = serve({});
  const onSubmit = vi.fn().mockResolvedValue({ id: message });
  render(<ReplyComposer savedReplies={[refund]} macroFor={conversation} onSubmit={onSubmit} />);
  pick('Refund approved');
  fireEvent.click(screen.getByRole('button', { name: 'Private note' }));
  expect(screen.getByRole('group', { name: /^Actions of Refund approved, when the reply is sent/ })).toHaveAttribute('data-waiting', 'true');
  fireEvent.change(box(), { target: { value: 'Called the customer.' } });
  fireEvent.click(screen.getByRole('button', { name: 'Add private note' }));
  await waitFor(() => expect(onSubmit).toHaveBeenCalled());
  await act(async () => { await Promise.resolve(); });
  expect(calls).toHaveLength(0);
  expect(screen.getByRole('group', { name: /^Actions of Refund approved/ })).toBeInTheDocument();
});

test('a role that cannot change conversations gets the text only, and the box says why', () => {
  render(<PermissionsContext.Provider value={['messages:send', 'saved_replies:read']}>
    <ReplyComposer savedReplies={[refund]} macroFor={conversation} /></PermissionsContext.Provider>);
  pick('Refund approved');
  expect(box().value).toBe('Your refund is approved.');
  expect(screen.queryByRole('group', { name: /^Actions of/ })).not.toBeInTheDocument();
  expect(screen.getByRole('status')).toHaveTextContent('Text only: your role can’t apply its actions.');
});

test('actions refused after the reply went say the reply was sent; Apply again sends no reply', async () => {
  let fail = true;
  const calls = serve({ [applyPath()]: () => (fail ? json(500) : json(200, application())), [`GET /api/v1/conversations/${conversation}`]: () => json(404) });
  const onSubmit = vi.fn().mockResolvedValue({ id: message });
  render(<ReplyComposer savedReplies={[refund]} macroFor={conversation} onSubmit={onSubmit} />);
  pick('Refund approved');
  fireEvent.click(screen.getByRole('button', { name: 'Send reply' }));
  const toast = await screen.findByRole('group', { name: 'Actions not applied' });
  expect(toast).toHaveTextContent('The reply was sent. Refund approved: the server did not answer. Apply again, or set them by hand.');
  fail = false;
  fireEvent.click(within(toast).getByRole('button', { name: 'Apply again' }));
  expect(await screen.findByRole('group', { name: 'Applied Refund approved' })).toBeInTheDocument();
  const applies = calls.filter((call) => call.method === 'POST');
  expect(applies).toHaveLength(2);
  // The same key: a first try that did apply, whose answer was lost, is not applied twice.
  expect(applies[1].headers['Idempotency-Key']).toBe(applies[0].headers['Idempotency-Key']);
  expect(applies[1].body).toEqual({ message_id: message });
  expect(onSubmit).toHaveBeenCalledTimes(1);
});

test('Undo (or Z) puts the actions back, says what it kept and that the reply stays sent', async () => {
  const undone = application({ undone_at: '2026-12-17T09:05:00Z', kept: [{ part: 'status', name: 'pending', reason: 'changed_since' }, { part: 'remove_tag', name: 'billing', reason: 'tag_deleted' }] });
  const calls = serve({ [applyPath()]: () => json(200, application()), [`GET /api/v1/conversations/${conversation}`]: () => json(404),
    [`POST /api/v1/saved-reply-applications/${undone.id}/undo`]: () => json(200, undone) });
  render(<ReplyComposer savedReplies={[refund]} macroFor={conversation} onSubmit={vi.fn().mockResolvedValue({ id: message })} />);
  pick('Refund approved');
  fireEvent.click(screen.getByRole('button', { name: 'Send reply' }));
  await screen.findByRole('group', { name: 'Applied Refund approved' });
  fireEvent.keyDown(document.body, { key: 'z' });
  const toast = await screen.findByRole('group', { name: 'Undid Refund approved' });
  expect(toast).toHaveTextContent('Kept: status Pending (changed since), tag billing (deleted since). The reply stays sent.');
  expect(calls.find((call) => call.path.endsWith('/undo'))?.headers['Idempotency-Key']).toBeTruthy();
});

test('the chip is part of the draft: it is still there after a reload', () => {
  const { unmount } = render(<ReplyComposer savedReplies={[refund]} macroFor={conversation} draftKey="w:a:c" />);
  pick('Refund approved');
  expect(JSON.parse(localStorage.getItem(`${draftPrefix}w:a:c`) ?? '{}').macro?.id).toBe(refund.id);
  unmount();
  render(<ReplyComposer savedReplies={[refund]} macroFor={conversation} draftKey="w:a:c" />);
  expect(screen.getByRole('group', { name: /^Actions of Refund approved/ })).toBeInTheDocument();
});

test('a refusal names its reason: applying or undoing without the permission a customer notice needs', async () => {
  const missing = { error: { code: 'permission_missing', message: 'Your role cannot message customers (messages:send), which this status change does.', missing_permissions: ['messages:send'] } };
  let undo = false;
  serve({ [applyPath()]: () => (undo ? json(200, application({ message_id: null })) : json(403, missing)), [`GET /api/v1/conversations/${conversation}`]: () => json(404),
    [`POST /api/v1/saved-reply-applications/${application().id}/undo`]: () => json(403, missing) });
  render(<ReplyComposer savedReplies={[refund]} macroFor={conversation} />);
  pick('Refund approved');
  fireEvent.change(box(), { target: { value: '' } });
  fireEvent.click(screen.getByRole('button', { name: 'Apply actions' }));
  expect(await screen.findByRole('group', { name: 'Actions not applied' })).toHaveTextContent('Refund approved: Your role cannot message customers (messages:send), which this status change does. Apply again');
  undo = true;
  fireEvent.click(screen.getByRole('button', { name: 'Apply again' }));
  const applied = await screen.findByRole('group', { name: 'Applied Refund approved' });
  fireEvent.click(within(applied).getByRole('button', { name: /^Undo/ }));
  expect(await screen.findByRole('group', { name: 'Undo failed. Nothing changed.' })).toHaveTextContent('Your role cannot message customers (messages:send)');
});

// Smoke round 1 (S1–S7).
const withCache = (seed: (client: QueryClient) => void, node: ReactNode) => {
  const client = new QueryClient();
  seed(client);
  return <QueryClientProvider client={client}>{node}</QueryClientProvider>;
};
const chatConversation = { id: conversation, status: 'open', channel_ref: { name: 'Zalo', type: 'zalo' }, chat_notices: ['resolved', 'pending'] };

test('S1: a chat that tells the customer on Resolved says so, read before the status changed', async () => {
  serve({ [applyPath()]: () => json(200, application()), [`GET /api/v1/conversations/${conversation}`]: () => json(404) });
  render(withCache((client) => client.setQueryData(['conversations', 'one', conversation], chatConversation),
    <ReplyComposer savedReplies={[refund]} macroFor={conversation} agentId={me} onSubmit={vi.fn().mockResolvedValue({ id: message })} />));
  pick('Refund approved');
  fireEvent.click(screen.getByRole('button', { name: 'Send reply' }));
  expect(await screen.findByRole('group', { name: 'Applied Refund approved' })).toHaveTextContent('Resolved · Assigned to you · Added refund. Told the customer on Zalo.');
});

test('S2–S4: skipped parts end with one full stop, a deleted tag is never an id, and past three tags the toast counts the rest', async () => {
  const many = ['a', 'b', 'c', 'd', 'e'].map((name) => ({ id: `t-${name}`, name }));
  serve({ [applyPath()]: () => json(200, application({ applied: { status: null, priority: null, assignee: null, added_tags: many, removed_tags: [] },
    skipped: [{ part: 'add_tag', name: 'a deleted tag', reason: 'tag_deleted' }, { part: 'assignee', name: 'Minh Tran', reason: 'agent_unavailable' }] })) });
  render(<ReplyComposer savedReplies={[refund]} macroFor={conversation} onSubmit={vi.fn().mockResolvedValue({ id: message })} />);
  pick('Refund approved');
  fireEvent.click(screen.getByRole('button', { name: 'Send reply' }));
  const toast = await screen.findByRole('group', { name: 'Applied Refund approved' });
  expect(toast).toHaveTextContent('Added a, b, c +2. Skipped: a tag that was deleted; Minh Tran is deactivated.');
  expect(toast.textContent).not.toMatch(/\.\./);
});

test('S5: a macro that sets a status on a conversation in Spam sends nothing and says why', async () => {
  const calls = serve({});
  const onSubmit = vi.fn().mockResolvedValue({ id: message });
  render(withCache((client) => client.setQueryData(['conversations', 'one', conversation], { ...chatConversation, status: 'spam' }),
    <ReplyComposer savedReplies={[refund]} macroFor={conversation} onSubmit={onSubmit} />));
  pick('Refund approved');
  fireEvent.click(screen.getByRole('button', { name: 'Send reply' }));
  const toast = await screen.findByRole('group', { name: 'Actions not applied' });
  expect(toast).toHaveTextContent('This conversation is in Spam: its status can’t be set. Mark it Not spam, then send.');
  expect(within(toast).queryByRole('button', { name: 'Apply again' })).not.toBeInTheDocument();
  expect(onSubmit).not.toHaveBeenCalled();
  expect(calls).toHaveLength(0);
});

test('S5: a conflict after the reply went names no API path and offers no Apply again', async () => {
  serve({ [applyPath()]: () => json(409, { error: { code: 'conversation_spam', message: 'A conversation in Spam keeps its status: mark it Not spam first, which puts it back where it was. Nothing was changed.' } }) });
  render(<ReplyComposer savedReplies={[refund]} macroFor={conversation} onSubmit={vi.fn().mockResolvedValue({ id: message })} />);
  pick('Refund approved');
  fireEvent.click(screen.getByRole('button', { name: 'Send reply' }));
  const toast = await screen.findByRole('group', { name: 'Actions not applied' });
  expect(toast).toHaveTextContent('The reply was sent. Refund approved: This conversation is in Spam: its status can’t be set. Mark it Not spam.');
  expect(toast.textContent).not.toContain('/api/');
  expect(toast.textContent).not.toContain('Nothing was changed');
  expect(within(toast).queryByRole('button', { name: 'Apply again' })).not.toBeInTheDocument();
});

test('S5: a request under the same key still running offers Apply again', async () => {
  serve({ [applyPath()]: () => json(409, { error: { code: 'request_in_progress', message: 'A request with this Idempotency-Key is still running. Try again in a moment to get its answer.' } }) });
  render(<ReplyComposer savedReplies={[refund]} macroFor={conversation} onSubmit={vi.fn().mockResolvedValue({ id: message })} />);
  pick('Refund approved');
  fireEvent.click(screen.getByRole('button', { name: 'Send reply' }));
  const toast = await screen.findByRole('group', { name: 'Actions not applied' });
  expect(within(toast).getByRole('button', { name: 'Apply again' })).toBeInTheDocument();
});

test('S6: the picker and the chip mark a deactivated assignee in words, as Settings does', () => {
  const minh = '99999999-9999-4999-8999-999999999999';
  const handed = reply('aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa', 'Hand over', 'Passing this on.', { ...noActions, assignee: { agent_id: minh, name: 'Minh Tran' } });
  render(withCache((client) => client.setQueryData(['agents'], { items: [{ id: minh, deactivated_at: '2026-12-01T00:00:00Z' }] }),
    <ReplyComposer savedReplies={[handed]} macroFor={conversation} />));
  fireEvent.click(screen.getByRole('button', { name: 'Saved replies' }));
  expect(screen.getByRole('option', { name: 'Hand over' })).toHaveAccessibleDescription('On send: Assigns to Minh Tran (deactivated)');
  fireEvent.click(screen.getByRole('option', { name: 'Hand over' }));
  expect(screen.getByRole('group', { name: /^Actions of Hand over/ })).toHaveTextContent('Assigns to Minh Tran (deactivated)');
});

test('S7: a role that cannot send replies gets the text only, and the box says why', () => {
  render(<PermissionsContext.Provider value={['conversations:update', 'saved_replies:read']}>
    <ReplyComposer savedReplies={[refund]} macroFor={conversation} /></PermissionsContext.Provider>);
  pick('Refund approved');
  expect(box().value).toBe('Your refund is approved.');
  expect(screen.queryByRole('group', { name: /^Actions of/ })).not.toBeInTheDocument();
  expect(screen.getByRole('status')).toHaveTextContent('Text only: your role can’t send the reply they follow.');
});
