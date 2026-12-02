import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, fireEvent, render as renderPage, screen, waitFor, within } from '@testing-library/react';
import { useState } from 'react';
import type { ReactElement } from 'react';
import { beforeAll, expect, test, vi } from 'vitest';
import type { Conversation } from '../../api/schemas';
import { InboxPage } from './inbox-page';
import { presenceViewPart } from './presence-part';

const row = (id: string, subject: string, status: Conversation['status'] = 'open'): Conversation => ({ latest_reply_number: 0, help_center: null,
  id, contact_id: '22222222-2222-4222-8222-222222222222', contact_name: 'Ada Lovelace', subject, status, priority: 'normal',
  assignee_id: null, tags: [], channel: 'email', origin: null, created_at: '2026-11-06T02:05:00Z', updated_at: '2026-11-06T02:05:00Z',
});
const refund = row('11111111-1111-4111-8111-111111111111', 'Refund for order 1042');
const invoice = row('33333333-3333-4333-8333-333333333333', 'Invoice address');
const zaloRef = { id: '12121212-1212-4212-8212-121212121212', type: 'zalo', name: 'Hảo Đạt OA', enabled: true, deleted: false, replies_via: null };
// The header's Request article button reads the query cache.
const render = (page: ReactElement) => renderPage(page, { wrapper: ({ children }) => <QueryClientProvider client={new QueryClient()}>{children}</QueryClientProvider> });
const header = () => within(screen.getByRole('region', { name: 'Timeline' }));

beforeAll(async () => {
  presenceViewPart.preload();
  await import('./presence-view');
});

test('Resolve in the header confirms with a toast, and Undo puts it back quietly where it was', async () => {
  const onSetStatus = vi.fn().mockResolvedValue(undefined);
  render(<InboxPage conversations={[refund]} selected={refund} onSetStatus={onSetStatus} />);
  fireEvent.click(header().getByRole('button', { name: 'Resolve' }));
  expect(onSetStatus).toHaveBeenCalledWith(refund.id, 'resolved', undefined);
  const toast = await screen.findByRole('group', { name: /resolved/i });
  expect(toast).toHaveTextContent('Conversation resolved.');
  fireEvent.click(within(toast).getByRole('button', { name: 'Undo' }));
  expect(onSetStatus).toHaveBeenLastCalledWith(refund.id, 'open', { notify: false });
  await waitFor(() => expect(screen.queryByRole('group', { name: /resolved/i })).not.toBeInTheDocument());
});

test('Undo of a pending conversation brings it back to Pending, not Open', async () => {
  const waiting = { ...refund, status: 'pending' as const };
  const onSetStatus = vi.fn().mockResolvedValue(undefined);
  render(<InboxPage conversations={[waiting]} selected={waiting} onSetStatus={onSetStatus} />);
  fireEvent.click(header().getByRole('button', { name: 'Resolve' }));
  fireEvent.click(within(await screen.findByRole('group', { name: /resolved/i })).getByRole('button', { name: 'Undo' }));
  expect(onSetStatus).toHaveBeenLastCalledWith(refund.id, 'pending', { notify: false });
});

test('the toast names the chat that told the customer, since Undo cannot take that message back', async () => {
  const chat = { ...refund, channel_ref: zaloRef, status_notices: ['resolved' as const] };
  render(<InboxPage conversations={[chat]} selected={chat} onSetStatus={vi.fn().mockResolvedValue(undefined)} />);
  fireEvent.click(header().getByRole('button', { name: 'Resolve and tell the customer on Hảo Đạt OA' }));
  expect(await screen.findByRole('group', { name: /resolved/i })).toHaveTextContent('Conversation resolved. Hảo Đạt OA told the customer.');
});

test('Send and resolve confirms with the same toast once the status changed', async () => {
  const onSetStatus = vi.fn().mockResolvedValue(undefined);
  const onMessage = vi.fn().mockResolvedValue(undefined);
  render(<InboxPage conversations={[refund]} selected={refund} onSetStatus={onSetStatus} onMessage={onMessage} />);
  fireEvent.change(screen.getByLabelText('Message body'), { target: { value: 'Refunded today' } });
  fireEvent.click(screen.getByRole('button', { name: 'Send and resolve' }));
  expect(await screen.findByRole('group', { name: /resolved/i })).toHaveTextContent('Conversation resolved.');
  expect(onSetStatus).toHaveBeenCalledWith(refund.id, 'resolved', undefined);
});

test('a refused resolve shows no toast, and opening another conversation clears the toast', async () => {
  const onSetStatus = vi.fn().mockRejectedValueOnce(new Error('refused')).mockResolvedValue(undefined);
  const { rerender } = render(<InboxPage conversations={[refund, invoice]} selected={refund} onSetStatus={onSetStatus} />);
  fireEvent.click(header().getByRole('button', { name: 'Resolve' }));
  expect(await screen.findByText('The status could not be changed. Try again.')).toBeInTheDocument();
  expect(screen.queryByRole('group', { name: /resolved/i })).not.toBeInTheDocument();

  fireEvent.click(header().getByRole('button', { name: 'Resolve' }));
  expect(await screen.findByRole('group', { name: /resolved/i })).toBeInTheDocument();
  rerender(<InboxPage conversations={[refund, invoice]} selected={invoice} onSetStatus={onSetStatus} />);
  expect(screen.queryByRole('group', { name: /resolved/i })).not.toBeInTheDocument();
});

test('the toast leaves by itself after 8 seconds, so it never covers the reply box for long, but stays while the pointer is on it', async () => {
  vi.useFakeTimers({ shouldAdvanceTime: true });
  try {
    render(<InboxPage conversations={[refund]} selected={refund} onSetStatus={vi.fn().mockResolvedValue(undefined)} />);
    fireEvent.click(header().getByRole('button', { name: 'Resolve' }));
    const toast = await screen.findByRole('group', { name: /resolved/i });
    fireEvent.mouseEnter(toast);
    await act(() => vi.advanceTimersByTimeAsync(9000));
    expect(screen.getByRole('group', { name: /resolved/i })).toBeInTheDocument();
    fireEvent.mouseLeave(toast);
    await act(() => vi.advanceTimersByTimeAsync(7000));
    expect(screen.getByRole('group', { name: /resolved/i })).toBeInTheDocument();
    await act(() => vi.advanceTimersByTimeAsync(1500));
    expect(screen.queryByRole('group', { name: /resolved/i })).not.toBeInTheDocument();
  } finally {
    vi.useRealTimers();
  }
});

test('Resolve answers the press at once: the button reads Resolving… until the server agrees', async () => {
  let agree: () => void = () => undefined;
  const onSetStatus = vi.fn(() => new Promise<void>((done) => { agree = done; }));
  render(<InboxPage conversations={[refund]} selected={refund} onSetStatus={onSetStatus} />);
  fireEvent.click(header().getByRole('button', { name: 'Resolve' }));
  expect(header().getByRole('button', { name: 'Resolving…' })).toHaveAttribute('aria-disabled', 'true');
  await act(async () => agree());
  expect(await screen.findByRole('group', { name: /resolved/i })).toBeInTheDocument();
});

test('the button keeps reading Resolving… while the list reloads after the conversation already reads resolved', async () => {
  let agree: () => void = () => undefined;
  const onSetStatus = vi.fn(() => new Promise<void>((done) => { agree = done; }));
  const { rerender } = render(<InboxPage conversations={[refund]} selected={refund} onSetStatus={onSetStatus} />);
  fireEvent.click(header().getByRole('button', { name: 'Resolve' }));
  rerender(<InboxPage conversations={[]} selected={{ ...refund, status: 'resolved' }} onSetStatus={onSetStatus} />);
  expect(header().getByRole('button', { name: 'Resolving…' })).toBeInTheDocument();
  await act(async () => agree());
  expect(header().getByRole('button', { name: 'Reopen' })).toBeInTheDocument();
});

test('the toast goes once the conversation is no longer resolved (a reply or a teammate reopened it), so Undo never overrides that', async () => {
  const onSetStatus = vi.fn().mockResolvedValue(undefined);
  const { rerender } = render(<InboxPage conversations={[refund]} selected={refund} onSetStatus={onSetStatus} />);
  fireEvent.click(header().getByRole('button', { name: 'Resolve' }));
  rerender(<InboxPage conversations={[]} selected={{ ...refund, status: 'resolved' }} onSetStatus={onSetStatus} />);
  expect(await screen.findByRole('group', { name: /resolved/i })).toBeInTheDocument();
  rerender(<InboxPage conversations={[refund]} selected={refund} onSetStatus={onSetStatus} />);
  expect(screen.queryByRole('group', { name: /resolved/i })).not.toBeInTheDocument();
});

test('a new toast leaves on time even when the pointer rested on the one before it', async () => {
  vi.useFakeTimers({ shouldAdvanceTime: true });
  try {
    const onSetStatus = vi.fn().mockResolvedValue(undefined);
    const { rerender } = render(<InboxPage conversations={[refund]} selected={refund} onSetStatus={onSetStatus} />);
    fireEvent.click(header().getByRole('button', { name: 'Resolve' }));
    rerender(<InboxPage conversations={[]} selected={{ ...refund, status: 'resolved' }} onSetStatus={onSetStatus} />);
    fireEvent.mouseEnter(await screen.findByRole('group', { name: /resolved/i }));
    fireEvent.click(header().getByRole('button', { name: 'Reopen' }));
    await waitFor(() => expect(screen.queryByRole('group', { name: /resolved/i })).not.toBeInTheDocument());
    rerender(<InboxPage conversations={[refund]} selected={refund} onSetStatus={onSetStatus} />);
    fireEvent.click(header().getByRole('button', { name: 'Resolve' }));
    await screen.findByRole('group', { name: /resolved/i });
    await act(() => vi.advanceTimersByTimeAsync(8500));
    expect(screen.queryByRole('group', { name: /resolved/i })).not.toBeInTheDocument();
  } finally {
    vi.useRealTimers();
  }
});

// #269: after a resolve the next conversation of the list is one step away, or opens by itself.
const third = row('44444444-4444-4444-8444-444444444444', 'Password reset');
// The page as the route drives it: onAdvance opens the next conversation in place of the resolved one.
function Desk({ rows, onSetStatus, onAdvance = vi.fn(), ...rest }: { rows: Conversation[]; onSetStatus: (...args: never[]) => Promise<unknown>; onAdvance?: (from: string, to: string) => void } & Partial<Parameters<typeof InboxPage>[0]>) {
  const [open, setOpen] = useState(rows[0]);
  return <InboxPage conversations={rows} selected={open} onSetStatus={onSetStatus as never} onMessage={vi.fn().mockResolvedValue(undefined)}
    onAdvance={(from, to) => { onAdvance(from, to); setOpen(rows.find((item) => item.id === to)!); }} {...rest} />;
}
const toastGroup = () => screen.findByRole('group', { name: /resolved/i });

test('Resolve with nothing unsent opens the next conversation; the toast goes with it, names what was resolved, and Undo opens it again', async () => {
  const onSetStatus = vi.fn().mockResolvedValue(undefined);
  const onAdvance = vi.fn();
  render(<Desk rows={[refund, invoice, third]} onSetStatus={onSetStatus} onAdvance={onAdvance} />);
  expect(header().getByRole('button', { name: 'Resolve' })).toHaveAccessibleDescription('Resolve and open the next conversation');
  fireEvent.click(header().getByRole('button', { name: 'Resolve' }));
  await waitFor(() => expect(onAdvance).toHaveBeenCalledWith(refund.id, invoice.id));
  expect(header().getByRole('heading', { name: 'Invoice address' })).toBeInTheDocument();
  const toast = await toastGroup();
  expect(toast).toHaveAccessibleName('Resolved: Refund for order 1042');
  // Said once, from the inbox's own status line.
  expect(document.querySelector('.resolve-said')).toHaveTextContent('Resolved: Refund for order 1042');
  expect(document.querySelector('.resolve-said')).toHaveAttribute('aria-live', 'polite');
  fireEvent.click(within(toast).getByRole('button', { name: 'Undo' }));
  await waitFor(() => expect(onAdvance).toHaveBeenLastCalledWith(invoice.id, refund.id));
  expect(onSetStatus).toHaveBeenLastCalledWith(refund.id, 'open', { notify: false });
  expect(header().getByRole('heading', { name: 'Refund for order 1042' })).toBeInTheDocument();
});

test('Send and resolve opens the next conversation, and its row takes the focus so J, K and R keep working', async () => {
  const onAdvance = vi.fn();
  render(<Desk rows={[refund, invoice]} onSetStatus={vi.fn().mockResolvedValue(undefined)} onAdvance={onAdvance} />);
  expect(screen.getByRole('button', { name: 'Send and resolve' })).toHaveAccessibleDescription('Then opens the next conversation in this list.');
  fireEvent.change(screen.getByLabelText('Message body'), { target: { value: 'Refunded today' } });
  fireEvent.click(screen.getByRole('button', { name: 'Send and resolve' }));
  await waitFor(() => expect(onAdvance).toHaveBeenCalledWith(refund.id, invoice.id));
  await waitFor(() => expect(document.activeElement?.closest('[data-conversation-id]')).toHaveAttribute('data-conversation-id', invoice.id));
});

test('Resolve with a draft not sent stays on it, keeps the draft, and offers Next conversation (J does the same)', async () => {
  const onAdvance = vi.fn();
  render(<Desk rows={[refund, invoice]} onSetStatus={vi.fn().mockResolvedValue(undefined)} onAdvance={onAdvance} />);
  fireEvent.change(screen.getByLabelText('Message body'), { target: { value: 'Half-written' } });
  expect(header().getByRole('button', { name: 'Resolve' })).toHaveAccessibleDescription('Resolve and stay here: your draft is not sent');
  fireEvent.click(header().getByRole('button', { name: 'Resolve' }));
  const toast = await toastGroup();
  expect(toast).toHaveTextContent('Conversation resolved. Your draft is still here, not sent.');
  expect(onAdvance).not.toHaveBeenCalled();
  expect(screen.getByLabelText('Message body')).toHaveValue('Half-written');
  fireEvent.keyDown(document.body, { key: 'j' });
  await waitFor(() => expect(onAdvance).toHaveBeenCalledWith(refund.id, invoice.id));
  expect(await toastGroup()).toHaveAccessibleName('Resolved: Refund for order 1042');
});

test('Next conversation in the toast opens the next one', async () => {
  const onAdvance = vi.fn();
  render(<Desk rows={[refund, invoice]} onSetStatus={vi.fn().mockResolvedValue(undefined)} onAdvance={onAdvance} />);
  fireEvent.change(screen.getByLabelText('Message body'), { target: { value: 'Half-written' } });
  fireEvent.click(header().getByRole('button', { name: 'Resolve' }));
  fireEvent.click(within(await toastGroup()).getByRole('button', { name: 'Next conversation' }));
  await waitFor(() => expect(onAdvance).toHaveBeenCalledWith(refund.id, invoice.id));
});

test('the last one in the list stays, and the toast says it was the last', async () => {
  const onAdvance = vi.fn();
  render(<Desk rows={[refund]} onSetStatus={vi.fn().mockResolvedValue(undefined)} onAdvance={onAdvance} />);
  expect(header().getByRole('button', { name: 'Resolve' })).toHaveAccessibleDescription('Resolve. This is the last one in this list');
  fireEvent.click(header().getByRole('button', { name: 'Resolve' }));
  expect(await toastGroup()).toHaveTextContent('Conversation resolved. That was the last one in this list.');
  expect(onAdvance).not.toHaveBeenCalled();
  expect(within(await toastGroup()).queryByRole('button', { name: 'Next conversation' })).toBeNull();
});

test('Z is Undo of the shown toast, outside a text field', async () => {
  const onSetStatus = vi.fn().mockResolvedValue(undefined);
  render(<Desk rows={[refund, invoice]} onSetStatus={onSetStatus} />);
  fireEvent.click(header().getByRole('button', { name: 'Resolve' }));
  await toastGroup();
  fireEvent.keyDown(screen.getByLabelText('Message body'), { key: 'z' });
  expect(onSetStatus).toHaveBeenCalledTimes(1);
  fireEvent.keyDown(document.body, { key: 'z' });
  await waitFor(() => expect(onSetStatus).toHaveBeenLastCalledWith(refund.id, 'open', { notify: false }));
});

test('the next conversation skips one a teammate is writing a reply in, not one a teammate only looks at', async () => {
  const onAdvance = vi.fn();
  const teammate = { agent_id: '55555555-5555-4555-8555-555555555555', name: 'Grace', writing: true, writing_since: null, edited_at: null, agent_token: null };
  const viewers = new Map([[invoice.id, [teammate]]]);
  const { unmount } = render(<Desk rows={[refund, invoice, third]} onSetStatus={vi.fn().mockResolvedValue(undefined)} onAdvance={onAdvance} viewers={viewers} />);
  fireEvent.click(header().getByRole('button', { name: 'Resolve' }));
  await waitFor(() => expect(onAdvance).toHaveBeenCalledWith(refund.id, third.id));
  unmount();
  onAdvance.mockClear();
  render(<Desk rows={[refund, invoice, third]} onSetStatus={vi.fn().mockResolvedValue(undefined)} onAdvance={onAdvance} viewers={new Map([[invoice.id, [{ ...teammate, writing: false }]]])} />);
  fireEvent.click(header().getByRole('button', { name: 'Resolve' }));
  await waitFor(() => expect(onAdvance).toHaveBeenCalledWith(refund.id, invoice.id));
});

test('resolving from the details stays on the conversation and offers Next conversation', async () => {
  const onAdvance = vi.fn();
  const onUpdate = vi.fn().mockResolvedValue({ ...refund, status: 'resolved' });
  render(<Desk rows={[refund, invoice]} onSetStatus={vi.fn().mockResolvedValue(undefined)} onAdvance={onAdvance} onUpdate={onUpdate} />);
  const details = within(screen.getByRole('complementary', { name: 'Conversation details' }));
  fireEvent.click(details.getByText('Open', { selector: '.status-pick summary *' }));
  fireEvent.click(details.getByRole('button', { name: 'Resolved' }));
  const toast = await toastGroup();
  expect(onUpdate).toHaveBeenCalledWith(refund.id, { status: 'resolved' });
  expect(onAdvance).not.toHaveBeenCalled();
  expect(within(toast).getByRole('button', { name: 'Next conversation' })).toBeInTheDocument();
});

test('in Mentions a resolve stays: there is no list to go on in', async () => {
  const onAdvance = vi.fn();
  render(<Desk rows={[refund, invoice]} onSetStatus={vi.fn().mockResolvedValue(undefined)} onAdvance={onAdvance} otherList={{ label: 'Mentions', content: null }} />);
  fireEvent.click(header().getByRole('button', { name: 'Resolve' }));
  expect(await toastGroup()).toHaveAccessibleName('Conversation resolved.');
  expect(onAdvance).not.toHaveBeenCalled();
});

test('opening another conversation by hand after an advance clears the toast', async () => {
  const onSetStatus = vi.fn().mockResolvedValue(undefined);
  const { rerender } = render(<InboxPage conversations={[refund, invoice, third]} selected={refund} onSetStatus={onSetStatus} onAdvance={vi.fn()} />);
  fireEvent.click(header().getByRole('button', { name: 'Resolve' }));
  rerender(<InboxPage conversations={[refund, invoice, third]} selected={invoice} onSetStatus={onSetStatus} onAdvance={vi.fn()} />);
  expect(await toastGroup()).toBeInTheDocument();
  rerender(<InboxPage conversations={[refund, invoice, third]} selected={third} onSetStatus={onSetStatus} onAdvance={vi.fn()} />);
  await waitFor(() => expect(screen.queryByRole('group', { name: /resolved/i })).not.toBeInTheDocument());
});

// The list as the route has it: read again after a change, without a conversation the change took out of it (Open).
function Refetching({ start, onAdvance, ...rest }: { start: Conversation; onAdvance: (from: string, to: string) => void } & Partial<Parameters<typeof InboxPage>[0]>) {
  const all = [refund, invoice, third];
  const [rows, setRows] = useState(all);
  const [open, setOpen] = useState(start);
  const drop = (id: string, status?: string) => {
    if (status === 'resolved') setRows((now) => now.filter((item) => item.id !== id));
    setOpen((now) => (now.id === id && status ? { ...now, status: status as Conversation['status'] } : now));
  };
  const onSetStatus = async (id: string, status: string) => { drop(id, status); return undefined; };
  const onUpdate = async (id: string, changes: { status?: string }) => { drop(id, changes.status); return { ...open, ...changes }; };
  return <InboxPage conversations={rows} selected={open} onSetStatus={onSetStatus as never} onUpdate={onUpdate as never} onMessage={vi.fn().mockResolvedValue(undefined)}
    onAdvance={(from, to) => { onAdvance(from, to); setOpen(all.find((item) => item.id === to)!); }} {...rest} />;
}

// A resolve that stayed reads the list as it was then: the list read again no longer holds the resolved row.
test('Next conversation after a resolve that stayed opens the row that was under it, once the list dropped it', async () => {
  const onAdvance = vi.fn();
  render(<Refetching start={invoice} onAdvance={onAdvance} />);
  fireEvent.change(screen.getByLabelText('Message body'), { target: { value: 'Half-written' } });
  fireEvent.click(header().getByRole('button', { name: 'Resolve' }));
  fireEvent.click(within(await toastGroup()).getByRole('button', { name: 'Next conversation' }));
  await waitFor(() => expect(onAdvance).toHaveBeenCalledWith(invoice.id, third.id));
  // The draft stayed on the conversation left behind: the toast no longer says it is here.
  const toast = await screen.findByRole('group', { name: 'Resolved: Invoice address' });
  expect(toast).not.toHaveTextContent('Your draft is still here');
});

test('J after a resolve that stayed opens the row that was under it, once the list dropped it', async () => {
  const onAdvance = vi.fn();
  render(<Refetching start={invoice} onAdvance={onAdvance} />);
  fireEvent.change(screen.getByLabelText('Message body'), { target: { value: 'Half-written' } });
  fireEvent.click(header().getByRole('button', { name: 'Resolve' }));
  await toastGroup();
  fireEvent.keyDown(document.body, { key: 'j' });
  await waitFor(() => expect(onAdvance).toHaveBeenCalledWith(invoice.id, third.id));
});

test('Next conversation after a resolve from the details opens the row that was under it, once the list dropped it', async () => {
  const onAdvance = vi.fn();
  render(<Refetching start={invoice} onAdvance={onAdvance} />);
  const details = within(screen.getByRole('complementary', { name: 'Conversation details' }));
  fireEvent.click(details.getByText('Open', { selector: '.status-pick summary *' }));
  fireEvent.click(details.getByRole('button', { name: 'Resolved' }));
  fireEvent.click(within(await toastGroup()).getByRole('button', { name: 'Next conversation' }));
  await waitFor(() => expect(onAdvance).toHaveBeenCalledWith(invoice.id, third.id));
});
