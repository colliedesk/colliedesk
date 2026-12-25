import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, expect, test, vi } from 'vitest';
import type { InboxQuery } from '../../lib/inbox-query';
import { SidebarGroups } from './sidebar-groups';

const api = vi.hoisted(() => ({ list: vi.fn() }));
vi.mock('../../api/groups', async (original) => ({ ...(await original()), groupsQuery: { queryKey: ['groups'], queryFn: api.list } }));

const group = (n: number, extra: Record<string, unknown> = {}) => ({ id: `00000000-0000-4000-8000-${String(n).padStart(12, '0')}`, name: `Region ${n}`, mine: false, archived_at: null, ...extra });
const hrefOf = (query: InboxQuery) => `/?group=${query.group}&status=${query.status}`;

beforeEach(() => vi.clearAllMocks());

function renderGroups(items: ReturnType<typeof group>[], current?: InboxQuery) {
  api.list.mockResolvedValue({ items, limit: 100 });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}><SidebarGroups current={current} hrefOf={hrefOf} /></QueryClientProvider>);
}
const names = () => screen.getAllByRole('link').map((link) => link.textContent);

test('your groups are listed, each opening the inbox on it, the open one marked', async () => {
  const billing = group(1, { name: 'Billing', mine: true });
  renderGroups([billing, group(2, { name: 'Technical' })], { group: billing.id, status: 'open' });
  const link = await screen.findByRole('link', { name: 'Billing' });
  expect(screen.getByRole('heading', { name: 'Groups' })).toBeInTheDocument();
  expect(link).toHaveAttribute('href', `/?group=${billing.id}&status=all`);
  expect(link).toHaveAttribute('aria-current', 'page');
  expect(screen.queryByRole('link', { name: 'Technical' })).not.toBeInTheDocument();
});

test('someone in no group sees every group in use, not the archived ones', async () => {
  renderGroups([group(1), group(2), group(3, { archived_at: '2026-12-01T00:00:00Z' })]);
  await screen.findByRole('link', { name: 'Region 1' });
  expect(names()).toEqual(['Region 1', 'Region 2']);
});

test('a workspace with no group shows no section', async () => {
  renderGroups([]);
  await waitFor(() => expect(api.list).toHaveBeenCalled());
  expect(screen.queryByRole('heading', { name: 'Groups' })).not.toBeInTheDocument();
});

test('past ten, the rest open in place, the focus on the eleventh, and the open group always shows', async () => {
  const many = Array.from({ length: 24 }, (_, index) => group(index + 1));
  renderGroups(many, { group: many[20].id, status: 'all' });
  await screen.findByRole('link', { name: 'Region 1' });
  expect(names()).toEqual([...many.slice(0, 10).map((each) => each.name), 'Region 21']);
  const more = screen.getByRole('button', { name: 'Show all 24' });
  expect(more).toHaveAttribute('aria-expanded', 'false');
  fireEvent.click(more);
  expect(screen.getAllByRole('link')).toHaveLength(24);
  expect(screen.getByRole('link', { name: 'Region 11' })).toHaveFocus();
  expect(screen.getByRole('button', { name: 'Show fewer' })).toHaveAttribute('aria-expanded', 'true');
  fireEvent.click(screen.getByRole('button', { name: 'Show fewer' }));
  expect(screen.getAllByRole('link')).toHaveLength(11);
});
