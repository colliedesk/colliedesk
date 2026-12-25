import { act, fireEvent, render, screen, within } from '@testing-library/react';
import { beforeAll, expect, test, vi } from 'vitest';
import { useState } from 'react';
import type { InboxQuery } from '../../lib/inbox-query';
import { InboxPage } from './inbox-page';
import { markdownPart } from './markdown-body';
import { presenceViewPart } from './presence-part';

const conversation = { latest_reply_number: 0, help_center: null,
  id: '11111111-1111-4111-8111-111111111111',
  contact_id: '22222222-2222-4222-8222-222222222222',
  contact_name: 'Mai Linh',
  subject: 'Example request',
  status: 'open' as const,
  priority: 'normal' as const,
  assignee_id: null,
  tags: [],
  channel: 'email' as const,
  origin: null,
  created_at: '2026-10-14T00:00:00Z',
  updated_at: '2026-10-14T00:00:00Z',
};


// The presence chunk loads when somebody else is on a conversation, a reply is refused or a notice shows;
// start with it there, so no test ends while it is still on its way (vitest refuses a module asked for
// after the test environment is gone).
beforeAll(async () => {
  // Replies' Markdown renders from its own chunk; it is there before these tests start.
  markdownPart.preload();
  await import('./markdown-render');
  presenceViewPart.preload();
  await import('./presence-view');
});

test('shows the dense inbox filters and three-pane conversation workspace', async () => {
  render(<InboxPage />);
  const filters = screen.getByRole('search', { name: /inbox/i });
  // At rest the list header is the place (every channel) with Search and Filter, then the status and the order; the
  // search field opens from Search.
  expect(within(filters).queryByRole('searchbox')).not.toBeInTheDocument();
  expect(within(filters).getByRole('heading', { level: 2, name: 'All channels' })).toBeInTheDocument();
  expect(within(filters).getByRole('button', { name: 'Status: Open' })).toBeInTheDocument();
  expect(within(filters).getByRole('combobox', { name: 'Sort' })).toBeInTheDocument();
  fireEvent.click(within(filters).getByText('Filter'));
  await screen.findByRole('checkbox', { name: 'Urgent' });
  const menu = within(filters).getByRole('group', { name: 'Filter' });
  for (const name of ['Priority', 'Assignee', 'Tags', 'Needs attention', 'Channel']) {
    expect(within(menu).getByRole('group', { name })).toBeInTheDocument();
  }
  for (const name of ['Who replies next', 'Source', 'Created', 'Last activity']) {
    expect(within(menu).queryByRole('group', { name })).not.toBeInTheDocument();
  }
  expect(within(filters).getByRole('combobox', { name: 'Sort' })).toBeInTheDocument();
  expect(screen.getByRole('region', { name: /conversation list/i })).toBeInTheDocument();
  expect(screen.getByRole('region', { name: /timeline/i })).toBeInTheDocument();
});

// The details and the reply box belong to the conversation that is open.
test('an open conversation shows its details and its reply box beside the thread', () => {
  render(<InboxPage selected={conversation} conversations={[conversation]} />);
  expect(screen.getByRole('region', { name: /timeline/i })).toBeInTheDocument();
  expect(screen.getByRole('complementary', { name: /conversation details/i })).toBeInTheDocument();
  expect(screen.getByRole('textbox', { name: /message body/i })).toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: /^private note$/i }));
  expect(screen.getByRole('button', { name: /add private note/i })).toBeInTheDocument();
});

test('adds and removes tags through atomic conversation tag callbacks', () => {
  const onAddTag = vi.fn();
  const onRemoveTag = vi.fn();
  const tag = { id: '33333333-3333-4333-8333-333333333333', name: 'Billing', color: '#64748b' };
  const { rerender } = render(<InboxPage selected={conversation} conversations={[conversation]} tags={[tag]} onAddTag={onAddTag} onRemoveTag={onRemoveTag} />);
  // The Filter menu lists the tag too; the one that changes the conversation is in its details.
  const details = () => screen.getByRole('complementary', { name: /conversation details/i });
  fireEvent.click(within(details()).getByRole('checkbox', { name: /billing/i }));
  expect(onAddTag).toHaveBeenCalledWith(conversation.id, tag.id);
  rerender(<InboxPage selected={{ ...conversation, tags: [tag] }} conversations={[conversation]} tags={[tag]} onAddTag={onAddTag} onRemoveTag={onRemoveTag} />);
  fireEvent.click(within(details()).getByRole('checkbox', { name: /billing/i }));
  expect(onRemoveTag).toHaveBeenLastCalledWith(conversation.id, tag.id);
});

test('creates a tag inline from conversation details', () => {
  const onCreateTag = vi.fn();
  render(<InboxPage selected={conversation} conversations={[conversation]} onCreateTag={onCreateTag} />);
  fireEvent.change(screen.getByRole('textbox', { name: /new tag name/i }), { target: { value: 'Escalated' } });
  fireEvent.click(screen.getByRole('button', { name: /create tag/i }));
  expect(onCreateTag).toHaveBeenCalledWith(conversation.id, 'Escalated');
});

test('moves between conversation pages', () => {
  const onPage = vi.fn();
  render(<InboxPage page={2} hasNextPage onPage={onPage} />);
  fireEvent.click(screen.getByRole('button', { name: /previous page/i }));
  fireEvent.click(screen.getByRole('button', { name: /next page/i }));
  expect(onPage.mock.calls).toEqual([[1], [3]]);
});

test('the count beside Inbox is the conversations of this page, a range when there are more pages', () => {
  const rows = (n: number) => Array.from({ length: n }, (_, i) => ({ ...conversation, id: `11111111-1111-4111-8111-${String(i).padStart(12, '0')}` }));
  const heading = () => screen.getByRole('heading', { level: 1, name: 'Inbox' }).parentElement as HTMLElement;
  const { rerender } = render(<InboxPage conversations={rows(3)} />);
  expect(heading()).toHaveTextContent(/^Inbox3/);
  // A full first page with more after it: never a bare 50 that reads as the total.
  rerender(<InboxPage conversations={rows(50)} hasNextPage pageSize={50} />);
  expect(within(heading()).getByText('Conversations 1 to 50 on this page')).toBeInTheDocument();
  expect(heading()).not.toHaveTextContent(/^Inbox50/);
  rerender(<InboxPage conversations={rows(25)} page={2} pageSize={50} />);
  expect(within(heading()).getByText('Conversations 51 to 75 on this page')).toBeInTheDocument();
});

test('renders message Markdown in the timeline', () => {
  render(<InboxPage selected={conversation} conversations={[conversation]} timeline={[{
    id: '44444444-4444-4444-8444-444444444444',
    conversation_id: conversation.id,
    author_agent_id: null,
    author_name: null,
    agent_token: null, ai_draft_id: null, ai_draft_outcome: null, ai_draft_source: null, drafted_by: null, agent_request_id: null,
    kind: 'outgoing',
    body: 'Use the **secure link**.',
    body_html: null,
    origin: null,
    attachments: [],
    cc: [],
    created_at: '2026-10-14T00:00:00Z',
    delivery: null, reply_number: null,
    email: null,
  }]} />);
  expect(screen.getByText('secure link').tagName).toBe('STRONG');
  expect(screen.getByRole('article')).toHaveTextContent('Reply');
});

test('tells the agent when replies will not be emailed', () => {
  render(<InboxPage selected={conversation} conversations={[conversation]} outboundNotice="Outgoing email is not configured on this server." />);
  expect(screen.getByRole('status')).toHaveTextContent('Outgoing email is not configured on this server.');
  expect(screen.queryByRole('button', { name: 'Open Settings' })).not.toBeInTheDocument();
});

test('the notice keeps its words in a line of their own beside Open Settings, so a phone can wrap them beside the link', () => {
  render(<InboxPage selected={conversation} conversations={[conversation]} outboundNotice="Outgoing email is not configured on this server." canManageChannels />);
  const words = screen.getByText('Outgoing email is not configured on this server.');
  expect(words).toHaveClass('composer-notice-text');
  // The whole sentence is also its title (and what a screen reader reads).
  expect(words).toHaveAttribute('title', 'Outgoing email is not configured on this server.');
  expect(within(screen.getByRole('status')).getByRole('link', { name: 'Open Settings' })).toBeInTheDocument();
});

test('an admin can go straight to Settings from the notice that replies are not emailed', () => {
  render(<InboxPage selected={conversation} conversations={[conversation]} outboundNotice="Gmail stopped sending." canManageChannels />);
  expect(within(screen.getByRole('status')).getByRole('link', { name: 'Open Settings' })).toHaveAttribute('href', '/settings/channels/type/email?tab=replies');
});

test('shows the author name and attachment download links on a timeline message', () => {
  render(<InboxPage selected={conversation} conversations={[conversation]} timeline={[{
    id: '55555555-5555-4555-8555-555555555555',
    conversation_id: conversation.id,
    author_agent_id: null,
    author_name: 'Grace Hopper',
    agent_token: null, ai_draft_id: null, ai_draft_outcome: null, ai_draft_source: null, drafted_by: null, agent_request_id: null,
    kind: 'incoming',
    body: 'Logs attached.',
    body_html: null,
    origin: null,
    attachments: [{
      id: '66666666-6666-4666-8666-666666666666',
      message_id: '55555555-5555-4555-8555-555555555555',
      filename: 'server.log',
      content_type: 'text/plain',
      size: 2048,
      sha256: 'b94d27b9934d3e08a52e52d7da7dabfac484efe37a5380ee9088f7ace2efcde9', inline: false,
      created_at: '2026-10-14T00:00:00Z',
    }],
    cc: [],
    created_at: '2026-10-14T00:00:00Z',
    delivery: null, reply_number: null,
    email: null,
  }]} />);
  expect(screen.getByText('Grace Hopper')).toBeInTheDocument();
  const link = screen.getByRole('link', { name: /server\.log/ });
  expect(link).toHaveAttribute('href', '/api/v1/attachments/66666666-6666-4666-8666-666666666666');
  expect(link).toHaveAttribute('download');
  expect(screen.getByText('2.0 KiB')).toBeInTheDocument();
});

const imported = {
  id: '77777777-7777-4777-8777-777777777777',
  conversation_id: conversation.id,
  author_agent_id: null,
  author_name: 'Bob Former',
  agent_token: null, ai_draft_id: null, ai_draft_outcome: null, ai_draft_source: null, drafted_by: null, agent_request_id: null,
  kind: 'note' as const,
  body: 'Forwarding the logs',
  body_html: '<p onclick="steal()">Forwarding the <b>logs</b><img src="https://tracker.example/p.gif"></p>',
  origin: { system: 'freshdesk', external_id: '7004', kind: 'forward' as const, from: null, to: ['vendor@partner.example'], cc: ['boss@acme.example'], bcc: [] },
  attachments: [],
  cc: [],
  created_at: '2026-10-14T00:00:00Z',
  delivery: null, reply_number: null,
  email: null,
};

test('labels imported messages with their source kind and recipients', () => {
  render(<InboxPage selected={conversation} conversations={[conversation]} timeline={[imported]} />);
  expect(screen.getByText('Forwarded from Freshdesk')).toBeInTheDocument();
  expect(screen.getByText('To: vendor@partner.example')).toBeInTheDocument();
  expect(screen.getByText('Cc: boss@acme.example')).toBeInTheDocument();
});

test('shows imported HTML by default, only inside a sandboxed frame that runs nothing and loads nothing directly', () => {
  const { container } = render(<InboxPage selected={conversation} conversations={[conversation]} timeline={[imported]} />);
  const frame = screen.getByTitle('Original message');
  expect(frame.tagName).toBe('IFRAME');
  expect(frame.getAttribute('sandbox')).not.toContain('allow-scripts');
  const document = frame.getAttribute('srcdoc') ?? '';
  expect(document).toContain("default-src 'none'");
  expect(document).toContain("script-src 'none'");
  expect(document).toContain('<b>logs</b>');
  expect(document).not.toContain('tracker.example');
  expect(container.querySelector('[onclick]')).toBeNull();
  fireEvent.click(screen.getByRole('button', { name: /show plain text/i }));
  expect(container.querySelector('iframe')).toBeNull();
  expect(screen.getByText('Forwarding the logs')).toBeInTheDocument();
});

test('shows where an imported conversation came from', () => {
  const origin = { system: 'freshdesk', external_id: '41', type: 'Problem', source: 'email', due_at: '2025-01-18T23:30:00Z', first_response_due_at: null, cc: [], forwarded_to: [] };
  render(<InboxPage selected={{ ...conversation, origin }} conversations={[conversation]} />);
  const details = screen.getByRole('complementary', { name: /conversation details/i });
  expect(within(details).getByText('Freshdesk ticket 41')).toBeInTheDocument();
  expect(within(details).getByText('Type: Problem')).toBeInTheDocument();
});

// The centre pane's next step is in inbox-page-start.test.tsx (#267), which gives the pane the session it reads.
test('an empty new workspace explains itself: the list says it has no conversations yet', () => {
  render(<InboxPage conversations={[]} canManage />);
  expect(within(screen.getByRole('region', { name: 'Conversation list' })).getByText('No conversations yet')).toBeInTheDocument();
});

test('an empty filtered list says no conversation matches', () => {
  render(<InboxPage conversations={[]} filtered />);
  expect(screen.queryByRole('region', { name: /get started/i })).not.toBeInTheDocument();
  expect(screen.getByText('No conversations match these filters.')).toBeInTheDocument();
});

test('an empty filtered list offers a way out that clears every filter back to the Open view', () => {
  const onQuery = vi.fn();
  // The inbox follows the filters in the address; this stands in for it.
  function Routed() {
    const [query, setQuery] = useState<InboxQuery>({ priority: 'urgent' });
    return <InboxPage conversations={[]} filtered query={query} searchSignal={1} onQuery={(next) => { setQuery(next); onQuery(next); }} />;
  }
  render(<Routed />);
  fireEvent.change(screen.getByRole('searchbox', { name: /search conversations/i }), { target: { value: 'refund' } });
  fireEvent.click(screen.getByRole('button', { name: 'Status: Open' }));
  fireEvent.click(screen.getByRole('menuitemradio', { name: 'Pending' }));
  fireEvent.click(screen.getByRole('button', { name: 'Clear filters' }));
  expect(onQuery).toHaveBeenLastCalledWith({});
  expect(screen.getByRole('searchbox', { name: /search conversations/i })).toHaveValue('');
  expect(screen.getByRole('button', { name: 'Status: Open' })).toBeInTheDocument();
  expect(screen.getByRole('searchbox', { name: /search conversations/i })).toHaveFocus();
});

const zaloChannel = 'dddddddd-dddd-4ddd-8ddd-dddddddddddd';

test('Clear filters on an empty channel list keeps the channel: it is the place, not a filter', () => {
  const onQuery = vi.fn();
  render(<InboxPage conversations={[]} filtered query={{ channel_id: zaloChannel, priority: 'urgent', status: 'pending' }} onQuery={onQuery} />);
  fireEvent.click(screen.getByRole('button', { name: 'Clear filters' }));
  expect(onQuery).toHaveBeenLastCalledWith({ channel_id: zaloChannel });
});

// Nothing was filtered there, so the list says what is empty in its place, never that filters match nothing.
test('an empty list narrowed only by its place and its status says so for that place and status, and offers no Clear filters', () => {
  const said: Array<[Record<string, string>, string]> = [
    [{ channel_id: zaloChannel }, 'No open conversations in Zalo OA.'],
    [{ channel_id: zaloChannel, status: 'pending' }, 'No pending conversations in Zalo OA.'],
    [{ status: 'pending' }, 'No pending conversations.'],
    [{ status: 'all', sort: 'priority' }, 'No conversations.'],
  ];
  for (const [query, text] of said) {
    const { unmount } = render(<InboxPage conversations={[]} filtered query={query} onQuery={vi.fn()} channels={[{ id: zaloChannel, name: 'Zalo OA' }]} />);
    expect(screen.getByText(text)).toBeInTheDocument();
    expect(screen.queryByText('No conversations match these filters.')).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Clear filters' })).not.toBeInTheDocument();
    unmount();
  }
});

// A saved view or a channel is only part of the Open queue: open conversations may wait outside it, so an empty one
// says it is empty there and never that every customer has an answer.
test('an empty Open list in a saved view or a channel never says every customer has an answer', () => {
  const mineOpen = { id: 'abababab-abab-4bab-8bab-abababababab', name: 'Mine, open', filters: { status: ['open' as const], assignee: ['me'] } };
  const said: Array<[Record<string, string>, string]> = [
    [{ assignee: 'me' }, 'No open conversations in Mine, open.'],
    [{ channel_id: zaloChannel }, 'No open conversations in Zalo OA.'],
  ];
  for (const [query, text] of said) {
    const { unmount } = render(<InboxPage conversations={[]} filtered query={query} onQuery={vi.fn()} channels={[{ id: zaloChannel, name: 'Zalo OA' }]} savedViews={[mineOpen]} />);
    expect(screen.getByText(text)).toBeInTheDocument();
    expect(screen.queryByText(/Every customer has an answer/)).not.toBeInTheDocument();
    unmount();
  }
});

test('a list that failed to load says so and offers a retry, never "Get started"', () => {
  const onRetry = vi.fn();
  render(<InboxPage conversations={[]} failed onRetry={onRetry} />);
  expect(screen.queryByRole('region', { name: /get started/i })).not.toBeInTheDocument();
  expect(screen.queryByText('No conversations match these filters.')).not.toBeInTheDocument();
  expect(screen.getByRole('alert')).toHaveTextContent('Conversations could not be loaded.');
  fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
  expect(onRetry).toHaveBeenCalled();
});

// Paper I5-a: with nothing open the thread pane says so in one line; a reply box and details would belong to no one.
function expectNothingOpen() {
  expect(screen.queryByRole('textbox', { name: /message body/i })).not.toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Send reply' })).not.toBeInTheDocument();
  expect(screen.queryByRole('complementary', { name: /conversation details/i })).not.toBeInTheDocument();
}

test('an empty inbox shows no reply box and no details, only that there is nothing to open', () => {
  render(<InboxPage conversations={[]} outboundNotice="Replies are not emailed yet." sendsFrom="Sends from support@acme.com" />);
  expectNothingOpen();
  expect(within(screen.getByRole('region', { name: /timeline/i })).getByText('Nothing to open here.')).toBeInTheDocument();
  expect(screen.queryByText('Select a conversation to read its timeline.')).not.toBeInTheDocument();
  // The notices about replies belong to the reply box, which is not there.
  expect(screen.queryByText('Replies are not emailed yet.')).not.toBeInTheDocument();
  expect(screen.queryByText('Sends from support@acme.com')).not.toBeInTheDocument();
});

test('while the list loads, after it failed, or while a linked conversation loads, nothing is open', () => {
  const { rerender } = render(<InboxPage conversations={[]} loading />);
  expectNothingOpen();
  expect(screen.queryByText('Nothing to open here.')).not.toBeInTheDocument();
  rerender(<InboxPage conversations={[]} failed />);
  expectNothingOpen();
  expect(screen.queryByText('Nothing to open here.')).not.toBeInTheDocument();
  rerender(<InboxPage conversations={[conversation]} threadOpen onBack={() => {}} timelineLoading />);
  expectNothingOpen();
  rerender(<InboxPage conversations={[conversation]} conversationFailed onRetryConversation={() => {}} />);
  expectNothingOpen();
  expect(screen.getByRole('alert')).toHaveTextContent('This conversation could not be loaded.');
});

// A link to a conversation that is not there (wrong, deleted, another workspace's) answers 404: the pane
// says so and leads back to the inbox; asking again would get the same answer, so there is no Retry.
test('a link to a conversation that is not there says it was not found and leads back to the inbox, without Retry', () => {
  render(<InboxPage conversations={[conversation]} threadOpen onBack={() => {}} conversationFailed="not_found" onRetryConversation={() => {}} />);
  expectNothingOpen();
  const timeline = within(screen.getByRole('region', { name: /timeline/i }));
  expect(timeline.getByRole('heading', { name: 'Conversation not found' })).toBeInTheDocument();
  expect(timeline.getByText('The link may be wrong, or the conversation was deleted or is in another workspace.')).toBeInTheDocument();
  expect(timeline.getByRole('link', { name: 'Back to Inbox' })).toHaveAttribute('href', '/');
  expect(timeline.queryByRole('button', { name: 'Retry' })).not.toBeInTheDocument();
  expect(screen.queryByText('This conversation could not be loaded.')).not.toBeInTheDocument();
  expect(screen.queryByText('Select a conversation to read its timeline.')).not.toBeInTheDocument();
});

test('Mentions with no conversation open shows no reply box and no details', () => {
  render(<InboxPage otherList={{ label: 'Mentions', content: <p>No mentions</p> }} />);
  expectNothingOpen();
  expect(screen.getByRole('region', { name: 'Mentions' })).toBeInTheDocument();
  // A mention opens its conversation beside the list.
  expect(within(screen.getByRole('region', { name: /timeline/i })).getByText('Select a conversation to read its timeline.')).toBeInTheDocument();
});

test('the list of a results number that was refreshed says so and leads back to Results', async () => {
  const onQuery = vi.fn();
  render(<InboxPage conversations={[]} failed="results_refreshed" query={{ status: 'all', result: '11111111-1111-4111-8111-111111111111:30d.first_response' }} onQuery={onQuery} filtered />);
  expect(screen.getByRole('alert')).toHaveTextContent('These numbers were refreshed. Open Reports again.');
  // Why they were refreshed is the tip of the alert, not a paragraph under it.
  expect(await screen.findByRole('button', { name: 'About refreshed numbers' })).toHaveAccessibleDescription(/Reports works its numbers out again every hour or so/);
  expect(screen.getByRole('link', { name: 'Open Reports' })).toHaveAttribute('href', '/results');
  expect(screen.queryByText('Conversations could not be loaded.')).not.toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Clear filter' }));
  expect(onQuery).toHaveBeenCalled();
});

test('details drawer takes focus when opened and returns it on Escape', () => {
  render(<InboxPage selected={conversation} conversations={[conversation]} />);
  const toggle = screen.getByRole('button', { name: /show details/i });
  expect(toggle).toHaveAttribute('aria-expanded', 'false');
  fireEvent.click(toggle);
  expect(toggle).toHaveAttribute('aria-expanded', 'true');
  expect(screen.getByRole('button', { name: /hide details/i })).toHaveFocus();
  fireEvent.keyDown(screen.getByRole('complementary', { name: /conversation details/i }), { key: 'Escape' });
  expect(screen.queryByRole('button', { name: /hide details/i })).not.toBeInTheDocument();
  expect(toggle).toHaveFocus();
});

test('Latest activity groups the list under Today and Earlier headings, only for groups that have rows; Due first does not', () => {
  vi.useFakeTimers({ toFake: ['Date'] });
  vi.setSystemTime(new Date('2026-10-14T15:00:00Z'));
  try {
    const older = { ...conversation, id: '44444444-4444-4444-8444-444444444444', subject: 'Older request', updated_at: '2026-10-10T09:00:00Z' };
    const latest = { sort: 'updated_desc' };
    const { rerender } = render(<InboxPage conversations={[conversation, older]} query={latest} />);
    const list = screen.getByRole('region', { name: /conversation list/i });
    // The day groups sit under the list's title (level 2).
    const headings = within(list).getAllByRole('heading', { level: 3 }).map((heading) => heading.textContent);
    expect(headings).toEqual(['Today', 'Earlier']);
    rerender(<InboxPage conversations={[conversation]} query={latest} />);
    expect(screen.queryByRole('heading', { name: 'Earlier' })).not.toBeInTheDocument();
    rerender(<InboxPage conversations={[conversation, older]} />);
    expect(within(list).queryByRole('heading', { name: 'Today' })).not.toBeInTheDocument();
  } finally {
    vi.useRealTimers();
  }
});

const other = { ...conversation, id: '55555555-5555-4555-8555-555555555555', subject: 'Another request' };
const openDrawer = () => fireEvent.click(screen.getByRole('button', { name: /show details/i }));

test('the details drawer closes when another conversation is selected', () => {
  const { rerender } = render(<InboxPage selected={conversation} conversations={[conversation, other]} />);
  openDrawer();
  expect(screen.getByRole('button', { name: /hide details/i })).toBeInTheDocument();
  rerender(<InboxPage selected={other} conversations={[conversation, other]} />);
  expect(screen.queryByRole('button', { name: /hide details/i })).not.toBeInTheDocument();
});

test('deselecting a conversation closes the drawer and keeps focus inside the list pane', () => {
  const { rerender } = render(<InboxPage selected={conversation} conversations={[conversation]} />);
  openDrawer();
  rerender(<InboxPage conversations={[conversation]} />);
  expect(screen.queryByRole('button', { name: /hide details/i })).not.toBeInTheDocument();
  expect(screen.getByRole('region', { name: /conversation list/i })).toHaveFocus();
});

test('Escape inside a select does not close the drawer, Escape elsewhere does', () => {
  render(<InboxPage selected={conversation} conversations={[conversation]} />);
  openDrawer();
  const panel = screen.getByRole('complementary', { name: /conversation details/i });
  fireEvent.keyDown(within(panel).getByLabelText(/^priority$/i), { key: 'Escape' });
  expect(screen.getByRole('button', { name: /hide details/i })).toBeInTheDocument();
  fireEvent.keyDown(within(panel).getByLabelText(/new tag name/i), { key: 'Escape' });
  expect(screen.queryByRole('button', { name: /hide details/i })).not.toBeInTheDocument();
});

test('widening the window past the drawer breakpoint closes the drawer instead of stranding focus', () => {
  let listener: ((event: { matches: boolean }) => void) | undefined;
  vi.stubGlobal('matchMedia', () => ({
    matches: false, addEventListener: (_: string, fn: typeof listener) => { listener = fn; }, removeEventListener: () => { listener = undefined; },
  }));
  try {
    render(<InboxPage selected={conversation} conversations={[conversation]} />);
    openDrawer();
    act(() => listener?.({ matches: true }));
    expect(screen.queryByRole('button', { name: /hide details/i })).not.toBeInTheDocument();
  } finally {
    vi.unstubAllGlobals();
  }
});

test('a refusal shown for one conversation does not follow the agent to the next', async () => {
  const other = { ...conversation, id: '99999999-9999-4999-8999-999999999999', subject: 'Other request' };
  const onMessage = vi.fn().mockRejectedValue(new Error('refused'));
  const { rerender } = render(<InboxPage selected={conversation} conversations={[conversation, other]} onMessage={onMessage} />);
  const body = screen.getByLabelText('Message body');
  fireEvent.change(body, { target: { value: 'For the first customer' } });
  fireEvent.keyDown(body, { key: 'Enter', ctrlKey: true });
  expect(await screen.findByRole('alert')).toHaveTextContent(/could not be sent/i);
  rerender(<InboxPage selected={other} conversations={[conversation, other]} onMessage={onMessage} />);
  expect(screen.queryByRole('alert')).not.toBeInTheDocument();
  expect(screen.getByLabelText('Message body')).toHaveValue('');
});

test('a delivery notice from a retry is shown above the composer', () => {
  render(<InboxPage selected={conversation} conversations={[conversation]} deliveryNotice="Try again later." />);
  expect(screen.getByRole('alert')).toHaveTextContent('Try again later.');
});

test('the reply box starts with the people the customer copied and sends them with the reply', () => {
  const onMessage = vi.fn();
  const timeline = [{
    id: '33333333-3333-4333-8333-333333333333', conversation_id: conversation.id, author_agent_id: null, author_name: null, agent_token: null, ai_draft_id: null, ai_draft_outcome: null, ai_draft_source: null, drafted_by: null, agent_request_id: null, kind: 'incoming' as const,
    body: 'Adding my manager.', body_html: null, origin: null, attachments: [], cc: [], created_at: '2026-10-14T00:00:00Z', delivery: null, reply_number: null,
    email: { from: 'mai@customer.example', authentication: 'pass' as const, attachments: [], original_attachment_id: null, cc: ['manager@customer.example'] },
  }];
  render(<InboxPage selected={conversation} conversations={[conversation]} timeline={timeline} onMessage={onMessage} />);
  expect(screen.getByRole('list', { name: 'Cc' })).toHaveTextContent('manager@customer.example');
  fireEvent.change(screen.getByLabelText('Message body'), { target: { value: 'Thanks both.' } });
  fireEvent.click(screen.getByRole('button', { name: 'Send reply' }));
  // No reply on screen yet: it was started having seen reply 0.
  expect(onMessage).toHaveBeenCalledWith('outgoing', 'Thanks both.', [], ['manager@customer.example'], 0);
});

test('on the hosted cloud the reply box offers no Cc from mail the workspace posted itself', () => {
  const posted = [{
    id: '33333333-3333-4333-8333-333333333333', conversation_id: conversation.id, author_agent_id: null, author_name: null, agent_token: null, ai_draft_id: null, ai_draft_outcome: null, ai_draft_source: null, drafted_by: null, agent_request_id: null, kind: 'incoming' as const,
    body: 'Adding my manager.', body_html: null, origin: null, attachments: [], cc: [], created_at: '2026-10-14T00:00:00Z', delivery: null, reply_number: null,
    email: { from: 'mai@customer.example', authentication: 'pass' as const, via: 'workspace' as const, attachments: [], original_attachment_id: null, cc: ['manager@customer.example'] },
  }];
  render(<InboxPage hosted selected={conversation} conversations={[conversation]} timeline={posted} />);
  expect(screen.queryByRole('list', { name: 'Cc' })).not.toBeInTheDocument();
});

test('an unsent reply belongs to the agent who wrote it: another agent signed in on the same browser starts empty', () => {
  window.localStorage.clear();
  const workspace = '33333333-3333-4333-8333-333333333333';
  const first = render(<InboxPage workspaceId={workspace} currentAgentId="agent-a" selected={conversation} conversations={[conversation]} />);
  fireEvent.change(screen.getByLabelText('Message body'), { target: { value: 'Private to agent A' } });
  first.unmount();
  const other = render(<InboxPage workspaceId={workspace} currentAgentId="agent-b" selected={conversation} conversations={[conversation]} />);
  expect(screen.getByLabelText('Message body')).toHaveValue('');
  other.unmount();
  render(<InboxPage workspaceId={workspace} currentAgentId="agent-a" selected={conversation} conversations={[conversation]} />);
  expect(screen.getByLabelText('Message body')).toHaveValue('Private to agent A');
});

test('an unsent reply comes back after a reload in which the conversation loads before the workspace, and stays stored', () => {
  window.localStorage.clear();
  const workspace = '44444444-4444-4444-8444-444444444444';
  const first = render(<InboxPage workspaceId={workspace} currentAgentId="agent-a" selected={conversation} conversations={[conversation]} />);
  fireEvent.change(screen.getByLabelText('Message body'), { target: { value: 'Typed before the reload' } });
  first.unmount();
  const kept = () => Object.entries(window.localStorage).map(([key, value]) => [key, (JSON.parse(value) as { body: string }).body]);
  const stored = kept();
  expect(stored).toHaveLength(1);
  const reloaded = render(<InboxPage selected={conversation} conversations={[conversation]} />);
  expect(kept()).toEqual(stored);
  reloaded.rerender(<InboxPage workspaceId={workspace} currentAgentId="agent-a" selected={conversation} conversations={[conversation]} />);
  expect(screen.getByLabelText('Message body')).toHaveValue('Typed before the reload');
  expect(kept()).toEqual(stored);
});

// The default email channel's settings as the inbox reads them (GET /api/v1/channels/email). mail_switch lists the
// workspace's mailboxes whose customer mail does not arrive here yet; the server leaves out a hosted address.
const MAILBOX = '55555555-5555-4555-8555-555555555555';
const BILLING = '66666666-6666-4666-8666-666666666666';
type Mailbox = { channel_id: string; name: string; support_address: string; old_help_desk?: boolean };
const supportBox: Mailbox = { channel_id: MAILBOX, name: 'Acme Support', support_address: 'support@acme.com' };
const billingBox: Mailbox = { channel_id: BILLING, name: 'Billing', support_address: 'billing@acme.com' };
const mailbox = (change: { mail_through_mailbox?: boolean; answers_before_forwarding?: 'colliedesk' | 'support_mailbox'; connected?: boolean; support_address?: string;
  hosted_address?: string; imported?: boolean; mailboxes?: Mailbox[] } = {}) => ({
  channel: change.connected === false ? null : {
    channel_id: MAILBOX, support_address: change.support_address ?? 'support@acme.com', sender_name: 'Acme Support', secret_set: true, secret_rotated_at: null, domain: 'acme.com',
    domain_verified_at: null, dns_record_name: '_colliedesk.acme.com', dns_record_value: 'colliedesk-verification=abc', dns_records: [], dns_records_expired_at: null,
    created_at: '2026-10-14T08:00:00Z', updated_at: '2026-10-14T09:00:00Z',
  },
  inbound_url: 'https://desk.example.com/api/v1/channels/email/inbound', from_policy: 'verified' as const, sending_from: null, hosted_address: change.hosted_address ?? 'support@acme.colliedesk.test', kb_address: null, kb_address_drops: null,
  domain_verification: 'txt' as const, sending_pause: null, smtp: { configured: true, host: 'smtp.example.net', port: 587, starttls: true, authenticated: true },
  gmail: { available: true, missing_settings: [], off_reason: null, redirect_uri: 'https://desk.example.com/gmail', connection: null, reads_inbox: false, inbox: null },
  microsoft: { available: true, missing_settings: [], off_reason: null, redirect_uri: 'https://desk.example.com/ms', admin_consent_redirect_uri: 'https://desk.example.com/ms-admin',
    admin_consent_url: null, large_attachment_bytes: 3145728, server_credentials_refused: false, connection: null },
  mail_through_mailbox: change.mail_through_mailbox ?? false, answers_before_forwarding: change.answers_before_forwarding ?? 'colliedesk',
  // A mailbox says itself whether its mail was the old help desk's; by default, as the workspace's import does.
  mail_switch: { imported: change.imported ?? true, mailboxes: (change.mailboxes ?? (change.mail_through_mailbox ? [] : [supportBox]))
    .map((box) => ({ ...box, old_help_desk: box.old_help_desk ?? change.imported ?? true })) },
});
const answerToMailbox = 'The customer\'s answer goes to your mailbox until it forwards here.';
const mailSwitchLine = () => screen.getByText((_, element) => element?.classList.contains('mail-switch') ?? false);
const noMailSwitchLine = () => expect(document.querySelector('.mail-switch')).toBeNull();

test('after an import, until customer mail arrives through the support mailbox, the inbox says new mail to it still reaches the old help desk, and Move your mail opens step 2 of the email setup', () => {
  render(<InboxPage canManageChannels defaultMailbox={mailbox()} />);
  const line = mailSwitchLine();
  expect(line).toHaveTextContent('New customer mail to support@acme.com still arrives in your old help desk until you move it. Replies you send here come back here. Move your mail');
  expect(within(line).getByRole('link', { name: 'Move your mail' })).toHaveAttribute('href', `/settings/channels/${MAILBOX}/setup?step=forward`);
});

test('without a finished import the line does not speak of an old help desk: customer mail does not arrive here yet, forward the mailbox to start', () => {
  render(<InboxPage canManageChannels defaultMailbox={mailbox({ imported: false })} />);
  const line = mailSwitchLine();
  expect(line).toHaveTextContent('Customer mail to support@acme.com does not arrive here yet. Forward your mailbox to start');
  expect(line).not.toHaveTextContent('old help desk');
  expect(within(line).getByRole('link', { name: 'Forward your mailbox to start' })).toHaveAttribute('href', `/settings/channels/${MAILBOX}/setup?step=forward`);
});

test('a mailbox added after the import is not told its mail still arrives in the old help desk', () => {
  const added = { ...billingBox, old_help_desk: false };
  const { rerender } = render(<InboxPage canManageChannels defaultMailbox={mailbox({ mailboxes: [added] })} />);
  expect(mailSwitchLine()).toHaveTextContent('Customer mail to billing@acme.com does not arrive here yet. Forward your mailbox to start');
  expect(mailSwitchLine()).not.toHaveTextContent('old help desk');
  rerender(<InboxPage canManageChannels defaultMailbox={mailbox({ mailboxes: [supportBox, added] })} />);
  expect(mailSwitchLine()).toHaveTextContent('New customer mail to support@acme.com still arrives in your old help desk until you move it. Replies you send here come back here. '
    + 'Customer mail to billing@acme.com does not arrive here yet. Move your mail');
  expect(within(mailSwitchLine()).getByRole('link', { name: 'Move your mail' })).toHaveAttribute('href', `/settings/channels/${MAILBOX}/setup?step=forward`);
});

test('the line names every mailbox whose customer mail does not arrive yet, and its action opens the first one', () => {
  const { rerender } = render(<InboxPage canManageChannels defaultMailbox={mailbox({ mailboxes: [billingBox] })} />);
  expect(mailSwitchLine()).toHaveTextContent('New customer mail to billing@acme.com still arrives in your old help desk until you move it.');
  expect(within(mailSwitchLine()).getByRole('link', { name: 'Move your mail' })).toHaveAttribute('href', `/settings/channels/${BILLING}/setup?step=forward`);
  rerender(<InboxPage canManageChannels defaultMailbox={mailbox({ mailboxes: [supportBox, billingBox], imported: false })} />);
  expect(mailSwitchLine()).toHaveTextContent('Customer mail to support@acme.com and billing@acme.com does not arrive here yet.');
  rerender(<InboxPage canManageChannels defaultMailbox={mailbox({ mailboxes: [supportBox, billingBox, { channel_id: '77777777-7777-4777-8777-777777777777', name: 'Sales', support_address: 'sales@acme.com' }] })} />);
  expect(mailSwitchLine()).toHaveTextContent('New customer mail to support@acme.com, billing@acme.com and sales@acme.com still arrives in your old help desk until you move it.');
});

test('the line about the old help desk is gone once every mailbox forwards here, without an email channel, and for a hosted address after the workspace address name changed', () => {
  const { rerender } = render(<InboxPage canManageChannels defaultMailbox={mailbox({ mail_through_mailbox: true })} />);
  noMailSwitchLine();
  rerender(<InboxPage canManageChannels defaultMailbox={mailbox({ connected: false, mailboxes: [] })} />);
  noMailSwitchLine();
  // The channel is still on the forwarding address of the old name, which no longer matches the hosted address shown:
  // the server knows it is a hosted address and lists nothing to move.
  rerender(<InboxPage canManageChannels defaultMailbox={mailbox({ support_address: 'support@acme-old.colliedesk.test', hosted_address: 'support@acme-new.colliedesk.test', mailboxes: [] })} />);
  noMailSwitchLine();
});

test('a teammate who cannot change channels reads that an admin can move the mail, without the action', () => {
  const { rerender } = render(<InboxPage canManage defaultMailbox={mailbox()} />);
  expect(mailSwitchLine()).toHaveTextContent('New customer mail to support@acme.com still arrives in your old help desk until you move it. Replies you send here come back here. An admin can move it.');
  expect(screen.queryByRole('link', { name: 'Move your mail' })).not.toBeInTheDocument();
  rerender(<InboxPage canManage defaultMailbox={mailbox({ imported: false })} />);
  expect(mailSwitchLine()).toHaveTextContent('Customer mail to support@acme.com does not arrive here yet. An admin can move it.');
  expect(within(mailSwitchLine()).queryByRole('link')).not.toBeInTheDocument();
});

test('on a server that cannot receive replies on its sending domain, the inbox line drops its second sentence and the reply box says where the answer goes', () => {
  const before = mailbox({ answers_before_forwarding: 'support_mailbox' });
  const { rerender } = render(<InboxPage canManageChannels defaultMailbox={before} selected={conversation} conversations={[conversation]} replyMailbox={before} />);
  const line = mailSwitchLine();
  expect(line).toHaveTextContent('New customer mail to support@acme.com still arrives in your old help desk until you move it. Move your mail');
  expect(line).not.toHaveTextContent('Replies you send here come back here.');
  expect(screen.getByText(answerToMailbox)).toBeInTheDocument();
  // Where the server receives the answer, or once the mailbox forwards here, the reply box says nothing of it.
  rerender(<InboxPage canManageChannels defaultMailbox={mailbox()} selected={conversation} conversations={[conversation]} replyMailbox={mailbox()} />);
  expect(screen.queryByText(answerToMailbox)).not.toBeInTheDocument();
  const forwarded = mailbox({ answers_before_forwarding: 'support_mailbox', mail_through_mailbox: true });
  rerender(<InboxPage canManageChannels defaultMailbox={forwarded} selected={conversation} conversations={[conversation]} replyMailbox={forwarded} />);
  expect(screen.queryByText(answerToMailbox)).not.toBeInTheDocument();
  // Only another mailbox still waits: this conversation's answer comes back through its forwarding mailbox.
  const other = mailbox({ answers_before_forwarding: 'support_mailbox', mailboxes: [billingBox] });
  rerender(<InboxPage canManageChannels defaultMailbox={other} selected={conversation} conversations={[conversation]} replyMailbox={other} />);
  expect(screen.queryByText(answerToMailbox)).not.toBeInTheDocument();
});

test('Open Settings beside the outbound notice follows the permission to change channels, not the AI settings one', () => {
  const { rerender } = render(<InboxPage canManage selected={conversation} conversations={[conversation]} outboundNotice="Replies are not sent yet." />);
  expect(screen.queryByRole('link', { name: 'Open Settings' })).not.toBeInTheDocument();
  rerender(<InboxPage canManageChannels selected={conversation} conversations={[conversation]} outboundNotice="Replies are not sent yet." />);
  expect(screen.getByRole('link', { name: 'Open Settings' })).toBeInTheDocument();
});

test('the list header leaves the page title and New conversation to the app frame, and keeps the heading for screen readers', () => {
  render(<InboxPage conversations={[conversation]} />);
  const heading = screen.getByRole('heading', { level: 1, name: 'Inbox' });
  // The top bar shows the title and the sidebar starts a conversation, so the list starts with its tabs.
  expect(heading.closest('.sr-only')).not.toBeNull();
  expect(screen.queryByRole('button', { name: 'New conversation' })).not.toBeInTheDocument();
});

test('Search in the sidebar puts the focus in the inbox search box', () => {
  const { rerender } = render(<InboxPage conversations={[conversation]} searchSignal={0} />);
  // At rest there is no search box; the sidebar's Search opens it with the focus in it.
  expect(screen.queryByRole('searchbox')).not.toBeInTheDocument();
  rerender(<InboxPage conversations={[conversation]} searchSignal={1} />);
  expect(screen.getByRole('searchbox', { name: 'Search conversations' })).toHaveFocus();
});
