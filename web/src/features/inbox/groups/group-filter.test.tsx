import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, expect, test, vi } from 'vitest';
import type { InboxQuery } from '../../../lib/inbox-query';
import { FilterChips, FilterMenu } from '../filter-panel';

const groups = vi.hoisted(() => ({ list: vi.fn() }));
vi.mock('../../../api/groups', async (original) => ({ ...(await original()), groupsQuery: { queryKey: ['groups'], queryFn: groups.list } }));

const uuid = (n: number) => `00000000-0000-4000-8000-${String(n).padStart(12, '0')}`;
const group = (n: number, name: string, extra: Record<string, unknown> = {}) => ({ id: uuid(n), name, mine: false, archived_at: null, ...extra });
const billing = group(1, 'Billing', { mine: true });
const technical = group(2, 'Technical');
const old = group(3, 'Old region', { archived_at: '2026-12-01T00:00:00Z' });

beforeEach(() => {
  vi.clearAllMocks();
  groups.list.mockResolvedValue({ items: [billing, old, technical], limit: 100 });
});

function show(query: InboxQuery) {
  const onChange = vi.fn();
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const props = { query, onChange, tags: [], agents: [], timezone: 'UTC' };
  render(<QueryClientProvider client={client}><FilterMenu {...props} /><FilterChips {...props} /></QueryClientProvider>);
  const menu = document.querySelector('.filter-menu') as HTMLDetailsElement;
  menu.open = true;
  fireEvent(menu, new Event('toggle'));
  return { onChange };
}
const fieldset = () => screen.findByRole('group', { name: 'Group' });
const boxes = (set: HTMLElement) => within(set).getAllByRole('checkbox').map((box) => box.closest('label')!.textContent);

test('Filter offers my groups, each group in use and no group', async () => {
  const { onChange } = show({ group: uuid(2) });
  const set = await fieldset();
  expect(boxes(set)).toEqual(['My groups', 'Billing', 'Technical', 'No group']);
  expect(within(set).getByRole('checkbox', { name: 'Technical' })).toBeChecked();
  fireEvent.click(within(set).getByRole('checkbox', { name: 'My groups' }));
  expect(onChange).toHaveBeenLastCalledWith({ group: `${uuid(2)},mine` });
});

test('an archived group shows only while it is filtered on, and its chip says so', async () => {
  show({ group: uuid(3) });
  expect(boxes(await fieldset())).toEqual(['My groups', 'Billing', 'Old region (archived)', 'Technical', 'No group']);
  expect(await screen.findByRole('button', { name: 'Remove filter Group: Old region (archived)' })).toBeInTheDocument();
});

test('a group that is gone is named as deleted, and its chip takes it off', async () => {
  const { onChange } = show({ group: uuid(9) });
  fireEvent.click(await screen.findByRole('button', { name: 'Remove filter Group: Deleted group' }));
  expect(onChange).toHaveBeenLastCalledWith({});
});

test('someone in no group is not offered My groups', async () => {
  groups.list.mockResolvedValue({ items: [technical], limit: 100 });
  show({});
  expect(boxes(await fieldset())).toEqual(['Technical', 'No group']);
});

test('a workspace with no group has no Group filter', async () => {
  groups.list.mockResolvedValue({ items: [], limit: 100 });
  show({});
  await waitFor(() => expect(groups.list).toHaveBeenCalled());
  expect(screen.queryByRole('group', { name: 'Group' })).not.toBeInTheDocument();
});

test('past ten groups a search narrows them', async () => {
  groups.list.mockResolvedValue({ items: Array.from({ length: 11 }, (_, index) => group(index + 1, `Region ${index + 1}`)), limit: 100 });
  show({});
  const set = await fieldset();
  fireEvent.change(within(set).getByRole('searchbox', { name: 'Find a group' }), { target: { value: 'region 1' } });
  expect(boxes(set)).toEqual(['Region 1', 'Region 10', 'Region 11', 'No group']);
});
