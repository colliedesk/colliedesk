import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { fireEvent, render, screen, within } from '@testing-library/react';
import { beforeEach, expect, test, vi } from 'vitest';
import { permissionsOf, rolesOf } from '../../../test-roles';
import { RulesRoute } from './rules-route';

const { api, arrivalRulesApi } = vi.hoisted(() => ({
  api: { me: vi.fn(), agents: vi.fn(), tags: vi.fn(), config: vi.fn(), billing: vi.fn() },
  arrivalRulesApi: { list: vi.fn(), trash: vi.fn(), create: vi.fn(), update: vi.fn(), remove: vi.fn(), restore: vi.fn() },
}));
vi.mock('../../../api/client', async (actual) => ({ ...(await actual<object>()), api }));
vi.mock('../../../api/arrival-rules', () => ({ arrivalRulesApi }));
vi.mock('../settings-nav', () => ({ SettingsNav: () => null }));

const admin = {
  agent: { id: '11111111-1111-4111-8111-111111111111', email: 'sam@example.com', display_name: '', roles: rolesOf('admin'), timezone_override: null }, permissions: permissionsOf('admin'),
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
  fireEvent.click(await screen.findByRole('button', { name: 'New rule' }));
  const assign = within(screen.getByRole('dialog', { name: 'New rule' })).getByLabelText('Assign to');
  await within(assign).findByRole('option', { name: 'Ana Lima' });
  expect(within(assign).getByRole('option', { name: 'sam@example.com' })).toHaveValue('11111111-1111-4111-8111-111111111111');
  expect(within(assign).getAllByRole('option').map((option) => option.textContent?.trim())).not.toContain('');
});

test('the conditions tip says From is the address given when the conversation opened, so a live help chat is matched by its message', async () => {
  api.agents.mockResolvedValue({ items: [] });
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><RulesRoute /></QueryClientProvider>);
  fireEvent.click(await screen.findByRole('button', { name: 'New rule' }));
  fireEvent.click(within(screen.getByRole('dialog', { name: 'New rule' })).getByRole('button', { name: 'About conditions' }));
  expect(await screen.findByText(/From reads the address the customer gave when the conversation opened; a live help chat usually gets it later, so match those by Message contains\./)).toBeInTheDocument();
});
