import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, expect, test, vi } from 'vitest';
import type { AISettings, ChannelAI } from '../../../api/ai';
import type { ChannelDetail } from '../../../api/channels';
import { SettingsEditsProvider } from '../settings-edits';
import { ChannelAITab } from './channel-ai-tab';

// A channel's AI tab and Auto on reply drafts (#281): only email has it, locked with its reason, the dialog names the channel.

const aiApi = vi.hoisted(() => ({ channel: vi.fn(), setChannel: vi.fn(), settings: vi.fn() }));
const autoAnswerApi = vi.hoisted(() => ({ readiness: vi.fn() }));
vi.mock('../../../api/ai', () => ({ aiApi }));
vi.mock('../../../api/auto-answer', () => ({ autoAnswerApi }));
vi.mock('../../../api/intake', () => ({ intakeApi: { stats: vi.fn() } }));

const ID = '55555555-5555-4555-8555-555555555555';
const channelOf = (type: string, name: string) => ({ id: ID, type, name, enabled: true, status: { state: 'working', reason_code: null, message: null }, summary: '',
  capabilities: [], held_count: 0, unsent_count: 0, last_inbound_at: null, created_at: '2026-10-25T08:00:00Z', updated_at: '2026-10-25T08:00:00Z', config: {} }) as unknown as ChannelDetail;
const levels = (draft: 'off' | 'suggest' | 'auto' | null): ChannelAI => ({ channel_id: ID, scopes: [{ scope: '', slots: [
  { slot: 'triage', level: null, effective_level: 'off', source: 'workspace', off_reason: null, options: null },
  { slot: 'draft', level: draft, effective_level: draft ?? 'suggest', source: draft ? 'channel' : 'workspace', off_reason: null, options: null }] }] });
const slot = (name: 'triage' | 'draft', level = 'off') => ({ slot: name, source: 'provider', provider_id: '11111111-1111-4111-8111-111111111111', model: 'm', fallback_model: null,
  effort: 'low', enabled: true, default_level: level, automatic: false, auto_parts: [], active: true, off_reason: null, consented_by: null, consented_at: null, updated_by: null, updated_at: null });
const settings = (draftLevel = 'suggest') => ({ slots: [slot('triage'), slot('draft', draftLevel)], source_consents: [] }) as unknown as AISettings;
const article = (gate: 'open' | 'closed') => ({ id: '00000000-0000-4000-8000-000000000001', number: 1, title: 'Refunds', sent_as_written: gate === 'open' ? 10 : 2, needed: 10, since: null,
  since_reason: null, from_gap: false, public: true, gate, missing: gate === 'open' ? [] : ['sent_as_written'] });
const readiness = (gate: 'open' | 'closed', sender = true, workspace = true) => ({ sender_check: { on: sender, reason: sender ? null : 'not_configured' },
  auto_send: { level_anywhere: false, sent_today: 0, to_check: 0, locked_reason: !sender ? 'sender_check' : !workspace ? 'workspace_not_ready' : gate === 'closed' ? 'gate_closed' : null },
  measuring: true, articles_max: 200, workspace: workspace ? { source: 'none', has_import: false, needed: 300, replay: null, drafts_model: 'claude-sonnet-5-5', history_used_up: false, resolved_to_recheck: 0, gate: 'open', missing: [] }
    : { source: 'none', has_import: true, needed: 300, replay: null, drafts_model: 'claude-sonnet-5-5', history_used_up: false, resolved_to_recheck: 0, gate: 'closed', missing: ['replay'] }, articles: [article(gate)] });

const view = (channel: ChannelDetail) => render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
  <SettingsEditsProvider><ChannelAITab channel={channel} isAdmin /></SettingsEditsProvider></QueryClientProvider>);

beforeEach(() => {
  vi.clearAllMocks();
  aiApi.channel.mockResolvedValue(levels(null));
  aiApi.settings.mockResolvedValue(settings());
  autoAnswerApi.readiness.mockResolvedValue(readiness('open'));
  aiApi.setChannel.mockImplementation((_id: string, _slot: string, input: { level: 'off' | 'suggest' | 'auto' | null }) => Promise.resolve(levels(input.level)));
});

test('an email channel offers Auto; picking it asks in a dialog that names the channel, and sends the confirmation', async () => {
  view(channelOf('email', 'Support'));
  const select = await screen.findByRole('combobox', { name: 'Reply drafts · Whole channel' });
  await waitFor(() => expect(within(select).getByRole('option', { name: 'Auto' })).toBeEnabled());
  fireEvent.change(select, { target: { value: 'auto' } });
  const dialog = await screen.findByRole('alertdialog', { name: 'Let AI send replies by itself on Support?' });
  expect(within(dialog).getByText('Refunds')).toBeVisible();
  await act(async () => { fireEvent.click(within(dialog).getByRole('button', { name: 'Let AI send' })); });
  expect(aiApi.setChannel).toHaveBeenCalledWith(ID, 'draft', { scope: '', level: 'auto', confirm_auto_send: true });
  await waitFor(() => expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument());
});

test('Auto is a locked option that says why: no article ready, or no sender check on this server', async () => {
  autoAnswerApi.readiness.mockResolvedValue(readiness('closed'));
  const { unmount } = view(channelOf('email', 'Support'));
  expect(await screen.findByRole('option', { name: 'Auto (no article ready)' })).toBeDisabled();
  expect(screen.getByText('Auto unlocks once an article is ready.')).toBeVisible();
  unmount();
  autoAnswerApi.readiness.mockResolvedValue(readiness('open', false));
  view(channelOf('email', 'Support'));
  expect(await screen.findByRole('option', { name: 'Auto (sender check off)' })).toBeDisabled();
  expect(screen.getByText('Auto needs the sender check on this server.')).toBeVisible();
  expect(screen.getByRole('link', { name: 'See readiness' })).toHaveAttribute('href', '/settings/ai');
});

test('a channel that is not email has no Auto for drafts, and following a workspace at Auto only drafts there', async () => {
  aiApi.settings.mockResolvedValue(settings('auto'));
  aiApi.channel.mockResolvedValue({ ...levels(null), scopes: [{ scope: '', slots: [{ slot: 'draft', level: null, effective_level: 'suggest', source: 'workspace', off_reason: null, options: null }] }] });
  view(channelOf('web_form', 'Contact form'));
  const select = await screen.findByRole('combobox', { name: 'Reply drafts · Whole channel' });
  expect(within(select).queryByRole('option', { name: /^Auto/ })).toBeNull();
  expect(await screen.findByText('Drafts only here: AI sends by itself only on email')).toBeVisible();
  expect(autoAnswerApi.readiness).not.toHaveBeenCalled();
});

test('lowering a channel from Auto saves at once and Undo puts Auto back with the confirmation', async () => {
  aiApi.channel.mockResolvedValue(levels('auto'));
  view(channelOf('email', 'Support'));
  const select = await screen.findByRole('combobox', { name: 'Reply drafts · Whole channel' });
  await act(async () => { fireEvent.change(select, { target: { value: 'off' } }); });
  expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument();
  expect(aiApi.setChannel).toHaveBeenLastCalledWith(ID, 'draft', { scope: '', level: 'off' });
  expect(await screen.findByText('Saved · AI no longer sends by itself on Support')).toBeVisible();
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: 'Undo' })); });
  expect(aiApi.setChannel).toHaveBeenLastCalledWith(ID, 'draft', { scope: '', level: 'auto', confirm_auto_send: true });
});

test('a workspace with imported history shows Auto as needing a check on past conversations', async () => {
  autoAnswerApi.readiness.mockResolvedValue(readiness('open', true, false));
  view(channelOf('email', 'Support'));
  expect(await screen.findByRole('option', { name: 'Auto (needs a check)' })).toBeDisabled();
  expect(screen.getByText(/Auto unlocks after a check on past conversations\./)).toBeVisible();
});
