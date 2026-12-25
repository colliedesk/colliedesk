import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, expect, test, vi } from 'vitest';
import { permissionsOf, rolesOf } from '../../../test-roles';
import { RulesRoute } from './rules-route';

const { api, arrivalRulesApi } = vi.hoisted(() => ({
  api: { me: vi.fn(), agents: vi.fn(), tags: vi.fn(), config: vi.fn(), billing: vi.fn() },
  arrivalRulesApi: { list: vi.fn(), trash: vi.fn(), create: vi.fn(), update: vi.fn(), remove: vi.fn(), restore: vi.fn() },
}));
vi.mock('../../../api/client', async (actual) => ({ ...(await actual<object>()), api }));
vi.mock('../../../api/arrival-rules', async (actual) => ({ ...(await actual<object>()), arrivalRulesApi }));
vi.mock('../settings-nav', () => ({ SettingsNav: () => null }));

const admin = {
  agent: { id: '11111111-1111-4111-8111-111111111111', email: 'sam@example.com', display_name: '', roles: rolesOf('admin'), timezone_override: null, public_name: null }, permissions: permissionsOf('admin'),
  workspace: { id: '22222222-2222-4222-8222-222222222222', slug: 'beta-desk', name: 'Beta Desk', timezone: 'UTC' }, timezone: 'UTC', plan: null,
};
const person = (id: string, email: string, display_name: string, deactivated_at: string | null = null) =>
  ({ id, email, display_name, roles: rolesOf('agent'), deactivated_at, created_at: '2026-11-01T09:00:00Z' });

beforeEach(() => {
  vi.clearAllMocks();
  api.me.mockResolvedValue(admin);
  api.config.mockResolvedValue({ billing: { enabled: false } });
  api.tags.mockResolvedValue({ items: [] });
  arrivalRulesApi.list.mockResolvedValue({ items: [] });
});

test('Assign to names a teammate who has no display name by their address, as the rest of the app does', async () => {
  api.agents.mockResolvedValue({ items: [
    person('11111111-1111-4111-8111-111111111111', 'sam@example.com', ''),
    person('33333333-3333-4333-8333-333333333333', 'ana@example.com', 'Ana Lima'),
  ] });
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><RulesRoute /></QueryClientProvider>);
  fireEvent.click(await screen.findByRole('button', { name: 'New rule on arrival' }));
  const assign = within(screen.getByRole('dialog', { name: 'New rule' })).getByLabelText('Assign to');
  await within(assign).findByRole('option', { name: 'Ana Lima' });
  expect(within(assign).getByRole('option', { name: 'sam@example.com' })).toHaveValue('11111111-1111-4111-8111-111111111111');
  expect(within(assign).getAllByRole('option').map((option) => option.textContent?.trim())).not.toContain('');
});

test('the conditions tip says From is the address given when the conversation opened, so a live help chat is matched by its message', async () => {
  api.agents.mockResolvedValue({ items: [] });
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><RulesRoute /></QueryClientProvider>);
  fireEvent.click(await screen.findByRole('button', { name: 'New rule on arrival' }));
  fireEvent.click(within(screen.getByRole('dialog', { name: 'New rule' })).getByRole('button', { name: 'About conditions' }));
  expect(await screen.findByText(/From reads the address the customer gave when the conversation opened; a live help chat usually gets it later, so match those by Message contains\./)).toBeInTheDocument();
});

test('saving a rule after a wait sends its whole wait and never its kind (a rule keeps when it runs)', async () => {
  api.agents.mockResolvedValue({ items: [] });
  const waiting = { id: '44444444-4444-4444-8444-444444444444', name: 'Escalate', enabled: true, position: 1, match: 'all', trigger: 'time', wait: { state: 'pending', hours: 72 },
    active_since: '2026-12-01T00:00:00Z', conditions: [], actions: { assignee: null, tags: [], priority: 'high', status: null }, matched_count: 0, last_matched_at: null,
    last_error: null, last_error_at: null, warnings: [], created_at: '2026-11-01T00:00:00Z', updated_at: '2026-11-01T00:00:00Z', deleted_at: null, purges_at: null, deleted_by: null };
  arrivalRulesApi.list.mockResolvedValue({ items: [waiting] });
  arrivalRulesApi.update.mockResolvedValue({ ...waiting, wait: { state: 'pending', hours: 48 } });
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><RulesRoute /></QueryClientProvider>);
  fireEvent.click(await screen.findByRole('button', { name: 'Escalate' }));
  const sheet = within(screen.getByRole('dialog', { name: 'Edit rule' }));
  fireEvent.change(sheet.getByLabelText('For more than, hours'), { target: { value: '48' } });
  fireEvent.click(sheet.getByRole('button', { name: 'Save rule' }));
  await waitFor(() => expect(arrivalRulesApi.update).toHaveBeenCalledTimes(1));
  const [id, body] = arrivalRulesApi.update.mock.calls[0]!;
  expect(id).toBe(waiting.id);
  expect(body).toEqual({ updated_at: waiting.updated_at, name: 'Escalate', match: 'all', conditions: [], wait: { state: 'pending', hours: 48 },
    actions: { assignee_id: null, tag_ids: [], priority: 'high', status: null } });
  expect(body).not.toHaveProperty('trigger');
});
