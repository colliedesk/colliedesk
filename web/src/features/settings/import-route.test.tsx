import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, expect, test, vi } from 'vitest';
import { permissionsOf, rolesOf } from '../../test-roles';
import { ImportRoute } from './import-route';

const { api, InvalidRequestError } = vi.hoisted(() => ({
  api: { me: vi.fn(), config: vi.fn(), agents: vi.fn(), roles: vi.fn() }, InvalidRequestError: class extends Error {},
}));
const invitesApi = vi.hoisted(() => ({ list: vi.fn(), bulk: vi.fn(), create: vi.fn(), resend: vi.fn(), revoke: vi.fn(), opened: vi.fn() }));
vi.mock('../../api/invites', () => ({ invitesApi }));
const imports = vi.hoisted(() => ({ list: vi.fn(), get: vi.fn(), preview: vi.fn(), start: vi.fn(), cancel: vi.fn(), setKey: vi.fn(), report: vi.fn(), undo: vi.fn(),
  people: vi.fn(), link: vi.fn(), unlink: vi.fn(), syncNow: vi.fn(), pauseSync: vi.fn(), switch: vi.fn() }));
// The email channels the I have switched question reads: one, that received mail.
const channels = vi.hoisted(() => ({ list: vi.fn() }));
vi.mock('../../api/channels', async (original) => ({ ...(await original<typeof import('../../api/channels')>()), channelsApi: channels }));
// The real client's error classes, so the pages' own checks (the backtest's retry asks instanceof NotFoundError) run as
// in the app; only the calls are stubbed.
vi.mock('../../api/client', async (original) => ({ ...(await original<typeof import('../../api/client')>()), api, InvalidRequestError }));
// A finished import shows its AI backtest line: no run yet, and the estimate never answers, so the line stays out.
vi.mock('../../api/backtests', async (original) => {
  const real = await original<typeof import('../../api/backtests')>();
  return { ...real, backtestsApi: { ...real.backtestsApi, list: vi.fn().mockResolvedValue({ items: [], first_run: null }), estimate: vi.fn(() => new Promise(() => {})) } };
});
vi.mock('../../api/imports', async (original) => ({ ...(await original<typeof import('../../api/imports')>()), importsApi: imports }));

const previewed = {
  id: '11111111-1111-4111-8111-111111111111', kind: 'import', source: 'freshdesk', domain: 'acme.freshdesk.com', account_source: 'freshdesk:account:777',
  undo_of: null, state: 'previewed', phase: 'preview', options: {}, progress: null, status: null, error_code: null, error_message: null,
  preview: { domain: 'acme.freshdesk.com', account_id: 777, source: 'freshdesk:account:777', agents: [], companies: 1, contacts: 1, tickets_outside_archive: 1,
    highest_listed_ticket_id: 1, archive: 'readable', canned_responses: 'readable', knowledge_base: 'none', rate_limit_per_minute: 100, api_calls: 1, checked_at: '2026-10-22T08:00:00Z' },
  has_key: true, has_interim_report: false, has_report: false, cancel_requested: false, next_run_at: null, created_by: null,
  created_at: '2026-10-22T08:00:00Z', started_at: null, finished_at: null, updated_at: '2026-10-22T08:00:00Z',
};

beforeEach(() => {
  vi.clearAllMocks();
  api.me.mockResolvedValue({ agent: { id: 'a', email: 'sam@example.com', display_name: '', roles: rolesOf('admin'), timezone_override: null, public_name: null }, permissions: permissionsOf('admin'), workspace: { id: 'w', slug: 's', name: 'S', timezone: 'UTC' }, timezone: 'UTC' });
  api.config.mockResolvedValue({ billing: { enabled: false } });
  imports.people.mockResolvedValue({ items: [] });
  api.agents.mockResolvedValue({ items: [] });
  api.roles.mockResolvedValue({ items: [] });
  invitesApi.list.mockResolvedValue({ items: [], can_email: true, seats_left: null });
});

test('a later action clears what an earlier one said', async () => {
  imports.list.mockResolvedValue({ items: [previewed] });
  imports.start.mockRejectedValue(new InvalidRequestError('An import or undo is already queued'));
  imports.cancel.mockResolvedValue({ ...previewed, state: 'discarded' });
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><ImportRoute /></QueryClientProvider>);
  fireEvent.click(await screen.findByRole('button', { name: 'Start import' }));
  expect(await screen.findByRole('alert')).toHaveTextContent('already queued');
  fireEvent.click(screen.getByRole('button', { name: 'Discard' }));
  await waitFor(() => expect(imports.cancel).toHaveBeenCalled());
  await waitFor(() => expect(screen.queryByText(/already queued/)).not.toBeInTheDocument());
});

test('discarding the preview just asked for gives the page back to the import before it', async () => {
  const done = { ...previewed, id: '22222222-2222-4222-8222-222222222222', state: 'finished', phase: 'full', status: 'OK', has_report: true, imported_conversations: 3 };
  const fresh = { ...previewed, imported_conversations: null };
  imports.list.mockResolvedValueOnce({ items: [done] }).mockResolvedValue({ items: [fresh, done] });
  imports.report.mockResolvedValue({ status: 'OK' });
  imports.preview.mockResolvedValue(fresh);
  imports.cancel.mockImplementation(async () => {
    imports.list.mockResolvedValue({ items: [{ ...fresh, state: 'discarded' }, done] });
    return { ...fresh, state: 'discarded' };
  });
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><ImportRoute /></QueryClientProvider>);
  fireEvent.click(await screen.findByRole('button', { name: 'New import' }));
  fireEvent.change(screen.getByLabelText('Freshdesk address'), { target: { value: 'acme.freshdesk.com' } });
  fireEvent.change(screen.getByLabelText('API key of a Freshdesk admin'), { target: { value: 'k' } });
  fireEvent.click(screen.getByRole('button', { name: 'Read account' }));
  fireEvent.click(await screen.findByRole('button', { name: 'Discard' }));
  expect(await screen.findByRole('button', { name: 'Undo import' })).toBeInTheDocument();
});

test('the old help center address typed in the form goes with the preview', async () => {
  imports.list.mockResolvedValue({ items: [] });
  imports.preview.mockResolvedValue(previewed);
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><ImportRoute /></QueryClientProvider>);
  fireEvent.change(await screen.findByLabelText('Freshdesk address'), { target: { value: 'acme.freshdesk.com' } });
  fireEvent.change(screen.getByLabelText('API key of a Freshdesk admin'), { target: { value: 'k' } });
  fireEvent.change(screen.getByLabelText('Old help center address (optional)'), { target: { value: 'support.acme.com' } });
  fireEvent.click(screen.getByRole('button', { name: 'Read account' }));
  await waitFor(() => expect(imports.preview).toHaveBeenCalledWith('acme.freshdesk.com', 'k', expect.stringMatching(/^[0-9a-f-]{36}$/), 'support.acme.com', true));
});

test('a later people action clears what an earlier one said', async () => {
  const finished = { ...previewed, state: 'finished', phase: 'full', status: 'OK', has_report: true, imported_conversations: 1 };
  imports.list.mockResolvedValue({ items: [finished] });
  imports.report.mockResolvedValue({ status: 'OK' });
  imports.people.mockResolvedValue({ items: [
    { external_id: '102', name: 'Bob', email: 'bob@old.example', active: false, linked_agent_id: null, linked_by_email: false, pending: false, updated_at: '2026-10-22T08:00:00Z' }] });
  imports.link.mockResolvedValue({});
  const sam = { id: '33333333-3333-4333-8333-333333333333', email: 'sam@acme.example', display_name: 'Sam', roles: rolesOf('admin'), timezone_override: null, public_name: null,
    deactivated_at: null, last_active_at: null, open_conversations: 0 };
  api.agents.mockResolvedValue({ items: [sam] });
  invitesApi.bulk.mockRejectedValue(new InvalidRequestError('No seat left for an invite'));
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><ImportRoute /></QueryClientProvider>);
  fireEvent.click(await screen.findByRole('button', { name: 'Invite Bob by email' }));
  expect(await screen.findByText('No seat left for an invite')).toBeInTheDocument();
  fireEvent.change(await screen.findByRole('combobox', { name: 'Link Bob to' }), { target: { value: sam.id } });
  fireEvent.click(screen.getByRole('button', { name: 'Link Bob to the chosen agent' }));
  await waitFor(() => expect(imports.link).toHaveBeenCalled());
  await waitFor(() => expect(screen.queryByText('No seat left for an invite')).not.toBeInTheDocument());
});

// #98: an import kept in sync with Freshdesk.
const kept = { ...previewed, state: 'syncing', phase: 'sync', options: { keep_in_sync: true }, status: 'OK', has_report: true, started_at: '2026-10-22T08:00:00Z',
  sync: { state: 'on', last_synced_at: '2026-10-22T09:41:00Z', next_sync_at: '2026-10-22T09:46:00Z', changed_last_pass: 0, behind: 0, last_error_code: null,
    last_error_message: null, last_error_at: null, key_kept_since: '2026-10-22T08:00:00Z', switched_at: null, accepted_incomplete: false } };

test('an import kept in sync runs a pass now, and its I have switched question reads the email channel', async () => {
  imports.list.mockResolvedValue({ items: [kept] });
  imports.report.mockResolvedValue({ status: 'OK' });
  imports.syncNow.mockResolvedValue({ ...kept, state: 'running', sync: { ...kept.sync, state: 'running' } });
  channels.list.mockResolvedValue({ items: [{ id: '99999999-9999-4999-8999-999999999999', type: 'email', name: 'Email', enabled: true, summary: 'support@acme.example',
    status: { state: 'working', reason_code: null, message: null }, capabilities: [], held_count: 0, unsent_count: 0, last_inbound_at: '2026-10-22T09:58:00Z',
    created_at: '2026-10-22T08:00:00Z', updated_at: '2026-10-22T08:00:00Z' }],
  types: [{ type: 'email', available: true, count: 1, default_channel_id: '99999999-9999-4999-8999-999999999999' }] });
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><ImportRoute /></QueryClientProvider>);
  fireEvent.click(await screen.findByRole('button', { name: 'Sync now' }));
  await waitFor(() => expect(imports.syncNow).toHaveBeenCalledWith(kept.id, expect.stringMatching(/.+/)));
  fireEvent.click(screen.getByRole('button', { name: 'I have switched' }));
  expect(await screen.findByText(/Email reaches Colliedesk/)).toBeInTheDocument();
});

test('a refused switch is said in its question, not twice at the top of the page', async () => {
  imports.list.mockResolvedValue({ items: [kept] });
  imports.report.mockResolvedValue({ status: 'OK' });
  channels.list.mockResolvedValue({ items: [], types: [] });
  imports.switch.mockRejectedValue(new InvalidRequestError('The import is already switching.'));
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><ImportRoute /></QueryClientProvider>);
  fireEvent.click(await screen.findByRole('button', { name: 'I have switched' }));
  const dialog = await screen.findByRole('alertdialog');
  fireEvent.click(within(dialog).getByRole('button', { name: 'I have switched' }));
  expect(await within(dialog).findByRole('alert')).toHaveTextContent('The import is already switching.');
  expect(imports.switch).toHaveBeenCalledWith(kept.id, expect.stringMatching(/.+/), false);
  expect(screen.getAllByRole('alert')).toHaveLength(1);
});

test('a switch pressed again after a failure goes under the same Idempotency-Key, so it runs once', async () => {
  imports.list.mockResolvedValue({ items: [kept] });
  imports.report.mockResolvedValue({ status: 'OK' });
  channels.list.mockResolvedValue({ items: [], types: [] });
  imports.switch.mockRejectedValueOnce(new Error('network')).mockResolvedValueOnce({ ...kept, state: 'running', phase: 'switch', sync: { ...kept.sync, state: 'switching' } });
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><ImportRoute /></QueryClientProvider>);
  fireEvent.click(await screen.findByRole('button', { name: 'I have switched' }));
  const dialog = await screen.findByRole('alertdialog');
  fireEvent.click(within(dialog).getByRole('button', { name: 'I have switched' }));
  await within(dialog).findByRole('alert');
  fireEvent.click(within(dialog).getByRole('button', { name: 'I have switched' }));
  await waitFor(() => expect(imports.switch).toHaveBeenCalledTimes(2));
  const [first, second] = imports.switch.mock.calls;
  expect(second[1]).toBe(first[1]);
});

test('a role that imports without reading the team is offered no invite and shown no error for it', async () => {
  const me = await api.me();
  api.me.mockResolvedValue({ ...me, permissions: ['imports:run', 'imports:read', 'conversations:read'] });
  imports.list.mockResolvedValue({ items: [previewed] });
  imports.people.mockResolvedValue({ items: [
    { external_id: '102', name: 'Bob', email: 'bob@old.example', active: true, linked_agent_id: null, linked_by_email: false, pending: false, updated_at: '2026-10-22T08:00:00Z' }] });
  // The real client refuses a read the person has no permission for.
  api.agents.mockRejectedValue(new Error('not allowed'));
  invitesApi.list.mockRejectedValue(new Error('not allowed'));
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><ImportRoute /></QueryClientProvider>);
  expect(await screen.findByText('Bob')).toBeInTheDocument();
  await new Promise((resolve) => { setTimeout(resolve, 20); });
  expect(api.agents).not.toHaveBeenCalled();
  expect(invitesApi.list).not.toHaveBeenCalled();
  expect(screen.queryByRole('alert')).not.toBeInTheDocument();
  expect(screen.queryByRole('button', { name: /^Invite/ })).not.toBeInTheDocument();
});

test('an import or undo that finishes reads the groups again, which the sidebar lists', async () => {
  imports.list.mockResolvedValue({ items: [{ ...previewed, kind: 'undo', state: 'running' }] });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const invalidated = vi.spyOn(client, 'invalidateQueries');
  render(<QueryClientProvider client={client}><ImportRoute /></QueryClientProvider>);
  await waitFor(() => expect(client.getQueryData(['imports'])).toBeDefined());
  await act(async () => {});
  imports.list.mockResolvedValue({ items: [{ ...previewed, kind: 'undo', state: 'finished' }] });
  await act(async () => { await client.refetchQueries({ queryKey: ['imports'] }); });
  await waitFor(() => expect(invalidated).toHaveBeenCalledWith({ queryKey: ['groups'] }));
});

test('an import that finishes reads the groups, the account and the setup steps again', async () => {
  imports.list.mockResolvedValue({ items: [{ ...previewed, state: 'running' }] });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const invalidated = vi.spyOn(client, 'invalidateQueries');
  render(<QueryClientProvider client={client}><ImportRoute /></QueryClientProvider>);
  await waitFor(() => expect(client.getQueryData(['imports'])).toBeDefined());
  await act(async () => {});
  imports.list.mockResolvedValue({ items: [{ ...previewed, state: 'finished' }] });
  await act(async () => { await client.refetchQueries({ queryKey: ['imports'] }); });
  for (const key of ['me', 'setup', 'groups']) await waitFor(() => expect(invalidated).toHaveBeenCalledWith({ queryKey: [key] }));
});
