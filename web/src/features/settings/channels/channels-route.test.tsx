import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, expect, test, vi } from 'vitest';
import { ChannelsRoute } from './channels-route';
import { permissionsOf, rolesOf } from '../../../test-roles';
import type { ChannelsSearch } from './channels-route';

const mocks = vi.hoisted(() => {
  class InvalidRequestError extends Error {}
  class ConflictError extends InvalidRequestError {
    detail?: Record<string, unknown>;
    constructor(message: string, detail?: Record<string, unknown>) { super(message); this.detail = detail; }
  }
  class PlanLimitError extends Error {}
  class UnauthorizedError extends Error {}
  const api = {
    me: vi.fn(), config: vi.fn(), emailChannel: vi.fn(), saveEmailChannel: vi.fn(), saveEmailSenderName: vi.fn(), updateWorkspaceSlug: vi.fn(),
    rotateEmailSecret: vi.fn(), verifyEmailDomain: vi.fn(), disconnectEmailChannel: vi.fn(), connectGmail: vi.fn(), disconnectGmail: vi.fn(),
  };
  const channelsApi = { list: vi.fn(), listAll: vi.fn(), get: vi.fn(), create: vi.fn(), update: vi.fn(), remove: vi.fn(), events: vi.fn(), replayHeld: vi.fn(), discardHeld: vi.fn(),
    email: vi.fn(), emailSecret: vi.fn(), emailVerifyDomain: vi.fn(), emailConnectGmail: vi.fn(), emailDisconnectGmail: vi.fn(),
    emailConnectMicrosoft: vi.fn(), emailDisconnectMicrosoft: vi.fn(), emailTestMessage: vi.fn() };
  const aiApi = { channel: vi.fn(), setChannel: vi.fn(), settings: vi.fn() };
  const helpCentersApi = { list: vi.fn(), create: vi.fn(), update: vi.fn(), remove: vi.fn() };
  return { api, channelsApi, aiApi, helpCentersApi, InvalidRequestError, ConflictError, PlanLimitError, UnauthorizedError };
});
vi.mock('../../../api/client', () => ({ api: mocks.api, InvalidRequestError: mocks.InvalidRequestError, ConflictError: mocks.ConflictError, PlanLimitError: mocks.PlanLimitError, UnauthorizedError: mocks.UnauthorizedError }));
vi.mock('../../../api/channels', () => ({ channelsApi: mocks.channelsApi }));
vi.mock('../../../api/ai', () => ({ aiApi: mocks.aiApi }));
vi.mock('../../kb/help-centers-api', async (importOriginal) => ({ ...(await importOriginal<object>()), helpCentersApi: mocks.helpCentersApi }));
const { api, channelsApi, aiApi, helpCentersApi } = mocks;

const EMAIL = '44444444-4444-4444-8444-444444444444';
const FORM = '55555555-5555-4555-8555-555555555555';
const me = (role: 'admin' | 'agent') => ({
  agent: { id: '11111111-1111-4111-8111-111111111111', email: 'sam@example.com', display_name: '', roles: rolesOf(role), timezone_override: null }, permissions: permissionsOf(role),
  workspace: { id: '22222222-2222-4222-8222-222222222222', slug: 'beta-desk', name: 'Beta Desk', timezone: 'UTC' }, timezone: 'UTC', plan: null,
});
const channel = (type: 'email' | 'web_form', change: Record<string, unknown> = {}) => ({
  id: type === 'email' ? EMAIL : FORM, type, name: type === 'email' ? 'Email' : 'Web form', enabled: true, is_default: true,
  status: { state: 'working', reason_code: null, message: null }, summary: type === 'email' ? 'support@example.com' : 'https://example.com',
  capabilities: type === 'email' ? ['threads', 'cc'] : ['form'], held_count: 0, unsent_count: 0, last_inbound_at: null,
  created_at: '2026-10-14T08:00:00Z', updated_at: '2026-10-14T09:00:00Z', ...change,
});
// As the server answers: every type can be added again; its default is the channel these fixtures have.
const types = (emailCount = 1, formCount = 1) => [
  { type: 'email', available: true, count: emailCount, default_channel_id: emailCount ? EMAIL : null },
  { type: 'web_form', available: true, count: formCount, default_channel_id: formCount ? FORM : null },
];
const withChannel = {
  channel: {
    support_address: 'support@example.com', sender_name: 'Acme Support', secret_set: true, secret_rotated_at: '2026-10-14T09:00:00Z', domain: 'example.com', domain_verified_at: null,
    dns_record_name: '_colliedesk.example.com', dns_record_value: 'colliedesk-verification=abc', dns_records: [], dns_records_expired_at: null,
    created_at: '2026-10-14T08:00:00Z', updated_at: '2026-10-14T09:00:00Z',
  },
  inbound_url: 'https://desk.example.com/x', smtp: { configured: true, host: 'smtp.example.net', port: 587, starttls: true, authenticated: true },
  from_policy: 'any', sending_from: 'support@example.com', hosted_address: null, domain_verification: 'txt', sending_pause: null,
  gmail: { available: true, missing_settings: [], redirect_uri: 'https://desk.example.com/api/v1/channels/email/gmail/callback', connection: null },
  microsoft: {
    available: false, missing_settings: ['MICROSOFT_OAUTH_CLIENT_ID', 'MICROSOFT_OAUTH_CLIENT_SECRET'],
    redirect_uri: 'https://desk.example.com/api/v1/channels/email/microsoft/callback',
    admin_consent_redirect_uri: 'https://desk.example.com/api/v1/channels/email/microsoft/admin-consent',
    admin_consent_url: null, large_attachment_bytes: 3145728, server_credentials_refused: false, connection: null,
  },
};
const webFormConfig = { enabled: true, allowed_origins: ['https://example.com'], submit_path: '/api/v1/public/forms/beta-desk' };

beforeEach(() => {
  vi.clearAllMocks();
  api.me.mockResolvedValue(me('admin'));
  api.config.mockResolvedValue({ billing: { enabled: false }, cloud_sign_in: { enabled: false, publishable_key: null }, product_analytics: { enabled: false, key: null, host: null, realm: null } });
  api.emailChannel.mockResolvedValue(withChannel);
  channelsApi.email.mockResolvedValue(withChannel);
  channelsApi.events.mockResolvedValue({ items: [], next_cursor: null });
});

function show(path: string, search: ChannelsSearch = {}, navigate = vi.fn()) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}><ChannelsRoute path={path} search={search} navigate={navigate} /></QueryClientProvider>);
  return navigate;
}

test('an empty workspace offers each type to connect, email first, and the help chat answers live', async () => {
  channelsApi.list.mockResolvedValue({ items: [], types: types(0, 0) });
  show('');
  const empty = await screen.findByRole('region', { name: 'No channel yet' });
  const links = within(empty).getAllByRole('link');
  expect(links[0]).toHaveTextContent('Connect your support email');
  expect(links[0]).toHaveAttribute('href', '/settings/channels/new/email');
  expect(within(empty).getByRole('link', { name: /Add a web form/ })).toHaveAttribute('href', '/settings/channels/new/web_form');
  // Live chat shipped in the help chat (#124): nothing is listed as not available yet.
  expect(within(empty).queryByText('Not available yet')).toBeNull();
  // A type this server does not list as available (here Zalo OA) is not offered.
  expect(within(empty).queryByText(/Zalo/)).toBeNull();
});

test('the list says when it is loading and when it failed, with a way to try again', async () => {
  channelsApi.list.mockRejectedValueOnce(new Error('API 500')).mockResolvedValue({ items: [channel('email')], types: types(1, 0) });
  show('');
  expect(document.querySelector('[aria-busy="true"]')).not.toBeNull();
  fireEvent.click(await screen.findByRole('button', { name: 'Try again' }));
  expect(await screen.findByText('support@example.com')).toBeInTheDocument();
});

test('a channel that needs attention says why with a link to fix it; one that is off reads Off', async () => {
  channelsApi.list.mockResolvedValue({ items: [
    channel('email', { status: { state: 'needs_attention', reason_code: 'cannot_send', message: null } }),
    channel('web_form', { enabled: false, status: { state: 'off', reason_code: null, message: null } }),
  ], types: types() });
  show('');
  const notice = await screen.findByText('Needs attention:');
  expect(notice.closest('.notice')).toHaveTextContent('Email: Replies cannot be sent yet.');
  expect(within(notice.closest('.notice') as HTMLElement).getByRole('link', { name: 'Fix it' })).toHaveAttribute('href', `/settings/channels/${EMAIL}`);
  expect(screen.getByRole('switch', { name: 'Web form' })).not.toBeChecked();
  expect(screen.getAllByText('Off').length).toBeGreaterThan(0);
});

test('a channel set up but with nothing received yet reads Waiting for first message, never Working, and says how to test it', async () => {
  const waiting = channel('email', { status: { state: 'waiting', reason_code: 'no_message_yet', message: null } });
  channelsApi.list.mockResolvedValue({ items: [waiting], types: types(1, 0) });
  show('');
  expect(await screen.findByText('Waiting for first message')).toBeInTheDocument();
  expect(screen.queryByText('Working')).toBeNull();
  channelsApi.get.mockResolvedValue({ ...waiting, config: withChannel.channel });
  show(EMAIL);
  const notice = await screen.findByText(/Nothing has arrived yet/);
  expect(notice).toHaveTextContent('Send yourself a test message');
  expect(notice).toHaveTextContent('from a different address than the support address');
});

test('an agent reads the channels without switches or Add channel', async () => {
  api.me.mockResolvedValue(me('agent'));
  channelsApi.list.mockResolvedValue({ items: [channel('email')], types: types(1, 0) });
  show('');
  expect(await screen.findByText('support@example.com')).toBeInTheDocument();
  expect(screen.queryByRole('switch')).toBeNull();
  expect(screen.queryByRole('button', { name: 'Add channel' })).toBeNull();
  expect(screen.getByRole('link', { name: 'Configure Email' })).toHaveAttribute('href', `/settings/channels/${EMAIL}`);
});

test('turning a channel off asks first, then sends enabled false; a failure puts the switch back and says so', async () => {
  channelsApi.list.mockResolvedValue({ items: [channel('web_form')], types: types(0, 1) });
  channelsApi.update.mockRejectedValue(new Error('API 500'));
  show('');
  const toggle = await screen.findByRole('switch', { name: 'Web form' });
  fireEvent.click(toggle);
  const question = screen.getByRole('alertdialog', { name: 'Turn Web form off?' });
  expect(question).toHaveTextContent('conversations stay');
  expect(channelsApi.update).not.toHaveBeenCalled();
  fireEvent.click(within(question).getByRole('button', { name: 'Turn off' }));
  await waitFor(() => expect(channelsApi.update).toHaveBeenCalledWith(FORM, { enabled: false }));
  expect(await screen.findByRole('alert')).toHaveTextContent('The channel could not be changed.');
  expect(screen.getByRole('switch', { name: 'Web form' })).toBeChecked();
});

test('turning a channel on needs no question', async () => {
  channelsApi.list.mockResolvedValue({ items: [channel('web_form', { enabled: false, status: { state: 'off', reason_code: null, message: null } })], types: types(0, 1) });
  channelsApi.update.mockResolvedValue({ ...channel('web_form'), config: webFormConfig });
  show('');
  fireEvent.click(await screen.findByRole('switch', { name: 'Web form' }));
  await waitFor(() => expect(channelsApi.update).toHaveBeenCalledWith(FORM, { enabled: true }));
  expect(screen.queryByRole('alertdialog')).toBeNull();
});

test('Add channel lists every type, a type already added too, and its help chat card says it chats live', async () => {
  channelsApi.list.mockResolvedValue({ items: [channel('email'), channel('web_form')], types: [...types(), { type: 'help_chat', available: true, count: 0, default_channel_id: null }] });
  const navigate = show('');
  const add = await screen.findByRole('button', { name: 'Add channel' });
  expect(add).toBeEnabled();
  fireEvent.click(add);
  const dialog = screen.getByRole('dialog', { name: 'Add channel' });
  expect(within(dialog).queryByText('Not available yet')).toBeNull();
  expect(within(dialog).getByText(/Talk to a person chats live/)).toBeInTheDocument();
  fireEvent.click(within(dialog).getByRole('button', { name: /support email/i }));
  expect(navigate).toHaveBeenCalledWith('/settings/channels/new/email');
});

test('the default channel of a type with two says Default; the other offers Make default', async () => {
  const second = channel('email', { id: '99999999-9999-4999-8999-999999999999', name: 'Sales', is_default: false, summary: 'sales@example.com' });
  channelsApi.list.mockResolvedValue({ items: [channel('email'), second], types: types(2, 0) });
  show('');
  expect(await screen.findByText('sales@example.com')).toBeInTheDocument();
  expect(screen.getAllByText('Default')).toHaveLength(1);
});

test('the channel name explains in plain words what the default channel does', async () => {
  channelsApi.get.mockResolvedValue({ ...channel('email'), config: withChannel.channel });
  show(EMAIL);
  const name = await screen.findByRole('textbox', { name: 'Name' });
  expect(name).toHaveAccessibleDescription(/^Shown in the inbox and in Settings\. A channel is an email address or web form where conversations come in and go out\. /);
  const sentences = (name.getAttribute('aria-describedby') ?? '').split(' ').map((id) => document.getElementById(id)?.textContent ?? '').join(' ')
    .split(/(?<=\.) /).filter((sentence) => /channel/.test(sentence));
  expect(sentences).toHaveLength(2);
  for (const sentence of sentences) expect(sentence.split(' ').length).toBeLessThanOrEqual(16);
});

test('what a channel handles is said in plain words', async () => {
  channelsApi.get.mockResolvedValue({ ...channel('email', { capabilities: ['threads', 'attachments_in', 'attachments_out', 'cc', 'html'] }), config: withChannel.channel });
  show(EMAIL);
  const line = await screen.findByText(/^What it handles:/);
  expect(line).toHaveTextContent('What it handles: Keeps replies in one conversation · Receives files · Sends files · Copies other people (Cc) · Formatted text');
  expect(screen.queryByText(/Carries/)).toBeNull();
});

test('Make default makes the channel the default of its type and says so where the button was', async () => {
  const second = channel('email', { id: '99999999-9999-4999-8999-999999999999', name: 'Sales', is_default: false, summary: 'sales@example.com' });
  channelsApi.get.mockResolvedValue({ ...second, config: withChannel.channel });
  channelsApi.update.mockImplementation(async () => {
    channelsApi.get.mockResolvedValue({ ...second, is_default: true, config: withChannel.channel });
    return { ...second, is_default: true, config: withChannel.channel };
  });
  show(second.id);
  fireEvent.click(await screen.findByRole('button', { name: 'Make default' }));
  await waitFor(() => expect(channelsApi.update).toHaveBeenCalledWith(second.id, { is_default: true }));
  const said = await screen.findByText(/Sales is now the default/);
  await waitFor(() => expect(document.activeElement).toBe(said.closest('[role="status"]')));
});

test('a name another channel has is refused at the name, with a link to that channel', async () => {
  channelsApi.get.mockResolvedValue({ ...channel('web_form'), config: webFormConfig });
  channelsApi.update.mockRejectedValue(new mocks.ConflictError('Another channel is called Careers.',
    { code: 'channel_name_taken', conflict: { channel_id: EMAIL, channel_name: 'Careers' } }));
  show(FORM);
  const name = await screen.findByRole('textbox', { name: 'Name' });
  fireEvent.change(name, { target: { value: 'Careers' } });
  fireEvent.click(screen.getByRole('button', { name: 'Save' }));
  await waitFor(() => expect(name).toHaveAttribute('aria-invalid', 'true'));
  // The refusal takes the focus to the field it is about, from the button that sent it.
  expect(name).toHaveFocus();
  expect(name).toHaveAccessibleDescription(/Another channel is called Careers/);
  expect(screen.getByRole('link', { name: 'Open Careers' })).toHaveAttribute('href', `/settings/channels/${EMAIL}`);
});

test('replies not sent while a channel was off are counted, with the inbox filter that lists them', async () => {
  channelsApi.list.mockResolvedValue({ items: [channel('email', { unsent_count: 2 })], types: types(1, 0) });
  show('');
  const notice = await screen.findByText(/2 replies were not sent while Email was off/);
  expect(within(notice.closest('.notice') as HTMLElement).getByRole('link', { name: 'See them' })).toHaveAttribute('href', `/?delivery_failed=true&channel_id=${EMAIL}`);
});

test('the type shortcut opens the channel of that type and keeps what the address carried', async () => {
  channelsApi.list.mockResolvedValue({ items: [channel('email')], types: types(1, 0) });
  const navigate = show('type/email', { tab: 'replies', gmail: 'connected' });
  await waitFor(() => expect(navigate).toHaveBeenCalledWith(`/settings/channels/${EMAIL}?tab=replies&gmail=connected`, true));
});

test('the type shortcut opens the connect form when the workspace has no channel of that type', async () => {
  channelsApi.list.mockResolvedValue({ items: [], types: types(0, 0) });
  const navigate = show('type/web_form');
  await waitFor(() => expect(navigate).toHaveBeenCalledWith('/settings/channels/new/web_form', true));
});

test('connecting email creates the channel with its support address and opens its setup', async () => {
  channelsApi.create.mockResolvedValue({ ...channel('email'), config: withChannel.channel });
  const navigate = show('new/email');
  fireEvent.change(await screen.findByRole('textbox', { name: 'Support address' }), { target: { value: ' help@example.com ' } });
  fireEvent.click(screen.getByRole('button', { name: 'Save support address' }));
  await waitFor(() => expect(channelsApi.create).toHaveBeenCalledWith({ type: 'email', config: { support_address: 'help@example.com' } }, expect.any(String)));
  await waitFor(() => expect(navigate).toHaveBeenCalledWith(`/settings/channels/${EMAIL}/setup`, true));
});

test('adding a web form creates it on, with its allowed origins, and opens it', async () => {
  channelsApi.create.mockResolvedValue({ ...channel('web_form'), config: webFormConfig });
  const navigate = show('new/web_form');
  expect(await screen.findByRole('heading', { name: 'Web form' })).toBeInTheDocument();
  const origins = await screen.findByRole('textbox', { name: /Allowed origins/i });
  expect(screen.queryByRole('checkbox')).toBeNull();
  fireEvent.change(origins, { target: { value: 'https://example.com' } });
  fireEvent.click(await screen.findByRole('button', { name: /save web form/i }));
  await waitFor(() => expect(channelsApi.create).toHaveBeenCalledWith({ type: 'web_form', enabled: true, config: { allowed_origins: ['https://example.com'] } }, expect.any(String)));
  await waitFor(() => expect(navigate).toHaveBeenCalledWith(`/settings/channels/${FORM}`, true));
});

test('a refused web form connect shows the server message', async () => {
  channelsApi.create.mockRejectedValue(new mocks.InvalidRequestError('Invalid origin "*".'));
  show('new/web_form');
  fireEvent.click(await screen.findByRole('button', { name: /save web form/i }));
  expect(await screen.findByRole('alert')).toHaveTextContent('Invalid origin "*".');
});

test('a refused connect shows the server message next to the form', async () => {
  channelsApi.create.mockRejectedValue(new mocks.InvalidRequestError('Enter a valid support address.'));
  show('new/email');
  fireEvent.change(await screen.findByRole('textbox', { name: 'Support address' }), { target: { value: 'help@example.com' } });
  fireEvent.click(screen.getByRole('button', { name: 'Save support address' }));
  expect(await screen.findByRole('alert')).toHaveTextContent('Enter a valid support address.');
});

test('a second mailbox with an address another channel has is refused at that field, with a link to that channel', async () => {
  channelsApi.create.mockRejectedValue(new mocks.ConflictError('Billing already uses support+x@example.com.',
    { code: 'support_address_taken', conflict: { channel_id: EMAIL, channel_name: 'Billing' } }));
  show('new/email');
  fireEvent.change(await screen.findByRole('textbox', { name: 'Name' }), { target: { value: 'Sales' } });
  const address = screen.getByRole('textbox', { name: 'Support address' });
  fireEvent.change(address, { target: { value: 'support+x@example.com' } });
  fireEvent.click(screen.getByRole('button', { name: 'Save support address' }));
  await waitFor(() => expect(channelsApi.create).toHaveBeenCalledWith({ type: 'email', name: 'Sales', config: { support_address: 'support+x@example.com' } }, expect.any(String)));
  await waitFor(() => expect(address).toHaveAttribute('aria-invalid', 'true'));
  expect(address).toHaveAccessibleDescription(/Billing already uses/);
  expect(address).toHaveFocus();
  // The words stand right after the field they are about, before the button.
  const alert = screen.getByRole('alert');
  expect(address.compareDocumentPosition(alert) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  expect(alert.compareDocumentPosition(screen.getByRole('button', { name: 'Save support address' })) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  expect(screen.getByRole('textbox', { name: 'Name' })).not.toHaveAttribute('aria-invalid');
  expect(screen.getByRole('link', { name: 'Open Billing' })).toHaveAttribute('href', `/settings/channels/${EMAIL}`);
});

test('a channel page shows the type tabs then History, and opens a tab from the address', async () => {
  channelsApi.get.mockResolvedValue({ ...channel('email'), config: withChannel.channel });
  const navigate = show(EMAIL, { tab: 'replies' });
  expect(await screen.findByRole('heading', { name: 'Email' })).toBeInTheDocument();
  const tabs = screen.getAllByRole('tab').map((tab) => tab.textContent);
  expect(tabs).toEqual(['Connection', 'Replies', 'AI', 'History']);
  expect(screen.getByRole('tab', { name: 'Replies' })).toHaveAttribute('aria-selected', 'true');
  expect(await screen.findByRole('textbox', { name: 'Sender name' })).toBeInTheDocument();
  fireEvent.click(screen.getByRole('tab', { name: 'Connection' }));
  expect(navigate).toHaveBeenCalledWith(`/settings/channels/${EMAIL}?tab=connection`, true);
  // Email's removal is named Disconnect email, from the same place and question as every channel.
  expect(screen.queryByRole('button', { name: 'Remove channel' })).toBeNull();
  expect(screen.getByRole('button', { name: 'Disconnect email' })).toBeInTheDocument();
});

test('the Replies tab puts each block under its heading, how replies leave first', async () => {
  channelsApi.get.mockResolvedValue({ ...channel('email'), config: withChannel.channel });
  show(EMAIL, { tab: 'replies' });
  await screen.findByRole('textbox', { name: 'Sender name' });
  const headings = (await screen.findAllByRole('heading', { level: 3 })).map((heading) => heading.textContent);
  expect(headings.slice(0, 3)).toEqual(['How replies leave', 'The name customers see', 'Your domain']);
  expect(within(screen.getByRole('region', { name: 'How replies leave' })).getByText('Replies are sent from support@example.com.')).toBeInTheDocument();
  expect(within(screen.getByRole('region', { name: 'Your domain' })).getByRole('textbox', { name: 'TXT record name' })).toBeInTheDocument();
});

test('a channel that does not exist says so, with the way back', async () => {
  channelsApi.get.mockRejectedValue(new Error('API 404'));
  show(EMAIL);
  expect(await screen.findByRole('alert')).toHaveTextContent('This channel was removed or does not exist.');
  expect(screen.getByRole('link', { name: 'All channels' })).toHaveAttribute('href', '/settings/channels');
});

// Moved from settings-route.test.tsx with the email channel; the assertions are unchanged.
test('Connect Gmail sends the browser to Google, and the outcome it comes back with is shown once', async () => {
  const assign = vi.fn();
  const original = window.location;
  window.history.replaceState(null, '', `/settings/channels/${EMAIL}?tab=replies&gmail_error=denied`);
  Object.defineProperty(window, 'location', { configurable: true, value: { ...original, assign, search: '?tab=replies&gmail_error=denied', pathname: `/settings/channels/${EMAIL}`, hash: '' } });
  try {
    channelsApi.emailConnectGmail.mockResolvedValue({ url: 'https://accounts.google.com/o/oauth2/v2/auth?state=x' });
    channelsApi.get.mockResolvedValue({ ...channel('email'), config: withChannel.channel });
    show(EMAIL, { tab: 'replies', gmail_error: 'denied' });
    expect(await screen.findByText('Gmail was not connected: access was cancelled at Google.')).toBeInTheDocument();
    fireEvent.click(await screen.findByRole('button', { name: 'Connect Gmail' }));
    await waitFor(() => expect(assign).toHaveBeenCalledWith('https://accounts.google.com/o/oauth2/v2/auth?state=x'));
  } finally {
    Object.defineProperty(window, 'location', { configurable: true, value: original });
  }
});

test('saving the sender name sends only the trimmed name to this channel, never the address this page loaded', async () => {
  channelsApi.get.mockResolvedValue({ ...channel('email'), config: withChannel.channel });
  channelsApi.update.mockResolvedValue({ ...channel('email'), config: withChannel.channel });
  show(EMAIL, { tab: 'replies' });
  const field = await screen.findByRole('textbox', { name: 'Sender name' });
  fireEvent.change(field, { target: { value: ' Colliedesk Support ' } });
  fireEvent.click(screen.getByRole('button', { name: 'Save' }));
  await waitFor(() => expect(channelsApi.update).toHaveBeenCalledWith(EMAIL, { config: { sender_name: 'Colliedesk Support' } }));
});

test('a web form that lists no website says so in plain words', async () => {
  channelsApi.get.mockResolvedValue({ ...channel('web_form', { status: { state: 'needs_attention', reason_code: 'no_origins', message: null } }), config: webFormConfig });
  show(FORM);
  expect(await screen.findByText('No website can send messages through this form yet. Add your website address below.')).toBeInTheDocument();
});

test('a help chat whose AI chat cannot answer says why the help center shows no chat', async () => {
  channelsApi.get.mockResolvedValue({ ...channel('web_form', { type: 'help_chat', name: 'Help chat', status: { state: 'needs_attention', reason_code: 'ai_chat_off', message: null } }),
    config: { channel_id: FORM, enabled: true, greeting: 'Hi!', suggestions: [], instructions: '', widget_origins: [], live: false } });
  show(FORM);
  expect(await screen.findByText('Your help center shows no chat: the AI chat is off in Settings → Built-in AI, or this server no longer offers its model.')).toBeInTheDocument();
});

// A channel's page is part of Channels: the nav has no list of channel types under it, and marks Channels as the current page.
test('a help chat channel page marks Channels in the nav, which lists no channel types under it', async () => {
  const chat = channel('web_form', { type: 'help_chat', name: 'Help chat' });
  channelsApi.list.mockResolvedValue({ items: [chat], types: types(0, 0) });
  channelsApi.get.mockResolvedValue({ ...chat, config: { channel_id: FORM, enabled: true, greeting: 'Hi!', suggestions: [], instructions: '', widget_origins: [], live: false } });
  show(FORM);
  const nav = await screen.findByRole('navigation', { name: 'Settings sections' });
  await waitFor(() => expect(within(nav).getByRole('link', { name: 'Channels' })).toHaveAttribute('aria-current', 'page'));
  expect(within(nav).queryByRole('list', { name: 'Channels' })).not.toBeInTheDocument();
  expect(within(nav).queryByRole('link', { name: 'Help chat' })).not.toBeInTheDocument();
});

test('the web form save shows Saved after it succeeds', async () => {
  channelsApi.get.mockResolvedValue({ ...channel('web_form'), config: webFormConfig });
  channelsApi.update.mockResolvedValue({ ...channel('web_form'), config: webFormConfig });
  show(FORM);
  fireEvent.change(await screen.findByRole('textbox', { name: /Allowed origins/i }), { target: { value: 'https://changed.example.com' } });
  fireEvent.click(await screen.findByRole('button', { name: 'Save' }));
  await waitFor(() => expect(screen.getByText('Saved')).toHaveAttribute('role', 'status'));
});

test('a refused web form save shows the server message, not the generic failure', async () => {
  channelsApi.get.mockResolvedValue({ ...channel('web_form'), config: webFormConfig });
  channelsApi.update.mockRejectedValue(new mocks.InvalidRequestError('Invalid origin "*": use an exact origin such as https://example.com.'));
  show(FORM);
  fireEvent.change(await screen.findByRole('textbox', { name: /Allowed origins/i }), { target: { value: 'https://changed.example.com' } });
  fireEvent.click(await screen.findByRole('button', { name: 'Save' }));
  // The field says it (an alert beside it), and so does the bar.
  expect(await screen.findByRole('alert')).toHaveTextContent(/Invalid origin "\*": use an exact origin/);
  expect(within(screen.getByRole('region', { name: 'Unsaved changes' })).getByText(/Invalid origin "\*": use an exact origin/)).toBeInTheDocument();
});

test('the web form save holds the bar on Saving… until the server answers, so a second press sends nothing', async () => {
  channelsApi.get.mockResolvedValue({ ...channel('web_form'), config: webFormConfig });
  let finish: () => void = () => {};
  channelsApi.update.mockReturnValue(new Promise((resolve) => { finish = () => resolve({ ...channel('web_form'), config: webFormConfig }); }));
  show(FORM);
  fireEvent.change(await screen.findByRole('textbox', { name: /Allowed origins/i }), { target: { value: 'https://changed.example.com' } });
  fireEvent.click(await screen.findByRole('button', { name: 'Save' }));
  const saving = await screen.findByRole('button', { name: 'Saving…' });
  expect(saving).toBeDisabled();
  expect(channelsApi.update).toHaveBeenCalledTimes(1);
  finish();
  await waitFor(() => expect(screen.queryByRole('button', { name: 'Saving…' })).toBeNull());
});

test('the Embed tab saves only the origins: the switch alone turns the form on or off', async () => {
  channelsApi.get.mockResolvedValue({ ...channel('web_form', { enabled: false }), config: { ...webFormConfig, enabled: false } });
  channelsApi.update.mockResolvedValue({ ...channel('web_form', { enabled: false }), config: { ...webFormConfig, enabled: false } });
  show(FORM);
  expect(await screen.findByRole('textbox', { name: /Allowed origins/i })).toBeInTheDocument();
  expect(screen.queryByRole('checkbox', { name: /Accept/i })).toBeNull();
  fireEvent.change(screen.getByRole('textbox', { name: /Allowed origins/i }), { target: { value: 'https://example.com\nhttps://shop.example.com' } });
  fireEvent.click(await screen.findByRole('button', { name: 'Save' }));
  await waitFor(() => expect(channelsApi.update).toHaveBeenCalledWith(FORM, { config: { allowed_origins: ['https://example.com', 'https://shop.example.com'] } }));
});

test('removing a web form asks first, then removes it and goes back to the list', async () => {
  channelsApi.get.mockResolvedValue({ ...channel('web_form'), config: webFormConfig });
  channelsApi.remove.mockResolvedValue(undefined);
  const navigate = show(FORM);
  fireEvent.click(await screen.findByRole('button', { name: 'Remove channel' }));
  const question = screen.getByRole('alertdialog', { name: 'Remove Web form?' });
  expect(question).toHaveTextContent('Its conversations stay');
  fireEvent.click(within(question).getByRole('button', { name: 'Yes, remove' }));
  await waitFor(() => expect(channelsApi.remove).toHaveBeenCalledWith(FORM));
  await waitFor(() => expect(navigate).toHaveBeenCalledWith('/settings/channels', true));
});

test('a channel that holds messages is not removed until they are opened or discarded', async () => {
  channelsApi.get.mockResolvedValue({ ...channel('web_form', { enabled: false, held_count: 2 }), config: webFormConfig });
  show(FORM);
  fireEvent.click(await screen.findByRole('button', { name: 'Remove channel' }));
  const question = screen.getByRole('alertdialog', { name: 'Remove Web form?' });
  expect(within(question).getByRole('alert')).toHaveTextContent('It holds 2 messages that arrived while it was off: open or discard them first.');
  expect(within(question).getByRole('button', { name: 'Yes, remove' })).toBeDisabled();
  expect(channelsApi.remove).not.toHaveBeenCalled();
});

test('disconnecting email asks in a dialog that names the address, and is refused up front while mail is held', async () => {
  channelsApi.get.mockResolvedValue({ ...channel('email', { held_count: 1 }), config: withChannel.channel });
  show(EMAIL);
  fireEvent.click(await screen.findByRole('button', { name: 'Disconnect email' }));
  const question = screen.getByRole('alertdialog', { name: 'Disconnect email?' });
  expect(question).toHaveTextContent('support@example.com');
  expect(within(question).getByRole('alert')).toHaveTextContent('It holds 1 message that arrived while it was off: open or discard it first.');
  expect(within(question).getByRole('button', { name: 'Yes, disconnect' })).toBeDisabled();
});

test('disconnecting email that holds nothing removes the channel and goes back to the list', async () => {
  channelsApi.get.mockResolvedValue({ ...channel('email'), config: withChannel.channel });
  channelsApi.remove.mockResolvedValue(undefined);
  const navigate = show(EMAIL);
  fireEvent.click(await screen.findByRole('button', { name: 'Disconnect email' }));
  fireEvent.click(within(screen.getByRole('alertdialog', { name: 'Disconnect email?' })).getByRole('button', { name: 'Yes, disconnect' }));
  await waitFor(() => expect(channelsApi.remove).toHaveBeenCalledWith(EMAIL));
  await waitFor(() => expect(navigate).toHaveBeenCalledWith('/settings/channels', true));
});

test('removing a channel reloads what the inbox reads of it: its own settings, the conversations and the history', async () => {
  channelsApi.get.mockResolvedValue({ ...channel('email'), config: withChannel.channel });
  channelsApi.remove.mockResolvedValue(undefined);
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  client.setQueryData(['email-channel'], withChannel);
  client.setQueryData(['conversations', {}], { items: [] });
  client.setQueryData(['channel-events', ''], { pages: [], pageParams: [] });
  const navigate = vi.fn();
  render(<QueryClientProvider client={client}><ChannelsRoute path={EMAIL} search={{}} navigate={navigate} /></QueryClientProvider>);
  fireEvent.click(await screen.findByRole('button', { name: 'Disconnect email' }));
  fireEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Yes, disconnect' }));
  await waitFor(() => expect(navigate).toHaveBeenCalledWith('/settings/channels', true));
  // Marked stale, or already read again when the page still shows it.
  for (const key of [['email-channel'], ['conversations', {}], ['channel-events', '']]) {
    const state = client.getQueryState(key);
    expect(Boolean(state?.isInvalidated) || (state?.dataUpdateCount ?? 0) > 1, JSON.stringify(key)).toBe(true);
  }
});

test('after a removal the list says which channel went, and focus is on that line', async () => {
  channelsApi.get.mockResolvedValue({ ...channel('web_form'), config: webFormConfig });
  channelsApi.remove.mockResolvedValue(undefined);
  channelsApi.list.mockResolvedValue({ items: [channel('email')], types: types(1, 0) });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const navigate = vi.fn();
  const view = render(<QueryClientProvider client={client}><ChannelsRoute path={FORM} search={{}} navigate={navigate} /></QueryClientProvider>);
  fireEvent.click(await screen.findByRole('button', { name: 'Remove channel' }));
  fireEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Yes, remove' }));
  await waitFor(() => expect(navigate).toHaveBeenCalledWith('/settings/channels', true));
  view.rerender(<QueryClientProvider client={client}><ChannelsRoute path="" search={{}} navigate={navigate} /></QueryClientProvider>);
  const said = await screen.findByText('Web form was removed.');
  await waitFor(() => expect(document.activeElement).toBe(said.closest('[role="status"]')));
});

test('removing the last channel says so above the empty list, with the focus there', async () => {
  channelsApi.get.mockResolvedValue({ ...channel('web_form'), config: webFormConfig });
  channelsApi.remove.mockResolvedValue(undefined);
  channelsApi.list.mockResolvedValue({ items: [], types: types(0, 0) });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const navigate = vi.fn();
  const view = render(<QueryClientProvider client={client}><ChannelsRoute path={FORM} search={{}} navigate={navigate} /></QueryClientProvider>);
  fireEvent.click(await screen.findByRole('button', { name: 'Remove channel' }));
  fireEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Yes, remove' }));
  await waitFor(() => expect(navigate).toHaveBeenCalledWith('/settings/channels', true));
  view.rerender(<QueryClientProvider client={client}><ChannelsRoute path="" search={{}} navigate={navigate} /></QueryClientProvider>);
  const said = await screen.findByText('Web form was removed.');
  await waitFor(() => expect(document.activeElement).toBe(said.closest('[role="status"]')));
  expect(screen.getByRole('region', { name: 'No channel yet' })).toBeInTheDocument();
});

test('creating the inbound secret reloads the channel, so its state and notice follow', async () => {
  channelsApi.get.mockResolvedValue({ ...channel('email', { status: { state: 'needs_attention', reason_code: 'no_inbound_secret', message: null } }), config: withChannel.channel });
  channelsApi.email.mockResolvedValue({ ...withChannel, channel: { ...withChannel.channel, secret_set: false, secret_rotated_at: null } });
  channelsApi.emailSecret.mockResolvedValue({ inbound_secret: 'k.secret', inbound_url: 'https://desk.example.com/x' });
  show(EMAIL);
  fireEvent.click(await screen.findByRole('button', { name: 'Create inbound secret' }));
  await waitFor(() => expect(channelsApi.emailSecret).toHaveBeenCalledWith(EMAIL));
  await waitFor(() => expect(channelsApi.get).toHaveBeenCalledTimes(2));
});

test('rotating the inbound secret asks first: the old one stops at once', async () => {
  channelsApi.get.mockResolvedValue({ ...channel('email'), config: withChannel.channel });
  channelsApi.emailSecret.mockResolvedValue({ inbound_secret: 'k.secret', inbound_url: 'https://desk.example.com/x' });
  show(EMAIL);
  fireEvent.click(await screen.findByRole('button', { name: 'Rotate inbound secret' }));
  const question = screen.getByRole('alertdialog', { name: 'Rotate the inbound secret?' });
  expect(question).toHaveTextContent('stops working at once');
  expect(channelsApi.emailSecret).not.toHaveBeenCalled();
  fireEvent.click(within(question).getByRole('button', { name: 'Rotate secret' }));
  await waitFor(() => expect(channelsApi.emailSecret).toHaveBeenCalledWith(EMAIL));
});

test('opening held messages says how many opened and links to them; discarding says how many went', async () => {
  channelsApi.get.mockResolvedValue({ ...channel('email', { held_count: 3 }), config: withChannel.channel });
  channelsApi.replayHeld.mockResolvedValue({ results: ['created', 'threaded', 'created', 'duplicate'].map((status) => ({ status, conversation_id: null, message_id: null })) });
  channelsApi.discardHeld.mockResolvedValue({ discarded: 3 });
  show(EMAIL);
  fireEvent.click(await screen.findByRole('button', { name: 'Open them as conversations' }));
  const opened = await screen.findByText(/3 messages opened in the inbox\. 1 was already there or set aside by the channel's rules\./);
  expect(within(opened.closest('.notice') as HTMLElement).getByRole('link', { name: 'View them in the inbox' })).toHaveAttribute('href', `/?channel_id=${EMAIL}`);
  fireEvent.click(screen.getByRole('button', { name: 'Discard 3 messages…' }));
  fireEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Discard' }));
  expect(await screen.findByText('3 messages discarded.')).toBeInTheDocument();
  expect(screen.queryByText(/3 messages opened/)).toBeNull();
});

test('after turning a channel off, focus is back on its switch', async () => {
  channelsApi.list.mockResolvedValue({ items: [channel('web_form')], types: types(0, 1) });
  channelsApi.update.mockResolvedValue({ ...channel('web_form', { enabled: false }), config: webFormConfig });
  show('');
  const toggle = await screen.findByRole('switch', { name: 'Web form' });
  fireEvent.click(toggle);
  fireEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Turn off' }));
  await waitFor(() => expect(channelsApi.update).toHaveBeenCalled());
  await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('switch', { name: 'Web form' })));
});

test('messages held while off can be opened as conversations, or discarded after a question', async () => {
  channelsApi.get.mockResolvedValue({ ...channel('email', { held_count: 3 }), config: withChannel.channel });
  channelsApi.replayHeld.mockResolvedValue({ results: [] });
  channelsApi.discardHeld.mockResolvedValue({ discarded: 3 });
  show(EMAIL);
  expect(await screen.findByText('3 messages arrived while Email was off.')).toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Open them as conversations' }));
  await waitFor(() => expect(channelsApi.replayHeld).toHaveBeenCalledWith(EMAIL));
  fireEvent.click(screen.getByRole('button', { name: 'Discard 3 messages…' }));
  const question = screen.getByRole('alertdialog', { name: 'Discard 3 messages?' });
  expect(question).toHaveTextContent('cannot be undone');
  fireEvent.click(within(question).getByRole('button', { name: 'Discard' }));
  await waitFor(() => expect(channelsApi.discardHeld).toHaveBeenCalledWith(EMAIL));
});

test('History names what changed, never a value, and how many held messages went', async () => {
  channelsApi.list.mockResolvedValue({ items: [channel('email')], types: types(1, 0) });
  const event = (kind: string, change: Record<string, unknown>) => ({ id: crypto.randomUUID(), at: '2026-10-15T10:00:00Z', kind, channel_id: EMAIL, channel_name: 'Email',
    channel_type: 'email', actor: { agent_id: null, name: 'Sam', token_label: null }, fields: [], count: null, ...change });
  channelsApi.events.mockResolvedValue({ items: [
    event('config_changed', { fields: ['sender_name', 'support_address'] }), event('credential_changed', { fields: ['inbound_secret'] }),
    event('held_replayed', { count: 3 }), event('held_discarded', { count: 1 }),
  ], next_cursor: null });
  show('', { tab: 'history' });
  expect(await screen.findByText(/changed the sender name and support address of Email/)).toBeInTheDocument();
  expect(screen.getByText(/replaced the inbound secret of Email/)).toBeInTheDocument();
  expect(screen.getByText(/opened 3 messages that arrived while Email was off/)).toBeInTheDocument();
  expect(screen.getByText(/discarded 1 message that arrived while Email was off/)).toBeInTheDocument();
});

test('History lists who changed which channel, newest first, and pages on', async () => {
  channelsApi.list.mockResolvedValue({ items: [channel('email')], types: types(1, 0) });
  channelsApi.events.mockResolvedValueOnce({ items: [{
    id: '66666666-6666-4666-8666-666666666666', at: '2026-10-15T10:00:00Z', kind: 'disabled', channel_id: EMAIL, channel_name: 'Email', channel_type: 'email',
    actor: { agent_id: null, name: 'Sam', token_label: null },
  }], next_cursor: 'c1' }).mockResolvedValueOnce({ items: [{
    id: '77777777-7777-4777-8777-777777777777', at: '2026-10-14T10:00:00Z', kind: 'added', channel_id: EMAIL, channel_name: 'Email', channel_type: 'email',
    actor: { agent_id: null, name: null, token_label: 'Codex' },
  }], next_cursor: null });
  show('', { tab: 'history' });
  expect(await screen.findByText('turned Email off', { exact: false })).toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Show more' }));
  expect(await screen.findByText(/added Email/)).toBeInTheDocument();
  expect(channelsApi.events).toHaveBeenLastCalledWith(undefined, 'c1');
});

test('removing the default of a type with another channel says which one becomes the default', async () => {
  const second = channel('email', { id: '99999999-9999-4999-8999-999999999999', name: 'Sales', is_default: false, summary: 'sales@example.com' });
  channelsApi.list.mockResolvedValue({ items: [channel('email'), second], types: types(2, 0) });
  channelsApi.get.mockResolvedValue({ ...channel('email'), config: withChannel.channel });
  show(EMAIL);
  fireEvent.click(await screen.findByRole('button', { name: 'Disconnect email' }));
  await waitFor(() => expect(screen.getByRole('alertdialog', { name: 'Disconnect email?' })).toHaveTextContent('Sales becomes the default in its place.'));
});

test('a web form is added with the name given, and a name another form has is refused at that field', async () => {
  channelsApi.create.mockRejectedValueOnce(new mocks.ConflictError('Another web form is called Careers.',
    { code: 'channel_name_taken', conflict: { channel_id: FORM, channel_name: 'Careers' } }))
    .mockResolvedValueOnce({ ...channel('web_form', { name: 'Shop form' }), config: webFormConfig });
  const navigate = show('new/web_form');
  const name = await screen.findByRole('textbox', { name: 'Name' });
  fireEvent.change(name, { target: { value: 'Careers' } });
  fireEvent.change(screen.getByRole('textbox', { name: /Allowed origins/i }), { target: { value: 'https://example.com' } });
  fireEvent.click(await screen.findByRole('button', { name: /save web form/i }));
  await waitFor(() => expect(name).toHaveAttribute('aria-invalid', 'true'));
  expect(name).toHaveAccessibleDescription(/Another web form is called Careers/);
  expect(name).toHaveFocus();
  expect(screen.getByRole('link', { name: 'Open Careers' })).toHaveAttribute('href', `/settings/channels/${FORM}`);
  fireEvent.change(name, { target: { value: ' Shop form ' } });
  expect(screen.queryByText('Another web form is called Careers.')).toBeNull();
  expect(name).not.toHaveAttribute('aria-invalid');
  fireEvent.click(await screen.findByRole('button', { name: /save web form/i }));
  await waitFor(() => expect(channelsApi.create).toHaveBeenLastCalledWith({ type: 'web_form', name: 'Shop form', enabled: true, config: { allowed_origins: ['https://example.com'] } }, expect.any(String)));
  await waitFor(() => expect(navigate).toHaveBeenCalledWith(`/settings/channels/${FORM}`, true));
});

// A refusal is about the value it refused: once the field holds another one, its words go; while it
// still holds it, they stay.
test('the refusal of a name goes once the name is changed, and is not left beside another refusal', async () => {
  channelsApi.get.mockResolvedValue({ ...channel('email', { name: 'Support' }), config: withChannel.channel });
  channelsApi.update
    .mockRejectedValueOnce(new mocks.ConflictError('Another email channel is called Billing.', { code: 'channel_name_taken', conflict: { channel_id: FORM, channel_name: 'Billing' } }))
    .mockRejectedValueOnce(new mocks.ConflictError('Sales already uses sales@example.com.', { code: 'support_address_taken', conflict: { channel_id: FORM, channel_name: 'Sales' } }));
  show(EMAIL);
  const name = await screen.findByRole('textbox', { name: 'Name' });
  fireEvent.change(name, { target: { value: 'Billing' } });
  fireEvent.click(screen.getByRole('button', { name: 'Save' }));
  expect(await screen.findByText('Another email channel is called Billing.')).toBeInTheDocument();
  fireEvent.change(name, { target: { value: 'Zed' } });
  expect(screen.queryByText('Another email channel is called Billing.')).toBeNull();
  expect(name).not.toHaveAttribute('aria-invalid');
  const address = screen.getByRole('textbox', { name: 'Support address' });
  fireEvent.change(address, { target: { value: 'sales@example.com' } });
  fireEvent.click(screen.getByRole('button', { name: 'Save support address' }));
  expect(await screen.findByText('Sales already uses sales@example.com.')).toBeInTheDocument();
  expect(screen.queryByText('Another email channel is called Billing.')).toBeNull();
  expect(screen.getAllByRole('alert')).toHaveLength(1);
  // Back to the refused address: the refusal is about it again.
  fireEvent.change(address, { target: { value: 'other@example.com' } });
  expect(screen.queryByText('Sales already uses sales@example.com.')).toBeNull();
  fireEvent.change(address, { target: { value: 'sales@example.com' } });
  expect(screen.getByText('Sales already uses sales@example.com.')).toBeInTheDocument();
  expect(address).toHaveAttribute('aria-invalid', 'true');
});

test('Microsoft saying an admin must approve comes back with the approval link open, and Connect Microsoft 365 goes to Microsoft', async () => {
  const assign = vi.fn();
  const original = window.location;
  const approval = 'https://login.microsoftonline.com/organizations/v2.0/adminconsent?client_id=c&state=' + EMAIL;
  window.history.replaceState(null, '', `/settings/channels/${EMAIL}?tab=replies&microsoft_error=denied`);
  Object.defineProperty(window, 'location', { configurable: true, value: { ...original, assign, search: '?tab=replies&microsoft_error=denied', pathname: `/settings/channels/${EMAIL}`, hash: '' } });
  try {
    channelsApi.email.mockResolvedValue({ ...withChannel, microsoft: { ...withChannel.microsoft, available: true, missing_settings: [], admin_consent_url: approval } });
    channelsApi.emailConnectMicrosoft.mockResolvedValue({ url: 'https://login.microsoftonline.com/common/oauth2/v2.0/authorize?state=x' });
    channelsApi.get.mockResolvedValue({ ...channel('email'), config: withChannel.channel });
    show(EMAIL, { tab: 'replies', microsoft_error: 'denied' });
    expect(await screen.findByText(/If Microsoft said you need admin approval, send your Microsoft 365 admin the approval link below/)).toBeInTheDocument();
    const fold = screen.getByText('Work account? Your IT admin may need to approve Colliedesk first').closest('details')!;
    expect(fold).toHaveAttribute('open');
    expect(within(fold as HTMLElement).getByRole('textbox', { name: 'Approval link for your Microsoft 365 admin' })).toHaveValue(approval);
    fireEvent.click(screen.getByRole('button', { name: 'Connect Microsoft 365' }));
    await waitFor(() => expect(channelsApi.emailConnectMicrosoft).toHaveBeenCalledWith(EMAIL));
    await waitFor(() => expect(assign).toHaveBeenCalledWith('https://login.microsoftonline.com/common/oauth2/v2.0/authorize?state=x'));
  } finally {
    Object.defineProperty(window, 'location', { configurable: true, value: original });
  }
});

test('back from an admin\'s approval, the block says to connect again', async () => {
  window.history.replaceState(null, '', `/settings/channels/${EMAIL}?tab=replies&microsoft=admin_consent_done`);
  channelsApi.email.mockResolvedValue({ ...withChannel, microsoft: { ...withChannel.microsoft, available: true, missing_settings: [] } });
  channelsApi.get.mockResolvedValue({ ...channel('email'), config: withChannel.channel });
  show(EMAIL, { tab: 'replies', microsoft: 'admin_consent_done' });
  expect(await screen.findByText('Your Microsoft 365 admin approved Colliedesk. Select Connect Microsoft 365 to finish.')).toBeInTheDocument();
});

test('the Connection tab sends a test message in one click and links to the conversation it opened; the terminal request is a detail', async () => {
  channelsApi.get.mockResolvedValue({ ...channel('email'), config: withChannel.channel });
  channelsApi.emailTestMessage.mockResolvedValue({ conversation_id: '66666666-6666-4666-8666-666666666666', message_id: '77777777-7777-4777-8777-777777777777', sent_to: 'sam@example.com' });
  show(EMAIL);
  const button = await screen.findByRole('button', { name: 'Send yourself a test message' });
  fireEvent.click(button);
  await waitFor(() => expect(channelsApi.emailTestMessage).toHaveBeenCalledWith(EMAIL, expect.any(String)));
  const sent = await screen.findByRole('status', { name: '' });
  expect(sent).toHaveTextContent('from sam@example.com');
  expect(within(sent).getByRole('link', { name: 'Open the test conversation' })).toHaveAttribute('href', '/conversations/66666666-6666-4666-8666-666666666666');
  const terminal = screen.getByText('Test from a terminal instead').closest('details');
  expect(terminal).not.toHaveAttribute('open');
  expect(within(terminal as HTMLElement).getByRole('button', { name: 'Copy test request' })).toBeInTheDocument();
});

test('a refused test message shows the server message', async () => {
  channelsApi.get.mockResolvedValue({ ...channel('email'), config: withChannel.channel });
  channelsApi.emailTestMessage.mockRejectedValue(new mocks.ConflictError('A workspace can send itself 5 test messages an hour. Try again later.'));
  show(EMAIL);
  fireEvent.click(await screen.findByRole('button', { name: 'Send yourself a test message' }));
  expect(await screen.findByRole('alert')).toHaveTextContent('5 test messages an hour');
});

test('three fast clicks send one test message, all under one key, and the button says it is sending', async () => {
  channelsApi.get.mockResolvedValue({ ...channel('email'), config: withChannel.channel });
  let finish: (value: unknown) => void = () => undefined;
  channelsApi.emailTestMessage.mockImplementation(() => new Promise((resolve) => { finish = resolve; }));
  show(EMAIL);
  const button = await screen.findByRole('button', { name: 'Send yourself a test message' });
  button.click(); button.click(); button.click();
  expect(await screen.findByRole('button', { name: 'Sending the test message…' })).toBeDisabled();
  expect(channelsApi.emailTestMessage).toHaveBeenCalledTimes(1);
  expect(channelsApi.emailTestMessage).toHaveBeenCalledWith(EMAIL, expect.stringMatching(/^[\x21-\x7e]{1,200}$/));
  finish({ conversation_id: '66666666-6666-4666-8666-666666666666', message_id: '77777777-7777-4777-8777-777777777777', sent_to: 'sam@example.com' });
  const sent = await screen.findByText(/Test message sent from sam@example.com/);
  await waitFor(() => expect(sent.closest('[role="status"]')).toHaveFocus());
});

test('a test message that fails without a reason says what to do next, and trying again reuses its key', async () => {
  channelsApi.get.mockResolvedValue({ ...channel('email'), config: withChannel.channel });
  channelsApi.emailTestMessage.mockRejectedValueOnce(new Error('API 500')).mockResolvedValueOnce({ conversation_id: '66666666-6666-4666-8666-666666666666', message_id: '77777777-7777-4777-8777-777777777777', sent_to: 'sam@example.com' });
  show(EMAIL);
  fireEvent.click(await screen.findByRole('button', { name: 'Send yourself a test message' }));
  const alert = await screen.findByRole('alert');
  expect(alert).toHaveTextContent('The test message could not be sent. Check your connection and select Send yourself a test message again.');
  await waitFor(() => expect(alert).toHaveFocus());
  fireEvent.click(screen.getByRole('button', { name: 'Send yourself a test message' }));
  await screen.findByText(/Test message sent from sam@example.com/);
  const [[, first], [, second]] = channelsApi.emailTestMessage.mock.calls as [string, string][];
  expect(second).toBe(first);
});

test('before a support address is saved, the test button says what to do first instead of doing nothing', async () => {
  channelsApi.get.mockResolvedValue({ ...channel('email', { status: { state: 'not_connected', reason_code: null, message: null } }), config: null });
  channelsApi.email.mockResolvedValue({ ...withChannel, channel: null });
  show(EMAIL);
  fireEvent.click(await screen.findByRole('button', { name: 'Send yourself a test message' }));
  expect(await screen.findByRole('status', { name: '' })).toHaveTextContent('Save a support address first, then send the test message.');
  expect(channelsApi.emailTestMessage).not.toHaveBeenCalled();
});

test('without an inbound secret, a test message that arrived says the inbox works and what customer email still needs', async () => {
  const unsecured = { ...withChannel.channel, secret_set: false, secret_rotated_at: null };
  channelsApi.get.mockResolvedValue({ ...channel('email', { status: { state: 'needs_attention', reason_code: 'no_inbound_secret', message: null } }), config: unsecured });
  channelsApi.email.mockResolvedValue({ ...withChannel, channel: unsecured });
  channelsApi.emailTestMessage.mockResolvedValue({ conversation_id: '66666666-6666-4666-8666-666666666666', message_id: '77777777-7777-4777-8777-777777777777', sent_to: 'sam@example.com' });
  show(EMAIL);
  const notice = await screen.findByText(/inbound secret/, { selector: '.notice span' });
  expect(notice).not.toHaveTextContent('no mail can arrive');
  expect(notice).toHaveTextContent('Customer email sent to your support address cannot arrive yet');
  expect(notice).toHaveTextContent('A test message works without it.');
  fireEvent.click(await screen.findByRole('button', { name: 'Send yourself a test message' }));
  const sent = await screen.findByText(/Test message sent from sam@example.com/);
  expect(sent.closest('[role="status"]')).toHaveTextContent('Your inbox and replies work. Customer email arrives once your support mailbox forwards here with an inbound secret (below).');
});

test('the Connection tab opens the conversation its test message started, as the inbox action does, before any inbound secret', async () => {
  channelsApi.get.mockResolvedValue({ ...channel('email'), status: { ...channel('email').status, reason_code: 'no_inbound_secret' }, config: withChannel.channel });
  channelsApi.email.mockResolvedValue({ ...withChannel, channel: { ...withChannel.channel, secret_set: false } });
  channelsApi.emailTestMessage.mockResolvedValue({ conversation_id: '66666666-6666-4666-8666-666666666666', message_id: '77777777-7777-4777-8777-777777777777', sent_to: 'sam@example.com' });
  const navigate = show(EMAIL);
  fireEvent.click(await screen.findByRole('button', { name: 'Send yourself a test message' }));
  await waitFor(() => expect(navigate).toHaveBeenCalledWith('/conversations/66666666-6666-4666-8666-666666666666'));
});

const aiSlot = (slot: 'triage' | 'draft' | 'intake' | 'chat', change: Record<string, unknown> = {}) => ({ slot, source: 'server', provider_id: null, model: 'claude-haiku-5-5', fallback_model: null, effort: 'low',
  enabled: true, default_level: slot === 'triage' ? 'suggest' : 'off', automatic: false, auto_parts: [], active: true, off_reason: null, consented_by: null,
  consented_at: null, updated_by: null, updated_at: null, ...change });
const aiSettings = (slots = [aiSlot('triage'), aiSlot('draft')]) => ({ server: null, server_off: null, providers: [], slots, events: [], provider_limit: 5, can_store_keys: true,
  allow_private_base_urls: false, automatic: { per_day: 300, per_minute: 30, used_today: 0, paused_until: null, draft_per_day: 100, drafts_today: 0, drafts_paused_until: null, drafts_reserved_until: null, intake_per_day: 300, intake_today: 0, intake_paused_until: null },
  allowance: null, auto_triage: { applied: 0, undone: 0 }, auto_draft_estimate: { customer_messages: 12, draft_cost_micro_usd: null }, channels: [], source_consents: [] });
const levelItem = (slot: 'triage' | 'draft', change: Record<string, unknown> = {}) => ({ slot, level: null, effective_level: slot === 'triage' ? 'suggest' : 'off',
  source: 'workspace', off_reason: null, options: null, ...change });
const formLevels = (triage = {}, draft = {}) => ({ channel_id: FORM, scopes: [{ scope: '', slots: [levelItem('triage', triage), levelItem('draft', draft)] }] });

test('the AI tab of a channel sets what each feature does by itself there, over the workspace default', async () => {
  channelsApi.get.mockResolvedValue({ ...channel('web_form'), config: webFormConfig });
  aiApi.settings.mockResolvedValue(aiSettings());
  aiApi.channel.mockResolvedValue(formLevels());
  aiApi.setChannel.mockResolvedValue(formLevels({ level: 'off', effective_level: 'off', source: 'channel' }));
  show(FORM, { tab: 'ai' });
  const triage = await screen.findByRole('combobox', { name: 'Triage · Whole channel' });
  await waitFor(() => expect(within(triage).getByRole('option', { name: 'Workspace default (Suggest)' })).toBeInTheDocument());
  expect(within(screen.getByRole('combobox', { name: 'Reply drafts · Whole channel' })).queryByRole('option', { name: 'Auto' })).toBeNull();
  expect(screen.queryByRole('combobox', { name: /Intake/ })).toBeNull();
  fireEvent.change(triage, { target: { value: 'off' } });
  await waitFor(() => expect(aiApi.setChannel).toHaveBeenCalledWith(FORM, 'triage', { scope: '', level: 'off' }));
  expect(screen.queryByRole('dialog')).toBeNull();
});

test('raising drafts on a channel asks first with what it costs, as Built-in AI does', async () => {
  channelsApi.get.mockResolvedValue({ ...channel('web_form'), config: webFormConfig });
  aiApi.settings.mockResolvedValue(aiSettings());
  aiApi.channel.mockResolvedValue(formLevels());
  aiApi.setChannel.mockResolvedValue(formLevels({}, { level: 'suggest', effective_level: 'suggest', source: 'channel' }));
  show(FORM, { tab: 'ai' });
  const drafts = await screen.findByRole('combobox', { name: 'Reply drafts · Whole channel' });
  await waitFor(() => expect(aiApi.settings).toHaveBeenCalled());
  await screen.findByRole('option', { name: 'Workspace default (Off)' });
  fireEvent.change(drafts, { target: { value: 'suggest' } });
  const dialog = await screen.findByRole('dialog', { name: 'Write a draft for every customer message?' });
  expect(aiApi.setChannel).not.toHaveBeenCalled();
  fireEvent.click(within(dialog).getByRole('button', { name: 'Turn on' }));
  await waitFor(() => expect(aiApi.setChannel).toHaveBeenCalledWith(FORM, 'draft', { scope: '', level: 'suggest' }));
});

test('a feature the workspace has off is off on the channel and says so; an agent reads without changing', async () => {
  api.me.mockResolvedValue(me('agent'));
  channelsApi.get.mockResolvedValue({ ...channel('web_form'), config: webFormConfig });
  aiApi.settings.mockResolvedValue(aiSettings([aiSlot('triage', { enabled: false, default_level: 'off' }), aiSlot('draft')]));
  aiApi.channel.mockResolvedValue(formLevels({ level: 'auto', effective_level: 'off', source: 'channel', off_reason: 'workspace_off' }));
  show(FORM, { tab: 'ai' });
  expect(await screen.findByText('Off: Triage is off for the workspace.')).toBeInTheDocument();
  expect(screen.getByText('Only admins can change this.')).toBeInTheDocument();
  expect(screen.getByRole('combobox', { name: 'Triage · Whole channel' })).toBeDisabled();
  expect(screen.queryByRole('link', { name: 'Turn on' })).toBeNull();
});

test('following a workspace default that applies by itself asks first, as picking Auto does', async () => {
  channelsApi.get.mockResolvedValue({ ...channel('web_form'), config: webFormConfig });
  aiApi.settings.mockResolvedValue(aiSettings([aiSlot('triage', { default_level: 'auto', auto_parts: ['tags', 'priority'] }), aiSlot('draft')]));
  aiApi.channel.mockResolvedValue(formLevels({ level: 'off', effective_level: 'off', source: 'channel' }));
  aiApi.setChannel.mockResolvedValue(formLevels({ effective_level: 'auto' }));
  show(FORM, { tab: 'ai' });
  const triage = await screen.findByRole('combobox', { name: 'Triage · Whole channel' });
  await screen.findByRole('option', { name: 'Workspace default (Auto)' });
  fireEvent.change(triage, { target: { value: '' } });
  const dialog = await screen.findByRole('dialog', { name: 'Apply triage suggestions automatically?' });
  expect(aiApi.setChannel).not.toHaveBeenCalled();
  fireEvent.click(within(dialog).getByRole('button', { name: 'Turn on' }));
  await waitFor(() => expect(aiApi.setChannel).toHaveBeenCalledWith(FORM, 'triage', { scope: '', level: null }));
});

test('a channel of a type the web app has no screens for still opens: its name and state, AI and History, and Remove', async () => {
  const CHAT = '66666666-6666-4666-8666-666666666666';
  channelsApi.get.mockResolvedValue({ ...channel('email', { id: CHAT, type: 'line_oa', name: 'Line Shop', summary: '', capabilities: [] }), config: { account: 'shop' } });
  show(CHAT, {});
  expect(await screen.findByRole('heading', { name: 'Line Shop' })).toBeInTheDocument();
  expect(screen.getAllByRole('tab').map((tab) => tab.textContent)).toEqual(['AI', 'History']);
  expect(screen.getByRole('tab', { name: 'AI' })).toHaveAttribute('aria-selected', 'true');
  expect(screen.getByRole('button', { name: 'Remove channel' })).toBeInTheDocument();
  expect(screen.queryByText(/not supported|unknown/i)).not.toBeInTheDocument();
});

const ZALO = '77777777-7777-4777-8777-777777777777';
const zaloConfig = { oa_id: '4318002291772207', app_id: '1188200455', staff_user_ids: [], groups: {}, webhook_path: '/api/v1/channels/zalo/webhook', site_verification: null, verification_prefix_path: '/api/v1/channels/zalo/', verification_prefix_url: null, webhook_url: null,
  credentials: ['app_secret', 'oa_secret_key', 'access_token', 'refresh_token'].map((name) => ({ name, hint: null, set_at: null })) };
const zalo = (change: Record<string, unknown> = {}) => ({ ...channel('email', { id: ZALO, type: 'zalo', name: 'Hảo Đạt OA', summary: 'OA 4318…2207 · 0 groups linked', capabilities: ['threads'], is_default: true, processing_paused_at: null, ...change }),
  config: zaloConfig, settings: {}, effective_settings: {} });

test('a channel that can pause is paused from its page after a question, and only then', async () => {
  // Running when the page opens; paused once Pause reloads it.
  channelsApi.get.mockResolvedValueOnce(zalo()).mockResolvedValue(zalo({ processing_paused_at: '2026-10-31T07:05:00Z', paused_count: 0 }));
  channelsApi.list.mockResolvedValue({ items: [zalo()], types: [{ type: 'zalo', available: true, count: 1, default_channel_id: ZALO }] });
  channelsApi.update.mockResolvedValue(zalo({ processing_paused_at: '2026-10-31T07:05:00Z' }));
  show(ZALO);
  fireEvent.click(await screen.findByRole('button', { name: 'Pause processing' }));
  const ask = screen.getByRole('alertdialog', { name: 'Pause processing on Hảo Đạt OA?' });
  expect(within(ask).getByRole('button', { name: 'Cancel' })).toHaveFocus();
  fireEvent.click(within(ask).getByRole('button', { name: 'Cancel' }));
  expect(channelsApi.update).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole('button', { name: 'Pause processing' }));
  fireEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Pause processing' }));
  await waitFor(() => expect(channelsApi.update).toHaveBeenCalledWith(ZALO, { processing_paused: true }));
  // The button that did it is gone (it reads Resume now): focus goes to what it did.
  const note = (await screen.findByText(/Processing is paused since/)).closest('p');
  await waitFor(() => expect(note).toHaveFocus());
});

test('a paused channel says so, since when, and resumes without a question', async () => {
  // Paused when the page opens; running once Resume reloads it.
  channelsApi.get.mockResolvedValueOnce(zalo({ processing_paused_at: '2026-10-31T07:05:00Z', paused_count: 12 })).mockResolvedValue(zalo());
  channelsApi.list.mockResolvedValue({ items: [zalo()], types: [{ type: 'zalo', available: true, count: 1, default_channel_id: ZALO }] });
  channelsApi.update.mockResolvedValue(zalo());
  show(ZALO);
  expect(await screen.findByText('Processing paused')).toBeInTheDocument();
  expect(screen.getByText(/Processing is paused since/)).toBeInTheDocument();
  expect(screen.getByText(/12 messages are kept and handled in the order they came/)).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Pause processing' })).toBeNull();
  fireEvent.click(screen.getByRole('button', { name: 'Resume processing' }));
  await waitFor(() => expect(channelsApi.update).toHaveBeenCalledWith(ZALO, { processing_paused: false }));
  const note = (await screen.findByText(/Processing resumed/)).closest('p');
  await waitFor(() => expect(note).toHaveFocus());
});

test('a paused channel that is also off says to turn it on first, and offers no Resume', async () => {
  channelsApi.get.mockResolvedValue(zalo({ enabled: false, status: { state: 'off', reason_code: null, message: null }, processing_paused_at: '2026-10-31T07:05:00Z' }));
  channelsApi.list.mockResolvedValue({ items: [zalo()], types: [{ type: 'zalo', available: true, count: 1, default_channel_id: ZALO }] });
  show(ZALO);
  expect(await screen.findByText(/and the channel is also off\. Turn the channel on first/)).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: /Resume processing|Pause processing/ })).toBeNull();
});

test('the list shows a paused channel as paused; a channel that cannot pause offers no Pause', async () => {
  channelsApi.list.mockResolvedValue({ items: [zalo({ processing_paused_at: '2026-10-31T07:05:00Z', paused_count: 3 }), channel('email')], types: [...types(1, 0), { type: 'zalo', available: true, count: 1, default_channel_id: ZALO }] });
  show('');
  expect(await screen.findByText('Processing paused')).toBeInTheDocument();
  expect(screen.getByText('3 messages waiting')).toBeInTheDocument();
  cleanupAndShowEmail();
  expect(await screen.findByRole('heading', { name: 'Email' })).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Pause processing' })).toBeNull();
});

function cleanupAndShowEmail() {
  document.body.innerHTML = '';
  channelsApi.get.mockResolvedValue({ ...channel('email'), config: withChannel.channel });
  show(EMAIL);
}

test('a paused channel counts what it keeps again while its page is open, and an agent is told an admin resumes it', async () => {
  vi.useFakeTimers({ shouldAdvanceTime: true });
  try {
    api.me.mockResolvedValue(me('agent'));
    channelsApi.get.mockResolvedValueOnce(zalo({ processing_paused_at: '2026-10-31T07:05:00Z', paused_count: 1 })).mockResolvedValue(zalo({ processing_paused_at: '2026-10-31T07:05:00Z', paused_count: 5 }));
    channelsApi.list.mockResolvedValue({ items: [zalo()], types: [{ type: 'zalo', available: true, count: 1, default_channel_id: ZALO }] });
    show(ZALO);
    expect(await screen.findByText(/1 message is kept and handled in the order they came when an admin resumes processing/)).toBeInTheDocument();
    await vi.advanceTimersByTimeAsync(20_000);
    expect(await screen.findByText(/5 messages are kept/)).toBeInTheDocument();
  } finally {
    vi.useRealTimers();
  }
});

// Quiet by default: a field keeps its label and one short line; the how and why wait in a help tip that is
// part of the field's description.
const helpChatConfig = { channel_id: FORM, enabled: true, greeting: 'Hi!', suggestions: [], instructions: '', widget_origins: [], live: false };
const helpChat = () => channel('web_form', { type: 'help_chat', name: 'Help chat' });

test('the Answer live switch saves live and explains email continuation', async () => {
  channelsApi.get.mockResolvedValueOnce({ ...helpChat(), config: helpChatConfig }).mockResolvedValue({ ...helpChat(), config: { ...helpChatConfig, live: true } });
  channelsApi.update.mockResolvedValue({ ...helpChat(), config: { ...helpChatConfig, live: true } });
  show(FORM);
  const live = await screen.findByRole('switch', { name: 'Answer live on Help chat' });
  expect(live).not.toBeChecked();
  expect(live).toHaveAccessibleDescription('Reply in the chat while the visitor is on the page.');
  fireEvent.click(screen.getByRole('button', { name: 'About Answer live' }));
  expect(await screen.findByText(/A reply not seen in 2 minutes, or sent after the visitor leaves, goes by email\./)).toBeInTheDocument();
  fireEvent.click(live);
  await waitFor(() => expect(channelsApi.update).toHaveBeenCalledWith(FORM, { config: { live: true } }));
  expect(await screen.findByText('Saved')).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Undo' })).toBeInTheDocument();
  // The page reads the channel again: the switch stays on.
  await waitFor(() => expect(channelsApi.get).toHaveBeenCalledTimes(2));
  expect(screen.getByRole('switch', { name: 'Answer live on Help chat' })).toBeChecked();
});

test('with AI answers off, Answer live says the chat opens on Talk to a person', async () => {
  channelsApi.get.mockResolvedValue({ ...helpChat(), config: { ...helpChatConfig, live: true } });
  aiApi.settings.mockResolvedValue(aiSettings([aiSlot('chat', { enabled: false, active: false })]));
  show(FORM);
  expect(await screen.findByRole('switch', { name: 'Answer live on Help chat' })).toBeChecked();
  expect(await screen.findByText('AI answers are off: the chat opens on Talk to a person.')).toBeInTheDocument();
});

test('live without a working email channel says how to fix it', async () => {
  channelsApi.get.mockResolvedValue({ ...channel('web_form', { type: 'help_chat', name: 'Help chat', status: { state: 'needs_attention', reason_code: 'live_no_email', message: null } }),
    config: { ...helpChatConfig, live: true } });
  show(FORM);
  const notice = (await screen.findByText('Answer live is on, but no email channel can send: a visitor who leaves gets no reply.')).closest('.notice') as HTMLElement;
  expect(within(notice).getByRole('link', { name: 'Set up email' })).toHaveAttribute('href', '/settings/channels/new/email');
});

test('an agent sees Answer live but cannot change it, and is told why', async () => {
  api.me.mockResolvedValue(me('agent'));
  channelsApi.get.mockResolvedValue({ ...helpChat(), config: helpChatConfig });
  show(FORM);
  const live = await screen.findByRole('switch', { name: 'Answer live on Help chat' });
  expect(live).toBeDisabled();
  expect(live).toHaveAccessibleDescription(/Only admins can change channels\./);
});

test('a help chat\'s greeting and instructions keep one short line, and the explanation is in their tip', async () => {
  channelsApi.get.mockResolvedValue({ ...helpChat(), config: helpChatConfig });
  show(FORM);
  const greeting = await screen.findByRole('textbox', { name: 'Greeting' });
  expect(greeting).toHaveAccessibleDescription(/^Shown first when a chat starts\. 3 \/ 300 It shows under “AI assistant · answers from your help articles”\.$/);
  expect(screen.getByRole('button', { name: 'About Greeting' })).toBeInTheDocument();
  expect(screen.getByRole('textbox', { name: 'Extra instructions' }))
    .toHaveAccessibleDescription(/^Answers still come only from published articles\. 0 \/ 2,000 Instructions change how the AI answers; they cannot add facts\.$/);
  for (const line of document.querySelectorAll('small.muted-copy')) expect((line.firstChild?.textContent ?? '').length).toBeLessThanOrEqual(60);
});

test('a trailing space typed in a help chat\'s greeting is not a change: the text that would be saved is the saved text, so no bar and no question on leaving', async () => {
  channelsApi.get.mockResolvedValue({ ...helpChat(), config: helpChatConfig });
  show(FORM);
  const greeting = await screen.findByRole('textbox', { name: 'Greeting' });
  const saved = (greeting as HTMLTextAreaElement).value;
  fireEvent.change(greeting, { target: { value: `${saved} ` } });
  expect(screen.queryByRole('region', { name: 'Unsaved changes' })).toBeNull();
  fireEvent.change(greeting, { target: { value: `${saved} more` } });
  expect(screen.getByRole('region', { name: 'Unsaved changes' })).toBeInTheDocument();
});

test('the sites a help chat may embed in are one line, and the rule for writing them is in the tip', async () => {
  channelsApi.get.mockResolvedValue({ ...helpChat(), config: helpChatConfig });
  show(FORM, { tab: 'embed' });
  const origins = await screen.findByRole('textbox', { name: 'Sites that may embed the chat' });
  expect(origins).toHaveAccessibleDescription('One per line, like https://shop.example.com. Write each site exactly as the browser shows it. No path, no wildcard. At most 20.');
});

test('adding a help chat or a web form says in one line what its name is for, and when it stays empty in a tip', async () => {
  channelsApi.list.mockResolvedValue({ items: [], types: [{ type: 'help_chat', available: true, count: 0, default_channel_id: null }, ...types(0, 0)] });
  show('new/help_chat');
  expect(await screen.findByRole('textbox', { name: 'Name' })).toHaveAccessibleDescription('Names this chat in the inbox and in Settings. Leave it empty to number it.');
  cleanup();
  show('new/web_form');
  expect(await screen.findByRole('textbox', { name: 'Name' })).toHaveAccessibleDescription('Names this form in the inbox and in Settings. Leave it empty to number it.');
});


test('a name typed while adding a help chat or a web form counts for closing the tab, though the form has its own button', async () => {
  channelsApi.list.mockResolvedValue({ items: [], types: [{ type: 'help_chat', available: true, count: 0, default_channel_id: null }, ...types(0, 0)] });
  show('new/help_chat');
  fireEvent.change(await screen.findByRole('textbox', { name: 'Name' }), { target: { value: 'Shop chat' } });
  await waitFor(() => expect(window.dispatchEvent(new Event('beforeunload', { cancelable: true }))).toBe(false));
  cleanup();
  show('new/web_form');
  fireEvent.change(await screen.findByRole('textbox', { name: 'Name' }), { target: { value: 'Contact form' } });
  await waitFor(() => expect(window.dispatchEvent(new Event('beforeunload', { cancelable: true }))).toBe(false));
});


test('a single space typed while adding a help chat is not text: nothing is asked on the way out', async () => {
  channelsApi.list.mockResolvedValue({ items: [], types: [{ type: 'help_chat', available: true, count: 0, default_channel_id: null }, ...types(0, 0)] });
  show('new/help_chat');
  fireEvent.change(await screen.findByRole('textbox', { name: 'Greeting' }), { target: { value: ' ' } });
  fireEvent.change(screen.getByRole('textbox', { name: 'Extra instructions' }), { target: { value: '  ' } });
  expect(window.dispatchEvent(new Event('beforeunload', { cancelable: true }))).toBe(true);
});


test('a channel tab left with text typed in it keeps the text and the bar: the panel stays, hidden, and comes back as it was', async () => {
  channelsApi.get.mockResolvedValue({ ...channel('web_form', { enabled: false }), config: { ...webFormConfig, enabled: false } });
  channelsApi.events.mockResolvedValue({ items: [], next_cursor: null });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const page = (tab: 'embed' | 'history') => <QueryClientProvider client={client}><ChannelsRoute path={FORM} search={{ tab }} navigate={vi.fn()} /></QueryClientProvider>;
  const view = render(page('embed'));
  fireEvent.change(await screen.findByRole('textbox', { name: /Allowed origins/i }), { target: { value: 'https://typed.example.com' } });
  expect(screen.getByRole('region', { name: 'Unsaved changes' })).toBeInTheDocument();
  view.rerender(page('history'));
  expect(screen.queryByRole('textbox', { name: /Allowed origins/i })).toBeNull();
  expect(screen.getByRole('region', { name: 'Unsaved changes' })).toBeInTheDocument();
  expect(window.dispatchEvent(new Event('beforeunload', { cancelable: true }))).toBe(false);
  view.rerender(page('embed'));
  expect(screen.getByRole('textbox', { name: /Allowed origins/i })).toHaveValue('https://typed.example.com');
});


test('text typed on one channel never reaches another: going to channel B shows B\'s own text with no bar, and Save on B sends nothing of A\'s', async () => {
  const A = '66666666-6666-4666-8666-666666666666';
  const B = '77777777-7777-4777-8777-777777777777';
  const chat = (id: string, name: string) => ({ ...channel('web_form', { id, type: 'help_chat', name }), config: { ...helpChatConfig, channel_id: id, greeting: '' } });
  channelsApi.get.mockImplementation((id: string) => Promise.resolve(id === A ? chat(A, 'Chat A') : chat(B, 'Chat B')));
  channelsApi.update.mockResolvedValue(chat(B, 'Chat B'));
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const page = (id: string) => <QueryClientProvider client={client}><ChannelsRoute path={id} search={{ tab: 'setup' }} navigate={vi.fn()} /></QueryClientProvider>;
  // B was opened before, so its page can draw at once, as it does when it is reached through an \"Open\" link.
  client.setQueryData(['channel', B], chat(B, 'Chat B'));
  const view = render(page(A));
  fireEvent.change(await screen.findByRole('textbox', { name: 'Greeting' }), { target: { value: 'Typed for A' } });
  expect(screen.getByRole('region', { name: 'Unsaved changes' })).toBeInTheDocument();
  view.rerender(page(B));
  await screen.findByRole('heading', { name: 'Chat B' });
  expect(screen.getByRole('textbox', { name: 'Greeting' })).toHaveValue('');
  expect(screen.queryByRole('region', { name: 'Unsaved changes' })).toBeNull();
  fireEvent.change(screen.getByRole('textbox', { name: 'Greeting' }), { target: { value: 'Typed for B' } });
  fireEvent.click(await screen.findByRole('button', { name: 'Save' }));
  await waitFor(() => expect(channelsApi.update).toHaveBeenCalledTimes(1));
  expect(channelsApi.update).toHaveBeenCalledWith(B, { config: expect.objectContaining({ greeting: 'Typed for B' }) });
  expect(JSON.stringify(channelsApi.update.mock.calls)).not.toContain('Typed for A');
});


const PRIMARY_CENTER = 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa';
const HARDWARE_CENTER = 'bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb';
const helpCenter = (id: string, name: string, primary: boolean) => ({
  id, name, handle: primary ? null : 'hardware', primary, enabled: true, title: name, locale: 'en', require_approval: false, show_tags: false,
  content_version: 1, updated_at: null, url: primary ? 'https://desk.example.com/help/beta-desk' : 'https://desk.example.com/help/beta-desk/hardware',
});

test('a web form of a workspace with two help centers chooses the one it serves; the primary is sent as null', async () => {
  helpCentersApi.list.mockResolvedValue({ help_centers: [helpCenter(PRIMARY_CENTER, 'Main answers', true), helpCenter(HARDWARE_CENTER, 'Hardware', false)], limit: 20 });
  channelsApi.get.mockResolvedValue({ ...channel('web_form', { help_center_id: null, help_center_name: 'Main answers' }), config: webFormConfig });
  channelsApi.update.mockResolvedValue({ ...channel('web_form', { help_center_id: HARDWARE_CENTER, help_center_name: 'Hardware' }), config: webFormConfig });
  show(FORM);
  const select = await screen.findByRole('combobox', { name: 'Help center' });
  expect(select).toHaveDisplayValue('Main answers');
  expect(select).toHaveAccessibleDescription(/^Conversations it opens are marked with this help center\./);
  expect(screen.getByRole('button', { name: 'About Help center' })).toHaveAccessibleDescription('A help chat answers only from the articles of the help center it serves.');
  expect(within(select).getAllByRole('option').map((option) => option.textContent)).toEqual(['Main answers', 'Hardware']);
  fireEvent.change(select, { target: { value: HARDWARE_CENTER } });
  await waitFor(() => expect(channelsApi.update).toHaveBeenCalledWith(FORM, { help_center_id: HARDWARE_CENTER }));
  fireEvent.change(select, { target: { value: PRIMARY_CENTER } });
  await waitFor(() => expect(channelsApi.update).toHaveBeenCalledWith(FORM, { help_center_id: null }));
});

test('a workspace with one help center, and a channel that serves none, have no help center to choose', async () => {
  helpCentersApi.list.mockResolvedValue({ help_centers: [helpCenter(PRIMARY_CENTER, 'Main answers', true)], limit: 20 });
  channelsApi.get.mockResolvedValue({ ...channel('web_form', { help_center_id: null, help_center_name: 'Main answers' }), config: webFormConfig });
  show(FORM);
  await screen.findByRole('textbox', { name: 'Name' });
  await waitFor(() => expect(helpCentersApi.list).toHaveBeenCalled());
  expect(screen.queryByRole('combobox', { name: 'Help center' })).toBeNull();
  cleanup();
  helpCentersApi.list.mockClear();
  channelsApi.get.mockResolvedValue({ ...channel('email', { help_center_id: null, help_center_name: null }), config: withChannel.channel });
  show(EMAIL);
  await screen.findByRole('textbox', { name: 'Name' });
  expect(screen.queryByRole('combobox', { name: 'Help center' })).toBeNull();
  expect(helpCentersApi.list).not.toHaveBeenCalled();
});
