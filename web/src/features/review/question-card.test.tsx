import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import type { ComponentProps } from 'react';
import { beforeEach, expect, test, vi } from 'vitest';
import { AGENT, CARD, CONVERSATION, DECISION, OTHER_CONVERSATION, candidate, chatItem, detail, suggestion } from './intake.test.fixture';
import { QuestionCard } from './question-card';

const { api } = vi.hoisted(() => ({ api: { messages: vi.fn() } }));
vi.mock('../../api/client', () => ({ api }));

const props = (overrides: Partial<ComponentProps<typeof QuestionCard>> = {}): ComponentProps<typeof QuestionCard> => ({
  item: detail(), timezone: 'UTC', channelName: () => 'Zalo HC Labs', agentName: (id) => (id === AGENT ? 'Ann Agent' : 'a teammate'),
  onDecide: vi.fn().mockResolvedValue(undefined), ...overrides,
});
const view = (values: ComponentProps<typeof QuestionCard>) => <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
  <QuestionCard {...values} /></QueryClientProvider>;
const show = (overrides: Partial<ComponentProps<typeof QuestionCard>> = {}) => {
  const values = props(overrides);
  render(view(values));
  return values;
};
const thread = () => screen.getByRole('list', { name: 'Messages' });
const uuid = (n: number) => `00000000-0000-4000-8000-${String(n).padStart(12, '0')}`;

beforeEach(() => { vi.clearAllMocks(); api.messages.mockResolvedValue({ items: [] }); });

test('the card asks one question and names who wrote, how many messages and which group', () => {
  show();
  expect(screen.getByRole('article', { name: 'Lan Nguyen sent 2 messages. What should happen with them?' })).toBeInTheDocument();
  expect(screen.getByText(/^Group Customer A support · Zalo HC Labs ·/)).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Decide' })).not.toBeInTheDocument();
  expect(screen.queryByRole('radio')).not.toBeInTheDocument();
});

test('a picture never hides the text sent after it', () => {
  show({ item: detail({ item_count: 2, items: [chatItem({ body: '[picture]', files: [{ name: 'image-1', content_type: 'image/png', status: 'stored', size: 10, error: null }] }),
    chatItem({ id: uuid(2), body: 'Can I still edit this slip?', occurred_at: '2026-10-26T02:01:00Z' })] }) });
  expect(within(thread()).getByRole('button', { name: /image-1/ }).querySelector('img')).toHaveAttribute('src', `/api/v1/intake/gatherings/${CARD}/items/${chatItem().id}/files/0`);
  expect(within(thread()).getByText('Can I still edit this slip?')).toBeInTheDocument();
  expect(within(thread()).queryByText('[picture]')).not.toBeInTheDocument();
});

test('what was said before and after reads in order around the new messages, two earlier ones first', () => {
  const said = (n: number, body: string, at: string, role: 'customer' | 'staff' = 'customer', name = 'Anh') =>
    chatItem({ id: uuid(n), body, occurred_at: at, role, sender: { kind: 'zalo_uid', value: `v${n}`, name } });
  show({ item: detail({ context: [said(1, 'oldest', '2026-10-26T01:00:00Z'), said(2, 'second', '2026-10-26T01:10:00Z'), said(3, 'third', '2026-10-26T01:20:00Z'),
    said(4, 'It is paid already', '2026-10-26T02:03:00Z', 'staff', 'Tu')], team_reply: { name: 'Tu', at: '2026-10-26T02:03:00Z', customer_wrote_since: false } }) });
  const read = () => within(thread()).getAllByRole('listitem').map((entry) => entry.textContent);
  expect(read()).toHaveLength(4);
  expect(read()[0]).toMatch(/Anh.*earlier.*second/);
  expect(read()[2]).toMatch(/Lan Nguyen.*The scale stopped printing labels.*Since this morning/);
  expect(read()[3]).toMatch(/Tu.*Staff.*after.*It is paid already/);
  expect(screen.getByText('Tu answered in the group. Lan Nguyen has not written since.')).toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Show earlier messages' }));
  expect(read()[0]).toMatch(/oldest/);
  expect(screen.queryByRole('button', { name: 'Show earlier messages' })).not.toBeInTheDocument();
});

test('one line says whether the team answered', () => {
  const values = props();
  const { rerender } = render(view(values));
  expect(screen.getByText('Nobody on the team has answered since.')).toBeInTheDocument();
  rerender(view({ ...values, item: detail({ team_reply: { name: 'Tu', at: '2026-10-26T02:03:00Z', customer_wrote_since: true } }) }));
  expect(screen.getByText('Tu answered in the group, then Lan Nguyen wrote again.')).toBeInTheDocument();
  rerender(view({ ...values, item: detail({ place: { kind: 'direct', name: null }, team_reply: { name: null, at: '2026-10-26T02:03:00Z', customer_wrote_since: false } }) }));
  expect(screen.getByText('A teammate answered in the chat. Lan Nguyen has not written since.')).toBeInTheDocument();
});

test('a long card folds the messages after the fifth, and one press shows them', () => {
  const items = Array.from({ length: 8 }, (_, n) => chatItem({ id: uuid(n), body: `line ${n}`, occurred_at: `2026-10-26T0${n}:00:00Z` }));
  show({ item: detail({ items, item_count: 8 }) });
  expect(within(thread()).queryByText('line 5')).not.toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Show 3 more messages' }));
  expect(within(thread()).getByText('line 7')).toBeInTheDocument();
});

test("AI's pick comes first with how sure it is and why, and its one button follows it", () => {
  const values = show({ item: detail({ suggestion: suggestion(), candidates: [candidate({ conversation_id: OTHER_CONVERSATION, subject: 'Login fails', conversation_ref: '#12' }), candidate({ conversation_ref: '#144' })] }) });
  const choices = within(screen.getByRole('list', { name: 'What should happen' })).getAllByRole('listitem');
  expect(choices[0]).toHaveTextContent('AI suggests · 92% sure');
  expect(choices[0]).toHaveTextContent('#144 Scale prints blank labels');
  expect(choices[0]).toHaveTextContent('Why AI picked it: Same scale, same morning');
  expect(choices[1]).toHaveTextContent('#12 Login fails');
  // Said once: no second press for the same thing, and no other word for how sure AI is.
  expect(screen.getAllByRole('button', { name: 'Add to #144' })).toHaveLength(1);
  expect(screen.queryByText(/not sure/i)).not.toBeInTheDocument();
  fireEvent.click(within(choices[0]).getByRole('button', { name: 'Add to #144' }));
  expect(values.onDecide).toHaveBeenCalledWith({ action: 'attach', conversation_id: CONVERSATION, follows_decision_id: DECISION });
});

test('another conversation says who has it and its last message, and one press adds the card to it', () => {
  const values = show({ item: detail({ candidates: [candidate({ conversation_ref: '#139', assignee_name: 'Tu', message_count: 3, last_message: { body: 'The price column is missing', from_team: false, at: '2026-10-25T02:00:00Z' } })] }) });
  const row = screen.getByText('#139 Scale prints blank labels').closest('li')!;
  expect(row).toHaveTextContent('Open · Tu · “The price column is missing”');
  fireEvent.click(within(row).getByRole('button', { name: 'Add to #139' }));
  expect(values.onDecide).toHaveBeenCalledWith({ action: 'attach', conversation_id: CONVERSATION });
});

test("a conversation's messages open in place, the last four with their pictures, with a link to all of it", async () => {
  const message = (n: number, body: string, attachments: unknown[] = []) => ({ id: uuid(n), kind: 'incoming', body, author_name: null, created_at: '2026-10-25T02:00:00Z', attachments });
  api.messages.mockResolvedValue({ items: [message(1, 'one'), { ...message(2, 'INTERNAL'), kind: 'note' }, message(3, 'two'), message(4, 'three'), message(5, 'four'), { ...message(7, 'We received your request #1'), kind: 'outgoing', notice_kind: 'received' },
    message(6, '[picture]', [{ id: uuid(9), message_id: uuid(6), filename: 'label.png', content_type: 'image/png', size: 10, sha256: '0'.repeat(64), inline: false, created_at: '2026-10-25T02:00:00Z' }])] });
  show({ item: detail({ candidates: [candidate({ conversation_ref: '#139', message_count: 5 })] }) });
  expect(api.messages).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole('button', { name: 'Show last 4 messages of #139' }));
  expect(await screen.findByText('four')).toBeInTheDocument();
  // "[picture]" says nothing the picture does not.
  expect(screen.queryByText('[picture]')).not.toBeInTheDocument();
  expect(screen.queryByText('one')).not.toBeInTheDocument();
  expect(screen.queryByText('INTERNAL')).not.toBeInTheDocument();
  // The channel's automatic notice is no message of the team, and takes no place of one.
  expect(screen.queryByText('We received your request #1')).not.toBeInTheDocument();
  expect(screen.getByText('two')).toBeInTheDocument();
  expect(screen.getByText('label.png')).toBeInTheDocument();
  expect(screen.getByRole('link', { name: 'Open #139 in full' })).toHaveAttribute('href', `/conversations/${CONVERSATION}`);
});

test('the conversation AI picked shows its messages without a press', async () => {
  api.messages.mockResolvedValue({ items: [{ id: uuid(1), kind: 'incoming', body: 'it prints nothing', author_name: null, created_at: '2026-10-25T02:00:00Z', attachments: [] }] });
  show({ item: detail({ suggestion: suggestion(), candidates: [candidate({ message_count: 1 })] }) });
  expect(await screen.findByText('it prints nothing')).toBeInTheDocument();
  expect(api.messages).toHaveBeenCalledWith(CONVERSATION);
});

test('a conversation that adding reopens says so; a thank-you keeps it resolved', () => {
  const resolved = candidate({ status: 'resolved', resolved: true });
  const values = props({ item: detail({ candidates: [resolved] }) });
  const { rerender } = render(view(values));
  expect(screen.getByText(/Resolved: adding reopens it/)).toBeInTheDocument();
  rerender(view({ ...values, item: detail({ candidates: [resolved], suggestion: suggestion({ target_status: 'resolved', reply_kind: 'acknowledgement' }) }) }));
  expect(screen.getByText(/Resolved: a thank-you, so it stays resolved/)).toBeInTheDocument();
});

test('a new conversation takes the first line without the command typed first; both can be changed', () => {
  const values = show({ item: detail({ items: [chatItem({ body: 'Bug The printer jams\nsecond line' })], commands: ['bug'], candidates: [] }) });
  expect(screen.getByText('New conversation: The printer jams')).toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Create conversation' }));
  expect(values.onDecide).toHaveBeenLastCalledWith({ action: 'create', subject: 'The printer jams' });
});

test('a card that starts with a picture is named by the first words, or by nothing when there are none', () => {
  const picture = chatItem({ body: '[picture]', files: [{ name: 'image-1', content_type: 'image/png', status: 'stored', size: 10, error: null }] });
  const values = props({ item: detail({ candidates: [], items: [picture, chatItem({ id: uuid(2), body: 'Can I still edit this slip?' })] }) });
  const { rerender } = render(view(values));
  expect(screen.getByText('New conversation: Can I still edit this slip?')).toBeInTheDocument();
  rerender(view({ ...values, item: detail({ candidates: [], item_count: 1, items: [picture] }) }));
  expect(screen.getByText('New conversation')).toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Create conversation' }));
  expect(values.onDecide).toHaveBeenCalledWith({ action: 'create' });
});

test('a person picks the command of a new conversation', () => {
  const values = show({ item: detail({ candidates: [] }) });
  fireEvent.click(screen.getByRole('button', { name: 'Change subject' }));
  fireEvent.change(screen.getByLabelText('Command (optional)'), { target: { value: 'question' } });
  fireEvent.click(screen.getByRole('button', { name: 'Create conversation' }));
  expect(values.onDecide).toHaveBeenCalledWith({ action: 'create', subject: 'The scale stopped printing labels', command: 'question' });
});

test('a suggestion to join a conversation the card no longer lists still says what the press does to it', () => {
  const values = props({ item: detail({ candidates: [], suggestion: suggestion({ target_status: 'closed' }) }) });
  const { rerender } = render(view(values));
  expect(screen.getByText('Closed: adding reopens it')).toBeInTheDocument();
  // A closed conversation reopens whatever joins it; a resolved one stays resolved on a thank-you.
  for (const [target_status, reply_kind, says] of [['closed', 'acknowledgement', 'Closed: adding reopens it'], ['resolved', 'substantive', 'Resolved: adding reopens it'],
    ['resolved', 'acknowledgement', 'Resolved: a thank-you, so it stays resolved'], ['open', 'substantive', 'Open']] as const) {
    rerender(view({ ...values, item: detail({ candidates: [], suggestion: suggestion({ target_status, reply_kind }) }) }));
    expect(screen.getByText(says)).toBeInTheDocument();
  }
});

test('changing the subject keeps following what AI suggested', () => {
  const values = show({ item: detail({ candidates: [], suggestion: suggestion({ action: 'create', target_conversation_id: null, target_subject: null, target_status: null, subject: 'Scale prints nothing', command: 'bug' }) }) });
  expect(screen.getByText('New conversation: Scale prints nothing')).toBeInTheDocument();
  expect(screen.getAllByRole('button', { name: 'Create conversation' })).toHaveLength(1);
  fireEvent.click(screen.getByRole('button', { name: 'Change subject' }));
  expect(screen.getByLabelText('Command (optional)')).toHaveValue('bug');
  fireEvent.change(screen.getByLabelText('Subject'), { target: { value: 'Scale is broken' } });
  fireEvent.click(screen.getByRole('button', { name: 'Create conversation' }));
  expect(values.onDecide).toHaveBeenCalledWith({ action: 'create', subject: 'Scale is broken', command: 'bug', follows_decision_id: DECISION });
});

test('setting aside records that the team answered, or that it is only chat', async () => {
  const values = props();
  const { rerender } = render(view(values));
  fireEvent.click(screen.getByRole('button', { name: 'Set aside' }));
  expect(values.onDecide).toHaveBeenLastCalledWith({ action: 'ignore', ignore_reason: 'chat' });
  await waitFor(() => expect(screen.getByRole('button', { name: 'Set aside' })).toBeEnabled());
  rerender(view({ ...values, item: detail({ team_reply: { name: 'Tu', at: '2026-10-26T02:03:00Z', customer_wrote_since: false } }) }));
  fireEvent.click(screen.getByRole('button', { name: 'Set aside' }));
  expect(values.onDecide).toHaveBeenLastCalledWith({ action: 'ignore', ignore_reason: 'handled_in_chat' });
});

test('a suggestion older than the last messages is no button: it says what it covers', () => {
  const values = show({ item: detail({ suggestion: suggestion({ action: 'ignore', target_conversation_id: null, target_subject: null, target_status: null, ignore_reason: 'chat', reads_whole_card: false }) }) });
  expect(screen.getByText('AI read only the earlier messages, before Lan Nguyen wrote again. It suggested: Nothing to do: just chat.')).toBeInTheDocument();
  expect(screen.queryByText(/AI suggests/)).not.toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Set aside' }));
  expect(values.onDecide).toHaveBeenCalledWith({ action: 'ignore', ignore_reason: 'chat' });
});

test('a suggestion without a reason shows no reason line', () => {
  show({ item: detail({ suggestion: suggestion({ reason: null }) }) });
  expect(screen.queryByText(/Why AI picked it/)).not.toBeInTheDocument();
});

test('more than three other conversations fold; one press shows them all', () => {
  show({ item: detail({ candidates: Array.from({ length: 5 }, (_, n) => candidate({ conversation_id: uuid(n), subject: `Case ${n}`, conversation_ref: `#${n}` })) }) });
  expect(screen.queryByText('#3 Case 3')).not.toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Show 2 more conversations' }));
  expect(screen.getByText('#4 Case 4')).toBeInTheDocument();
});

test('a call that was not saved says so and can be sent again', async () => {
  const onDecide = vi.fn().mockRejectedValueOnce(new Error('API 500')).mockResolvedValueOnce(undefined);
  show({ onDecide });
  fireEvent.click(screen.getByRole('button', { name: 'Create conversation' }));
  // Nothing else can be pressed while it is saved.
  expect(screen.getByRole('button', { name: 'Set aside' })).toBeDisabled();
  expect(await screen.findByRole('alert')).toHaveTextContent('It was not saved');
  fireEvent.click(screen.getByRole('button', { name: 'Create conversation' }));
  await waitFor(() => expect(screen.queryByRole('alert')).not.toBeInTheDocument());
  expect(onDecide).toHaveBeenCalledTimes(2);
});

test('a card says when it holds a password, waits behind another, was put back or was taken back', () => {
  const values = props({ item: detail({ review_reason: 'credential' }) });
  const { rerender } = render(view(values));
  expect(screen.getByText(/Ask the customer to change it/)).toBeInTheDocument();
  rerender(view({ ...values, item: detail({ suggestion: suggestion({ not_applied_reason: 'credential' }) }) }));
  expect(screen.getByText(/Ask the customer to change it/)).toBeInTheDocument();
  rerender(view({ ...values, item: detail({ review_reason: 'lane_blocked' }) }));
  expect(screen.queryByText(/Ask the customer to change it/)).not.toBeInTheDocument();
  expect(screen.getByText('An earlier card of this customer waits above.')).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'About Lan Nguyen’s earlier card' })).toHaveAccessibleDescription('Deciding that one first keeps their messages in order.');
  rerender(view({ ...values, item: detail({ review_reason: 'requeued', requeued_by_agent_id: AGENT }) }));
  expect(screen.getByText('Put back by Ann Agent')).toBeInTheDocument();
  const detached = { action: 'review' as const, rule: 'detached', basis: 'default' as const, target_conversation_id: null };
  rerender(view({ ...values, item: detail({ review_reason: 'requeued', rules: detached, requeued_by_agent_id: AGENT }) }));
  expect(screen.getByText('Taken back from a conversation by Ann Agent')).toBeInTheDocument();
  rerender(view({ ...values, item: detail({ review_reason: 'requeued', rules: detached }) }));
  expect(screen.getByText('Taken back from a conversation')).toBeInTheDocument();
});
