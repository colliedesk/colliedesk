import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, test, vi } from 'vitest';
import { ConflictError, InvalidRequestError } from '../../../api/client';
import { permissionsOf } from '../../../test-roles';
import { GroupsTab } from './groups-tab';

const api = vi.hoisted(() => ({ me: vi.fn(), agents: vi.fn(), roles: vi.fn(), config: vi.fn(), billing: vi.fn() }));
const invites = vi.hoisted(() => ({ list: vi.fn(), bulk: vi.fn() }));
vi.mock('../../../api/invites', async (original) => ({ ...(await original()), invitesApi: invites }));
const groups = vi.hoisted(() => ({ list: vi.fn(), listCounted: vi.fn(), create: vi.fn(), change: vi.fn(), remove: vi.fn() }));
vi.mock('../../../api/client', async (original) => ({ ...(await original()), api }));
vi.mock('../../../api/groups', async (original) => ({ ...(await original()), groupsApi: groups }));

const uuid = (n: number) => `00000000-0000-4000-8000-${String(n).padStart(12, '0')}`;
const person = (n: number, name: string, active = true) => ({ id: uuid(n), name, email: `${name.split(' ')[0].toLowerCase()}@acme.example`, active });
const ann = person(1, 'Ann Lee');
const bob = person(2, 'Bob Tran');
const chi = person(3, 'Chi Pham');
const dev = person(4, 'Dev Rao');
const old = person(5, 'Old Account', false);
const agents = [ann, bob, chi, dev, old].map((each) => ({ id: each.id, display_name: each.name, email: each.email, deactivated_at: each.active ? null : '2026-01-01T00:00:00Z' }));
const group = (n: number, name: string, extra: Record<string, unknown> = {}) => ({
  id: uuid(100 + n), name, description: '', mine: false, archived_at: null, member_count: 0, members: [], waiting: [], open_conversations: 0, conversations: 0, imported_from: null,
  updated_at: '2026-12-25T10:00:00Z', ...extra,
});
const billing = group(1, 'Billing', { members: [ann, bob], member_count: 2, open_conversations: 12, conversations: 40, imported_from: 'freshdesk' });
const technical = group(2, 'Technical', { members: [ann, bob, chi, dev, old], member_count: 5, waiting: [
  { external_id: '7', name: 'Kim Vu', email: 'kim@acme.example', invited: false, inactive_at_source: false }, { external_id: '8', name: 'Lou Diaz', email: 'lou@acme.example', invited: true, inactive_at_source: false }] });
const vip = group(3, 'VIP');
const region = group(4, 'Old region', { archived_at: '2026-12-01T00:00:00Z' });

beforeEach(() => {
  vi.clearAllMocks();
  api.me.mockResolvedValue({ agent: { id: ann.id }, permissions: permissionsOf('admin') });
  api.agents.mockResolvedValue({ items: agents });
  groups.listCounted.mockResolvedValue({ items: [billing, region, technical, vip], limit: 100 });
  api.roles.mockResolvedValue({ items: [{ id: uuid(900), name: 'Agent', system: 'agent', permissions: [] }] });
  api.config.mockResolvedValue({ billing: { enabled: true, switched_off: false } });
  invites.list.mockResolvedValue({ items: [], can_email: true, seats_left: null });
});

function renderTab({ permissions = permissionsOf('admin') as string[], onShow = vi.fn() } = {}) {
  api.me.mockResolvedValue({ agent: { id: ann.id }, permissions });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}><GroupsTab onShow={onShow} /></QueryClientProvider>);
  return { onShow, client };
}
const row = (name: string) => screen.getByText(name, { selector: '.fields-name' }).closest('li') as HTMLElement;
const menuOf = (name: string) => {
  fireEvent.click(screen.getByRole('button', { name: `Actions for ${name}` }));
  return within(screen.getByRole('menu'));
};

test('the list says who is in each group, who waits and what is open', async () => {
  renderTab();
  await screen.findByRole('heading', { name: 'Groups' });
  expect(await screen.findByText('3 groups')).toBeInTheDocument();
  expect(row('Billing')).toHaveTextContent('Ann Lee, Bob Tran · From Freshdesk');
  expect(row('Billing')).toHaveTextContent('12 open or pending');
  expect(row('Technical')).toHaveTextContent('Ann Lee, Bob Tran, Chi Pham and 1 more · 1 deactivated');
  expect(row('Technical')).toHaveTextContent('Waiting to join: Kim Vu, Lou Diaz (invited)');
  expect(row('VIP')).toHaveTextContent('No one in it yet');
  expect(row('VIP')).toHaveTextContent('Nothing open');
  expect(screen.getByRole('button', { name: 'Edit Billing' })).toHaveAccessibleDescription('Ann Lee, Bob Tran · From Freshdesk 12 open or pending');
  expect(screen.queryByText('Old region')).not.toBeInTheDocument();
});

test('someone who may not change them reads them, with counts where the team is hidden', async () => {
  groups.listCounted.mockResolvedValue({ items: [{ ...billing, members: null, waiting: null }, vip], limit: 100 });
  renderTab({ permissions: ['conversations:read'] });
  expect(await screen.findByText('2 groups. Only admins can change them.')).toBeInTheDocument();
  expect(row('Billing')).toHaveTextContent('2 people · From Freshdesk');
  expect(screen.queryByRole('button', { name: 'New group' })).not.toBeInTheDocument();
  expect(screen.queryByRole('button', { name: /^Edit|^Actions/ })).not.toBeInTheDocument();
  expect(api.agents).not.toHaveBeenCalled();
});

test('a role that may not read conversations is told why the tab is empty', async () => {
  renderTab({ permissions: ['team:read'] });
  expect(await screen.findByText('Your role cannot see groups.')).toBeInTheDocument();
  expect(groups.listCounted).not.toHaveBeenCalled();
});

test('no group yet says what a group is for, and offers one or the import', async () => {
  groups.listCounted.mockResolvedValue({ items: [], limit: 100 });
  renderTab();
  expect(await screen.findByRole('heading', { name: 'Give Billing and Technical their own queue' })).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'New group' })).toBeInTheDocument();
  expect(screen.getByRole('link', { name: 'Import from Freshdesk' })).toHaveAttribute('href', '/settings/data');
});

test('a failed load says so and reads again', async () => {
  groups.listCounted.mockRejectedValueOnce(new Error('offline'));
  renderTab();
  expect(await screen.findByRole('alert')).toHaveTextContent('Groups could not be loaded.');
  fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
  expect(await screen.findByText('3 groups')).toBeInTheDocument();
});

test('a full list says so and offers no new group', async () => {
  groups.listCounted.mockResolvedValue({ items: [billing, vip], limit: 2 });
  renderTab();
  expect(await screen.findByText('2 of 2 groups. Archive one to add another.')).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'New group' })).toBeDisabled();
});

describe('the dialog', () => {
  test('creates a group with the people ticked, then says the next step', async () => {
    groups.create.mockResolvedValue(group(9, 'Returns', { member_count: 2 }));
    renderTab();
    fireEvent.click(await screen.findByRole('button', { name: 'New group' }));
    const dialog = within(screen.getByRole('dialog', { name: 'New group' }));
    expect(dialog.getByText('No one chosen')).toBeInTheDocument();
    await dialog.findByRole('checkbox', { name: /Ann Lee/ });
    expect(dialog.queryByRole('checkbox', { name: /Old Account/ })).not.toBeInTheDocument();
    fireEvent.change(dialog.getByRole('textbox', { name: 'Name' }), { target: { value: ' Returns ' } });
    fireEvent.click(dialog.getByRole('checkbox', { name: /Bob Tran/ }));
    fireEvent.click(dialog.getByRole('checkbox', { name: /Ann Lee/ }));
    expect(dialog.getByText('2 chosen')).toBeInTheDocument();
    fireEvent.click(dialog.getByRole('button', { name: 'Create group' }));
    await waitFor(() => expect(groups.create).toHaveBeenCalledWith({ name: 'Returns', agent_ids: [bob.id, ann.id] }, expect.any(String)));
    expect(await screen.findByText('Added Returns with 2 people.')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Add a rule that fills it' })).toHaveAttribute('href', '/settings/rules');
    await waitFor(() => expect(screen.getByText('Added Returns with 2 people.').closest('[role="status"]')).toHaveFocus());
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  });

  test('a name is needed, and a taken one is said before and after sending', async () => {
    groups.create.mockRejectedValue(new ConflictError('taken', { code: 'group_name_taken' }));
    renderTab();
    fireEvent.click(await screen.findByRole('button', { name: 'New group' }));
    const dialog = within(screen.getByRole('dialog'));
    fireEvent.click(dialog.getByRole('button', { name: 'Create group' }));
    expect(dialog.getByText('A group needs a name.')).toBeInTheDocument();
    fireEvent.change(dialog.getByRole('textbox', { name: 'Name' }), { target: { value: 'billing' } });
    fireEvent.click(dialog.getByRole('button', { name: 'Create group' }));
    expect(dialog.getByText('There is already a group with this name.')).toBeInTheDocument();
    expect(groups.create).not.toHaveBeenCalled();
    fireEvent.change(dialog.getByRole('textbox', { name: 'Name' }), { target: { value: 'Old region' } });
    fireEvent.click(dialog.getByRole('button', { name: 'Create group' }));
    await waitFor(() => expect(groups.create).toHaveBeenCalled());
    expect(await dialog.findByText('There is already a group with this name.')).toBeInTheDocument();
  });

  test('the line about a taken name goes once another is typed', async () => {
    renderTab();
    fireEvent.click(await screen.findByRole('button', { name: 'New group' }));
    const dialog = within(screen.getByRole('dialog'));
    const name = dialog.getByRole('textbox', { name: 'Name' });
    fireEvent.change(name, { target: { value: 'billing' } });
    fireEvent.click(dialog.getByRole('button', { name: 'Create group' }));
    expect(dialog.getByText('There is already a group with this name.')).toBeInTheDocument();
    fireEvent.change(name, { target: { value: 'billing 2' } });
    expect(dialog.queryByText('There is already a group with this name.')).not.toBeInTheDocument();
    expect(name).not.toHaveAttribute('aria-invalid', 'true');
  });

  test('saves only what changed: people added and removed, waiting people dismissed', async () => {
    groups.change.mockResolvedValue(technical);
    renderTab();
    fireEvent.click(await screen.findByRole('button', { name: 'Edit Technical' }));
    const dialog = within(screen.getByRole('dialog', { name: 'Edit Technical' }));
    expect(await dialog.findByRole('checkbox', { name: /Old Account \(deactivated\)/ })).toBeChecked();
    fireEvent.click(dialog.getByRole('checkbox', { name: /Old Account/ }));
    fireEvent.click(dialog.getByRole('button', { name: 'Remove Kim Vu from the waiting list' }));
    expect(dialog.queryByText('Kim Vu · kim@acme.example')).not.toBeInTheDocument();
    expect(dialog.getByRole('button', { name: 'Remove Lou Diaz from the waiting list' })).toHaveFocus();
    fireEvent.click(dialog.getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(groups.change).toHaveBeenCalledWith(technical.id, { updated_at: technical.updated_at, remove_agent_ids: [old.id], dismiss_waiting: ['7'] }));
    expect(await screen.findByText('Saved Technical.')).toBeInTheDocument();
  });

  test('closing after typing asks first', async () => {
    renderTab();
    fireEvent.click(await screen.findByRole('button', { name: 'New group' }));
    const dialog = within(screen.getByRole('dialog'));
    fireEvent.change(dialog.getByRole('textbox', { name: 'Name' }), { target: { value: 'x' } });
    fireEvent.click(dialog.getByRole('button', { name: 'Cancel' }));
    expect(dialog.getByText('Discard what you typed?')).toBeInTheDocument();
    fireEvent.click(dialog.getByRole('button', { name: 'Keep editing' }));
    expect(screen.getByRole('dialog')).toBeInTheDocument();
  });

  test('a change made elsewhere locks Save and offers Reload', async () => {
    groups.change.mockRejectedValue(new ConflictError('changed', { code: 'changed_elsewhere' }));
    renderTab();
    fireEvent.click(await screen.findByRole('button', { name: 'Edit VIP' }));
    const dialog = within(screen.getByRole('dialog'));
    fireEvent.change(dialog.getByRole('textbox', { name: 'What it handles (optional)' }), { target: { value: 'Big buyers' } });
    fireEvent.click(dialog.getByRole('button', { name: 'Save' }));
    expect(await dialog.findByText('Someone else changed this group just now. Reload to see it; what you typed here is lost.')).toBeInTheDocument();
    expect(dialog.getByRole('button', { name: 'Save' })).toBeDisabled();
    expect(dialog.getByRole('button', { name: 'Reload' })).toBeInTheDocument();
  });

  test('a list read again while the dialog is open does not slip into the save', async () => {
    groups.change.mockResolvedValue(vip);
    const { client } = renderTab();
    fireEvent.click(await screen.findByRole('button', { name: 'Edit VIP' }));
    const dialog = within(screen.getByRole('dialog'));
    groups.listCounted.mockResolvedValue({ items: [{ ...vip, name: 'VIP 2', description: 'their words', updated_at: '2026-12-26T10:00:00Z' }], limit: 100 });
    await act(async () => { await client.refetchQueries({ queryKey: ['groups'] }); });
    fireEvent.click(await dialog.findByRole('checkbox', { name: /Ann Lee/ }));
    fireEvent.click(dialog.getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(groups.change).toHaveBeenCalledWith(vip.id, { updated_at: vip.updated_at, add_agent_ids: [ann.id] }));
  });

  test('Reload opens on what is stored, the focus on the name, and closing returns to the row', async () => {
    groups.change.mockRejectedValue(new ConflictError('changed', { code: 'changed_elsewhere' }));
    renderTab();
    const edit = await screen.findByRole('button', { name: 'Edit VIP' });
    edit.focus();
    fireEvent.click(edit);
    const dialog = within(screen.getByRole('dialog'));
    fireEvent.change(dialog.getByRole('textbox', { name: 'What it handles (optional)' }), { target: { value: 'Big buyers' } });
    fireEvent.click(dialog.getByRole('button', { name: 'Save' }));
    const reload = await dialog.findByRole('button', { name: 'Reload' });
    expect(reload).toHaveFocus();
    groups.listCounted.mockResolvedValue({ items: [{ ...vip, name: 'VIP 2', updated_at: '2026-12-26T10:00:00Z' }], limit: 100 });
    fireEvent.click(reload);
    await waitFor(() => expect(screen.getByRole('textbox', { name: 'Name' })).toHaveValue('VIP 2'));
    expect(screen.getByRole('textbox', { name: 'Name' })).toHaveFocus();
    expect(screen.getByRole('textbox', { name: 'What it handles (optional)' })).toHaveValue('');
    expect(screen.queryByRole('button', { name: 'Reload' })).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Edit VIP 2' })).toHaveFocus();
  });

  test('without team:read the dialog says an admin adds people', async () => {
    renderTab({ permissions: ['conversations:read', 'workspace:update'] });
    fireEvent.click(await screen.findByRole('button', { name: 'New group' }));
    expect(within(screen.getByRole('dialog')).getByText('Your role cannot see the team. An admin can add people.')).toBeInTheDocument();
  });
});

describe('archive, restore and delete', () => {
  test('a group with open conversations asks first, and Undo restores it', async () => {
    groups.change.mockImplementation(async (id: string, value: { archived: boolean }) => ({ ...billing, archived_at: value.archived ? '2026-12-25T11:00:00Z' : null }));
    const { onShow } = renderTab();
    await screen.findByRole('button', { name: 'Edit Billing' });
    fireEvent.click(menuOf('Billing').getByRole('menuitem', { name: 'Archive' }));
    const ask = within(screen.getByRole('group', { name: 'Archive Billing' }));
    expect(ask.getByText(/Its 12 open or pending conversations stay in it/)).toBeInTheDocument();
    expect(ask.getByRole('button', { name: 'Cancel' })).toHaveFocus();
    fireEvent.click(ask.getByRole('button', { name: 'Show them' }));
    expect(onShow).toHaveBeenCalledWith(billing.id);
    fireEvent.click(ask.getByRole('button', { name: 'Archive group' }));
    expect(await screen.findByText('Archived Billing. Its conversations keep it, and rules skip it.')).toBeInTheDocument();
    expect(groups.change).toHaveBeenLastCalledWith(billing.id, { updated_at: billing.updated_at, archived: true });
    fireEvent.click(screen.getByRole('button', { name: 'Undo' }));
    expect(await screen.findByText('Restored Billing.')).toBeInTheDocument();
  });

  test('Cancel gives the focus back to the row menu', async () => {
    renderTab();
    await screen.findByRole('button', { name: 'Edit Billing' });
    fireEvent.click(menuOf('Billing').getByRole('menuitem', { name: 'Archive' }));
    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
    expect(screen.getByRole('button', { name: 'Actions for Billing' })).toHaveFocus();
  });

  test('with nothing open it archives at once', async () => {
    groups.change.mockResolvedValue({ ...vip, archived_at: '2026-12-25T11:00:00Z' });
    renderTab();
    await screen.findByRole('button', { name: 'Edit VIP' });
    fireEvent.click(menuOf('VIP').getByRole('menuitem', { name: 'Archive' }));
    await waitFor(() => expect(groups.change).toHaveBeenCalledWith(vip.id, { updated_at: vip.updated_at, archived: true }));
  });

  test('a restore onto a taken name says what to do', async () => {
    groups.change.mockRejectedValue(new ConflictError('taken', { code: 'group_name_taken' }));
    renderTab();
    fireEvent.click(await screen.findByRole('button', { name: 'Archived (1)' }));
    fireEvent.click(screen.getByRole('button', { name: 'Restore Old region' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('Another group is called Old region now. Rename that one, then restore this.');
  });

  test('delete is offered only to a group never used, after a question', async () => {
    groups.remove.mockResolvedValue(undefined);
    renderTab();
    await screen.findByRole('button', { name: 'Edit Billing' });
    expect(menuOf('Billing').queryByRole('menuitem', { name: 'Delete' })).not.toBeInTheDocument();
    fireEvent.keyDown(screen.getByRole('menu'), { key: 'Escape' });
    fireEvent.click(menuOf('VIP').getByRole('menuitem', { name: 'Delete' }));
    const ask = within(screen.getByRole('group', { name: 'Delete VIP' }));
    expect(ask.getByText('Delete this group for good? Nothing uses it.')).toBeInTheDocument();
    await act(async () => { fireEvent.click(ask.getByRole('button', { name: 'Delete group' })); });
    expect(groups.remove).toHaveBeenCalledWith(vip.id);
    expect(await screen.findByText('Deleted VIP.')).toBeInTheDocument();
  });

  test('a group that still holds resolved conversations is not offered Delete', async () => {
    groups.listCounted.mockResolvedValue({ items: [{ ...vip, open_conversations: 0, conversations: 5 }], limit: 100 });
    renderTab();
    await screen.findByRole('button', { name: 'Edit VIP' });
    expect(menuOf('VIP').queryByRole('menuitem', { name: 'Delete' })).not.toBeInTheDocument();
  });

  test('one open conversation is said as one', async () => {
    groups.listCounted.mockResolvedValue({ items: [{ ...vip, open_conversations: 1, conversations: 1 }], limit: 100 });
    renderTab();
    await screen.findByRole('button', { name: 'Edit VIP' });
    fireEvent.click(menuOf('VIP').getByRole('menuitem', { name: 'Archive' }));
    expect(screen.getByText(/Its 1 open or pending conversation stays in it/)).toBeInTheDocument();
  });

  test('a refused archive or restore keeps the focus on the line that says why', async () => {
    groups.change.mockRejectedValue(new ConflictError('changed', { code: 'changed_elsewhere' }));
    renderTab();
    await screen.findByRole('button', { name: 'Edit Billing' });
    fireEvent.click(menuOf('Billing').getByRole('menuitem', { name: 'Archive' }));
    fireEvent.click(screen.getByRole('button', { name: 'Archive group' }));
    await waitFor(() => expect(screen.getByRole('alert')).toHaveFocus());
    groups.change.mockRejectedValue(new ConflictError('taken', { code: 'group_name_taken' }));
    fireEvent.click(screen.getByRole('button', { name: 'Archived (1)' }));
    fireEvent.click(screen.getByRole('button', { name: 'Restore Old region' }));
    await waitFor(() => expect(screen.getByRole('alert')).toHaveTextContent('Another group is called Old region now.'));
    expect(screen.getByRole('alert')).toHaveFocus();
  });

  test('a delete the server refuses says why', async () => {
    groups.remove.mockRejectedValue(new ConflictError('used', { code: 'group_in_use' }));
    renderTab();
    await screen.findByRole('button', { name: 'Edit VIP' });
    fireEvent.click(menuOf('VIP').getByRole('menuitem', { name: 'Delete' }));
    fireEvent.click(screen.getByRole('button', { name: 'Delete group' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('A rule or a saved view uses it, so it cannot be deleted. Archive it instead.');
  });
});

describe('inviting the people who wait to join', () => {
  const kim = { external_id: '7', name: 'Kim Vu', email: 'kim@acme.example', invited: false, inactive_at_source: false };
  const max = { external_id: '9', name: 'Max Ho', email: 'max@acme.example', invited: false, inactive_at_source: false };
  const lou = { external_id: '8', name: 'Lou Diaz', email: 'lou@acme.example', invited: true, inactive_at_source: false };
  const nomail = { external_id: '10', name: 'No Mail', email: '', invited: false, inactive_at_source: false };
  const waitingFor = (...waiting: unknown[]) => groups.listCounted.mockResolvedValue({ items: [{ ...technical, waiting }], limit: 100 });
  const answer = (email: string, outcome = 'invited', url: string | null = null) => ({ input: email, email, outcome, message: '', invite: null, url, member: null });

  test('one press invites them as Agent, and the line that replaces the button takes the focus', async () => {
    waitingFor(kim, max, lou, nomail);
    let done: (value: unknown) => void = () => undefined;
    invites.bulk.mockReturnValue(new Promise((resolve) => { done = resolve; }));
    renderTab();
    const button = await screen.findByRole('button', { name: 'Invite 2 people as Agent' });
    fireEvent.click(button);
    expect(await screen.findByRole('button', { name: 'Sending…' })).toHaveAttribute('aria-disabled', 'true');
    fireEvent.click(screen.getByRole('button', { name: 'Sending…' }));
    expect(invites.bulk).toHaveBeenCalledTimes(1);
    expect(invites.bulk).toHaveBeenCalledWith({ emails: ['kim@acme.example', 'max@acme.example'], role_ids: [uuid(900)], delivery: 'email' }, expect.any(String));
    await act(async () => done({ delivery: 'email', items: [answer(kim.email), answer(max.email)], seats_left: null }));
    const said = await screen.findByText('2 invites sent. They join this group when they accept.');
    expect(said).toHaveAttribute('role', 'status');
    await waitFor(() => expect(said).toHaveFocus());
    expect(screen.queryByRole('button', { name: /as Agent/ })).not.toBeInTheDocument();
    await waitFor(() => expect(groups.listCounted).toHaveBeenCalledTimes(2));
  });

  test('who was not invited is named with why', async () => {
    waitingFor(kim, max);
    invites.bulk.mockResolvedValue({ delivery: 'email', items: [answer(kim.email), answer(max.email, 'no_seat')], seats_left: 0 });
    renderTab();
    fireEvent.click(await screen.findByRole('button', { name: 'Invite 2 people as Agent' }));
    expect(await screen.findByText('1 of 2 invited. Max Ho: No seat left.')).toHaveAttribute('role', 'status');
  });

  test('a refusal says the server sentence and the button stays, under the same key', async () => {
    waitingFor(kim);
    invites.bulk.mockRejectedValue(new InvalidRequestError('Your role cannot give these roles.'));
    renderTab();
    const button = await screen.findByRole('button', { name: 'Invite Kim Vu as Agent' });
    button.focus();
    fireEvent.click(button);
    expect(await screen.findByRole('alert')).toHaveTextContent('Your role cannot give these roles.');
    expect(button).toHaveFocus();
    fireEvent.click(button);
    await waitFor(() => expect(invites.bulk).toHaveBeenCalledTimes(2));
    expect(invites.bulk.mock.calls[1][1]).toBe(invites.bulk.mock.calls[0][1]);
  });

  test('with no seat left the button is off and says why', async () => {
    waitingFor(kim);
    invites.list.mockResolvedValue({ items: [], can_email: true, seats_left: 0 });
    renderTab();
    const button = await screen.findByRole('button', { name: 'Invite Kim Vu as Agent' });
    expect(button).toHaveAttribute('aria-disabled', 'true');
    expect(button).toHaveAccessibleDescription('No seats left. Revoke a waiting invite, or change the plan.');
    fireEvent.click(button);
    expect(invites.bulk).not.toHaveBeenCalled();
  });

  test('a server that cannot send mail makes a link for each, shown once', async () => {
    waitingFor(kim, max);
    invites.list.mockResolvedValue({ items: [], can_email: false, seats_left: null });
    invites.bulk.mockResolvedValue({ delivery: 'link', items: [answer(kim.email, 'invited', 'https://x.example/invite/a'), answer(max.email, 'invited', 'https://x.example/invite/b')], seats_left: null });
    renderTab();
    fireEvent.click(await screen.findByRole('button', { name: 'Make 2 links as Agent' }));
    const first = await screen.findByRole('textbox', { name: 'Invite link for kim@acme.example' });
    expect(invites.bulk).toHaveBeenCalledWith({ emails: [kim.email, max.email], role_ids: [uuid(900)], delivery: 'link' }, expect.any(String));
    await waitFor(() => expect(first).toHaveFocus());
    expect(screen.getByRole('textbox', { name: 'Invite link for max@acme.example' })).toHaveValue('https://x.example/invite/b');
    expect(row('Technical')).toHaveTextContent('Kim Vu');
    expect(screen.getByText('Each shows only once, so copy them now.')).toBeInTheDocument();
  });

  test('one person without mail on the server: the button names them', async () => {
    waitingFor(kim, lou);
    invites.list.mockResolvedValue({ items: [], can_email: false, seats_left: null });
    renderTab();
    expect(await screen.findByRole('button', { name: 'Make a link for Kim Vu as Agent' })).toBeInTheDocument();
  });

  test('no button for someone who may not invite or change groups, or when everyone was invited', async () => {
    waitingFor(kim);
    renderTab({ permissions: ['conversations:read', 'workspace:update', 'team:read'] });
    expect(await screen.findByText('Waiting to join: Kim Vu')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /as Agent/ })).not.toBeInTheDocument();
    expect(invites.list).not.toHaveBeenCalled();
  });

  test('someone already invited gets no button', async () => {
    waitingFor(lou);
    renderTab();
    expect(await screen.findByText('Waiting to join: Lou Diaz (invited)')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /as Agent/ })).not.toBeInTheDocument();
  });
});

test('someone deactivated in Freshdesk is said so beside the name and is left out of the one press', async () => {
  const gone = { external_id: '11', name: 'Bob Former', email: 'bob@former.example', invited: false, inactive_at_source: true };
  const kim = { external_id: '7', name: 'Kim Vu', email: 'kim@acme.example', invited: false, inactive_at_source: false };
  groups.listCounted.mockResolvedValue({ items: [{ ...technical, waiting: [gone, kim] }], limit: 100 });
  invites.bulk.mockResolvedValue({ delivery: 'email', items: [{ input: kim.email, email: kim.email, outcome: 'invited', message: '', invite: null, url: null, member: null }], seats_left: null });
  renderTab();
  expect(await screen.findByText('Waiting to join: Bob Former (deactivated in Freshdesk), Kim Vu')).toBeInTheDocument();
  fireEvent.click(await screen.findByRole('button', { name: 'Invite Kim Vu as Agent' }));
  await waitFor(() => expect(invites.bulk).toHaveBeenCalledWith(expect.objectContaining({ emails: [kim.email] }), expect.any(String)));
  fireEvent.click(screen.getByRole('button', { name: 'Edit Technical' }));
  expect(within(screen.getByRole('dialog')).getByText('Bob Former · bob@former.example · deactivated in Freshdesk')).toBeInTheDocument();
});

test('only people deactivated in Freshdesk waiting: no button, and no invite list is read', async () => {
  groups.listCounted.mockResolvedValue({ items: [{ ...technical, waiting: [{ external_id: '11', name: 'Bob Former', email: 'bob@former.example', invited: false, inactive_at_source: true }] }], limit: 100 });
  renderTab();
  expect(await screen.findByText('Waiting to join: Bob Former (deactivated in Freshdesk)')).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: /as Agent/ })).not.toBeInTheDocument();
  expect(screen.getByRole('link', { name: 'import page' })).toHaveAttribute('href', '/settings/data');
  expect(screen.getByRole('link', { name: 'import page' }).closest('p')).toHaveTextContent('To invite Bob Former, use the import page.');
  expect(invites.list).not.toHaveBeenCalled();
});

test('someone who may not run an import is not sent to its page', async () => {
  groups.listCounted.mockResolvedValue({ items: [{ ...technical, waiting: [{ external_id: '11', name: 'Bob Former', email: 'bob@former.example', invited: false, inactive_at_source: true }] }], limit: 100 });
  renderTab({ permissions: permissionsOf('admin').filter((each) => each !== 'imports:run') });
  expect(await screen.findByText('Waiting to join: Bob Former (deactivated in Freshdesk)')).toBeInTheDocument();
  expect(screen.queryByRole('link', { name: 'import page' })).not.toBeInTheDocument();
});

test('up to three deactivated people are named, more are counted, so the line is never read as about those just invited', async () => {
  const gone = (names: string[]) => ({ items: [{ ...technical, waiting: names.map((name, index) => ({ external_id: String(index + 11), name, email: `${index}@former.example`, invited: false, inactive_at_source: true })) }], limit: 100 });
  const line = async () => (await screen.findByRole('link', { name: 'import page' })).closest('p');
  groups.listCounted.mockResolvedValue(gone(['Bo', 'Cy']));
  const { client } = renderTab();
  expect(await line()).toHaveTextContent('To invite Bo or Cy, use the import page.');
  const say = async (names: string[]) => {
    groups.listCounted.mockResolvedValue(gone(names));
    await act(async () => { await client.refetchQueries({ queryKey: ['groups'] }); });
    return line();
  };
  expect(await say(['Bo', 'Cy', 'Dee'])).toHaveTextContent('To invite Bo, Cy or Dee, use the import page.');
  await say(['Bo', 'Cy', 'Dee', 'Eve', 'Fay']);
  await waitFor(async () => expect(await line()).toHaveTextContent('To invite the 5 people deactivated in Freshdesk, use the import page.'));
});
