import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, expect, test, vi } from 'vitest';
import type { Conversation, TeamMember } from '../../../api/schemas';
import { BulkActionBar } from '../bulk-action-bar';

const groups = vi.hoisted(() => ({ list: vi.fn() }));
vi.mock('../../../api/groups', async (original) => ({ ...(await original()), groupsQuery: { queryKey: ['groups'], queryFn: groups.list } }));

const uuid = (n: number) => `00000000-0000-4000-8000-${String(n).padStart(12, '0')}`;
const person = (n: number, name: string) => ({ id: uuid(n), name, email: `${n}@acme.example`, active: true });
const ann = person(1, 'Ann Lee');
const bob = person(2, 'Bob Tran');
const sam = person(3, 'Sam Lee');
const agents = [ann, bob, sam].map((each) => ({ id: each.id, first_name: '', display_name: each.name, email: each.email, deactivated_at: null }));
const billing = { id: uuid(101), name: 'Billing', archived_at: null, members: [ann, bob] };
const technical = { id: uuid(102), name: 'Technical', archived_at: null, members: [sam] };
const row = (n: number, group: typeof billing | null) => ({
  id: uuid(900 + n), status: 'open', tags: [], assignee_id: null, group: group && { id: group.id, name: group.name, archived: false },
}) as unknown as Conversation;

beforeEach(() => {
  vi.clearAllMocks();
  groups.list.mockResolvedValue({ items: [billing, technical], limit: 100 });
});

function show(selected: Conversation[], team = agents) {
  const onApply = vi.fn();
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}><BulkActionBar selected={selected} total={5} agents={team as unknown as TeamMember[]} tags={[]} currentAgentId={ann.id} busy={false} onApply={onApply} onClear={vi.fn()} /></QueryClientProvider>);
  return { onApply };
}
const open = (name: string) => {
  const details = screen.getByLabelText(name, { selector: 'summary' }).closest('details') as HTMLDetailsElement;
  details.open = true;
  fireEvent(details, new Event('toggle'));
  return details;
};
const options = (details: HTMLElement) => within(details).getAllByRole('button').map((button) => button.textContent);

test('Put in group moves the selection, ticked for a group all are in, mixed for some', async () => {
  const { onApply } = show([row(1, billing), row(2, null)]);
  await screen.findByLabelText('Put in group', { selector: 'summary' });
  const menu = open('Put in group');
  expect(options(menu)).toEqual(['Billing', 'Technical', 'No group']);
  expect(within(menu).getByRole('button', { name: 'Billing' })).toHaveAttribute('aria-pressed', 'mixed');
  expect(within(menu).getByRole('button', { name: 'Technical' })).toHaveAttribute('aria-pressed', 'false');
  expect(within(menu).getByRole('button', { name: 'No group' })).toHaveAttribute('aria-pressed', 'mixed');
  fireEvent.click(within(menu).getByRole('button', { name: 'Technical' }));
  expect(onApply).toHaveBeenCalledWith({ group_id: technical.id }, expect.any(Function));
  const said = onApply.mock.calls[0][1] as (result: unknown) => string;
  expect(said({ unassigned: 1 })).toBe('. 1 is now unassigned: its assignee is not in Technical.');
  expect(said({ unassigned: 2 })).toBe('. 2 are now unassigned: their assignee is not in Technical.');
  expect(said({ unassigned: 0 })).toBe('');
});

test('rows of one group are assigned within it, with the way outside', async () => {
  const { onApply } = show([row(1, billing), row(2, billing)]);
  await waitFor(() => expect(groups.list).toHaveBeenCalled());
  await screen.findByLabelText('Put in group', { selector: 'summary' });
  const menu = open('Assign to');
  expect(options(menu)).toEqual(['Me', 'Bob Tran', 'Unassigned', 'Someone outside Billing…']);
  const outside = within(menu).getByRole('button', { name: 'Someone outside Billing…' });
  outside.focus();
  fireEvent.click(outside);
  expect(menu.open).toBe(true);
  fireEvent.click(within(menu).getByRole('button', { name: 'Sam Lee' }));
  expect(onApply).toHaveBeenCalledWith({ assignee_id: sam.id });
});

test('rows of different groups are assigned as before', async () => {
  show([row(1, billing), row(2, technical)]);
  await screen.findByLabelText('Put in group', { selector: 'summary' });
  expect(options(open('Assign to'))).toEqual(['Me', 'Unassigned', 'Bob Tran', 'Sam Lee']);
});

test('a workspace with no group has no Put in group', async () => {
  groups.list.mockResolvedValue({ items: [], limit: 100 });
  show([row(1, null)]);
  await waitFor(() => expect(groups.list).toHaveBeenCalled());
  expect(screen.queryByLabelText('Put in group')).not.toBeInTheDocument();
});

test('Assign to within one group names its people by first name', async () => {
  show([row(1, billing), row(2, billing)], agents.map((each) => ({ ...each, first_name: each.display_name.split(' ')[0] })));
  await screen.findByLabelText('Put in group', { selector: 'summary' });
  expect(options(open('Assign to')).slice(0, 2)).toEqual(['Me', 'Bob']);
});
