import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { setupProgress as setupFixture } from './../../test-setup-progress';
import { beforeAll, beforeEach, describe, expect, test, vi } from 'vitest';
import { OutboundRefusedError } from '../../api/outbound-error';
import { ReplyConflictError } from '../../api/client';
import { InboxRoute } from './inbox-route';
import { askInbox } from '../shell/inbox-intents';
import { readRecent } from '../shell/recent-items';
import { testRouter } from './test-router';
import { permissionsOf, rolesOf } from '../../test-roles';
import { presenceViewPart } from './presence-part';
import { articleRequestPart } from './article-request-part';

const api = vi.hoisted(() => ({
  announcePresence: vi.fn(async (_id: string, _body: unknown): Promise<{ viewers: unknown[]; heartbeat_seconds: number }> => ({ viewers: [], heartbeat_seconds: 5 })), leavePresence: vi.fn(async () => undefined),
  me: vi.fn(), conversations: vi.fn(), conversation: vi.fn(), agents: vi.fn(), tags: vi.fn(), messages: vi.fn(), timeEntries: vi.fn(),
  updateConversation: vi.fn(), bulkUpdateConversations: vi.fn(), createMessage: vi.fn(), createTag: vi.fn(), config: vi.fn(),
  addConversationTag: vi.fn(), removeConversationTag: vi.fn(), retryDelivery: vi.fn(),
  contacts: vi.fn(), createContact: vi.fn(), createConversation: vi.fn(),
  savedReplies: vi.fn(async (): Promise<{ items: unknown[] }> => ({ items: [] })), contact: vi.fn(),
  channelCounts: vi.fn(async () => ({ types: [{ type: 'email', count: 1 }] })),
  emailChannelOf: vi.fn(),
  setupProgress: vi.fn(async (): Promise<unknown> => ({ steps: [], plan: [], summary: null, answers: null, migration_request: null, complete: true, recommended: null })), setSetupGuideHidden: vi.fn(async (hidden: boolean) => ({ hidden })),
  emailChannel: vi.fn(async () => ({ channel: null, inbound_url: 'https://desk.example.com/api/v1/channels/email/inbound', smtp: { configured: false, host: '', port: 587, starttls: true, authenticated: false }, from_policy: 'verified', sending_from: null })),
}));

vi.mock('../../api/client', () => ({ api, InvalidRequestError: class extends Error {}, ReplyConflictError: class extends Error {} }));
vi.mock('./presence-api', () => ({ presenceApi: { announce: api.announcePresence, leave: api.leavePresence }, RetryLater: class extends Error {} }));
// The window that starts a conversation reads the workspace's email channels: one here, its default.
const emailChannelID = '99999999-9999-4999-8999-999999999999';
vi.mock('../../api/channels', () => ({ channelsApi: {
  list: async () => ({ items: [{ id: emailChannelID, type: 'email', name: 'Email', enabled: true }], types: [{ type: 'email', default_channel_id: emailChannelID }] }),
  email: () => api.emailChannel(),
} }));
vi.mock('../contacts/contact-api', () => ({ contactApi: { startConversation: api.createConversation, searchContacts: api.contacts }, existingContact: () => undefined }));
const views = vi.hoisted(() => ({
  list: vi.fn(async (): Promise<{ items: unknown[] }> => ({ items: [] })), trash: vi.fn(async (): Promise<{ items: unknown[] }> => ({ items: [] })),
  create: vi.fn(), update: vi.fn(), remove: vi.fn(), restore: vi.fn(),
}));
vi.mock('../../api/saved-views', () => ({ savedViewsApi: views }));
// A workspace with no custom field: the details show no Fields section.
vi.mock('../../api/conversation-fields', async (original) => ({ ...(await original<typeof import('../../api/conversation-fields')>()),
  fieldsApi: { list: vi.fn(async () => ({ items: [], limit: 100 })), values: vi.fn(async () => ({ items: [], missing_to_close: [] })) } }));
// The workspace's help centers: one, the primary, unless a test says otherwise.
const helpCenters = vi.hoisted(() => ({ list: vi.fn(async (): Promise<unknown> => ({ help_centers: [], limit: 20 })) }));
vi.mock('../kb/help-centers-api', async (original) => ({ ...(await original<typeof import('../kb/help-centers-api')>()),
  helpCentersApi: { list: helpCenters.list } }));
vi.mock('@tanstack/react-router', async () => (await import('./test-router')).routerModule);
// The drafts of the open conversation; a test sets what the server holds.
const drafts = vi.hoisted(() => ({ list: vi.fn(async (_conversation: string, _before?: string): Promise<unknown> => ({ items: [], next_before: null })) }));
vi.mock('./ai-draft-api', async (original) => ({ ...(await original<typeof import('./ai-draft-api')>()),
  aiDraftApi: { list: drafts.list, get: vi.fn(), create: vi.fn(), discard: vi.fn(), restore: vi.fn() } }));
beforeEach(() => testRouter.reset());

const conversation = (id: string, subject: string) => ({ latest_reply_number: 0,
  id, contact_id: '22222222-2222-4222-8222-222222222222', contact_name: 'Mai Linh', subject,
  status: 'open' as const, priority: 'normal' as const, assignee_id: null, tags: [], channel: 'email' as const, origin: null, help_center: null,
  created_at: '2026-10-14T00:00:00Z', updated_at: '2026-10-14T00:00:00Z',
});

// A ticket opened by its address must not wait for the list or for the conversation detail before it asks for
// its messages: those three requests are independent, and a chain of them costs a round trip each.

// The presence chunk loads once a conversation is open; start with it there, so no test ends while it is
// still on its way (vitest refuses a module asked for after the test environment is gone).
beforeAll(async () => {
  presenceViewPart.preload();
  await import('./presence-view');
});

test('a ticket opened by its address asks for its messages and time entries at once, before the list or the detail arrive', async () => {
  const id = '11111111-1111-4111-8111-111111111111';
  testRouter.params = { conversationId: id };
  try {
    api.me.mockResolvedValue({ timezone: 'UTC', permissions: permissionsOf('agent') });
    api.conversations.mockReset();
    api.conversations.mockReturnValue(new Promise(() => {})); // the list never answers in this test
    api.conversation.mockReturnValue(new Promise(() => {})); // nor does the detail
    api.agents.mockResolvedValue({ items: [] });
    api.tags.mockResolvedValue({ items: [] });
    api.messages.mockReset();
    api.messages.mockReturnValue(new Promise(() => {}));
    api.timeEntries.mockReset();
    api.timeEntries.mockReturnValue(new Promise(() => {}));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={client}><InboxRoute /></QueryClientProvider>);
    await waitFor(() => expect(api.messages).toHaveBeenCalledWith(id));
    expect(api.timeEntries).toHaveBeenCalledWith(id);
    // The side lists wait for the session (they ask only for what its roles may read); they still go out.
    await waitFor(() => { for (const side of [api.agents, api.tags, api.savedReplies, api.emailChannel]) expect(side).toHaveBeenCalled(); });
    expect(api.conversations).toHaveBeenCalled();
    expect(api.conversation).toHaveBeenCalledWith(id);
    // What the open ticket needs goes out before the side lists (agents, tags, saved replies, channel): a
    // browser allows only six HTTP/1.1 connections per host, and the later requests wait for a free one.
    const first = (mock: { mock: { invocationCallOrder: number[] } }) => mock.mock.invocationCallOrder[0];
    for (const critical of [api.conversations, api.conversation, api.messages, api.timeEntries]) {
      for (const side of [api.agents, api.tags, api.savedReplies, api.emailChannel, views.list, views.trash]) {
        // The saved views load with their lazy menu, possibly after this test ends; when they did load, it was later.
        if (side.mock.calls.length === 0 && (side === views.list || side === views.trash)) continue;
        expect(first(critical), 'a side list was requested before the open ticket').toBeLessThan(first(side));
      }
    }
  } finally {
    testRouter.params = {};
  }
});

// A ticket opened by its address that is not in the list shows nothing of another ticket: not its header, not its
// composer. A reply typed under the wrong header would go to the wrong customer.
test('a ticket opened by address that is not in the list never shows another ticket\'s header, and offers no reply box, while its detail is missing', async () => {
  const alpha = conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation');
  const bravo = conversation('33333333-3333-4333-8333-333333333333', 'Bravo conversation');
  testRouter.params = { conversationId: bravo.id };
  try {
    api.me.mockResolvedValue({ timezone: 'UTC', permissions: permissionsOf('agent') });
    api.conversations.mockReset();
    api.conversations.mockResolvedValue({ items: [alpha], page: 1, page_size: 50 });
    let resolveDetail!: (value: typeof bravo) => void;
    api.conversation.mockReset();
    api.conversation.mockReturnValue(new Promise((resolve) => { resolveDetail = resolve; }));
    api.agents.mockResolvedValue({ items: [] });
    api.tags.mockResolvedValue({ items: [] });
    api.messages.mockReset();
    api.messages.mockResolvedValue({ items: [] });
    api.timeEntries.mockResolvedValue({ items: [], deleted_count: 0 });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={client}><InboxRoute /></QueryClientProvider>);
    await waitFor(() => expect(api.messages).toHaveBeenCalledWith(bravo.id));
    await screen.findByRole('button', { name: /alpha conversation/i }); // the list has arrived, the detail has not
    expect(screen.queryByRole('heading', { name: 'Alpha conversation' })).toBeNull();
    expect(screen.queryByLabelText('Message body')).toBeNull(); // nothing can be sent yet: there is no reply box
    expect(api.messages).not.toHaveBeenCalledWith(alpha.id);
    resolveDetail(bravo);
    expect(await screen.findByRole('heading', { name: 'Bravo conversation' })).toBeInTheDocument();
    await waitFor(() => expect(screen.getAllByLabelText('Message body').some((box) => !(box as HTMLTextAreaElement).disabled)).toBe(true));
  } finally {
    testRouter.params = {};
  }
});

test('a ticket whose detail fails to load never gets a usable composer, and nothing is sent to the first listed ticket', async () => {
  const alpha = conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation');
  const bravo = conversation('33333333-3333-4333-8333-333333333333', 'Bravo conversation');
  testRouter.params = { conversationId: bravo.id };
  try {
    api.me.mockResolvedValue({ timezone: 'UTC', permissions: permissionsOf('agent') });
    api.conversations.mockReset();
    api.conversations.mockResolvedValue({ items: [alpha], page: 1, page_size: 50 });
    api.conversation.mockReset();
    api.conversation.mockRejectedValue(new Error('server error'));
    api.agents.mockResolvedValue({ items: [] });
    api.tags.mockResolvedValue({ items: [] });
    api.messages.mockReset();
    api.messages.mockResolvedValue({ items: [] });
    api.timeEntries.mockResolvedValue({ items: [], deleted_count: 0 });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={client}><InboxRoute /></QueryClientProvider>);
    await screen.findByRole('button', { name: /alpha conversation/i });
    await waitFor(() => expect(api.conversation).toHaveBeenCalledWith(bravo.id));
    await new Promise((resolve) => setTimeout(resolve, 50));
    expect(screen.queryByRole('heading', { name: 'Alpha conversation' })).toBeNull();
    expect(screen.queryByLabelText('Message body')).toBeNull();
    expect(api.createMessage).not.toHaveBeenCalled();
  } finally {
    testRouter.params = {};
  }
});

// A ticket the person opens from the list has its row already. Its header and composer come from that row at
// once; the detail request is not made, and a slow one would not matter. This is what keeps a warm open fast.
test('opening a listed ticket renders its header and asks for its messages without any detail request', async () => {
  const alpha = conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation');
  const bravo = conversation('33333333-3333-4333-8333-333333333333', 'Bravo conversation');
  api.me.mockResolvedValue({ timezone: 'UTC', permissions: permissionsOf('agent') });
  api.conversations.mockReset();
  api.conversations.mockResolvedValue({ items: [alpha, bravo], page: 1, page_size: 50 });
  api.conversation.mockReset();
  api.conversation.mockReturnValue(new Promise(() => {}));
  api.agents.mockResolvedValue({ items: [] });
  api.tags.mockResolvedValue({ items: [] });
  api.messages.mockReset();
  api.messages.mockResolvedValue({ items: [] });
  api.timeEntries.mockResolvedValue({ items: [], deleted_count: 0 });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}><InboxRoute /></QueryClientProvider>);
  await screen.findByRole('button', { name: /bravo conversation/i });
  fireEvent.click(screen.getByRole('button', { name: /bravo conversation/i }));
  expect(await screen.findByRole('heading', { name: 'Bravo conversation' })).toBeInTheDocument();
  await waitFor(() => expect(api.messages).toHaveBeenCalledWith(bravo.id));
  expect(api.conversation).not.toHaveBeenCalled();
});

// The list row has no rules that ran and a listed email ticket makes no detail read: the messages read brings them (#867).
test('a listed email ticket opened from the list names the rules that ran on it from its messages read, still without a detail request', async () => {
  const alpha = conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation');
  const bravo = { ...conversation('33333333-3333-4333-8333-333333333333', 'Bravo conversation'), may_tell_customer: false };
  api.me.mockResolvedValue({ timezone: 'UTC', permissions: permissionsOf('agent') });
  api.conversations.mockReset();
  api.conversations.mockResolvedValue({ items: [alpha, bravo], page: 1, page_size: 50 });
  api.conversation.mockReset();
  api.conversation.mockReturnValue(new Promise(() => {}));
  api.agents.mockResolvedValue({ items: [] });
  api.tags.mockResolvedValue({ items: [] });
  api.messages.mockReset();
  api.messages.mockImplementation(async (id: string) => (id === bravo.id ? { items: [],
    arrival_rules: [{ rule_id: null, name: 'Billing → Ana', at: '2026-12-01T10:24:01Z', outcome: 'applied', skipped: [], applied: [{ action: 'priority', priority: 'urgent' }] }],
    time_rules: [{ rule_id: null, name: 'Escalate', at: '2026-12-02T10:24:01Z', outcome: 'applied', skipped: [], applied: [{ action: 'priority', priority: 'high' }],
      wait: { state: 'waiting_on_team', hours: 24, since: '2026-12-01T10:24:01Z' } }] } : { items: [], arrival_rules: [], time_rules: [] }));
  api.timeEntries.mockResolvedValue({ items: [], deleted_count: 0 });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}><InboxRoute /></QueryClientProvider>);
  await screen.findByRole('button', { name: /bravo conversation/i });
  fireEvent.click(screen.getByRole('button', { name: /bravo conversation/i }));
  expect(await screen.findByText((_, el) => el?.tagName === "P" && /Rule Billing → Ana.*set priority Urgent/.test(el.textContent ?? ""))).toBeInTheDocument();
  expect(await screen.findByText((_, el) => el?.tagName === "P" && /Escalate after 24 h waiting on the team/.test(el.textContent ?? ""))).toBeInTheDocument();
  expect(api.conversation).not.toHaveBeenCalled();
});

test('a ticket opened by an address that is in the list renders from its row while the detail is still pending', async () => {
  const alpha = conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation');
  const bravo = conversation('33333333-3333-4333-8333-333333333333', 'Bravo conversation');
  testRouter.params = { conversationId: bravo.id };
  try {
    api.me.mockResolvedValue({ timezone: 'UTC', permissions: permissionsOf('agent') });
    api.conversations.mockReset();
    api.conversations.mockResolvedValue({ items: [alpha, bravo], page: 1, page_size: 50 });
    api.conversation.mockReset();
    api.conversation.mockReturnValue(new Promise(() => {})); // never answers
    api.agents.mockResolvedValue({ items: [] });
    api.tags.mockResolvedValue({ items: [] });
    api.messages.mockReset();
    api.messages.mockResolvedValue({ items: [] });
    api.timeEntries.mockResolvedValue({ items: [], deleted_count: 0 });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={client}><InboxRoute /></QueryClientProvider>);
    expect(await screen.findByRole('heading', { name: 'Bravo conversation' })).toBeInTheDocument();
    await waitFor(() => expect(screen.getAllByLabelText('Message body').some((box) => !(box as HTMLTextAreaElement).disabled)).toBe(true));
  } finally {
    testRouter.params = {};
  }
});

// When the ticket an address names cannot be loaded, the pane says so and offers to try again.
test('a ticket whose detail fails to load says so and Retry asks for it again', async () => {
  const alpha = conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation');
  const bravo = conversation('33333333-3333-4333-8333-333333333333', 'Bravo conversation');
  testRouter.params = { conversationId: bravo.id };
  try {
    api.me.mockResolvedValue({ timezone: 'UTC', permissions: permissionsOf('agent') });
    api.conversations.mockReset();
    api.conversations.mockResolvedValue({ items: [alpha], page: 1, page_size: 50 });
    api.conversation.mockReset();
    api.conversation.mockRejectedValueOnce(new Error('server error')).mockResolvedValue(bravo);
    api.agents.mockResolvedValue({ items: [] });
    api.tags.mockResolvedValue({ items: [] });
    api.messages.mockReset();
    api.messages.mockResolvedValue({ items: [] });
    api.timeEntries.mockResolvedValue({ items: [], deleted_count: 0 });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={client}><InboxRoute /></QueryClientProvider>);
    const alert = await screen.findByRole('alert');
    expect(alert).toHaveTextContent(/could not be loaded/i);
    expect(screen.queryByRole('heading', { name: 'Alpha conversation' })).toBeNull();
    fireEvent.click(within(alert).getByRole('button', { name: /retry/i }));
    expect(await screen.findByRole('heading', { name: 'Bravo conversation' })).toBeInTheDocument();
    expect(screen.queryByRole('alert')).toBeNull();
    expect(api.conversation).toHaveBeenCalledTimes(2);
  } finally {
    testRouter.params = {};
  }
});

test('inline tag creation stays bound to the conversation selected at call time', async () => {
  const alpha = conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation');
  const beta = conversation('33333333-3333-4333-8333-333333333333', 'Beta conversation');
  const tag = { id: '44444444-4444-4444-8444-444444444444', name: 'Escalated', color: '#64748b' };
  let resolveTag!: (value: typeof tag) => void;
  api.me.mockResolvedValue({ timezone: 'UTC', permissions: permissionsOf('agent') });
  api.conversations.mockResolvedValue({ items: [alpha, beta], page: 1, page_size: 50 });
  api.agents.mockResolvedValue({ items: [] });
  api.tags.mockResolvedValue({ items: [] });
  api.messages.mockResolvedValue({ items: [] });
  api.timeEntries.mockResolvedValue({ items: [], deleted_count: 0 });
  api.createTag.mockReturnValue(new Promise((resolve) => { resolveTag = resolve; }));
  api.addConversationTag.mockResolvedValue({ ...alpha, tags: [tag] });

  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}><InboxRoute /></QueryClientProvider>);
  await screen.findByRole('button', { name: /alpha conversation/i });
  fireEvent.change(screen.getByRole('textbox', { name: /new tag name/i }), { target: { value: tag.name } });
  fireEvent.click(screen.getByRole('button', { name: /create tag/i }));
  fireEvent.click(screen.getByRole('button', { name: /beta conversation/i }));
  resolveTag(tag);

  await waitFor(() => expect(api.addConversationTag).toHaveBeenCalledWith(alpha.id, tag.id));
  expect(api.addConversationTag).not.toHaveBeenCalledWith(beta.id, tag.id);
  expect(api.updateConversation).not.toHaveBeenCalledWith(beta.id, expect.objectContaining({ tag_ids: expect.anything() }));
});

test('loads the time entries of the selected conversation', async () => {
  const alpha = conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation');
  api.me.mockResolvedValue({ timezone: 'UTC', permissions: permissionsOf('agent') });
  api.conversations.mockResolvedValue({ items: [alpha], page: 1, page_size: 50 });
  api.agents.mockResolvedValue({ items: [] });
  api.tags.mockResolvedValue({ items: [] });
  api.messages.mockResolvedValue({ items: [] });
  api.timeEntries.mockResolvedValue({ deleted_count: 0, items: [{ id: '55555555-5555-4555-8555-555555555555', conversation_id: alpha.id, agent_id: null,
    agent_name: 'Alice Agent', minutes: 30, note: 'Setup', billable: true, executed_at: '2025-01-16T02:00:00Z', updated_at: null, token_label: null, imported: true, editable: false }] });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}><InboxRoute /></QueryClientProvider>);
  expect(await screen.findByRole('button', { name: 'Logged 30 min' })).toBeInTheDocument();
  expect(api.timeEntries).toHaveBeenCalledWith(alpha.id);
});

test('coming back to the inbox shows mail that arrived meanwhile, even within the cache window', async () => {
  const alpha = conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation');
  api.me.mockResolvedValue({ timezone: 'UTC', permissions: permissionsOf('agent') });
  api.conversations.mockReset();
  api.conversations.mockResolvedValueOnce({ items: [], page: 1, page_size: 50 }).mockResolvedValue({ items: [alpha], page: 1, page_size: 50 });
  api.agents.mockResolvedValue({ items: [] });
  api.tags.mockResolvedValue({ items: [] });
  api.messages.mockResolvedValue({ items: [] });
  api.timeEntries.mockResolvedValue({ items: [], deleted_count: 0 });
  // Same cache settings as the app (main.tsx).
  const client = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: 15_000 } } });
  const first = render(<QueryClientProvider client={client}><InboxRoute /></QueryClientProvider>);
  await waitFor(() => expect(api.conversations).toHaveBeenCalledTimes(1));
  first.unmount(); // the agent opens Settings, the customer's email arrives
  render(<QueryClientProvider client={client}><InboxRoute /></QueryClientProvider>);
  expect(await screen.findByRole('button', { name: /alpha conversation/i })).toBeInTheDocument();
});

test('a reply the trial refuses stays in the composer with the reason', async () => {
  const alpha = conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation');
  api.me.mockResolvedValue({ timezone: 'UTC', permissions: permissionsOf('agent') });
  api.conversations.mockResolvedValue({ items: [alpha], page: 1, page_size: 50 });
  api.agents.mockResolvedValue({ items: [] });
  api.tags.mockResolvedValue({ items: [] });
  api.messages.mockResolvedValue({ items: [] });
  api.timeEntries.mockResolvedValue({ items: [], deleted_count: 0 });
  api.createMessage.mockRejectedValue(new OutboundRefusedError('trial_outbound_restricted', 'server text'));
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}><InboxRoute /></QueryClientProvider>);
  await screen.findByRole('button', { name: /alpha conversation/i });
  const body = screen.getByLabelText('Message body');
  fireEvent.change(body, { target: { value: 'Please read this' } });
  fireEvent.keyDown(body, { key: 'Enter', ctrlKey: true });
  expect(await screen.findByRole('alert')).toHaveTextContent(/verify your sending domain/i);
  expect(body).toHaveValue('Please read this');
});

// A reply that just failed may mean Gmail broke: the channel is read again, so the composer notice follows
// without a reload.
test('a failed delivery on the open conversation reloads the email channel', async () => {
  const alpha = conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation');
  api.me.mockResolvedValue({ timezone: 'UTC', permissions: permissionsOf('agent') });
  api.conversations.mockResolvedValue({ items: [alpha], page: 1, page_size: 50 });
  api.agents.mockResolvedValue({ items: [] });
  api.tags.mockResolvedValue({ items: [] });
  api.timeEntries.mockResolvedValue({ items: [], deleted_count: 0 });
  api.messages.mockResolvedValue({ items: [{
    id: '44444444-4444-4444-8444-444444444444', conversation_id: alpha.id, author_agent_id: null, author_name: null, agent_token: null, agent_request_id: null, kind: 'outgoing', body: 'Answer.',
    body_html: null, origin: null, attachments: [], cc: [], created_at: '2026-10-14T00:00:00Z', email: null,
    delivery: { status: 'failed', attempts: 1, last_error: 'Gmail stopped.', sent_at: null },
  }] });
  api.emailChannel.mockClear();
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}><InboxRoute /></QueryClientProvider>);
  await screen.findByText('Gmail stopped.');
  await waitFor(() => expect(api.emailChannel.mock.calls.length).toBeGreaterThan(1));
});

test('a retry the trial refuses says why instead of doing nothing', async () => {
  const alpha = conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation');
  api.me.mockResolvedValue({ timezone: 'UTC', permissions: permissionsOf('agent') });
  api.conversations.mockResolvedValue({ items: [alpha], page: 1, page_size: 50 });
  api.agents.mockResolvedValue({ items: [] });
  api.tags.mockResolvedValue({ items: [] });
  api.timeEntries.mockResolvedValue({ items: [], deleted_count: 0 });
  api.messages.mockResolvedValue({ items: [{
    id: '33333333-3333-4333-8333-333333333333', conversation_id: alpha.id, author_agent_id: null, author_name: null, agent_token: null, agent_request_id: null, kind: 'outgoing', body: 'Answer.',
    body_html: null, origin: null, attachments: [], cc: [], created_at: '2026-10-14T00:00:00Z', email: null,
    delivery: { status: 'failed', attempts: 1, last_error: 'x', sent_at: null },
  }] });
  api.retryDelivery.mockRejectedValue(new OutboundRefusedError('trial_outbound_limit', 'server text', 7200));
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}><InboxRoute /></QueryClientProvider>);
  fireEvent.click(await screen.findByRole('button', { name: /retry delivery/i }));
  expect(await screen.findByRole('alert')).toHaveTextContent(/200 people in 24 hours, counting everyone copied.*about 2 hours/i);
});

test('typing in search keeps the previous rows until the new response arrives', async () => {
  const alpha = conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation');
  const beta = conversation('33333333-3333-4333-8333-333333333333', 'Beta conversation');
  let resolveSearch!: (value: unknown) => void;
  api.me.mockResolvedValue({ timezone: 'UTC', permissions: permissionsOf('agent') });
  api.conversations.mockReset();
  api.conversations.mockResolvedValueOnce({ items: [alpha, beta], page: 1, page_size: 50 })
    .mockReturnValue(new Promise((resolve) => { resolveSearch = resolve; }));
  api.agents.mockResolvedValue({ items: [] });
  api.tags.mockResolvedValue({ items: [] });
  api.messages.mockResolvedValue({ items: [] });
  api.timeEntries.mockResolvedValue({ items: [], deleted_count: 0 });
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><InboxRoute /></QueryClientProvider>);
  await screen.findByRole('button', { name: /alpha conversation/i });
  act(() => askInbox('search'));
  fireEvent.change(screen.getByRole('searchbox', { name: /search/i }), { target: { value: 'beta' } });
  await waitFor(() => expect(api.conversations).toHaveBeenCalledTimes(2));
  expect(screen.getByRole('button', { name: /alpha conversation/i })).toBeInTheDocument();
  expect(document.querySelector('.conversation-scroll')).toHaveAttribute('aria-busy', 'true');
  resolveSearch({ items: [beta], page: 1, page_size: 50 });
  await waitFor(() => expect(screen.queryByRole('button', { name: /alpha conversation/i })).not.toBeInTheDocument());
  expect(document.querySelector('.conversation-scroll')).toHaveAttribute('aria-busy', 'false');
});

test('opening a conversation shows the loading status in its timeline until the messages arrive', async () => {
  const alpha = conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation');
  api.me.mockResolvedValue({ timezone: 'UTC', permissions: permissionsOf('agent') });
  api.conversations.mockReset();
  api.conversations.mockResolvedValue({ items: [alpha], page: 1, page_size: 50 });
  api.agents.mockResolvedValue({ items: [] });
  api.tags.mockResolvedValue({ items: [] });
  api.messages.mockReturnValue(new Promise(() => {}));
  api.timeEntries.mockResolvedValue({ items: [], deleted_count: 0 });
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><InboxRoute /></QueryClientProvider>);
  await screen.findByRole('button', { name: /alpha conversation/i });
  expect(within(screen.getByRole('region', { name: /timeline/i })).getByRole('status')).toHaveTextContent('Loading workspace…');
});

// A stalled connection: the first list request never answers. Try again must send a new one, not join that one.
test('a conversation list still loading after 5 seconds offers Try again, which aborts the stuck request and sends a new one', async () => {
  vi.useFakeTimers({ shouldAdvanceTime: true });
  try {
    const alpha = conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation');
    api.me.mockResolvedValue({ timezone: 'UTC', permissions: permissionsOf('agent') });
    api.conversations.mockReset();
    api.conversations.mockReturnValueOnce(new Promise(() => {}));
    api.conversations.mockResolvedValue({ items: [alpha], page: 1, page_size: 50 });
    api.agents.mockResolvedValue({ items: [] });
    api.tags.mockResolvedValue({ items: [] });
    api.messages.mockResolvedValue({ items: [] });
    api.timeEntries.mockResolvedValue({ items: [], deleted_count: 0 });
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><InboxRoute /></QueryClientProvider>);
    await waitFor(() => expect(api.conversations).toHaveBeenCalledTimes(1));
    act(() => { vi.advanceTimersByTime(5_000); });
    fireEvent.click(await screen.findByRole('button', { name: 'Try again' }));
    await screen.findByRole('button', { name: /alpha conversation/i });
    expect(api.conversations).toHaveBeenCalledTimes(2);
    expect((api.conversations.mock.calls[0][1] as AbortSignal).aborted).toBe(true);
  } finally {
    vi.useRealTimers();
  }
});

test('a timeline still loading after 5 seconds offers Try again, which asks for the messages again', async () => {
  vi.useFakeTimers({ shouldAdvanceTime: true });
  try {
    const alpha = conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation');
    api.me.mockResolvedValue({ timezone: 'UTC', permissions: permissionsOf('agent') });
    api.conversations.mockReset();
    api.conversations.mockResolvedValue({ items: [alpha], page: 1, page_size: 50 });
    api.agents.mockResolvedValue({ items: [] });
    api.tags.mockResolvedValue({ items: [] });
    api.messages.mockReset();
    api.messages.mockReturnValueOnce(new Promise(() => {}));
    api.messages.mockResolvedValue({ items: [] });
    api.timeEntries.mockResolvedValue({ items: [], deleted_count: 0 });
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><InboxRoute /></QueryClientProvider>);
    await screen.findByRole('button', { name: /alpha conversation/i });
    await waitFor(() => expect(api.messages).toHaveBeenCalledTimes(1));
    act(() => { vi.advanceTimersByTime(5_000); });
    const timeline = screen.getByRole('region', { name: /timeline/i });
    fireEvent.click(await within(timeline).findByRole('button', { name: 'Try again' }));
    await waitFor(() => expect(api.messages).toHaveBeenCalledTimes(2));
    await waitFor(() => expect(within(timeline).queryByRole('status')).not.toBeInTheDocument());
  } finally {
    vi.useRealTimers();
  }
});

test('a bulk status change sends the selected ids, then reloads the list and reports the result', async () => {
  const alpha = conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation');
  const beta = conversation('33333333-3333-4333-8333-333333333333', 'Beta conversation');
  const gamma = conversation('55555555-5555-4555-8555-555555555555', 'Gamma conversation');
  api.me.mockResolvedValue({ timezone: 'UTC', agent: { id: '66666666-6666-4666-8666-666666666666', email: 'alice@example.com', display_name: 'Alice', roles: rolesOf('agent') }, permissions: permissionsOf('agent') });
  api.conversations.mockReset();
  api.conversations.mockResolvedValue({ items: [alpha, beta, gamma], page: 1, page_size: 50 });
  api.agents.mockResolvedValue({ items: [] });
  api.tags.mockResolvedValue({ items: [] });
  api.messages.mockResolvedValue({ items: [] });
  api.timeEntries.mockResolvedValue({ items: [], deleted_count: 0 });
  api.bulkUpdateConversations.mockResolvedValue({ updated: 2 });

  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}><InboxRoute /></QueryClientProvider>);
  await screen.findByRole('button', { name: /alpha conversation/i });
  fireEvent.click(screen.getByRole('checkbox', { name: /alpha conversation/i }));
  fireEvent.click(screen.getByRole('checkbox', { name: /gamma conversation/i }));
  const loadsBefore = api.conversations.mock.calls.length;
  fireEvent.click(within(screen.getByRole('group', { name: /bulk actions/i })).getByRole('button', { name: 'Resolved' }));

  await waitFor(() => expect(api.bulkUpdateConversations).toHaveBeenCalledWith([alpha.id, gamma.id], { status: 'resolved' }));
  expect(await screen.findByText('Updated 2 conversations')).toHaveAttribute('aria-live', 'polite');
  await waitFor(() => expect(api.conversations.mock.calls.length).toBeGreaterThan(loadsBefore));
  expect(screen.queryByRole('group', { name: /bulk actions/i })).not.toBeInTheDocument();
});

test('a refused bulk change reloads the list, so a conversation that is gone stops being selectable', async () => {
  const alpha = conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation');
  api.me.mockResolvedValue({ timezone: 'UTC', agent: { id: '66666666-6666-4666-8666-666666666666', email: 'alice@example.com', display_name: 'Alice', roles: rolesOf('agent') }, permissions: permissionsOf('agent') });
  api.conversations.mockReset();
  api.conversations.mockResolvedValue({ items: [alpha], page: 1, page_size: 50 });
  api.agents.mockResolvedValue({ items: [] });
  api.tags.mockResolvedValue({ items: [] });
  api.messages.mockResolvedValue({ items: [] });
  api.timeEntries.mockResolvedValue({ items: [], deleted_count: 0 });
  api.bulkUpdateConversations.mockRejectedValue(new Error('API 404'));
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}><InboxRoute /></QueryClientProvider>);
  await screen.findByRole('button', { name: /alpha conversation/i });
  fireEvent.click(screen.getByRole('checkbox', { name: /alpha conversation/i }));
  const loadsBefore = api.conversations.mock.calls.length;
  fireEvent.click(within(screen.getByRole('group', { name: /bulk actions/i })).getByRole('button', { name: 'Closed' }));
  expect(await screen.findByRole('alert')).toBeInTheDocument();
  await waitFor(() => expect(api.conversations.mock.calls.length).toBeGreaterThan(loadsBefore));
});

const quietApis = () => {
  api.me.mockResolvedValue({ timezone: 'UTC', permissions: permissionsOf('agent') });
  api.agents.mockResolvedValue({ items: [] });
  api.tags.mockResolvedValue({ items: [] });
  api.messages.mockResolvedValue({ items: [] });
  api.timeEntries.mockResolvedValue({ items: [], deleted_count: 0 });
};
const renderRoute = () => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}><InboxRoute /></QueryClientProvider>);
};

test('the inbox opens on open conversations', async () => {
  quietApis();
  api.conversations.mockReset();
  api.conversations.mockResolvedValue({ items: [conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation')], page: 1, page_size: 50 });
  renderRoute();
  await screen.findByRole('button', { name: /alpha conversation/i });
  expect(new URLSearchParams(api.conversations.mock.calls[0][0]).get('status')).toBe('open');
});

test('with reply targets off the server answers Due first in Waiting longest order; the Sort menu says so, also while the next filters load', async () => {
  quietApis();
  api.conversations.mockReset();
  // The server orders due as waiting_longest and says so; Pending in the default order never answers in this test.
  api.conversations.mockImplementation((query: string) => {
    const params = new URLSearchParams(query);
    const sort = params.get('sort') === 'due' ? 'waiting_longest' : params.get('sort');
    if (params.get('status') === 'pending' && sort === 'waiting_longest') return new Promise(() => {});
    return Promise.resolve({ items: [conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation')], page: 1, page_size: 50, sort });
  });
  const lastQuery = () => new URLSearchParams(api.conversations.mock.lastCall?.[0]);
  const sortMenu = () => screen.getByRole('combobox', { name: 'Sort' });
  renderRoute();
  await screen.findByRole('button', { name: /alpha conversation/i });
  expect(new URLSearchParams(api.conversations.mock.calls[0][0]).get('sort')).toBe('due');
  await waitFor(() => expect(sortMenu()).toHaveValue('waiting_longest'));
  fireEvent.change(sortMenu(), { target: { value: 'priority' } });
  fireEvent.click(screen.getByRole('button', { name: /^Status: / }));
  fireEvent.click(screen.getByRole('menuitemradio', { name: 'Pending' }));
  await waitFor(() => expect(lastQuery().get('status')).toBe('pending'));
  expect(lastQuery().get('sort')).toBe('priority');
  // Back to the default order: its page is still loading and the Priority page holds the screen meanwhile.
  fireEvent.change(sortMenu(), { target: { value: 'waiting_longest' } });
  await waitFor(() => expect(lastQuery().get('sort')).toBe('due'));
  expect(sortMenu()).toHaveValue('waiting_longest');
  // The order in use reads in words beside the sort icon.
  expect(screen.getByText('Waiting longest', { selector: 'span.sort-label' })).toBeInTheDocument();
});

test('a workspace whose conversations are all closed says nothing is open, not "Get started"', async () => {
  quietApis();
  api.conversations.mockReset();
  const closed = { ...conversation('11111111-1111-4111-8111-111111111111', 'Imported from Freshdesk'), status: 'closed' as const };
  api.conversations.mockImplementation(async (query: string) =>
    ({ items: new URLSearchParams(query).get('status') === 'open' ? [] : [closed], page: 1, page_size: 50 }));
  renderRoute();
  expect(await screen.findByText('No open conversations. Every customer has an answer.')).toBeInTheDocument();
  expect(screen.queryByRole('region', { name: /get started/i })).not.toBeInTheDocument();
});

test('a brand-new workspace still shows "Get started"', async () => {
  quietApis();
  api.conversations.mockReset();
  api.conversations.mockResolvedValue({ items: [], page: 1, page_size: 50 });
  renderRoute();
  expect(await screen.findByRole('region', { name: /get started/i })).toBeInTheDocument();
});

const setupSteps = (states: Record<string, string> = {}) => setupFixture(states);

test('an empty inbox offers an admin the first undone setup step, the one Quick start highlights', async () => {
  quietApis();
  api.me.mockResolvedValue({ timezone: 'UTC', agent: { id: '11111111-1111-4111-8111-111111111111', email: 'sam@example.com', display_name: 'Sam' }, permissions: permissionsOf('admin') });
  api.setupProgress.mockResolvedValue(setupSteps());
  api.conversations.mockReset();
  api.conversations.mockResolvedValue({ items: [], page: 1, page_size: 50 });
  renderRoute();
  const start = await screen.findByRole('region', { name: /get started/i });
  expect(await within(start).findByRole('link', { name: 'Connect your support email' })).toHaveAttribute('href', '/setup/email');
});

test('an empty inbox names the step Quick start highlights: an address waiting for its first email is still that step', async () => {
  quietApis();
  api.me.mockResolvedValue({ timezone: 'UTC', agent: { id: '11111111-1111-4111-8111-111111111111', email: 'sam@example.com', display_name: 'Sam' }, permissions: permissionsOf('admin') });
  api.setupProgress.mockResolvedValue(setupSteps({ email: 'waiting' }));
  api.conversations.mockReset();
  api.conversations.mockResolvedValue({ items: [], page: 1, page_size: 50 });
  renderRoute();
  const start = await screen.findByRole('region', { name: /get started/i });
  // Begun, the step is opened to see how it goes (#267): its state under the title, and its button says so.
  expect(await within(start).findByRole('link', { name: 'Open email setup' })).toHaveAttribute('href', '/setup/email');
  expect(within(start).getByText('Waiting for the first email')).toBeInTheDocument();
});

test('an empty inbox is text only when the person has no step left to take', async () => {
  quietApis();
  api.me.mockResolvedValue({ timezone: 'UTC', agent: { id: '11111111-1111-4111-8111-111111111111', email: 'sam@example.com', display_name: 'Sam' }, permissions: permissionsOf('agent') });
  api.setupProgress.mockResolvedValue(setupSteps({ first_reply: 'sent' }));
  api.conversations.mockReset();
  api.conversations.mockResolvedValue({ items: [], page: 1, page_size: 50 });
  renderRoute();
  const start = await screen.findByRole('region', { name: /get started/i });
  await waitFor(() => expect(api.setupProgress).toHaveBeenCalled());
  expect(within(start).queryByRole('link')).not.toBeInTheDocument();
});

test('resolving the open conversation keeps it on screen although it left the Open list', async () => {
  quietApis();
  api.conversations.mockReset();
  const alpha = conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation');
  const resolved = { ...alpha, status: 'resolved' as const };
  let isResolved = false;
  api.conversations.mockImplementation(async () => ({ items: isResolved ? [] : [alpha], page: 1, page_size: 50 }));
  api.conversation.mockResolvedValue(resolved);
  api.updateConversation.mockImplementation(async () => { isResolved = true; return resolved; });
  renderRoute();
  fireEvent.click(await screen.findByRole('button', { name: /alpha conversation/i }));
  fireEvent.click(within(screen.getByRole('group', { name: 'Status' })).getByRole('button', { name: 'Resolved' }));
  await waitFor(() => expect(api.conversation).toHaveBeenCalledWith(alpha.id));
  expect(await screen.findByRole('heading', { name: 'Alpha conversation' })).toBeInTheDocument();
});

test('resolving the open conversation never swaps the screen to another one, so its draft survives', async () => {
  quietApis();
  api.conversations.mockReset();
  api.conversation.mockReset();
  const alpha = conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation');
  const beta = conversation('33333333-3333-4333-8333-333333333333', 'Beta conversation');
  let isResolved = false;
  api.conversations.mockImplementation(async () => ({ items: isResolved ? [beta] : [alpha, beta], page: 1, page_size: 50 }));
  api.conversation.mockReturnValue(new Promise(() => {})); // the by-id fetch never answers: only the update response can keep alpha
  api.updateConversation.mockImplementation(async () => { isResolved = true; return { ...alpha, status: 'resolved' as const }; });
  renderRoute();
  fireEvent.click(await screen.findByRole('button', { name: /alpha conversation/i }));
  fireEvent.change(screen.getByLabelText('Message body'), { target: { value: 'Half-written answer' } });
  fireEvent.click(within(screen.getByRole('group', { name: 'Status' })).getByRole('button', { name: 'Resolved' }));
  await waitFor(() => expect(screen.queryByRole('button', { name: /alpha conversation/i })).not.toBeInTheDocument());
  expect(screen.getByRole('heading', { name: 'Alpha conversation' })).toBeInTheDocument();
  expect(screen.queryByRole('heading', { name: 'Beta conversation' })).not.toBeInTheDocument();
  expect(screen.getByLabelText('Message body')).toHaveValue('Half-written answer');
});

// #269: a resolve opens the next conversation of the list in place of the resolved one, without a new history entry.
test('Resolve opens the row that was under it, replacing the address, with its messages asked for at the press', async () => {
  quietApis();
  api.conversations.mockReset();
  api.conversation.mockReset();
  api.messages.mockClear();
  const alpha = conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation');
  const beta = conversation('33333333-3333-4333-8333-333333333333', 'Beta conversation');
  const gamma = conversation('44444444-4444-4444-8444-444444444444', 'Gamma conversation');
  let isResolved = false;
  let press = 0;
  api.conversations.mockImplementation(async () => ({ items: isResolved ? [beta, gamma] : [alpha, beta, gamma], page: 1, page_size: 50 }));
  api.conversation.mockReturnValue(new Promise(() => {}));
  api.updateConversation.mockImplementation(async () => { press = api.messages.mock.calls.length; isResolved = true; return { ...alpha, status: 'resolved' as const }; });
  const navigate = vi.spyOn(testRouter, 'navigate');
  try {
    renderRoute();
    fireEvent.click(await screen.findByRole('button', { name: /alpha conversation/i }));
    fireEvent.click(within(screen.getByRole('region', { name: 'Timeline' })).getByRole('button', { name: 'Resolve' }));
    expect(await screen.findByRole('heading', { name: 'Beta conversation' })).toBeInTheDocument();
    expect(navigate).toHaveBeenLastCalledWith(expect.objectContaining({ params: { conversationId: beta.id }, replace: true }));
    // Beta's messages went out with the press, before the status had changed.
    expect(api.messages.mock.calls.slice(0, press).some(([id]) => id === beta.id)).toBe(true);
    expect(await screen.findByRole('group', { name: 'Resolved: Alpha conversation' })).toBeInTheDocument();
  } finally {
    navigate.mockRestore();
  }
});

// Waiting longest puts a conversation behind the others once it is answered: Send and resolve reads the list as it was at
// the press, before its reply went, and opens the row that was under it, not the one over its new place.
test('Send and resolve opens the row that was under it at the press, although the reply moved it to the end of the list', async () => {
  quietApis();
  api.conversations.mockReset();
  api.conversation.mockReset();
  api.createMessage.mockReset();
  const alpha = conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation');
  const beta = conversation('33333333-3333-4333-8333-333333333333', 'Beta conversation');
  const gamma = conversation('44444444-4444-4444-8444-444444444444', 'Gamma conversation');
  let step: 'open' | 'answered' | 'resolved' = 'open';
  const items = () => (step === 'open' ? [alpha, beta, gamma] : step === 'answered' ? [beta, gamma, alpha] : [beta, gamma]);
  api.conversations.mockImplementation(async () => ({ items: items(), page: 1, page_size: 50 }));
  api.conversation.mockReturnValue(new Promise(() => {}));
  api.createMessage.mockImplementation(async () => { step = 'answered'; return { id: '77777777-7777-4777-8777-777777777777' }; });
  api.updateConversation.mockImplementation(async () => { step = 'resolved'; return { ...alpha, status: 'resolved' as const }; });
  renderRoute();
  fireEvent.click(await screen.findByRole('button', { name: /alpha conversation/i }));
  fireEvent.change(screen.getByLabelText('Message body'), { target: { value: 'Answered' } });
  fireEvent.click(screen.getByRole('button', { name: 'Send and resolve' }));
  expect(await screen.findByRole('heading', { name: 'Beta conversation' })).toBeInTheDocument();
});

test('the last row of a full page opens the row that moved up from the next page, not the one above it', async () => {
  quietApis();
  api.conversations.mockReset();
  api.conversation.mockReset();
  const alpha = conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation');
  const beta = conversation('33333333-3333-4333-8333-333333333333', 'Beta conversation');
  const gamma = conversation('44444444-4444-4444-8444-444444444444', 'Gamma conversation');
  let isResolved = false;
  // A page of two: Beta is its last row, and Gamma waits on the next page.
  api.conversations.mockImplementation(async () => ({ items: isResolved ? [alpha, gamma] : [alpha, beta], page: 1, page_size: 2 }));
  api.conversation.mockReturnValue(new Promise(() => {}));
  api.updateConversation.mockImplementation(async () => { isResolved = true; return { ...beta, status: 'resolved' as const }; });
  renderRoute();
  fireEvent.click(await screen.findByRole('button', { name: /beta conversation/i }));
  fireEvent.click(within(screen.getByRole('region', { name: 'Timeline' })).getByRole('button', { name: 'Resolve' }));
  expect(await screen.findByRole('heading', { name: 'Gamma conversation' })).toBeInTheDocument();
});

// A reply answers with a message, not the conversation, so nothing seeds it. On a full page of Waiting longest
// the reply moves it off the page, and it stays on screen all the same while its by-id read is on the way.
test('a reply that moves the open conversation off the page keeps it and its reply box on screen', async () => {
  quietApis();
  api.conversations.mockReset();
  api.conversation.mockReset();
  api.createMessage.mockReset();
  const alpha = conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation');
  const beta = conversation('33333333-3333-4333-8333-333333333333', 'Beta conversation');
  let answered = false;
  api.conversations.mockImplementation(async () => ({ items: answered ? [beta] : [alpha, beta], page: 1, page_size: 50 }));
  api.conversation.mockReturnValue(new Promise(() => {})); // the by-id read never answers
  api.createMessage.mockImplementation(async () => { answered = true; return { id: '77777777-7777-4777-8777-777777777777' }; });
  renderRoute();
  fireEvent.click(await screen.findByRole('button', { name: /alpha conversation/i }));
  fireEvent.change(screen.getByLabelText('Message body'), { target: { value: 'Answered' } });
  fireEvent.click(screen.getByRole('button', { name: 'Send reply' }));
  await waitFor(() => expect(screen.queryByRole('button', { name: /alpha conversation/i })).not.toBeInTheDocument());
  expect(screen.getByRole('heading', { name: 'Alpha conversation' })).toBeInTheDocument();
  expect(screen.queryByRole('heading', { name: 'Beta conversation' })).not.toBeInTheDocument();
  expect(screen.getByLabelText('Message body')).toBeInTheDocument();
});

// With nothing picked the first row is on screen; a live refresh that puts a new conversation on top must not
// swap the thread and the reply box under the agent who started reading and writing there.
test('with nothing picked, the conversation shown first stays on screen when a live refresh puts another on top', async () => {
  quietApis();
  api.conversations.mockReset();
  api.conversation.mockReset();
  const alpha = conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation');
  const beta = conversation('33333333-3333-4333-8333-333333333333', 'Beta conversation');
  let arrived = false;
  api.conversations.mockImplementation(async () => ({ items: arrived ? [beta, alpha] : [alpha], page: 1, page_size: 50 }));
  api.conversation.mockReturnValue(new Promise(() => {}));
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}><InboxRoute /></QueryClientProvider>);
  await screen.findByRole('heading', { name: 'Alpha conversation' });
  fireEvent.change(screen.getByLabelText('Message body'), { target: { value: 'Half-written answer to Alpha' } });
  arrived = true;
  await act(async () => { await client.invalidateQueries({ queryKey: ['conversations'] }); });
  await screen.findByRole('button', { name: /beta conversation/i });
  expect(screen.getByRole('heading', { name: 'Alpha conversation' })).toBeInTheDocument();
  expect(screen.queryByRole('heading', { name: 'Beta conversation' })).not.toBeInTheDocument();
  expect(screen.getByLabelText('Message body')).toHaveValue('Half-written answer to Alpha');
  // A pick still changes it.
  fireEvent.click(screen.getByRole('button', { name: /beta conversation/i }));
  expect(await screen.findByRole('heading', { name: 'Beta conversation' })).toBeInTheDocument();
});

// On a phone the list and a conversation take turns on the screen: a conversation the person has not tapped is not
// in front of them, so teammates must not see them viewing it, and the notes asking them stay unread.
test('on a phone the list opens no conversation until a tap: no presence, no thread requests, no row marked open', async () => {
  const phone = { matches: true, media: '(max-width: 44rem)', addEventListener: vi.fn(), removeEventListener: vi.fn() };
  vi.stubGlobal('matchMedia', (query: string) => (query.includes('44rem') ? phone : { ...phone, matches: false, media: query }));
  try {
    quietApis();
    const alpha = conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation');
    api.conversations.mockReset();
    api.conversations.mockResolvedValue({ items: [alpha], page: 1, page_size: 50 });
    api.conversation.mockReset();
    api.messages.mockClear();
    api.timeEntries.mockClear();
    drafts.list.mockClear();
    api.announcePresence.mockClear();
    renderRoute();
    const row = await screen.findByRole('button', { name: /alpha conversation/i });
    await waitFor(() => expect(api.agents).toHaveBeenCalled());
    await act(async () => { await new Promise((done) => setTimeout(done, 200)); });
    expect(screen.queryByRole('heading', { name: 'Alpha conversation' })).toBeNull();
    expect(row).not.toHaveAttribute('aria-current');
    expect(api.messages).not.toHaveBeenCalled();
    expect(api.timeEntries).not.toHaveBeenCalled();
    expect(drafts.list).not.toHaveBeenCalled();
    expect(api.announcePresence).not.toHaveBeenCalled();
    // A tap opens it (the address names it), and only then is it read and announced.
    testRouter.params = { conversationId: alpha.id };
    fireEvent.click(row);
    expect(await screen.findByRole('heading', { name: 'Alpha conversation' })).toBeInTheDocument();
    await waitFor(() => expect(api.messages).toHaveBeenCalledWith(alpha.id));
    await waitFor(() => expect(api.announcePresence).toHaveBeenCalledWith(alpha.id, expect.anything()), { timeout: 3_000 });
  } finally {
    vi.unstubAllGlobals();
    testRouter.params = {};
  }
});

// A phone turned from landscape (the wide layout shows the first row) to portrait puts the list in front of the
// person: the first row they never tapped is no longer open there, so it is not marked open and its thread goes.
test('when the screen narrows to the phone layout, the first row shown on the wide layout is no longer open', async () => {
  const listeners = new Set<(event: { matches: boolean }) => void>();
  const phone = { matches: false, media: '(max-width: 44rem)',
    addEventListener: (_: string, change: (event: { matches: boolean }) => void) => { listeners.add(change); },
    removeEventListener: (_: string, change: (event: { matches: boolean }) => void) => { listeners.delete(change); } };
  const other = (query: string) => ({ matches: false, media: query, addEventListener: vi.fn(), removeEventListener: vi.fn() });
  vi.stubGlobal('matchMedia', (query: string) => (query.includes('44rem') ? phone : other(query)));
  try {
    quietApis();
    const alpha = conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation');
    api.conversations.mockReset();
    api.conversations.mockResolvedValue({ items: [alpha], page: 1, page_size: 50 });
    renderRoute();
    expect(await screen.findByRole('heading', { name: 'Alpha conversation' })).toBeInTheDocument();
    const row = screen.getByRole('button', { name: /alpha conversation/i });
    expect(row).toHaveAttribute('aria-current', 'true');
    act(() => {
      phone.matches = true;
      for (const change of listeners) change({ matches: true });
    });
    await waitFor(() => expect(screen.queryByRole('heading', { name: 'Alpha conversation' })).toBeNull());
    expect(screen.getByRole('button', { name: /alpha conversation/i })).not.toHaveAttribute('aria-current');
  } finally {
    vi.unstubAllGlobals();
  }
});

// A change in the details that the server refuses must not look saved: the details say so and show the value the
// conversation still has. While it saves, the details show the value picked, not the old one.
test('a details edit that fails says it was not saved and shows the value back; while it saves, the pick shows', async () => {
  quietApis();
  const tag = { id: '44444444-4444-4444-8444-444444444444', name: 'billing', color: '#64748b' };
  api.tags.mockResolvedValue({ items: [tag] });
  const alpha = conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation');
  api.conversations.mockReset();
  api.conversations.mockResolvedValue({ items: [alpha], page: 1, page_size: 50 });
  api.conversation.mockReset();
  let refuse!: (error: Error) => void;
  api.updateConversation.mockReset();
  api.updateConversation.mockImplementation(() => new Promise((_resolve, reject) => { refuse = reject; }));
  api.addConversationTag.mockReset();
  api.addConversationTag.mockRejectedValue(new Error('API 500'));
  renderRoute();
  await screen.findByRole('heading', { name: 'Alpha conversation' });
  const priority = screen.getByRole('combobox', { name: 'Priority' });
  fireEvent.change(priority, { target: { value: 'urgent' } });
  expect(priority).toHaveValue('urgent');
  await waitFor(() => expect(api.updateConversation).toHaveBeenCalledTimes(1));
  await act(async () => { refuse(new Error('API 500')); });
  expect(await screen.findByRole('alert')).toHaveTextContent('Priority not saved. Try again.');
  expect(priority).toHaveValue('normal');
  // The status menu: the picked status shows while it saves, then comes back with the message.
  fireEvent.click(within(screen.getByRole('group', { name: 'Status' })).getByRole('button', { name: 'Pending' }));
  const statusShown = () => document.querySelector('.status-pick-row summary');
  await waitFor(() => expect(statusShown()).toHaveTextContent('Pending'));
  await waitFor(() => expect(api.updateConversation).toHaveBeenCalledTimes(2));
  await act(async () => { refuse(new Error('API 500')); });
  await waitFor(() => expect(screen.getByRole('alert')).toHaveTextContent('Status not saved. Try again.'));
  expect(statusShown()).toHaveTextContent('Open');
  // A tag ticked and refused is unticked again.
  const billing = await within(document.getElementById('conversation-details')!).findByRole('checkbox', { name: 'billing' });
  fireEvent.click(billing);
  await waitFor(() => expect(screen.getByRole('alert')).toHaveTextContent('Tags not saved. Try again.'));
  expect(billing).not.toBeChecked();
});

test('resolving quietly from the header sends notify false; a plain press sends none', async () => {
  quietApis();
  api.conversations.mockReset();
  const alpha = conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation');
  const zalo = { id: '12121212-1212-4212-8212-121212121212', type: 'zalo', name: 'Bếp Mây OA', enabled: true, deleted: false, replies_via: null };
  api.conversations.mockResolvedValue({ items: [{ ...alpha, channel_ref: zalo }], page: 1, page_size: 50 });
  api.conversation.mockResolvedValue({ ...alpha, channel_ref: zalo, status_notices: ['resolved'] });
  api.updateConversation.mockResolvedValue({ ...alpha, channel_ref: zalo });
  renderRoute();
  fireEvent.click(await screen.findByRole('button', { name: /alpha conversation/i }));
  const more = within(await screen.findByRole('group', { name: 'More ways to resolve' }));
  fireEvent.click(more.getByRole('button', { name: 'Resolve without telling the customer' }));
  await waitFor(() => expect(api.updateConversation).toHaveBeenCalledWith(alpha.id, { status: 'resolved', notify: false }));
  fireEvent.click(await screen.findByRole('button', { name: 'Resolve and tell the customer on Bếp Mây OA' }));
  await waitFor(() => expect(api.updateConversation).toHaveBeenLastCalledWith(alpha.id, { status: 'resolved' }));
});

test('a listed chat conversation cannot be resolved from the header until the server says whether it tells', async () => {
  quietApis();
  api.conversations.mockReset();
  api.conversation.mockReset();
  const alpha = conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation');
  const zalo = { id: '12121212-1212-4212-8212-121212121212', type: 'zalo', name: 'Bếp Mây OA', enabled: true, deleted: false, replies_via: null };
  api.conversations.mockResolvedValue({ items: [{ ...alpha, channel_ref: zalo }], page: 1, page_size: 50 });
  api.conversation.mockReturnValue(new Promise(() => {}));
  api.updateConversation.mockClear();
  renderRoute();
  fireEvent.click(await screen.findByRole('button', { name: /alpha conversation/i }));
  const resolve = await screen.findByRole('button', { name: 'Resolve' });
  expect(resolve).toHaveAttribute('aria-disabled', 'true');
  fireEvent.click(resolve);
  expect(api.updateConversation).not.toHaveBeenCalled();
  expect(screen.queryByRole('combobox', { name: 'Status' })).not.toBeInTheDocument();
});

test('the first row shown with nothing picked is read for its notices too, so its Resolve is not stuck', async () => {
  quietApis();
  api.conversations.mockReset();
  api.conversation.mockReset();
  const alpha = conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation');
  const zalo = { id: '12121212-1212-4212-8212-121212121212', type: 'zalo', name: 'Bếp Mây OA', enabled: true, deleted: false, replies_via: null };
  api.conversations.mockResolvedValue({ items: [{ ...alpha, channel_ref: zalo, may_tell_customer: true }], page: 1, page_size: 50 });
  api.conversation.mockResolvedValue({ ...alpha, channel_ref: zalo, may_tell_customer: true, status_notices: ['resolved'] });
  renderRoute();
  const resolve = await screen.findByRole('button', { name: 'Resolve and tell the customer on Bếp Mây OA' });
  expect(resolve).not.toHaveAttribute('aria-disabled');
  expect(api.conversation).toHaveBeenCalledWith(alpha.id);
});

test('the inbox asks for the Request article chunk at once, so the header’s buttons are all there when a conversation opens', async () => {
  quietApis();
  const preload = vi.spyOn(articleRequestPart, 'preload');
  renderRoute();
  await waitFor(() => expect(preload).toHaveBeenCalled());
  preload.mockRestore();
});

test('a listed email conversation that would ask for a rating is read, and its header names the rating request, not a chat', async () => {
  quietApis();
  api.conversations.mockReset();
  api.conversation.mockReset();
  const alpha = conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation');
  const email = { id: '13131313-1313-4313-8313-131313131313', type: 'email', name: 'Email', enabled: true, deleted: false, replies_via: null };
  api.conversations.mockResolvedValue({ items: [{ ...alpha, channel_ref: email, may_tell_customer: true }], page: 1, page_size: 50 });
  api.conversation.mockResolvedValue({ ...alpha, channel_ref: email, may_tell_customer: true, status_notices: ['resolved', 'closed'], rating_on: ['resolved', 'closed'] });
  renderRoute();
  fireEvent.click(await screen.findByRole('button', { name: /alpha conversation/i }));
  expect(await screen.findByRole('button', { name: 'Resolve and ask the customer for a rating by email' })).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: /on Email$/ })).not.toBeInTheDocument();
});

test('an email conversation in the list is not read again to open it', async () => {
  quietApis();
  api.conversations.mockReset();
  api.conversation.mockReset();
  const alpha = conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation');
  api.conversations.mockResolvedValue({ items: [alpha], page: 1, page_size: 50 });
  renderRoute();
  fireEvent.click(await screen.findByRole('button', { name: /alpha conversation/i }));
  expect(await screen.findByRole('heading', { name: 'Alpha conversation' })).toBeInTheDocument();
  expect(api.conversation).not.toHaveBeenCalled();
});

test('when the caught-up check fails, the inbox does not pretend the workspace is new', async () => {
  quietApis();
  api.conversations.mockReset();
  api.conversations.mockImplementation(async (query: string) => {
    if (new URLSearchParams(query).get('status') === 'open') return { items: [], page: 1, page_size: 50 };
    throw new Error('network');
  });
  renderRoute();
  expect(await screen.findByText('No open conversations. Every customer has an answer.')).toBeInTheDocument();
  expect(screen.queryByRole('region', { name: /get started/i })).not.toBeInTheDocument();
});

test('the server limit from the config warns about oversized files before anything is uploaded', async () => {
  const alpha = conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation');
  api.me.mockResolvedValue({ timezone: 'UTC', permissions: permissionsOf('agent') });
  api.config.mockResolvedValue({ cloud_sign_in: { enabled: false, publishable_key: null }, billing: { enabled: false }, signup: { enabled: false },
    limits: { outgoing_attachments_bytes: 1024, outgoing_attachments_files: 2 } });
  api.conversations.mockResolvedValue({ items: [alpha], page: 1, page_size: 50 });
  api.agents.mockResolvedValue({ items: [] });
  api.tags.mockResolvedValue({ items: [] });
  api.messages.mockResolvedValue({ items: [] });
  api.timeEntries.mockResolvedValue({ items: [], deleted_count: 0 });
  api.createMessage.mockReset();
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}><InboxRoute /></QueryClientProvider>);
  await screen.findByRole('button', { name: /alpha conversation/i });
  await waitFor(() => expect(api.config).toHaveBeenCalled());
  fireEvent.change(screen.getByLabelText('Attach files'), { target: { files: [new File([new Uint8Array(2048)], 'big.bin')] } });
  fireEvent.change(screen.getByLabelText('Message body'), { target: { value: 'Here' } });
  expect(await screen.findByRole('alert')).toHaveTextContent('1.0 KiB');
  fireEvent.keyDown(screen.getByLabelText('Message body'), { key: 'Enter', ctrlKey: true });
  expect(api.createMessage).not.toHaveBeenCalled();
});

test('a saved reply inserted the moment a conversation is selected already has the customer name, with no extra request', async () => {
  const alpha = conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation');
  api.contact.mockReset();
  api.me.mockResolvedValue({ timezone: 'UTC', agent: { id: '66666666-6666-4666-8666-666666666666', email: 'chinh@example.com', display_name: 'Chinh', roles: rolesOf('agent') }, permissions: permissionsOf('agent') });
  api.conversations.mockResolvedValue({ items: [alpha], page: 1, page_size: 50 });
  api.agents.mockResolvedValue({ items: [] });
  api.tags.mockResolvedValue({ items: [] });
  api.messages.mockResolvedValue({ items: [] });
  api.timeEntries.mockResolvedValue({ items: [], deleted_count: 0 });
  api.savedReplies.mockResolvedValue({ items: [{ id: '77777777-7777-4777-8777-777777777777', title: 'Greeting', body: 'Hi {{customer.name}}, {{agent.name}} here.',
    created_by_agent_id: null, created_at: '2026-10-14T00:00:00Z', updated_at: '2026-10-14T00:00:00Z' }] });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}><InboxRoute /></QueryClientProvider>);
  await waitFor(() => expect(screen.getByRole('button', { name: 'Saved replies' })).toBeEnabled());
  fireEvent.click(screen.getByRole('button', { name: 'Saved replies' }));
  fireEvent.click(await screen.findByRole('option', { name: 'Greeting' }));
  expect(screen.getByLabelText('Message body')).toHaveValue('Hi Mai Linh, Chinh here.');
  expect(api.contact).not.toHaveBeenCalled();
});

test('a saved reply signs with the email name of an agent who has no display name', async () => {
  const alpha = conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation');
  api.me.mockResolvedValue({ timezone: 'UTC', agent: { id: '66666666-6666-4666-8666-666666666666', email: 'qa-b@hclabs.colliedesk.com', display_name: '', roles: rolesOf('agent') }, permissions: permissionsOf('agent') });
  api.conversations.mockResolvedValue({ items: [alpha], page: 1, page_size: 50 });
  api.agents.mockResolvedValue({ items: [] });
  api.tags.mockResolvedValue({ items: [] });
  api.messages.mockResolvedValue({ items: [] });
  api.timeEntries.mockResolvedValue({ items: [], deleted_count: 0 });
  api.savedReplies.mockResolvedValue({ items: [{ id: '77777777-7777-4777-8777-777777777777', title: 'Closing', body: 'Best regards,\n{{agent.name}}',
    created_by_agent_id: null, created_at: '2026-10-14T00:00:00Z', updated_at: '2026-10-14T00:00:00Z' }] });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}><InboxRoute /></QueryClientProvider>);
  await waitFor(() => expect(screen.getByRole('button', { name: 'Saved replies' })).toBeEnabled());
  fireEvent.click(screen.getByRole('button', { name: 'Saved replies' }));
  fireEvent.click(await screen.findByRole('option', { name: 'Closing' }));
  expect(screen.getByLabelText('Message body')).toHaveValue('Best regards,\nqa-b');
});

test('Manage saved replies opens Settings in a new tab, so a draft is not lost', async () => {
  const alpha = conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation');
  const open = vi.spyOn(window, 'open').mockReturnValue(null);
  api.me.mockResolvedValue({ timezone: 'UTC', agent: { id: '66666666-6666-4666-8666-666666666666', email: 'chinh@example.com', display_name: 'Chinh', roles: rolesOf('agent') }, permissions: permissionsOf('agent') });
  api.conversations.mockResolvedValue({ items: [alpha], page: 1, page_size: 50 });
  api.agents.mockResolvedValue({ items: [] });
  api.tags.mockResolvedValue({ items: [] });
  api.messages.mockResolvedValue({ items: [] });
  api.timeEntries.mockResolvedValue({ items: [], deleted_count: 0 });
  api.savedReplies.mockResolvedValue({ items: [] });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}><InboxRoute /></QueryClientProvider>);
  await waitFor(() => expect(screen.getByRole('button', { name: 'Saved replies' })).toBeEnabled());
  fireEvent.click(screen.getByRole('button', { name: 'Saved replies' }));
  fireEvent.click(await screen.findByRole('button', { name: 'Manage saved replies' }));
  expect(open).toHaveBeenCalledExactlyOnceWith('/settings/saved-replies', '_blank', 'noopener');
  open.mockRestore();
});

test('the filters in the address are the list, and changing one keeps the open conversation in the address', async () => {
  const alpha = conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation');
  testRouter.params = { conversationId: alpha.id };
  testRouter.search = { priority: 'high,urgent', has_pending_draft: true, sort: 'waiting_longest' };
  const navigate = vi.spyOn(testRouter, 'navigate');
  api.me.mockResolvedValue({ timezone: 'UTC', permissions: permissionsOf('agent') });
  api.conversations.mockReset();
  api.conversations.mockResolvedValue({ items: [alpha], page: 1, page_size: 50 });
  api.conversation.mockResolvedValue(alpha);
  api.agents.mockResolvedValue({ items: [] });
  api.tags.mockResolvedValue({ items: [] });
  api.messages.mockResolvedValue({ items: [] });
  api.timeEntries.mockResolvedValue({ items: [], deleted_count: 0 });
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><InboxRoute /></QueryClientProvider>);
  await waitFor(() => expect(api.conversations).toHaveBeenCalledWith('priority=high%2Curgent&sort=waiting_longest&has_pending_draft=true&status=open&page=1&page_size=50&counts=true', expect.anything()));
  expect(await screen.findByRole('list', { name: 'Active filters' })).toHaveTextContent('Reply draft waiting to be sent');
  fireEvent.click(screen.getByRole('button', { name: 'Remove filter Priority: High' }));
  expect(navigate).toHaveBeenLastCalledWith({ to: '/conversations/$conversationId', params: { conversationId: alpha.id },
    search: { priority: 'urgent', has_pending_draft: true, sort: 'waiting_longest' }, replace: false });
  await waitFor(() => expect(api.conversations).toHaveBeenLastCalledWith('priority=urgent&sort=waiting_longest&has_pending_draft=true&status=open&page=1&page_size=50&counts=true', expect.anything()));
  // Opening another conversation carries the filters, so Back and a shared link show the same list.
  fireEvent.click(await screen.findByRole('button', { name: /alpha conversation/i }));
  expect(navigate).toHaveBeenLastCalledWith({ to: '/conversations/$conversationId', params: { conversationId: alpha.id },
    search: { priority: 'urgent', has_pending_draft: true, sort: 'waiting_longest' } });
});

test('a saved view is saved from the filters on screen and opens them again', async () => {
  testRouter.search = { status: 'pending', awaiting: 'team' };
  api.me.mockResolvedValue({ timezone: 'UTC', permissions: permissionsOf('agent') });
  api.conversations.mockReset();
  api.conversations.mockResolvedValue({ items: [], page: 1, page_size: 50 });
  api.agents.mockResolvedValue({ items: [] });
  api.tags.mockResolvedValue({ items: [] });
  views.create.mockResolvedValue({});
  const urgent = { id: '99999999-9999-4999-8999-999999999999', name: 'Urgent', area: 'inbox', scope: 'shared', filters: { priority: ['urgent'] }, owner_agent_id: null,
    created_at: '2026-10-01T00:00:00Z', updated_at: '2026-10-01T00:00:00Z', deleted_at: null, purges_at: null };
  views.list.mockResolvedValue({ items: [urgent] });
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><InboxRoute /></QueryClientProvider>);
  // The views menu loads on its own chunk; its button shows meanwhile.
  fireEvent.click(await screen.findByText('Views', { selector: 'summary span' }));
  const menu = screen.getByRole('group', { name: 'Views' });
  fireEvent.change(within(menu).getByLabelText('View name'), { target: { value: 'Pending, our turn' } });
  fireEvent.click(within(menu).getByRole('button', { name: 'Save view' }));
  await waitFor(() => expect(views.create).toHaveBeenCalledWith({ name: 'Pending, our turn', scope: 'personal', filters: { status: ['pending'], awaiting: 'team' } }, expect.any(String)));
  fireEvent.click(await within(menu).findByRole('button', { name: 'Urgent' }));
  await waitFor(() => expect(api.conversations).toHaveBeenLastCalledWith('priority=urgent&sort=due&page=1&page_size=50&counts=true', expect.anything()));
});

test('on the trial with an unverified domain, New conversation says it cannot send yet; once verified it starts the conversation', async () => {
  const alpha = conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation');
  const pat = { id: '77777777-7777-4777-8777-777777777777', name: 'Pat', email: 'pat@prospect.example', organization: null, merged_into_id: null,
    created_at: '2026-01-02T00:00:00Z', updated_at: '2026-01-02T00:00:00Z' };
  api.me.mockResolvedValue({ timezone: 'UTC', permissions: permissionsOf('agent'), plan: { plan: 'trial', trial_ends_at: '2026-11-01T00:00:00Z', locked: false, trial_extended: false, agents_over: 0, seat_paused: false, internal: false } });
  api.conversations.mockResolvedValue({ items: [alpha], page: 1, page_size: 50 });
  api.agents.mockResolvedValue({ items: [] });
  api.tags.mockResolvedValue({ items: [] });
  api.messages.mockResolvedValue({ items: [] });
  api.timeEntries.mockResolvedValue({ items: [], deleted_count: 0 });
  const channel = { support_address: 'support@desk.example', domain_verified_at: null };
  api.emailChannel.mockResolvedValue({ channel, inbound_url: 'https://desk.example.com/x', smtp: { configured: true, host: '', port: 587, starttls: true, authenticated: false },
    from_policy: 'verified', sending_from: 'support@desk.example' } as never);
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  api.emailChannel.mockClear();
  const { unmount } = render(<QueryClientProvider client={client}><InboxRoute /></QueryClientProvider>);
  await screen.findAllByText('Alpha conversation');
  await waitFor(() => expect(api.emailChannel).toHaveBeenCalled());
  act(() => askInbox('new-conversation'));
  const dialog = await screen.findByRole('dialog', { name: 'Start a conversation' });
  await waitFor(() => expect(within(dialog).getByRole('status')).toHaveTextContent(/trial/));
  unmount();

  api.emailChannel.mockResolvedValue({ channel: { ...channel, domain_verified_at: '2026-10-01T00:00:00Z' }, inbound_url: 'https://desk.example.com/x',
    smtp: { configured: true, host: '', port: 587, starttls: true, authenticated: false }, from_policy: 'verified', sending_from: 'support@desk.example' } as never);
  api.contacts.mockResolvedValue({ items: [pat] });
  api.createConversation.mockResolvedValue({ ...alpha, id: '88888888-8888-4888-8888-888888888888', subject: 'Hello', contact_id: pat.id, contact_name: 'Pat' });
  api.emailChannel.mockClear();
  const second = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={second}><InboxRoute /></QueryClientProvider>);
  await screen.findAllByText('Alpha conversation');
  await waitFor(() => expect(api.emailChannel).toHaveBeenCalled());
  act(() => askInbox('new-conversation'));
  const ready = await screen.findByRole('dialog', { name: 'Start a conversation' });
  expect(within(ready).queryByRole('status')).not.toBeInTheDocument();
  fireEvent.change(within(ready).getByLabelText('Find a customer by name or email'), { target: { value: 'pat' } });
  fireEvent.click(await within(ready).findByRole('option', { name: /pat@prospect.example/ }));
  fireEvent.change(within(ready).getByLabelText('Subject'), { target: { value: 'Hello' } });
  fireEvent.change(within(ready).getByLabelText('Message'), { target: { value: 'First words' } });
  fireEvent.click(within(ready).getByRole('button', { name: 'Send' }));
  await waitFor(() => expect(api.createConversation).toHaveBeenCalledWith(pat.id, 'Hello', { body: 'First words', files: [], cc: [], channelID: emailChannelID }, expect.any(String)));
  await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
});

test('New conversation takes no input until the plan and the email channel are known', async () => {
  const alpha = conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation');
  api.me.mockReturnValue(new Promise(() => {})); // whether the workspace is on the trial is not known yet
  api.conversations.mockResolvedValue({ items: [alpha], page: 1, page_size: 50 });
  api.agents.mockResolvedValue({ items: [] });
  api.tags.mockResolvedValue({ items: [] });
  api.messages.mockResolvedValue({ items: [] });
  api.timeEntries.mockResolvedValue({ items: [], deleted_count: 0 });
  api.emailChannel.mockResolvedValue({ channel: { support_address: 'support@desk.example', domain_verified_at: null }, inbound_url: 'https://desk.example.com/x',
    smtp: { configured: true, host: '', port: 587, starttls: true, authenticated: false }, from_policy: 'verified', sending_from: 'support@desk.example' } as never);
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><InboxRoute /></QueryClientProvider>);
  await screen.findAllByText('Alpha conversation');
  act(() => askInbox('new-conversation'));
  const dialog = await screen.findByRole('dialog', { name: 'Start a conversation' });
  // Typing now could be lost: the trial may refuse the email once the plan is known.
  expect(within(dialog).getByLabelText('Subject')).toBeDisabled();
  expect(within(dialog).getByLabelText('Message')).toBeDisabled();
  expect(within(dialog).getByRole('button', { name: 'Send' })).toBeDisabled();
});

test('Search and New conversation asked from the sidebar on another page are done once the inbox opens', async () => {
  const alpha = conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation');
  api.me.mockResolvedValue({ timezone: 'UTC', permissions: permissionsOf('agent') });
  api.conversations.mockResolvedValue({ items: [alpha], page: 1, page_size: 50 });
  api.messages.mockResolvedValue({ items: [] });
  api.timeEntries.mockResolvedValue({ items: [], deleted_count: 0 });
  // Asked while another page is on screen: the inbox is not mounted yet.
  askInbox('search');
  const first = render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><InboxRoute /></QueryClientProvider>);
  await screen.findAllByText('Alpha conversation');
  await waitFor(() => expect(screen.getByRole('searchbox', { name: 'Search conversations' })).toHaveFocus());
  first.unmount();
  askInbox('new-conversation');
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><InboxRoute /></QueryClientProvider>);
  expect(await screen.findByRole('dialog', { name: 'Start a conversation' })).toBeInTheDocument();
});

test('the open ticket is announced only after its own requests and the side lists went out, and names who else is writing', async () => {
  const alpha = conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation');
  testRouter.params = { conversationId: alpha.id };
  try {
    api.me.mockResolvedValue({ timezone: 'UTC', permissions: permissionsOf('agent') });
    api.conversations.mockReset();
    api.conversations.mockResolvedValue({ items: [alpha], page: 1, page_size: 50 });
    api.conversation.mockReset();
    api.conversation.mockResolvedValue(alpha);
    api.agents.mockResolvedValue({ items: [] });
    api.tags.mockResolvedValue({ items: [] });
    api.messages.mockReset();
    api.messages.mockResolvedValue({ items: [] });
    api.timeEntries.mockResolvedValue({ items: [], deleted_count: 0 });
    api.announcePresence.mockReset();
    api.announcePresence.mockResolvedValue({ viewers: [{ agent_id: '44444444-4444-4444-8444-444444444444', name: 'Lan', writing: true,
      writing_since: new Date().toISOString(), edited_at: new Date().toISOString(), agent_token: null }], heartbeat_seconds: 5 });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={client}><InboxRoute /></QueryClientProvider>);
    expect(await screen.findByText('Lan is writing a reply')).toBeInTheDocument();
    expect(api.announcePresence).toHaveBeenCalledWith(alpha.id, expect.objectContaining({ writing: false }));
    const first = (mock: { mock: { invocationCallOrder: number[] } }) => mock.mock.invocationCallOrder[0];
    for (const earlier of [api.conversations, api.messages, api.timeEntries, api.agents, api.tags, api.savedReplies, api.emailChannel]) {
      expect(first(earlier)).toBeLessThan(first(api.announcePresence));
    }
    // Typing a reply is said to the others (never the text).
    fireEvent.change(screen.getByLabelText('Message body'), { target: { value: 'On its way' } });
    await waitFor(() => expect(api.announcePresence).toHaveBeenLastCalledWith(alpha.id, expect.objectContaining({ writing: true })), { timeout: 3_000 });
    expect(JSON.stringify(api.announcePresence.mock.calls)).not.toContain('On its way');
  } finally {
    testRouter.params = {};
  }
});

test('Send and resolve posts the reply first and resolves through the conversation update only after it', async () => {
  quietApis();
  api.conversations.mockReset();
  api.updateConversation.mockReset();
  api.createMessage.mockReset();
  const alpha = conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation');
  let current: { status: 'open' | 'resolved' } & Omit<typeof alpha, 'status'> = alpha;
  api.conversations.mockImplementation(async () => ({ items: [current], page: 1, page_size: 50 }));
  api.createMessage.mockResolvedValue({ id: '77777777-7777-4777-8777-777777777777' });
  api.updateConversation.mockImplementation(async () => { current = { ...alpha, status: 'resolved' }; return current; });
  renderRoute();
  await screen.findByRole('button', { name: /alpha conversation/i });
  fireEvent.change(screen.getByLabelText('Message body'), { target: { value: 'All done' } });
  fireEvent.click(screen.getByRole('button', { name: 'Send and resolve' }));
  await waitFor(() => expect(api.updateConversation).toHaveBeenCalledWith(alpha.id, { status: 'resolved' }));
  expect(api.createMessage).toHaveBeenCalledWith(alpha.id, 'outgoing', 'All done', [], [], 0, undefined, expect.any(String));
  expect(api.createMessage.mock.invocationCallOrder[0]).toBeLessThan(api.updateConversation.mock.invocationCallOrder[0]);
  // Resolved, the header offers the way back.
  expect(await screen.findByRole('button', { name: 'Reopen' })).toBeInTheDocument();
});

test('a reply refused on Send and resolve never changes the status', async () => {
  quietApis();
  api.conversations.mockReset();
  api.updateConversation.mockReset();
  api.createMessage.mockReset();
  const alpha = conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation');
  api.conversations.mockResolvedValue({ items: [alpha], page: 1, page_size: 50 });
  api.createMessage.mockRejectedValue(new OutboundRefusedError('trial_outbound_restricted', 'server text'));
  renderRoute();
  await screen.findByRole('button', { name: /alpha conversation/i });
  const body = screen.getByLabelText('Message body');
  fireEvent.change(body, { target: { value: 'Not yet' } });
  fireEvent.keyDown(body, { key: 'Enter', ctrlKey: true, shiftKey: true });
  expect(await screen.findByRole('alert')).toHaveTextContent(/verify your sending domain/i);
  expect(body).toHaveValue('Not yet');
  expect(api.updateConversation).not.toHaveBeenCalled();
});

test('Resolve and Reopen in the thread header change the status through the conversation update', async () => {
  quietApis();
  api.conversations.mockReset();
  api.updateConversation.mockReset();
  const alpha = conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation');
  // The list answers with the status the server holds now.
  let current: { status: 'open' | 'resolved' } & Omit<typeof alpha, 'status'> = alpha;
  api.conversations.mockImplementation(async () => ({ items: [current], page: 1, page_size: 50 }));
  api.updateConversation.mockImplementation(async (_id: string, changes: { status: 'open' | 'resolved' }) => { current = { ...alpha, status: changes.status }; return current; });
  renderRoute();
  await screen.findByRole('button', { name: /alpha conversation/i });
  fireEvent.click(screen.getByRole('button', { name: 'Resolve' }));
  await waitFor(() => expect(api.updateConversation).toHaveBeenCalledWith(alpha.id, { status: 'resolved' }));
  fireEvent.click(await screen.findByRole('button', { name: 'Reopen' }));
  await waitFor(() => expect(api.updateConversation).toHaveBeenLastCalledWith(alpha.id, { status: 'open' }));
});

// On a phone the list and the open conversation take turns on the screen; the layout reads which one from
// data-view (layout.css), and the thread offers the way back to the list.
const phoneInbox = (alpha: ReturnType<typeof conversation>) => {
  api.me.mockResolvedValue({ timezone: 'UTC', permissions: permissionsOf('agent') });
  api.conversations.mockReset();
  api.conversations.mockResolvedValue({ items: [alpha], page: 1, page_size: 50 });
  api.conversation.mockResolvedValue(alpha);
  api.agents.mockResolvedValue({ items: [] });
  api.tags.mockResolvedValue({ items: [] });
  api.messages.mockResolvedValue({ items: [] });
  api.timeEntries.mockResolvedValue({ items: [], deleted_count: 0 });
  return render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><InboxRoute /></QueryClientProvider>);
};

test('without a conversation in the address the inbox is the list, with no way back to show', async () => {
  const alpha = conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation');
  const { container } = phoneInbox(alpha);
  await screen.findByRole('button', { name: /alpha conversation/i });
  expect(container.querySelector('.inbox-shell')).toHaveAttribute('data-view', 'list');
  expect(screen.queryByRole('button', { name: 'Back to Inbox' })).not.toBeInTheDocument();
});

test('a conversation reached by its address is the thread view, and Back to Inbox opens the list with the same filters', async () => {
  const alpha = conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation');
  testRouter.params = { conversationId: alpha.id };
  testRouter.search = { status: 'all', priority: 'urgent' };
  const navigate = vi.spyOn(testRouter, 'navigate');
  const back = vi.spyOn(window.history, 'back').mockImplementation(() => {});
  const { container } = phoneInbox(alpha);
  expect(await screen.findByRole('heading', { name: 'Alpha conversation' })).toBeInTheDocument();
  expect(container.querySelector('.inbox-shell')).toHaveAttribute('data-view', 'thread');
  fireEvent.click(screen.getByRole('button', { name: 'Back to Inbox' }));
  // Nothing in this tab's history is the list (a shared link), so Back opens it rather than leaving the app.
  expect(back).not.toHaveBeenCalled();
  expect(navigate).toHaveBeenLastCalledWith({ to: '/', search: { status: 'all', priority: 'urgent' } });
  back.mockRestore();
});

test('Back to Inbox after opening a row goes back in the history, so the browser Back does not return to the thread', async () => {
  const alpha = conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation');
  testRouter.search = { status: 'all' };
  const back = vi.spyOn(window.history, 'back').mockImplementation(() => {});
  const view = phoneInbox(alpha);
  fireEvent.click(await screen.findByRole('button', { name: /alpha conversation/i }));
  // The route follows the address the row navigated to.
  testRouter.params = { conversationId: alpha.id };
  view.rerender(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><InboxRoute /></QueryClientProvider>);
  fireEvent.click(await screen.findByRole('button', { name: 'Back to Inbox' }));
  expect(back).toHaveBeenCalledTimes(1);
  back.mockRestore();
});

test('a conversation whose channel is off says its reply waits, and an admin is led to that channel', async () => {
  const navigate = vi.spyOn(testRouter, 'navigate');
  const ref = { id: '44444444-4444-4444-8444-444444444444', type: 'web_form', name: 'Web form', enabled: true, deleted: false,
    replies_via: { id: '55555555-5555-4555-8555-555555555555', name: 'Email', enabled: false } };
  const alpha = { ...conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation'), channel: 'web_form' as const, channel_ref: ref };
  api.me.mockResolvedValue({ timezone: 'UTC', agent: { id: '66666666-6666-4666-8666-666666666666', email: 'sam@example.com', display_name: 'Sam', roles: rolesOf('admin'), timezone_override: null, public_name: null }, permissions: permissionsOf('admin'), workspace: { id: '77777777-7777-4777-8777-777777777777', slug: 'beta', name: 'Beta', timezone: 'UTC' } });
  api.conversations.mockReset();
  api.conversations.mockResolvedValue({ items: [alpha], page: 1, page_size: 50 });
  api.conversation.mockReset();
  api.conversation.mockResolvedValue(alpha);
  api.agents.mockResolvedValue({ items: [] });
  api.tags.mockResolvedValue({ items: [] });
  api.messages.mockReset();
  api.messages.mockResolvedValue({ items: [] });
  api.timeEntries.mockResolvedValue({ items: [], deleted_count: 0 });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}><InboxRoute /></QueryClientProvider>);
  const notice = (await screen.findByText(/Email is off: this reply is saved but not sent until the channel is on/)).closest('p')!;
  // One channel of a type: no mailbox name on the rows or the thread.
  expect(document.querySelector('.channel-pill')).toBeNull();
  expect(within(notice).getByRole('link', { name: 'Open Settings' })).toHaveAttribute('href', '/settings/channels/55555555-5555-4555-8555-555555555555');
  navigate.mockRestore();
});

test('a web form conversation with no email connected can still be answered, and the box says to connect email', async () => {
  const navigate = vi.spyOn(testRouter, 'navigate');
  const ref = { id: '44444444-4444-4444-8444-444444444444', type: 'web_form', name: 'Web form', enabled: true, deleted: false,
    replies_via: null };
  const alpha = { ...conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation'), channel: 'web_form' as const, channel_ref: ref };
  api.me.mockResolvedValue({ timezone: 'UTC', agent: { id: '66666666-6666-4666-8666-666666666666', email: 'sam@example.com', display_name: 'Sam', roles: rolesOf('admin'), timezone_override: null, public_name: null }, permissions: permissionsOf('admin'), workspace: { id: '77777777-7777-4777-8777-777777777777', slug: 'beta', name: 'Beta', timezone: 'UTC' } });
  api.conversations.mockReset();
  api.conversations.mockResolvedValue({ items: [alpha], page: 1, page_size: 50 });
  api.conversation.mockReset();
  api.conversation.mockResolvedValue(alpha);
  api.agents.mockResolvedValue({ items: [] });
  api.tags.mockResolvedValue({ items: [] });
  api.messages.mockReset();
  api.messages.mockResolvedValue({ items: [] });
  api.timeEntries.mockResolvedValue({ items: [], deleted_count: 0 });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}><InboxRoute /></QueryClientProvider>);
  const notice = (await screen.findByText('Replies to this conversation are not emailed until you connect your support email.')).closest('p')!;
  expect(screen.queryByText(/was removed/)).toBeNull();
  fireEvent.change(screen.getAllByLabelText('Message body').at(-1)!, { target: { value: 'Hello' } });
  expect(screen.getAllByRole('button', { name: 'Send reply' }).at(-1)).toBeEnabled();
  expect(within(notice).getByRole('link', { name: 'Open Settings' })).toHaveAttribute('href', '/settings/channels/type/email?tab=replies');
  navigate.mockRestore();
});

test('a conversation whose channel was removed takes private notes but no reply', async () => {
  const navigate = vi.spyOn(testRouter, 'navigate');
  const ref = { id: '44444444-4444-4444-8444-444444444444', type: 'email', name: 'Email', enabled: false, deleted: true,
    replies_via: null };
  const alpha = { ...conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation'), channel: 'email' as const, channel_ref: ref };
  api.me.mockResolvedValue({ timezone: 'UTC', agent: { id: '66666666-6666-4666-8666-666666666666', email: 'sam@example.com', display_name: 'Sam', roles: rolesOf('admin'), timezone_override: null, public_name: null }, permissions: permissionsOf('admin'), workspace: { id: '77777777-7777-4777-8777-777777777777', slug: 'beta', name: 'Beta', timezone: 'UTC' } });
  api.conversations.mockReset();
  api.conversations.mockResolvedValue({ items: [alpha], page: 1, page_size: 50 });
  api.conversation.mockReset();
  api.conversation.mockResolvedValue(alpha);
  api.agents.mockResolvedValue({ items: [] });
  api.tags.mockResolvedValue({ items: [] });
  api.messages.mockReset();
  api.messages.mockResolvedValue({ items: [] });
  api.timeEntries.mockResolvedValue({ items: [], deleted_count: 0 });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}><InboxRoute /></QueryClientProvider>);
  expect(await screen.findByText('Replies to this conversation cannot be sent: Email was removed.')).toBeInTheDocument();
  const box = screen.getAllByLabelText('Message body').at(-1)!;
  fireEvent.change(box, { target: { value: 'Hello' } });
  // The box opens on a private note; a reply is refused with why.
  expect(screen.getAllByRole('button', { name: 'Add private note' }).at(-1)).toBeEnabled();
  fireEvent.click(screen.getAllByRole('button', { name: /^Reply/ }).at(-1)!);
  expect(box).toHaveAttribute('placeholder', 'Replies to this conversation cannot be sent. Write a private note instead (N).');
  expect(screen.getAllByRole('button', { name: 'Send reply' }).at(-1)).toBeDisabled();
  navigate.mockRestore();
});

// A conversation kept in sync with Freshdesk is answered there until the team switches (#98): opened from the list,
// its detail says so, and the composer takes notes only, with the Freshdesk ticket to look up.
test('a conversation synced from Freshdesk, opened from the list, takes private notes but no reply', async () => {
  const navigate = vi.spyOn(testRouter, 'navigate');
  const origin = { system: 'freshdesk', external_id: '10482', type: null, source: 'email', due_at: null, first_response_due_at: null, cc: [], forwarded_to: [] };
  const row = { ...conversation('11111111-1111-4111-8111-111111111111', 'Refund never arrived'), channel: 'imported' as const, origin };
  api.me.mockResolvedValue({ timezone: 'UTC', agent: { id: '66666666-6666-4666-8666-666666666666', email: 'sam@example.com', display_name: 'Sam', roles: rolesOf('agent'), timezone_override: null, public_name: null }, permissions: permissionsOf('agent'), workspace: { id: '77777777-7777-4777-8777-777777777777', slug: 'beta', name: 'Beta', timezone: 'UTC' } });
  api.conversations.mockReset();
  api.conversations.mockResolvedValue({ items: [row], page: 1, page_size: 50 });
  api.conversation.mockReset();
  api.conversation.mockResolvedValue({ ...row, synced_from: 'freshdesk' });
  api.agents.mockResolvedValue({ items: [] });
  api.tags.mockResolvedValue({ items: [] });
  api.messages.mockReset();
  api.messages.mockResolvedValue({ items: [] });
  api.timeEntries.mockResolvedValue({ items: [], deleted_count: 0 });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}><InboxRoute /></QueryClientProvider>);
  expect(await screen.findByText('Synced from Freshdesk ticket #10482: reply there until your team switches.')).toBeInTheDocument();
  // An agent who may not run imports gets the words without the link to Settings.
  expect(screen.queryByRole('link', { name: 'Open Settings' })).toBeNull();
  const box = screen.getAllByLabelText('Message body').at(-1)!;
  fireEvent.change(box, { target: { value: 'Hello' } });
  expect(screen.getAllByRole('button', { name: 'Add private note' }).at(-1)).toBeEnabled();
  fireEvent.click(screen.getAllByRole('button', { name: /^Reply/ }).at(-1)!);
  expect(box).toHaveAttribute('placeholder', 'Replies to this conversation cannot be sent. Write a private note instead (N).');
  expect(screen.getAllByRole('button', { name: 'Send reply' }).at(-1)).toBeDisabled();
  navigate.mockRestore();
});

// The list leaves the ticket's unmapped values out (#443): they are read from the conversation itself, and stay on
// screen when the row is the newer of the two.
test('an imported ticket shows the values no field took, which only its detail carries', async () => {
  const navigate = vi.spyOn(testRouter, 'navigate');
  const origin = { system: 'freshdesk', external_id: '10482', type: null, source: 'email', due_at: null, first_response_due_at: null, cc: [], forwarded_to: [] };
  const row = { ...conversation('11111111-1111-4111-8111-111111111111', 'Refund never arrived'), channel: 'imported' as const, origin };
  api.me.mockResolvedValue({ timezone: 'UTC', agent: { id: '66666666-6666-4666-8666-666666666666', email: 'sam@example.com', display_name: 'Sam', roles: rolesOf('agent'), timezone_override: null, public_name: null }, permissions: permissionsOf('agent'), workspace: { id: '77777777-7777-4777-8777-777777777777', slug: 'beta', name: 'Beta', timezone: 'UTC' } });
  api.conversations.mockReset();
  api.conversations.mockResolvedValue({ items: [row], page: 1, page_size: 50 });
  api.conversation.mockReset();
  api.conversation.mockResolvedValue({ ...row, origin: { ...origin, custom_fields: [{ name: 'cf_colour', label: 'Colour', value: 'Teal' }] } });
  api.agents.mockResolvedValue({ items: [] });
  api.tags.mockResolvedValue({ items: [] });
  api.messages.mockReset();
  api.messages.mockResolvedValue({ items: [] });
  api.timeEntries.mockResolvedValue({ items: [], deleted_count: 0 });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}><InboxRoute /></QueryClientProvider>);
  expect((await screen.findAllByText('Teal')).at(-1)).toBeInTheDocument();
  navigate.mockRestore();
});

test('an admin is led from a synced conversation to Settings > Data, and a conversation no longer synced replies again', async () => {
  const navigate = vi.spyOn(testRouter, 'navigate');
  const row = { ...conversation('11111111-1111-4111-8111-111111111111', 'Refund never arrived'), channel: 'imported' as const };
  api.me.mockResolvedValue({ timezone: 'UTC', agent: { id: '66666666-6666-4666-8666-666666666666', email: 'sam@example.com', display_name: 'Sam', roles: rolesOf('admin'), timezone_override: null, public_name: null }, permissions: permissionsOf('admin'), workspace: { id: '77777777-7777-4777-8777-777777777777', slug: 'beta', name: 'Beta', timezone: 'UTC' } });
  api.conversations.mockReset();
  api.conversations.mockResolvedValue({ items: [row], page: 1, page_size: 50 });
  api.conversation.mockReset();
  api.conversation.mockResolvedValue({ ...row, synced_from: 'freshdesk' });
  api.agents.mockResolvedValue({ items: [] });
  api.tags.mockResolvedValue({ items: [] });
  api.messages.mockReset();
  api.messages.mockResolvedValue({ items: [] });
  api.timeEntries.mockResolvedValue({ items: [], deleted_count: 0 });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const view = render(<QueryClientProvider client={client}><InboxRoute /></QueryClientProvider>);
  // Without a Freshdesk ticket number it still names Freshdesk.
  expect(await screen.findByText('Synced from Freshdesk: reply there until your team switches.')).toBeInTheDocument();
  expect(screen.getByRole('link', { name: 'Open Settings' })).toHaveAttribute('href', '/settings/data');
  // Once the team switched, the same conversation answers without synced_from: the notice goes and a reply can be sent.
  api.conversation.mockResolvedValue({ ...row, synced_from: null });
  await act(async () => { await client.invalidateQueries({ queryKey: ['conversations', 'one'] }); });
  await waitFor(() => expect(screen.queryByText(/Synced from Freshdesk/)).toBeNull());
  view.unmount();
  navigate.mockRestore();
});

// With two mailboxes the composer says which one a reply leaves from, and why when the one it was pinned to is gone.
test('with two mailboxes the composer names the one a reply leaves from', async () => {
  const sales = { id: '55555555-5555-4555-8555-555555555555', name: 'Sales', enabled: true };
  const ref = { id: sales.id, type: 'email', name: 'Sales', enabled: true, deleted: false, replies_via: { ...sales, instead_of: null } };
  const alpha = { ...conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation'), channel_ref: ref };
  const beta = { ...conversation('22222222-2222-4222-8222-222222222223', 'Beta conversation'),
    channel_ref: { ...ref, id: '33333333-3333-4333-8333-333333333334', name: 'Careers', enabled: false, deleted: true,
      replies_via: { id: '44444444-4444-4444-8444-444444444445', name: 'Support', enabled: true, instead_of: { id: '33333333-3333-4333-8333-333333333334', name: 'Careers' } } } };
  api.me.mockResolvedValue({ timezone: 'UTC', agent: { id: '66666666-6666-4666-8666-666666666666', email: 'sam@example.com', display_name: 'Sam', roles: rolesOf('admin'), timezone_override: null, public_name: null }, permissions: permissionsOf('admin'), workspace: { id: '77777777-7777-4777-8777-777777777777', slug: 'beta', name: 'Beta', timezone: 'UTC' } });
  api.emailChannel.mockResolvedValue({ channel: { support_address: 'support@desk.example', domain_verified_at: '2026-10-01T00:00:00Z' }, inbound_url: 'https://desk.example.com/x',
    smtp: { configured: true, host: '', port: 587, starttls: true, authenticated: false }, from_policy: 'verified', sending_from: 'support@desk.example' } as never);
  api.channelCounts.mockResolvedValue({ types: [{ type: 'email', count: 2 }] });
  api.conversations.mockReset();
  api.conversations.mockResolvedValue({ items: [alpha, beta], page: 1, page_size: 50 });
  api.conversation.mockReset();
  api.conversation.mockImplementation(async (id: string) => (id === beta.id ? beta : alpha));
  api.agents.mockResolvedValue({ items: [] });
  api.tags.mockResolvedValue({ items: [] });
  api.messages.mockReset();
  api.messages.mockResolvedValue({ items: [] });
  api.timeEntries.mockResolvedValue({ items: [], deleted_count: 0 });
  testRouter.params = { conversationId: alpha.id };
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const { unmount } = render(<QueryClientProvider client={client}><InboxRoute /></QueryClientProvider>);
  expect(await screen.findByText('Replies send from Sales.')).toBeInTheDocument();
  // The row and the thread's header name the mailbox, since there are two.
  expect(screen.getByRole('button', { name: /Alpha conversation/ })).toHaveTextContent('Sales');
  expect(document.querySelector('.timeline-header .channel-pill')).toHaveTextContent('Sales');
  expect(screen.getByRole('button', { name: /Beta conversation/ })).toHaveTextContent('Careers (removed)');
  unmount();
  testRouter.params = { conversationId: beta.id };
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><InboxRoute /></QueryClientProvider>);
  expect(await screen.findByText('Careers was removed; replies send from Support.')).toBeInTheDocument();
  api.channelCounts.mockResolvedValue({ types: [{ type: 'email', count: 1 }] });
});

// The composer speaks of the mailbox the conversation's replies leave from, not of the default one.
test('the composer warns about the mailbox a reply leaves from, and leads to that mailbox', async () => {
  const navigate = vi.spyOn(testRouter, 'navigate');
  const sales = { id: '55555555-5555-4555-8555-555555555555', type: 'email', name: 'Sales', enabled: true };
  const ref = { id: sales.id, type: 'email', name: 'Sales', enabled: true, deleted: false, replies_via: { ...sales, instead_of: null } };
  const alpha = { ...conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation'), channel_ref: ref };
  const settings = (address: string, gmail: 'connected' | 'failed') => ({ channel: { support_address: address, domain_verified_at: null }, inbound_url: 'https://desk.example.com/x',
    smtp: { configured: true, host: '', port: 587, starttls: true, authenticated: false }, from_policy: 'verified', sending_from: gmail === 'connected' ? address : null,
    gmail: { available: true, missing_settings: [], redirect_uri: 'https://desk.example.com/cb', connection: { provider: 'google', address, status: gmail, error_code: gmail === 'failed' ? 'revoked' : null,
      error: null, failed_at: null, connected_at: '2026-09-01T00:00:00Z' } } });
  api.me.mockResolvedValue({ timezone: 'UTC', agent: { id: '66666666-6666-4666-8666-666666666666', email: 'sam@example.com', display_name: 'Sam', roles: rolesOf('admin'), timezone_override: null, public_name: null }, permissions: permissionsOf('admin'), workspace: { id: '77777777-7777-4777-8777-777777777777', slug: 'beta', name: 'Beta', timezone: 'UTC' } });
  api.channelCounts.mockResolvedValue({ types: [{ type: 'email', count: 2 }] });
  api.conversations.mockReset();
  api.conversations.mockResolvedValue({ items: [alpha], page: 1, page_size: 50 });
  api.conversation.mockReset();
  api.conversation.mockResolvedValue(alpha);
  api.agents.mockResolvedValue({ items: [] });
  api.tags.mockResolvedValue({ items: [] });
  api.messages.mockReset();
  api.messages.mockResolvedValue({ items: [] });
  api.timeEntries.mockResolvedValue({ items: [], deleted_count: 0 });
  testRouter.params = { conversationId: alpha.id };
  try {
    // The default mailbox's Gmail broke; Sales sends: nothing to warn about.
    api.emailChannel.mockResolvedValue(settings('billing@desk.example', 'failed') as never);
    api.emailChannelOf.mockResolvedValue(settings('sales@desk.example', 'connected'));
    const first = render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><InboxRoute /></QueryClientProvider>);
    expect(await screen.findByText('Replies send from Sales.')).toBeInTheDocument();
    expect(screen.queryByText(/Gmail stopped sending/)).toBeNull();
    expect(api.emailChannelOf).toHaveBeenCalledWith(sales.id);
    first.unmount();

    // Sales' Gmail broke: the warning names it and Open Settings leads to Sales.
    api.emailChannel.mockResolvedValue(settings('billing@desk.example', 'connected') as never);
    api.emailChannelOf.mockResolvedValue(settings('sales@desk.example', 'failed'));
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><InboxRoute /></QueryClientProvider>);
    const notice = (await screen.findByText(/Gmail stopped sending/)).closest('p')!;
    expect(within(notice).getByRole('link', { name: 'Open Settings' })).toHaveAttribute('href', `/settings/channels/${sales.id}?tab=replies`);
  } finally {
    api.channelCounts.mockResolvedValue({ types: [{ type: 'email', count: 1 }] });
    navigate.mockRestore();
  }
});

test('a retried send carries the key of its first attempt, and the next message gets a new one', async () => {
  quietApis();
  api.conversations.mockReset();
  api.createMessage.mockReset();
  const alpha = conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation');
  api.conversations.mockResolvedValue({ items: [alpha], page: 1, page_size: 50 });
  api.createMessage.mockRejectedValueOnce(new Error('network')).mockResolvedValue({ id: '77777777-7777-4777-8777-777777777777' });
  renderRoute();
  await screen.findByRole('button', { name: /alpha conversation/i });
  const body = screen.getByLabelText('Message body');
  fireEvent.change(body, { target: { value: 'Retry me' } });
  fireEvent.keyDown(body, { key: 'Enter', ctrlKey: true });
  await screen.findByRole('alert');
  fireEvent.keyDown(body, { key: 'Enter', ctrlKey: true });
  await waitFor(() => expect(body).toHaveValue(''));
  fireEvent.change(body, { target: { value: 'Retry me' } });
  fireEvent.keyDown(body, { key: 'Enter', ctrlKey: true });
  await waitFor(() => expect(api.createMessage).toHaveBeenCalledTimes(3));
  const keys = api.createMessage.mock.calls.map((call) => call[7] as string);
  expect(keys[0]).toMatch(/^[0-9a-f-]{32,36}$/);
  expect(keys[1]).toBe(keys[0]);
  expect(keys[2]).not.toBe(keys[0]);
});

test('a reply that lands after the person opened another conversation reloads the timeline it was sent to', async () => {
  const alpha = conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation');
  const beta = conversation('33333333-3333-4333-8333-333333333333', 'Beta conversation');
  let land!: (value: unknown) => void;
  api.me.mockResolvedValue({ timezone: 'UTC', permissions: permissionsOf('agent') });
  api.conversations.mockResolvedValue({ items: [alpha, beta], page: 1, page_size: 50 });
  api.agents.mockResolvedValue({ items: [] });
  api.tags.mockResolvedValue({ items: [] });
  api.messages.mockResolvedValue({ items: [] });
  api.timeEntries.mockResolvedValue({ items: [], deleted_count: 0 });
  api.createMessage.mockReturnValue(new Promise((resolve) => { land = resolve; }));
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}><InboxRoute /></QueryClientProvider>);
  await screen.findByRole('button', { name: /alpha conversation/i });
  const body = screen.getByLabelText('Message body');
  fireEvent.change(body, { target: { value: 'For Alpha' } });
  fireEvent.keyDown(body, { key: 'Enter', ctrlKey: true });
  await waitFor(() => expect(api.createMessage.mock.calls[0]?.[0]).toBe(alpha.id));
  fireEvent.click(screen.getByRole('button', { name: /beta conversation/i }));
  await waitFor(() => expect(api.messages).toHaveBeenCalledWith(beta.id));
  api.messages.mockClear();
  land({ id: 'm-1', conversation_id: alpha.id });
  // Alpha's timeline is not on screen, so it is marked stale rather than read now: it is read when it opens.
  await waitFor(() => expect(client.getQueryState(['messages', alpha.id])?.isInvalidated).toBe(true));
  expect(api.messages).not.toHaveBeenCalledWith(beta.id);
});

const adminMe = () => ({ timezone: 'UTC', agent: { id: 'a-1', roles: rolesOf('admin'), email: 'ann@example.com', display_name: 'Ann' }, permissions: permissionsOf('admin'),
  onboarding_goal: null, setup_guide_hidden: false, workspace: { id: 'w-1', slug: 'ann', name: 'Ann Desk', timezone: 'UTC' } });

test('the inbox floats no setup guide over its list: Quick start in the sidebar holds the steps', async () => {
  quietApis();
  api.me.mockResolvedValue(adminMe());
  api.setupProgress.mockClear();
  api.conversations.mockReset();
  api.conversations.mockResolvedValue({ items: [conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation')], page: 1, page_size: 50 });
  renderRoute();
  await screen.findByRole('button', { name: /alpha conversation/i });
  expect(screen.queryByText('Finish setting up')).not.toBeInTheDocument();
  expect(api.setupProgress).not.toHaveBeenCalled();
});

test('a conversation the person opens heads Recent in the search palette', async () => {
  localStorage.clear();
  quietApis();
  api.me.mockResolvedValue(adminMe());
  api.conversations.mockReset();
  api.conversations.mockResolvedValue({ items: [conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation'), conversation('22222222-2222-4222-8222-222222222222', 'Beta conversation')], page: 1, page_size: 50 });
  renderRoute();
  // The first row on screen by itself is not one the person opened.
  await screen.findByRole('button', { name: /beta conversation/i });
  expect(readRecent('w-1')).toEqual([]);
  fireEvent.click(screen.getByRole('button', { name: /beta conversation/i }));
  await waitFor(() => expect(readRecent('w-1')).toEqual([expect.objectContaining({ kind: 'conversation', id: '22222222-2222-4222-8222-222222222222', title: 'Beta conversation' })]));
});

// A chat conversation's replies leave through its chat channel: no email settings are asked for it.
test('a conversation whose replies leave through a chat channel asks for no email settings', async () => {
  const chat = { id: '88888888-8888-4888-8888-888888888888', type: 'zalo', name: 'Zalo HC Labs', enabled: true };
  const ref = { id: chat.id, type: 'zalo', name: chat.name, enabled: true, deleted: false, replies_via: { ...chat, instead_of: null } };
  const alpha = { ...conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation'), channel: 'zalo', channel_ref: ref };
  api.conversations.mockReset();
  api.conversations.mockResolvedValue({ items: [alpha], page: 1, page_size: 50 });
  api.conversation.mockReset();
  api.conversation.mockResolvedValue(alpha);
  api.messages.mockReset();
  api.messages.mockResolvedValue({ items: [] });
  api.emailChannelOf.mockClear();
  testRouter.params = { conversationId: alpha.id };
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><InboxRoute /></QueryClientProvider>);
  expect(await screen.findByRole('heading', { name: 'Alpha conversation' })).toBeInTheDocument();
  await waitFor(() => expect(api.messages).toHaveBeenCalled());
  // A chat channel has no email settings: asking for them would be refused (404).
  expect(api.emailChannelOf).not.toHaveBeenCalled();
});

// A role that reads conversations and writes notes, and nothing more, is asked for nothing else and offered
// nothing else: no team, tag, saved reply, channel or AI draft list, no Reply and no New conversation.
test('a role that reads only conversations asks for nothing else and is offered only a note', async () => {
  const alpha = conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation');
  api.me.mockResolvedValue({ timezone: 'UTC', permissions: ['conversations:read', 'conversations:update', 'messages:read', 'messages:note'] });
  api.conversations.mockResolvedValue({ items: [alpha], page: 1, page_size: 50 });
  api.messages.mockResolvedValue({ items: [] });
  api.timeEntries.mockResolvedValue({ items: [], deleted_count: 0 });
  for (const call of [api.agents, api.tags, api.savedReplies, api.emailChannel]) call.mockClear();
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}><InboxRoute /></QueryClientProvider>);
  fireEvent.click(await screen.findByRole('button', { name: /alpha conversation/i }));
  expect(await screen.findByRole('button', { name: /Private note/, pressed: true })).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: /^Reply/ })).not.toBeInTheDocument();
  // The sidebar offers no New conversation to this role, and a request for one opens nothing.
  act(() => askInbox('new-conversation'));
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  expect(screen.queryByRole('textbox', { name: /new tag name/i })).not.toBeInTheDocument();
  for (const call of [api.agents, api.tags, api.savedReplies, api.emailChannel]) expect(call).not.toHaveBeenCalled();
});

// A role that reads conversations but not their messages, saved views, channels or contacts opens a
// conversation that says why its messages are not shown, with no Views menu and no New conversation.
test('a role without messages:read is told why the messages are not shown, and nothing it cannot use is offered', async () => {
  const alpha = conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation');
  api.me.mockResolvedValue({ timezone: 'UTC', permissions: ['conversations:read', 'messages:send'] });
  api.conversations.mockResolvedValue({ items: [alpha], page: 1, page_size: 50 });
  api.messages.mockClear();
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}><InboxRoute /></QueryClientProvider>);
  fireEvent.click(await screen.findByRole('button', { name: /alpha conversation/i }));
  expect(await screen.findByText('Your roles do not let you read the messages of a conversation (messages:read).')).toBeInTheDocument();
  expect(api.messages).not.toHaveBeenCalled();
  expect(screen.queryByRole('button', { name: /Views/ })).not.toBeInTheDocument();
  act(() => askInbox('new-conversation'));
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
});

// A written draft waiting on a conversation; outcome discarded is what resolving or closing makes of it.
const writtenDraft = (conversationId: string, outcome: 'discarded' | null) => ({ id: '77777777-7777-4777-8777-777777777777', conversation_id: conversationId,
  status: 'ready', source: 'written', cc: null, written_by: { token_label: 'Claude', agent_name: 'Alice' }, files: [], error_code: null, prompt: '',
  text: 'Your refund is on its way.', missing_info: null, sources: [], lookups: [], warnings: [], model: null, outcome, similarity: null, sent_message_id: null,
  requested_by_agent_id: null, automatic: false, answers_message_id: null, reply_needed: null, created_at: '2026-10-14T00:00:00Z', ready_at: '2026-10-14T00:00:00Z',
  decided_at: outcome ? '2026-10-14T01:00:00Z' : null, decided_by_name: null, restored_at: null, auto_send_candidate: null, would_auto_send: null, auto_send_excluded: null, gate_snapshot: null, auto_send_at: null, auto_send_stopped_at: null, auto_send_stopped_reason: null, auto_send_stopped_by_name: null });

// The notice that a reply came while the draft was reviewed is about that conversation; another one opened next
// must not say someone replied to it.
test('the notice that someone replied while a draft was reviewed stays with its conversation', async () => {
  quietApis();
  api.conversations.mockReset();
  const alpha = conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation');
  const beta = conversation('33333333-3333-4333-8333-333333333333', 'Beta conversation');
  api.conversations.mockResolvedValue({ items: [alpha, beta], page: 1, page_size: 50 });
  drafts.list.mockImplementation(async (id: string) => ({ items: id === alpha.id ? [writtenDraft(alpha.id, null)] : [], next_before: null }));
  api.createMessage.mockReset();
  api.createMessage.mockRejectedValue(Object.assign(new (ReplyConflictError as unknown as new () => Error)(), { newer: [{ reply_number: 1, origin: null }] }));
  renderRoute();
  fireEvent.click(await screen.findByRole('button', { name: /alpha conversation/i }));
  const card = await screen.findByRole('region', { name: /draft from claude/i });
  fireEvent.click(within(card).getByRole('button', { name: 'Send' }));
  const notice = /Someone replied to this conversation while you were reviewing the draft/;
  expect(await screen.findByText(notice)).toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: /beta conversation/i }));
  expect(await screen.findByRole('heading', { name: 'Beta conversation' })).toBeInTheDocument();
  expect(screen.queryByText(notice)).toBeNull();
  // Back on the conversation it happened in, it still says so.
  fireEvent.click(screen.getByRole('button', { name: /alpha conversation/i }));
  expect(await screen.findByText(notice)).toBeInTheDocument();
  drafts.list.mockReset();
  drafts.list.mockImplementation(async () => ({ items: [], next_before: null }));
});

test('resolving a conversation takes its waiting draft away at once: it moves to Earlier drafts', async () => {
  quietApis();
  api.conversations.mockReset();
  api.updateConversation.mockReset();
  const alpha = conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation');
  let resolved = false;
  api.conversations.mockImplementation(async () => ({ items: [{ ...alpha, status: resolved ? 'resolved' : 'open' }], page: 1, page_size: 50 }));
  api.updateConversation.mockImplementation(async () => { resolved = true; return { ...alpha, status: 'resolved' }; });
  // The server discards the waiting draft when the conversation is resolved.
  drafts.list.mockImplementation(async () => ({ items: [writtenDraft(alpha.id, resolved ? 'discarded' : null)], next_before: null }));
  renderRoute();
  fireEvent.click(await screen.findByRole('button', { name: /alpha conversation/i }));
  expect(await screen.findByRole('region', { name: /draft from claude/i })).toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Resolve' }));
  await waitFor(() => expect(screen.queryByRole('region', { name: /draft from claude/i })).not.toBeInTheDocument());
  expect(await screen.findByText('Earlier drafts (1)')).toBeInTheDocument();
});

test('a bulk close takes the waiting draft of the open conversation away at once', async () => {
  quietApis();
  api.conversations.mockReset();
  const alpha = conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation');
  let closed = false;
  api.conversations.mockImplementation(async () => ({ items: [{ ...alpha, status: closed ? 'closed' : 'open' }], page: 1, page_size: 50 }));
  api.bulkUpdateConversations.mockReset();
  api.bulkUpdateConversations.mockImplementation(async () => { closed = true; return { updated: 1 }; });
  drafts.list.mockImplementation(async () => ({ items: [writtenDraft(alpha.id, closed ? 'discarded' : null)], next_before: null }));
  renderRoute();
  fireEvent.click(await screen.findByRole('button', { name: /alpha conversation/i }));
  expect(await screen.findByRole('region', { name: /draft from claude/i })).toBeInTheDocument();
  fireEvent.click(screen.getByRole('checkbox', { name: /alpha conversation/i }));
  fireEvent.click(within(screen.getByRole('group', { name: /bulk actions/i })).getByRole('button', { name: 'Closed' }));
  await waitFor(() => expect(screen.queryByRole('region', { name: /draft from claude/i })).not.toBeInTheDocument());
});

// The inbox's line about moving the mail and the reply box's note read the email settings: the default
// mailbox's for the line, the mailbox the open conversation's replies leave from for the note.
const SUPPORT = '88888888-8888-4888-8888-888888888888';
const SALES = '55555555-5555-4555-8555-555555555555';
const switchSettings = (id: string, address: string, waiting: string[], answers: 'colliedesk' | 'support_mailbox' = 'colliedesk') => ({
  channel: { channel_id: id, support_address: address, domain_verified_at: null }, inbound_url: 'https://desk.example.com/x', hosted_address: null,
  smtp: { configured: true, host: '', port: 587, starttls: true, authenticated: false }, from_policy: 'verified', sending_from: address,
  mail_through_mailbox: !waiting.includes(id), answers_before_forwarding: answers,
  mail_switch: { imported: true, mailboxes: waiting.map((channel) => ({ channel_id: channel, name: channel === SALES ? 'Sales' : 'Support',
    support_address: channel === SALES ? 'sales@desk.example' : 'support@desk.example', old_help_desk: true })) },
});
const salesRef = { id: SALES, type: 'email', name: 'Sales', enabled: true, deleted: false, replies_via: { id: SALES, type: 'email', name: 'Sales', enabled: true, instead_of: null } };
const answerToMailbox = 'The customer\'s answer goes to your mailbox until it forwards here.';
const openOn = (ref: unknown) => {
  const alpha = { ...conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation'), channel_ref: ref };
  quietApis();
  api.conversations.mockReset();
  api.conversations.mockResolvedValue({ items: [alpha], page: 1, page_size: 50 });
  api.conversation.mockReset();
  api.conversation.mockResolvedValue(alpha);
  testRouter.params = { conversationId: alpha.id };
  return alpha;
};

test('Move your mail is offered to whoever may change channels, also without the AI settings permission, and only to them', async () => {
  quietApis();
  api.conversations.mockReset();
  api.conversations.mockResolvedValue({ items: [], page: 1, page_size: 50 });
  api.emailChannel.mockResolvedValue(switchSettings(SUPPORT, 'support@desk.example', [SUPPORT]) as never);
  try {
    api.me.mockResolvedValue({ timezone: 'UTC', permissions: [...permissionsOf('agent'), 'channels:update'] });
    const first = render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><InboxRoute /></QueryClientProvider>);
    expect(await screen.findByRole('link', { name: 'Move your mail' })).toHaveAttribute('href', `/settings/channels/${SUPPORT}/setup?step=forward`);
    first.unmount();
    api.me.mockResolvedValue({ timezone: 'UTC', permissions: [...permissionsOf('agent'), 'ai_settings:update'] });
    renderRoute();
    expect(await screen.findByText(/An admin can move it\./)).toBeInTheDocument();
    expect(screen.queryByRole('link', { name: 'Move your mail' })).toBeNull();
  } finally {
    api.emailChannel.mockReset();
  }
});

test('the reply box speaks of the mailbox the open conversation\'s replies leave from, not of the default one', async () => {
  try {
    // The default mailbox does not forward yet; Sales, which carries this conversation's replies, does.
    openOn(salesRef);
    api.emailChannel.mockResolvedValue(switchSettings(SUPPORT, 'support@desk.example', [SUPPORT], 'support_mailbox') as never);
    api.emailChannelOf.mockResolvedValue(switchSettings(SALES, 'sales@desk.example', [SUPPORT], 'support_mailbox'));
    const first = render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><InboxRoute /></QueryClientProvider>);
    expect(await screen.findByText(/New customer mail to support@desk\.example still arrives/)).toBeInTheDocument();
    await waitFor(() => expect(api.emailChannelOf).toHaveBeenCalledWith(SALES));
    expect(screen.queryByText(answerToMailbox)).toBeNull();
    first.unmount();

    // Sales does not forward yet: its answer goes to its mailbox.
    api.emailChannelOf.mockResolvedValue(switchSettings(SALES, 'sales@desk.example', [SUPPORT, SALES], 'support_mailbox'));
    const second = render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><InboxRoute /></QueryClientProvider>);
    expect(await screen.findByText(answerToMailbox)).toBeInTheDocument();
    second.unmount();

    // Replies that leave through a chat have no mailbox: nothing is said, whatever the default mailbox's state.
    openOn({ id: '44444444-4444-4444-8444-444444444444', type: 'zalo', name: 'Zalo', enabled: true, deleted: false,
      replies_via: { id: '44444444-4444-4444-8444-444444444444', type: 'zalo', name: 'Zalo', enabled: true, instead_of: null } });
    renderRoute();
    expect(await screen.findByText(/New customer mail to support@desk\.example still arrives/)).toBeInTheDocument();
    expect(screen.queryByText(answerToMailbox)).toBeNull();
  } finally {
    api.emailChannel.mockReset();
    api.emailChannelOf.mockReset();
  }
});

test('with a conversation open on another mailbox, the default mailbox is asked for beside it, not after it', async () => {
  try {
    openOn(salesRef);
    api.conversations.mockReturnValue(new Promise(() => {})); // the list never answers in this test
    api.emailChannelOf.mockReturnValue(new Promise(() => {})); // nor does Sales' settings
    api.emailChannel.mockReturnValue(new Promise(() => {}) as never);
    renderRoute();
    await waitFor(() => expect(api.emailChannelOf).toHaveBeenCalledWith(SALES));
    expect(api.emailChannel).toHaveBeenCalled();
  } finally {
    api.emailChannel.mockReset();
    api.emailChannelOf.mockReset();
  }
});

// The list's title names the place it is in, from what the inbox and the sidebar already read: no request of its own.
test('a channel in the address titles the list with its name, from the channel list the inbox already reads', async () => {
  quietApis();
  const zalo = 'dddddddd-dddd-4ddd-8ddd-dddddddddddd';
  api.conversations.mockReset();
  api.conversations.mockResolvedValue({ items: [conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation')], page: 1, page_size: 50 });
  api.channelCounts.mockClear();
  api.channelCounts.mockResolvedValueOnce({ types: [{ type: 'zalo_oa', count: 1 }], items: [{ id: zalo, name: 'Zalo OA', type: 'zalo_oa', status: { state: 'working' } }] } as never);
  testRouter.search = { channel_id: zalo, status: 'all' };
  renderRoute();
  expect(await screen.findByRole('heading', { level: 2, name: 'Zalo OA' })).toBeInTheDocument();
  expect(api.channelCounts).toHaveBeenCalledTimes(1);
});

test('inside one channel the rows leave out the channel name the title already says; every channel names it on each row', async () => {
  quietApis();
  const zalo = 'dddddddd-dddd-4ddd-8ddd-dddddddddddd';
  const ref = { id: zalo, type: 'zalo_oa', name: 'Tea House', enabled: true, deleted: false, replies_via: null };
  const channels = { types: [{ type: 'zalo_oa', count: 2 }], items: [{ id: zalo, name: 'Tea House', type: 'zalo_oa', status: { state: 'working' } },
    { id: 'eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee', name: 'Zalo Shop', type: 'zalo_oa', status: { state: 'working' } }] };
  api.conversations.mockReset();
  api.conversations.mockResolvedValue({ items: [{ ...conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation'), channel_ref: ref }], page: 1, page_size: 50 });
  api.channelCounts.mockResolvedValue(channels as never);
  testRouter.search = { channel_id: zalo, status: 'all' };
  const { unmount } = render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><InboxRoute /></QueryClientProvider>);
  expect(await screen.findByRole('heading', { level: 2, name: 'Tea House' })).toBeInTheDocument();
  expect(screen.getByRole('button', { name: /Alpha conversation/ })).not.toHaveTextContent('Tea House');
  unmount();
  testRouter.search = { status: 'all' };
  renderRoute();
  await waitFor(() => expect(screen.getByRole('button', { name: /Alpha conversation/ })).toHaveTextContent('Tea House'));
  api.channelCounts.mockResolvedValue({ types: [{ type: 'email', count: 1 }] });
});

test('a saved view the sidebar has read titles the list with its name, without asking for the views again', async () => {
  quietApis();
  api.conversations.mockReset();
  api.conversations.mockResolvedValue({ items: [conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation')], page: 1, page_size: 50 });
  views.list.mockClear();
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  client.setQueryData(['saved-views'], { items: [{ id: 'ffffffff-ffff-4fff-8fff-ffffffffffff', name: 'Urgent', area: 'inbox', scope: 'shared', filters: { priority: ['urgent'] },
    owner_agent_id: null, created_at: '2026-11-01T00:00:00Z', updated_at: '2026-11-01T00:00:00Z', deleted_at: null, purges_at: null }] });
  testRouter.search = { priority: 'urgent', status: 'all' };
  render(<QueryClientProvider client={client}><InboxRoute /></QueryClientProvider>);
  expect(await screen.findByRole('heading', { level: 2, name: 'Urgent' })).toBeInTheDocument();
  expect(views.list).not.toHaveBeenCalled();
});

// Inside a channel nothing was filtered: an empty status there is caught up, and says so for that place.
test('an empty status inside a channel says so for that channel, not that filters match nothing', async () => {
  quietApis();
  const zalo = 'dddddddd-dddd-4ddd-8ddd-dddddddddddd';
  const counts = { open: 0, pending: 0, resolved: 2, closed: 0, spam: 0 };
  api.conversations.mockReset();
  api.conversations.mockResolvedValue({ items: [], page: 1, page_size: 50, status_counts: counts });
  api.channelCounts.mockResolvedValue({ types: [{ type: 'zalo_oa', count: 1 }], items: [{ id: zalo, name: 'Zalo OA', type: 'zalo_oa', status: { state: 'working' } }] } as never);
  testRouter.search = { channel_id: zalo };
  renderRoute();
  expect(await screen.findByText('No open conversations in Zalo OA.')).toBeInTheDocument();
  expect(screen.queryByText('No conversations match these filters.')).toBeNull();
  expect(screen.queryByRole('button', { name: 'Clear filters' })).toBeNull();
  act(() => testRouter.navigate({ search: { channel_id: zalo, status: 'pending' } }));
  expect(await screen.findByText('No pending conversations in Zalo OA.')).toBeInTheDocument();
  api.channelCounts.mockReset();
  api.channelCounts.mockImplementation(async () => ({ types: [{ type: 'email', count: 1 }] }));
});

// The first answer already counts every status: a workspace with conversations but none open is caught up, known
// without asking for the list a second time.
test('an empty Open inbox tells caught up from new from the status counts of its own answer, with no second request', async () => {
  quietApis();
  api.conversations.mockReset();
  api.conversations.mockResolvedValue({ items: [], page: 1, page_size: 50, status_counts: { open: 0, pending: 0, resolved: 0, closed: 4, spam: 0 } });
  renderRoute();
  expect(await screen.findByText('No open conversations. Every customer has an answer.')).toBeInTheDocument();
  expect(api.conversations).toHaveBeenCalledTimes(1);
});

test('a channel list whose channel names could not be read still has a title: never a blank heading', async () => {
  quietApis();
  const zalo = 'dddddddd-dddd-4ddd-8ddd-dddddddddddd';
  api.conversations.mockReset();
  api.conversations.mockResolvedValue({ items: [conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation')], page: 1, page_size: 50 });
  api.channelCounts.mockClear();
  api.channelCounts.mockRejectedValueOnce(new Error('channels unavailable'));
  testRouter.search = { channel_id: zalo, status: 'all' };
  renderRoute();
  expect(await screen.findByRole('heading', { level: 2, name: 'A channel' })).toBeInTheDocument();
});

const MAIN_CENTER = 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa';
const HARDWARE_CENTER = 'bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb';
const helpCenter = (id: string, name: string, primary: boolean) => ({
  id, name, handle: primary ? null : 'hardware', primary, enabled: true, title: name, locale: 'en', require_approval: false, show_tags: false, show_author: false, request_form: false, request_suggestions: true,
  content_version: 1, updated_at: null, url: primary ? 'https://desk.example.com/help/acme' : 'https://desk.example.com/help/acme/hardware',
});
const formConversation = (id: string, subject: string, center: string, name: string, primary: boolean) => ({
  ...conversation(id, subject), channel: 'web_form' as const, help_center: { id: center, name, handle: primary ? '' : 'hardware', primary },
});

test('the open conversation says which help center it came through once the workspace has two', async () => {
  quietApis();
  helpCenters.list.mockResolvedValue({ help_centers: [helpCenter(MAIN_CENTER, 'Main answers', true), helpCenter(HARDWARE_CENTER, 'Hardware', false)], limit: 20 });
  const main = formConversation('11111111-1111-4111-8111-111111111111', 'Main question', MAIN_CENTER, 'Main answers', true);
  const hardware = formConversation('33333333-3333-4333-8333-333333333333', 'Hardware question', HARDWARE_CENTER, 'Hardware', false);
  const email = conversation('44444444-4444-4444-8444-444444444444', 'Email question');
  api.conversations.mockReset();
  api.conversations.mockResolvedValue({ items: [main, hardware, email], page: 1, page_size: 50 });
  renderRoute();
  fireEvent.click(await screen.findByRole('button', { name: /main question/i }));
  await screen.findByRole('heading', { name: 'Main question' });
  expect(await screen.findByText('via Main answers')).toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: /hardware question/i }));
  await screen.findByRole('heading', { name: 'Hardware question' });
  expect(screen.getByText('via Hardware')).toBeInTheDocument();
  expect(screen.queryByText('via Main answers')).toBeNull();
  fireEvent.click(screen.getByRole('button', { name: /email question/i }));
  await screen.findByRole('heading', { name: 'Email question' });
  expect(screen.queryByText(/^via (Main answers|Hardware)$/)).toBeNull();
});

test('with one help center the header names none; a role that cannot read help centers still sees one that is not the primary', async () => {
  quietApis();
  helpCenters.list.mockClear();
  helpCenters.list.mockResolvedValue({ help_centers: [helpCenter(MAIN_CENTER, 'Main answers', true)], limit: 20 });
  const main = formConversation('11111111-1111-4111-8111-111111111111', 'Main question', MAIN_CENTER, 'Main answers', true);
  api.conversations.mockReset();
  api.conversations.mockResolvedValue({ items: [main], page: 1, page_size: 50 });
  renderRoute();
  fireEvent.click(await screen.findByRole('button', { name: /main question/i }));
  await screen.findByRole('heading', { name: 'Main question' });
  await waitFor(() => expect(helpCenters.list).toHaveBeenCalled());
  expect(screen.queryByText('via Main answers')).toBeNull();
  cleanup();

  api.me.mockResolvedValue({ timezone: 'UTC', permissions: permissionsOf('agent').filter((permission) => permission !== 'help_center:read') });
  helpCenters.list.mockClear();
  const hardware = formConversation('33333333-3333-4333-8333-333333333333', 'Hardware question', HARDWARE_CENTER, 'Hardware', false);
  api.conversations.mockReset();
  api.conversations.mockResolvedValue({ items: [hardware], page: 1, page_size: 50 });
  renderRoute();
  fireEvent.click(await screen.findByRole('button', { name: /hardware question/i }));
  await screen.findByRole('heading', { name: 'Hardware question' });
  expect(await screen.findByText('via Hardware')).toBeInTheDocument();
  expect(helpCenters.list).not.toHaveBeenCalled();
});

test.each([[false, true], [true, false]])('a reply that would not be emailed is said so, but not in a sandbox (sandbox %s)', async (sandbox, said) => {
  quietApis();
  api.me.mockResolvedValue({ timezone: 'UTC', permissions: permissionsOf('admin'), workspace: { sandbox } });
  api.conversations.mockResolvedValue({ items: [conversation('11111111-1111-4111-8111-111111111111', 'Alpha conversation')], page: 1, page_size: 50 });
  api.emailChannel.mockResolvedValue({ channel: { address: 'support@example.com' }, inbound_url: '', smtp: { configured: false, host: '', port: 587, starttls: true, authenticated: false }, from_policy: 'verified', sending_from: null } as never);
  renderRoute();
  await screen.findByLabelText('Message body');
  await waitFor(() => expect(api.messages).toHaveBeenCalled());
  await new Promise((done) => setTimeout(done, 50));
  expect(screen.queryByText(/Outgoing email is not configured/) !== null).toBe(said);
});

// On the trial the conversation itself says whether a reply could go (trial_reply_refusal): the box says so
// before anything is written, and follows the server without a reload.
describe('a reply the trial would refuse', () => {
  const mailbox = { id: '55555555-5555-4555-8555-555555555555', name: 'Support', enabled: true };
  const row = { ...conversation('11111111-1111-4111-8111-111111111111', 'Typed in a form'), channel: 'web_form' as const,
    channel_ref: { ...mailbox, type: 'web_form', deleted: false, replies_via: { ...mailbox, type: 'email', instead_of: null } } };
  const typed = { code: 'trial_outbound_restricted', reason: 'address_not_confirmed', why: 'This customer typed their email address, so Colliedesk cannot confirm it is theirs.',
    what_to_do: 'To reply to this customer now, verify your sending domain in Settings or choose a plan.', retry_after_seconds: null };
  const capped = { code: 'trial_outbound_limit', reason: null, why: 'The trial emails up to 200 people in 24 hours, counting everyone copied.',
    what_to_do: 'Try again later, or upgrade to remove this limit.', retry_after_seconds: 7200 };
  const open = (refusal: unknown, { plan = 'trial', permissions = permissionsOf('admin') }: { plan?: string; permissions?: string[] } = {}) => {
    api.me.mockReset();
    api.me.mockResolvedValue({ timezone: 'UTC', plan: { plan }, agent: { id: '66666666-6666-4666-8666-666666666666', email: 'sam@example.com', display_name: 'Sam', roles: rolesOf('admin'), timezone_override: null, public_name: null }, permissions });
    api.conversations.mockReset();
    api.conversations.mockResolvedValue({ items: [row], page: 1, page_size: 50 });
    api.conversation.mockReset();
    api.conversation.mockResolvedValue({ ...row, trial_reply_refusal: refusal });
    api.emailChannel.mockReset();
    api.emailChannelOf.mockReset();
    const settings = { channel: { support_address: 'support@desk.example', domain_verified_at: null }, inbound_url: 'https://desk.example.com/x',
      smtp: { configured: true, host: '', port: 587, starttls: true, authenticated: false }, from_policy: 'verified', sending_from: null };
    api.emailChannel.mockResolvedValue(settings as never);
    api.emailChannelOf.mockResolvedValue(settings);
    api.agents.mockResolvedValue({ items: [] });
    api.tags.mockResolvedValue({ items: [] });
    api.messages.mockReset();
    api.messages.mockResolvedValue({ items: [] });
    api.timeEntries.mockResolvedValue({ items: [], deleted_count: 0 });
    drafts.list.mockReset();
    drafts.list.mockResolvedValue({ items: [], next_before: null });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={client}><InboxRoute /></QueryClientProvider>);
    return client;
  };
  const notice = async (words: RegExp) => (await screen.findByText(words)).closest('.composer-notice') as HTMLElement;
  const box = () => screen.getAllByLabelText('Message body').at(-1)!;
  const send = () => screen.getAllByRole('button', { name: 'Send reply' }).at(-1)!;
  const say = (text: string) => fireEvent.change(box(), { target: { value: text } });
  const readAgain = (client: QueryClient, refusal: unknown) => {
    api.conversation.mockResolvedValue({ ...row, trial_reply_refusal: refusal });
    return act(async () => { await client.invalidateQueries({ queryKey: ['conversations', 'one'] }); });
  };

  test('an admin reads why with both ways out; Send reply is off, a private note goes', async () => {
    open(typed);
    const said = await notice(/typed their email address/);
    expect(within(said).getByRole('link', { name: 'Verify your sending domain in Settings' })).toHaveAttribute('href', `/settings/channels/${mailbox.id}?tab=replies`);
    expect(within(said).getByRole('link', { name: 'Choose a plan' })).toHaveAttribute('href', '/settings/billing');
    // The one reason that holds the reply back is said, once.
    expect(document.querySelectorAll('.composer-notice')).toHaveLength(1);
    say('Hello');
    expect(send()).toBeDisabled();
    expect(screen.getAllByRole('button', { name: /^Send and resolve/ }).at(-1)).toBeDisabled();
    api.createMessage.mockReset();
    api.createMessage.mockResolvedValue({ id: 'm1' });
    fireEvent.keyDown(box(), { key: 'Enter', ctrlKey: true });
    expect(api.createMessage).not.toHaveBeenCalled();
    fireEvent.click(screen.getAllByRole('button', { name: /^Private note/ }).at(-1)!);
    fireEvent.click(screen.getAllByRole('button', { name: 'Add private note' }).at(-1)!);
    await waitFor(() => expect(api.createMessage.mock.calls[0]?.slice(0, 3)).toEqual([row.id, 'note', 'Hello']));
  });

  test.each([
    ['a role that may do neither is told whom to ask', permissionsOf('agent'), [], true],
    ['a role that manages channels only verifies the domain', [...permissionsOf('agent'), 'channels:update'], ['Verify your sending domain in Settings'], false],
    ['a role that manages billing only chooses a plan', [...permissionsOf('agent'), 'billing:manage'], ['Choose a plan'], false],
  ])('%s', async (_name, permissions, links, asks) => {
    open(typed, { permissions });
    const said = await notice(/typed their email address/);
    expect(within(said).queryAllByRole('link').map((link) => link.textContent)).toEqual(links);
    expect(said.textContent?.includes('Ask an admin to choose a plan.')).toBe(asks);
  });

  test('the daily limit says when it ends and offers only a plan, since a verified domain does not lift it', async () => {
    open(capped);
    const said = await notice(/up to 200 people in 24 hours/);
    expect(said).toHaveTextContent('Try again in about 2 hours');
    expect(within(said).getAllByRole('link').map((link) => link.textContent)).toEqual(['Choose a plan']);
  });

  test('the text and the Reply tab stay while the state changes under the person', async () => {
    const client = open(null);
    await waitFor(() => expect(api.conversation).toHaveBeenCalled());
    say('Half a reply');
    await waitFor(() => expect(send()).toBeEnabled());
    await readAgain(client, typed);
    await notice(/typed their email address/);
    expect(send()).toBeDisabled();
    expect(screen.getAllByRole('button', { name: /^Reply/, pressed: true }).length).toBeGreaterThan(0);
    expect(box()).toHaveValue('Half a reply');
    await readAgain(client, null);
    await waitFor(() => expect(screen.queryByText(/typed their email address/)).toBeNull());
    expect(send()).toBeEnabled();
    expect(box()).toHaveValue('Half a reply');
  });

  test('a reply refused after all reads the conversation again: the notice takes the place of the error', async () => {
    open(null);
    await waitFor(() => expect(api.conversation).toHaveBeenCalled());
    api.createMessage.mockReset();
    api.createMessage.mockRejectedValue(new OutboundRefusedError('trial_outbound_restricted', 'server text'));
    say('Hello');
    await waitFor(() => expect(send()).toBeEnabled());
    api.conversation.mockResolvedValue({ ...row, trial_reply_refusal: typed });
    fireEvent.click(send());
    await notice(/typed their email address/);
    await waitFor(() => expect(document.querySelectorAll('.composer-notice')).toHaveLength(1));
    expect(box()).toHaveValue('Hello');
  });

  test('a change to the conversation keeps the notice until it is read again', async () => {
    const client = open(typed);
    await notice(/typed their email address/);
    api.conversation.mockReturnValue(new Promise(() => {}));
    api.updateConversation.mockReset();
    api.updateConversation.mockResolvedValue({ ...row, status: 'resolved' });
    fireEvent.click(screen.getAllByRole('button', { name: /^Resolve/ })[0]!);
    await waitFor(() => expect(client.getQueryData<{ status: string }>(['conversations', 'one', row.id])?.status).toBe('resolved'));
    expect(screen.getByText(/typed their email address/)).toBeInTheDocument();
  });

  test('a reply draft left for the person cannot be sent either', async () => {
    open(typed);
    drafts.list.mockResolvedValue({ items: [{ id: 'd1', conversation_id: row.id, source: 'written', status: 'ready', outcome: null, text: 'Drafted words', cc: [], files: [], written_by: { agent_name: 'Sam', token_label: 'Claude' }, created_at: '2026-10-14T00:00:00Z' }], next_before: null });
    await screen.findByText('Drafted words');
    await notice(/typed their email address/);
    expect(within(screen.getByText('Drafted words').closest('section')!).getByRole('button', { name: /^Send/ })).toBeDisabled();
  });

  test('a plan chosen meanwhile ends it at once, whatever the last read of the conversation said', async () => {
    const client = open(typed);
    await notice(/typed their email address/);
    act(() => { client.setQueryData(['me'], (now: object) => ({ ...now, plan: { plan: 'team' } })); });
    await waitFor(() => expect(screen.queryByText(/typed their email address/)).toBeNull());
  });

  test('off the trial a listed conversation is not read again for it', async () => {
    open(typed, { plan: 'team' });
    await waitFor(() => expect(api.messages).toHaveBeenCalled());
    say('Hello');
    await waitFor(() => expect(send()).toBeEnabled());
    expect(api.conversation).not.toHaveBeenCalled();
  });
});
