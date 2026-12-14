import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, expect, test, vi } from 'vitest';
import type { HelpChatSetup } from '../../api/help-chat';
import { permissionsOf, rolesOf } from '../../test-roles';
import { HelpChatRoute } from './home';

// Settings → Help chat (#405): the page a person opens from the Settings menu, with the switch that turns the chat on
// for customers, the rows that say what they see, and the test chat beside them.

const mocks = vi.hoisted(() => ({
  api: { me: vi.fn(), config: vi.fn(), channelCounts: vi.fn(), billing: vi.fn() },
  helpChatApi: { get: vi.fn(), setLive: vi.fn() },
  channelsApi: { create: vi.fn(), update: vi.fn(), remove: vi.fn(), events: vi.fn(), get: vi.fn() },
  aiApi: { chatPreview: vi.fn(), channel: vi.fn(), settings: vi.fn() },
}));
vi.mock('../../api/client', async (original) => ({ ...(await original<object>()), api: mocks.api }));
vi.mock('../../api/help-chat', () => ({ helpChatApi: mocks.helpChatApi }));
vi.mock('../../api/channels', async (original) => ({ ...(await original<object>()), channelsApi: mocks.channelsApi }));
vi.mock('../../api/ai', async (original) => ({ ...(await original<object>()), aiApi: mocks.aiApi }));
const { api, helpChatApi, channelsApi, aiApi } = mocks;

const CHAT = '88888888-8888-4888-8888-888888888888';
const OTHER = '99999999-9999-4999-8999-999999999999';
const CENTER = 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa';
const me = (role: 'admin' | 'agent') => ({
  agent: { id: '11111111-1111-4111-8111-111111111111', email: 'sam@example.com', display_name: 'Sam', roles: rolesOf(role), timezone_override: null, public_name: null }, permissions: permissionsOf(role),
  workspace: { id: '22222222-2222-4222-8222-222222222222', slug: 'acme', name: 'Acme', timezone: 'UTC' }, timezone: 'UTC', plan: null,
});
const config = { channel_id: CHAT, enabled: true, greeting: 'Hello from Acme', suggestions: ['Where is my order?'], instructions: '', widget_origins: [], live: false };
const chatChannel = (change: Record<string, unknown> = {}, configChange: Partial<typeof config> = {}) => ({
  id: CHAT, type: 'help_chat', name: 'Help chat', enabled: true, is_default: true, status: { state: 'working', reason_code: null, message: null }, summary: '',
  capabilities: [], held_count: 0, unsent_count: 0, last_inbound_at: null, created_at: '2026-11-01T08:00:00Z', updated_at: '2026-11-01T08:00:00Z',
  config: { ...config, ...configChange }, ...change,
}) as unknown as NonNullable<HelpChatSetup['channel']>;
// A new workspace: published articles, the help center still off, AI chat off, no help chat yet.
const setupOf = (change: Partial<HelpChatSetup> = {}): HelpChatSetup => ({
  live: false, channel: null, channels: [],
  help_center: { id: CENTER, name: 'Acme Help', enabled: false, url: 'https://help.acme.test/', locale: 'en', languages: ['en'] },
  articles: 12,
  ai: { active: false, source: 'server', label: 'Colliedesk AI', model: 'claude-sonnet', off_reason: null, settings_url: '/settings/ai#ai-chat-provider' },
  defaults: { greeting: 'Hi! Ask anything about Acme Help.', suggestions: ['How do I reset my password?', 'Where is my order?'] },
  blockers: [], ...change,
});
const liveSetup = (change: Partial<HelpChatSetup> = {}) => setupOf({ live: true, channel: chatChannel(),
  channels: [{ id: CHAT, name: 'Help chat', enabled: true, is_default: true, help_center_name: 'Acme Help' }],
  help_center: { ...setupOf().help_center, enabled: true }, ai: { ...setupOf().ai, active: true }, ...change });
const unchanged = { channel_id: CHAT, channel_created: false, channel_turned_on: false, channel_turned_off: false, ai_chat_turned_on: false, ai_chat_turned_off: false,
  help_center_turned_on: false, help_center_turned_off: false };
const preview = (change: Record<string, unknown> = {}) => ({ answered_by: { label: 'Colliedesk AI', model: 'claude-sonnet' }, answer: 'Open **Settings** and choose Reset [#12].',
  status: 'answered', sources: [{ number: 12, title: 'Reset your password', folder: 'Account' }], redacted: false, whole: true, articles: 12, took_ms: 1400, ...change });

beforeEach(() => {
  vi.clearAllMocks();
  api.me.mockResolvedValue(me('admin'));
  api.config.mockResolvedValue({ billing: { enabled: false }, cloud_sign_in: { enabled: false, publishable_key: null }, product_analytics: { enabled: false, key: null, host: null, realm: null } });
  api.channelCounts.mockResolvedValue({ items: [], types: [] });
  channelsApi.events.mockResolvedValue({ items: [], next_cursor: null });
});

function show(setup: HelpChatSetup | Error, channel?: string) {
  if (setup instanceof Error) helpChatApi.get.mockRejectedValue(setup); else helpChatApi.get.mockResolvedValue(setup);
  const navigate = vi.fn();
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}><HelpChatRoute channel={channel} navigate={navigate} /></QueryClientProvider>);
  return navigate;
}
const theSwitch = () => screen.findByRole('switch', { name: 'Customers can chat' });

test('a new workspace sees the chat off, what turning it on also changes, every row with its value, and the test chat beside them', async () => {
  show(setupOf());
  const control = await theSwitch();
  expect(control).not.toBeChecked();
  expect(control).toBeEnabled();
  expect(control).toHaveAccessibleDescription(/Off Customers see no chat yet/);
  expect(screen.getByText('Turning this on also turns on AI chat and publishes your help center: 12 articles go online.')).toHaveAttribute('data-quiet', 'consequence');
  expect(screen.getByRole('link', { name: /Help chat/, current: 'page' })).toHaveAttribute('href', '/settings/help-chat');
  const rows = screen.getByRole('region', { name: 'Setup' });
  expect(within(rows).getByRole('link', { name: /^Who sees it Anyone who opens Acme Help/ })).toHaveAttribute('href', '/knowledge/settings#help-center-heading');
  expect(within(rows).getByRole('button', { name: /^Where Chat page on the help center$/ })).toHaveAttribute('aria-expanded', 'false');
  expect(within(rows).getByRole('button', { name: /^Introduces itself “Hi! Ask anything about Acme Help\.” · 2 questions$/ })).toBeInTheDocument();
  expect(within(rows).getByRole('link', { name: /^Uses 12 published articles from Acme Help, change in Knowledge base$/ })).toHaveAttribute('href', '/knowledge');
  expect(within(rows).getByRole('button', { name: /^Follows No extra instructions$/ })).toBeInTheDocument();
  expect(within(rows).getByRole('button', { name: /^Hands over Talk to a person opens a conversation$/ })).toBeInTheDocument();
  expect(within(rows).getByRole('link', { name: /^AI Colliedesk AI · claude-sonnet, change in AI & agents$/ })).toHaveAttribute('href', '/settings/ai#ai-chat-provider');
  const pane = screen.getByRole('complementary', { name: 'Test chat' });
  expect(within(pane).getByText('AI assistant · answers from Acme Help’s help articles')).toBeInTheDocument();
  expect(within(pane).getByText('Hi! Ask anything about Acme Help.', { selector: '.chat-bubble p' })).toBeInTheDocument();
  expect(within(within(pane).getByRole('group', { name: 'Suggested questions' })).getAllByRole('button').map((chip) => chip.textContent))
    .toEqual(['How do I reset my password?', 'Where is my order?']);
  expect(within(pane).getByText('Not counted as customer answers · uses the AI chat budget')).toBeInTheDocument();
  // A help chat not added yet has nothing more to show: no This chat, no picker.
  expect(screen.queryByRole('region', { name: 'This chat' })).toBeNull();
  expect(screen.queryByRole('combobox', { name: 'Chat' })).toBeNull();
});

test('turning the chat on is one call that says it is live, and Undo puts back what it turned on', async () => {
  const created = liveSetup();
  helpChatApi.setLive.mockResolvedValueOnce({ setup: created, changed: { ...unchanged, channel_created: true, channel_turned_on: true, ai_chat_turned_on: true, help_center_turned_on: true } })
    .mockResolvedValueOnce({ setup: setupOf({ channel: chatChannel({ enabled: false }) }), changed: { ...unchanged, channel_turned_off: true, ai_chat_turned_off: true, help_center_turned_off: true } });
  show(setupOf());
  fireEvent.click(await theSwitch());
  await waitFor(() => expect(helpChatApi.setLive).toHaveBeenCalledWith({ live: true }));
  expect(await screen.findByText('Help chat is live')).toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Undo' }));
  await waitFor(() => expect(helpChatApi.setLive).toHaveBeenLastCalledWith({ live: false,
    restore: { ...unchanged, channel_created: true, channel_turned_on: true, ai_chat_turned_on: true, help_center_turned_on: true } }));
  expect(helpChatApi.setLive).toHaveBeenCalledTimes(2);
});

test('a live chat says where it is with the way to the chat page; the same switch pauses it, and Undo turns it back on', async () => {
  helpChatApi.setLive.mockResolvedValue({ setup: liveSetup({ live: false, channel: chatChannel({ enabled: false }) }), changed: { ...unchanged, channel_turned_off: true } });
  show(liveSetup(), CHAT);
  const control = await theSwitch();
  expect(control).toBeChecked();
  expect(control).toHaveAccessibleDescription(/Live On Acme Help/);
  expect(screen.getByRole('link', { name: 'Open the chat page ↗' })).toHaveAttribute('href', 'https://help.acme.test/chat');
  expect(screen.queryByText(/Turning this on also/)).toBeNull();
  fireEvent.click(control);
  await waitFor(() => expect(helpChatApi.setLive).toHaveBeenCalledWith({ live: false, channel_id: CHAT }));
  expect(await screen.findByText('Help chat is paused')).toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Undo' }));
  await waitFor(() => expect(helpChatApi.setLive).toHaveBeenLastCalledWith({ live: true, channel_id: CHAT }));
});

test('each Off says why customers see no chat, and the switch fixes it: paused, AI chat off, help center turned off later', async () => {
  show(liveSetup({ live: false, channel: chatChannel({ enabled: false }) }), CHAT);
  expect(await theSwitch()).toHaveAccessibleDescription(/Paused Customers see no chat$/);
  cleanup();
  show(liveSetup({ live: false, ai: { ...setupOf().ai, active: false } }), CHAT);
  expect(await theSwitch()).toHaveAccessibleDescription(/Off AI chat is off, so customers see no chat/);
  expect(screen.getByText('Turning this on also turns on AI chat for this workspace.')).toBeInTheDocument();
  cleanup();
  show(liveSetup({ live: false, help_center: { ...setupOf().help_center, enabled: false } }), CHAT);
  expect(await theSwitch()).toHaveAccessibleDescription(/Off Your help center is off, so customers see no chat/);
  expect(screen.getByText('Turning this on also publishes your help center: 12 articles go online.')).toBeInTheDocument();
});

test('with no published article the banner names the one thing to do, the switch waits, and the content row says more is needed', async () => {
  show(setupOf({ articles: 0, defaults: { greeting: 'Hi!', suggestions: [] },
    blockers: [{ code: 'no_articles', message: 'Publish an article first.', fix: 'write_article' }] }));
  const control = await theSwitch();
  expect(control).toBeDisabled();
  expect(control).toHaveAccessibleDescription(/Publish an article first: the chat answers only from published articles\./);
  expect(screen.getByRole('link', { name: 'Write an article' })).toHaveAttribute('href', '/knowledge/new');
  expect(screen.getByRole('link', { name: /^Uses No published articles More content required/ })).toBeInTheDocument();
  expect(screen.getByText('Publish an article and the test chat answers from it.')).toBeInTheDocument();
  expect(screen.getByRole('textbox', { name: 'Ask as a customer would' })).toBeDisabled();
  expect(screen.getByRole('button', { name: /^Introduces itself “Hi!” · no questions$/ })).toBeInTheDocument();
});

test.each([
  ['provider', 'Choose an AI provider for AI chat to turn the chat on.', 'No AI provider chosen'],
  ['operator', 'This server has no AI model. Ask whoever runs it to add one.', 'No AI model on this server'],
  ['server_off', 'Whoever runs this server turned AI chat off.', 'Turned off on this server'],
] as const)('with no AI model (%s) the banner says what fixes it and the AI row says why', async (fix, line, value) => {
  show(setupOf({ ai: { ...setupOf().ai, source: 'none', label: null, model: null }, blockers: [{ code: 'no_ai_model', message: 'No AI.', fix }] }));
  expect(await theSwitch()).toBeDisabled();
  const banner = screen.getByText(line).closest('.notice') as HTMLElement;
  if (fix === 'provider') expect(within(banner).getByRole('link', { name: 'Choose a provider' })).toHaveAttribute('href', '/settings/ai#ai-chat-provider');
  if (fix === 'operator') expect(within(banner).getByRole('link', { name: 'How it’s set up ↗' })).toHaveAttribute('href', expect.stringContaining('docs/self-host/'));
  if (fix !== 'provider') {
    fireEvent.click(within(banner).getByRole('button', { name: 'Answer live without AI' }));
    await waitFor(() => expect(screen.getByRole('switch', { name: 'Answer live on Help chat' })).toHaveFocus());
    expect(screen.getByRole('button', { name: /^Hands over/ })).toHaveAttribute('aria-expanded', 'true');
  }
  expect(screen.getByRole('link', { name: new RegExp(`^AI ${value}`) })).toBeInTheDocument();
  expect(screen.getByText('No AI model to test with yet.')).toBeInTheDocument();
  expect(screen.queryByText('Not counted as customer answers · uses the AI chat budget')).toBeNull();
});

test('a switch that could not save says so and goes back; a missing permission names it', async () => {
  const { PermissionError } = await import('../../api/client');
  helpChatApi.setLive.mockRejectedValueOnce(new Error('API 500')).mockRejectedValueOnce(new PermissionError('This needs help_center:update: ask an admin.'));
  show(setupOf());
  fireEvent.click(await theSwitch());
  expect(await screen.findByRole('alert')).toHaveTextContent('Couldn’t turn the chat on. Try again.');
  expect(await theSwitch()).not.toBeChecked();
  fireEvent.click(await theSwitch());
  expect(await screen.findByText('This needs help_center:update: ask an admin.')).toBeInTheDocument();
});

test('an agent reads every value but cannot turn the chat on, and is told why', async () => {
  api.me.mockResolvedValue(me('agent'));
  show(liveSetup({ live: false, channel: chatChannel({ enabled: false }, { instructions: 'Be brief.' }) }), CHAT);
  const control = await theSwitch();
  expect(control).toBeDisabled();
  expect(control).toHaveAccessibleDescription(/Only admins can turn the help chat on or pause it\./);
  expect(screen.queryByText(/Turning this on also/)).toBeNull();
  fireEvent.click(screen.getByRole('button', { name: /^Follows “Be brief\.”$/ }));
  expect(screen.queryByRole('textbox', { name: 'Extra instructions' })).toBeNull();
  expect(screen.getByText('Be brief.', { selector: 'dd' })).toBeInTheDocument();
  // The test chat is anyone's who may ask the AI.
  expect(screen.getByRole('textbox', { name: 'Ask as a customer would' })).toBeEnabled();
});

test('the test chat answers as the customer sees it, and Yes, No and Talk to a person send nothing', async () => {
  aiApi.chatPreview.mockResolvedValue(preview());
  show(liveSetup(), CHAT);
  const pane = await screen.findByRole('complementary', { name: 'Test chat' });
  fireEvent.change(within(pane).getByRole('textbox', { name: 'Ask as a customer would' }), { target: { value: 'How do I reset?' } });
  fireEvent.click(within(pane).getByRole('button', { name: 'Ask' }));
  await waitFor(() => expect(within(pane).getByText('Settings', { selector: 'strong' })).toBeInTheDocument());
  expect(aiApi.chatPreview).toHaveBeenCalledWith('How do I reset?', expect.any(String), { channel: CHAT, locale: undefined });
  expect(pane.querySelector('[role="tabpanel"]')?.textContent).not.toContain('**');
  expect(pane.textContent).toContain('[1]');
  const sources = within(pane).getByRole('list', { name: 'Learn more in these articles' });
  // The article opens on the help center as the team's preview, not counted as a reader's view.
  const source = within(sources).getByRole('link', { name: /Reset your password/ });
  expect(source).toHaveAttribute('href', 'https://help.acme.test/a/12?colliedesk_team=1');
  expect(source).toHaveAttribute('rel', 'noopener');
  const calls = aiApi.chatPreview.mock.calls.length + helpChatApi.setLive.mock.calls.length + channelsApi.update.mock.calls.length;
  fireEvent.click(within(pane).getByRole('button', { name: 'Yes' }));
  expect(within(pane).getByRole('button', { name: 'Yes' })).toHaveAttribute('aria-pressed', 'true');
  fireEvent.click(within(pane).getByRole('button', { name: 'Talk to a person' }));
  expect(within(pane).getByText('In a test, nothing is sent and no rating is kept.')).toBeInTheDocument();
  expect(aiApi.chatPreview.mock.calls.length + helpChatApi.setLive.mock.calls.length + channelsApi.update.mock.calls.length).toBe(calls);
  // What the AI did: the steps of the answer, from the answer itself.
  fireEvent.click(within(pane).getByRole('tab', { name: 'What the AI did' }));
  const log = within(pane).getByRole('tabpanel', { name: 'What the AI did' });
  expect([...log.querySelectorAll('.hc-steps li')].map((step) => step.textContent)).toEqual(['Read the whole help center · 12 articles',
    'Answered with Colliedesk AI · claude-sonnet', 'Cited 1 article: Reset your password', 'Answered in 1.4 s']);
});

test('a test answer with no source, one past the limit and one the AI did not write each say so; Try again asks again', async () => {
  const { ConflictError } = await import('../../api/client');
  aiApi.chatPreview.mockResolvedValueOnce(preview({ status: 'no_source', answer: '', sources: [] }))
    .mockRejectedValueOnce(new Error('API 502')).mockResolvedValueOnce(preview({ status: 'over_limit', answer: '' }))
    .mockRejectedValueOnce(new ConflictError('No AI.', { code: 'no_ai_model' }));
  show(liveSetup(), CHAT);
  const pane = await screen.findByRole('complementary', { name: 'Test chat' });
  const ask = async (text: string) => {
    fireEvent.change(within(pane).getByRole('textbox', { name: 'Ask as a customer would' }), { target: { value: text } });
    fireEvent.keyDown(within(pane).getByRole('textbox', { name: 'Ask as a customer would' }), { key: 'Enter' });
    await waitFor(() => expect(within(pane).getByRole('button', { name: 'Ask' })).toBeInTheDocument());
  };
  await ask('Unknown?');
  expect(await within(pane).findByText('No article covers this yet.')).toBeInTheDocument();
  expect(within(pane).getByText('Customers see Talk to a person here.')).toBeInTheDocument();
  await ask('Fails?');
  const failed = await within(pane).findByRole('alert');
  expect(failed).toHaveTextContent('The AI did not answer.');
  fireEvent.click(within(failed).getByRole('button', { name: 'Try again' }));
  expect(await within(pane).findByText('Paused by this month’s limit: customers see these articles and Talk to a person.')).toBeInTheDocument();
  expect(aiApi.chatPreview.mock.calls[2]![0]).toBe('Fails?');
  await ask('No model?');
  expect(await within(pane).findByText('No AI model to test with yet.')).toBeInTheDocument();
});

test('a help center in several languages tests in the one chosen, and a provider of its own bills the test', async () => {
  aiApi.chatPreview.mockResolvedValue(preview());
  show(liveSetup({ help_center: { ...liveSetup().help_center, languages: ['en', 'de'] }, ai: { ...liveSetup().ai, source: 'provider', label: 'Our OpenAI' } }), CHAT);
  const pane = await screen.findByRole('complementary', { name: 'Test chat' });
  const language = within(pane).getByRole('combobox', { name: 'Testing as' });
  expect(within(language).getAllByRole('option').map((option) => option.textContent)).toEqual(['English', 'Deutsch']);
  fireEvent.change(language, { target: { value: 'de' } });
  fireEvent.click(within(pane).getByRole('button', { name: 'Where is my order?' }));
  await waitFor(() => expect(aiApi.chatPreview).toHaveBeenCalledWith('Where is my order?', expect.any(String), { channel: CHAT, locale: 'de' }));
  expect(within(pane).getByText('Your AI provider bills test answers.')).toBeInTheDocument();
});

test('before the workspace has a help chat, one Save of the greeting and the instructions adds one, off, and saves both to it', async () => {
  channelsApi.create.mockResolvedValue(chatChannel({ enabled: false }));
  channelsApi.update.mockResolvedValue(chatChannel({ enabled: false }));
  show(setupOf());
  fireEvent.click(await screen.findByRole('button', { name: /^Introduces itself/ }));
  const greeting = await screen.findByRole('textbox', { name: 'Greeting' });
  await waitFor(() => expect(greeting).toHaveFocus());
  fireEvent.change(greeting, { target: { value: 'Welcome to Acme' } });
  expect(screen.getByText('Testing saved settings. Save to test your changes.')).toHaveAttribute('data-quiet', 'state');
  fireEvent.click(screen.getByRole('button', { name: /^Follows/ }));
  fireEvent.change(screen.getByRole('textbox', { name: 'Extra instructions' }), { target: { value: 'Be brief.' } });
  fireEvent.click(screen.getByRole('button', { name: 'Save' }));
  await waitFor(() => expect(channelsApi.update).toHaveBeenCalledTimes(2));
  expect(channelsApi.create).toHaveBeenCalledTimes(1);
  expect(channelsApi.create).toHaveBeenCalledWith({ type: 'help_chat', enabled: false,
    config: { greeting: 'Hi! Ask anything about Acme Help.', suggestions: ['How do I reset my password?', 'Where is my order?'] } }, expect.any(String));
  expect(channelsApi.update).toHaveBeenCalledWith(CHAT, { config: expect.objectContaining({ greeting: 'Welcome to Acme' }) });
  expect(channelsApi.update).toHaveBeenCalledWith(CHAT, { config: { instructions: 'Be brief.' } });
});

test('a help chat with no questions of its own offers the ones written from the articles, which Use these saves', async () => {
  channelsApi.update.mockResolvedValue(chatChannel());
  show(liveSetup({ channel: chatChannel({}, { suggestions: [] }) }), CHAT);
  const pane = await screen.findByRole('complementary', { name: 'Test chat' });
  expect(within(pane).getByText('Written from your articles · not saved yet')).toBeInTheDocument();
  fireEvent.click(within(pane).getByRole('button', { name: 'Use these' }));
  await waitFor(() => expect(channelsApi.update).toHaveBeenCalledWith(CHAT, { config: { suggestions: ['How do I reset my password?', 'Where is my order?'] } }));
});

test('two help chats are picked by name and state, and another is added off from the same page', async () => {
  channelsApi.create.mockResolvedValue({ ...chatChannel({ id: OTHER, enabled: false }) });
  const two = liveSetup({ channels: [{ id: CHAT, name: 'Help chat', enabled: true, is_default: true, help_center_name: 'Acme Help' },
    { id: OTHER, name: 'Shop chat for the storefront, the wholesale portal and the old domain', enabled: false, is_default: false, help_center_name: 'Acme Help' }] });
  const navigate = show(two, CHAT);
  const pick = await screen.findByRole('combobox', { name: 'Chat' });
  expect(within(pick).getAllByRole('option').map((option) => option.textContent)).toEqual(['Help chat — Live', 'Shop chat for the storefront, the wholesale portal and the old domain — Paused']);
  fireEvent.change(pick, { target: { value: OTHER } });
  expect(navigate).toHaveBeenCalledWith(`/settings/help-chat?channel=${OTHER}`, true);
  fireEvent.click(screen.getAllByRole('button', { name: 'Add another help chat' })[0]!);
  await waitFor(() => expect(navigate).toHaveBeenLastCalledWith(`/settings/help-chat?channel=${OTHER}`, true));
  expect(channelsApi.create).toHaveBeenCalledWith(expect.objectContaining({ type: 'help_chat', enabled: false }), expect.any(String));
});

test('a help chat the address names that is not there says so and shows the default one; one that failed to load offers Try again', async () => {
  const { NotFoundError } = await import('../../api/client');
  const navigate = show(new NotFoundError(), OTHER);
  await waitFor(() => expect(navigate).toHaveBeenCalledWith('/settings/help-chat', true));
  cleanup();
  show(new Error('API 500'));
  // A failed read is asked again twice before the page says so.
  const alert = await screen.findByRole('alert', {}, { timeout: 5000 });
  expect(alert).toHaveTextContent('Help chat settings could not be loaded.');
  helpChatApi.get.mockResolvedValue(setupOf());
  fireEvent.click(within(alert).getByRole('button', { name: 'Try again' }));
  expect(await theSwitch()).toBeInTheDocument();
});

test('This chat keeps what the old channel page had: the name, the history once opened, and Remove after a question', async () => {
  channelsApi.remove.mockResolvedValue(undefined);
  const navigate = show(liveSetup(), CHAT);
  const more = await screen.findByRole('region', { name: 'This chat' });
  expect(channelsApi.events).not.toHaveBeenCalled();
  fireEvent.click(within(more).getByRole('button', { name: /^History/ }));
  await waitFor(() => expect(channelsApi.events).toHaveBeenCalledWith(CHAT, undefined));
  fireEvent.click(within(more).getByRole('button', { name: 'Remove help chat' }));
  const dialog = await screen.findByRole('alertdialog', { name: 'Remove Help chat?' });
  fireEvent.click(within(dialog).getByRole('button', { name: 'Yes, remove' }));
  await waitFor(() => expect(channelsApi.remove).toHaveBeenCalledWith(CHAT));
  await waitFor(() => expect(navigate).toHaveBeenCalledWith('/settings/help-chat', true));
  await act(async () => {});
});

test('each helper line keeps to 60 characters; the longer ones are states or consequences', async () => {
  show(setupOf());
  await theSwitch();
  for (const line of document.querySelectorAll('.muted-copy, .hc-test-note, .hc-test-foot > span:first-child')) {
    if (line.closest('[data-quiet]')) continue;
    expect((line.firstChild?.textContent ?? '').length, line.textContent ?? '').toBeLessThanOrEqual(60);
  }
});

// A blocker keeps a chat from going live, never from pausing: a live chat whose last article left the AI is still on
// for customers, and its switch must still turn it off (adr FE1).
test('a live chat with a blocker can still be paused', async () => {
  helpChatApi.setLive.mockResolvedValue({ setup: liveSetup({ live: false, channel: chatChannel({ enabled: false }) }), changed: { ...unchanged, channel_turned_off: true } });
  show(liveSetup({ articles: 0, blockers: [{ code: 'no_articles', message: 'Publish an article first.', fix: 'write_article' }] }), CHAT);
  const control = await theSwitch();
  expect(control).toBeChecked();
  expect(control).toBeEnabled();
  fireEvent.click(control);
  await waitFor(() => expect(helpChatApi.setLive).toHaveBeenCalledWith({ live: false, channel_id: CHAT }));
});

// Trying an answer, then turning the chat on, is the issue's own path: the help chat added by the switch does not
// wipe the test chat or close what is open (adr FE2).
test('turning the chat on keeps the test chat and the open rows, though it adds the help chat', async () => {
  aiApi.chatPreview.mockResolvedValue(preview());
  helpChatApi.setLive.mockResolvedValue({ setup: liveSetup(), changed: { ...unchanged, channel_created: true, channel_turned_on: true } });
  show(setupOf());
  const pane = await screen.findByRole('complementary', { name: 'Test chat' });
  fireEvent.click(screen.getByRole('button', { name: /^Follows/ }));
  fireEvent.change(within(pane).getByRole('textbox', { name: 'Ask as a customer would' }), { target: { value: 'How do I reset?' } });
  fireEvent.click(within(pane).getByRole('button', { name: 'Ask' }));
  await waitFor(() => expect(within(pane).getByText('Settings', { selector: 'strong' })).toBeInTheDocument());
  helpChatApi.get.mockResolvedValue(liveSetup());
  fireEvent.click(await theSwitch());
  expect(await screen.findByText('Help chat is live')).toBeInTheDocument();
  await waitFor(() => expect(screen.getByRole('switch', { name: 'Customers can chat' })).toBeChecked());
  expect(screen.getByRole('complementary', { name: 'Test chat' }).textContent).toContain('How do I reset?');
  expect(screen.getByRole('button', { name: /^Follows/ })).toHaveAttribute('aria-expanded', 'true');
});

// A help chat with no greeting greets customers with none: the test chat shows what they get, and the row says so
// in words, never as empty quotes (smoke S-FE1).
test('a help chat with no greeting shows none in the test chat, and its row says No greeting', async () => {
  show(liveSetup({ channel: chatChannel({}, { greeting: '', suggestions: [] }) }), CHAT);
  const pane = await screen.findByRole('complementary', { name: 'Test chat' });
  expect(within(pane).queryByText('Hi! Ask anything about Acme Help.', { selector: '.chat-bubble p' })).toBeNull();
  expect(pane.querySelectorAll('.chat-bubble')).toHaveLength(0);
  expect(screen.getByRole('button', { name: /^Introduces itself No greeting · no questions$/ })).toBeInTheDocument();
  expect(within(pane).getByRole('button', { name: /^Greeting and questions No greeting · no questions$/ })).toBeInTheDocument();
  expect(document.body.textContent).not.toContain('“”');
});
