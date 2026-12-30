import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, test, vi } from 'vitest';
import type { Conversation } from '../../../api/schemas';
import { PermissionsContext } from '../../../lib/permissions-context';
import { permissionsOf } from '../../../test-roles';
import { GroupFields } from './group-row';
import type { GroupFieldsProps } from './group-row';

const api = vi.hoisted(() => ({ me: vi.fn(), agents: vi.fn(), conversation: vi.fn(), groups: vi.fn() }));
vi.mock('../../../api/client', async (original) => ({ ...(await original()), api }));
vi.mock('../../../api/groups', async (original) => ({ ...(await original()), groupsQuery: { queryKey: ['groups'], queryFn: api.groups } }));

const uuid = (n: number) => `00000000-0000-4000-8000-${String(n).padStart(12, '0')}`;
const person = (n: number, name: string, extra: Record<string, unknown> = {}) => ({ id: uuid(n), name, email: `${n}@acme.example`, active: true, ...extra });
const me = uuid(1);
const ann = person(1, 'Ann Lee');
const bob = person(2, 'Bob Tran');
const sam = person(3, 'Sam Lee');
const emi = person(4, 'Emi Sato');
const agents = [ann, bob, sam, emi].map((each) => ({ id: each.id, first_name: '', display_name: each.name, email: each.email, deactivated_at: null }));
const group = (n: number, name: string, members: ReturnType<typeof person>[], extra: Record<string, unknown> = {}) => ({
  id: uuid(100 + n), name, description: '', mine: false, archived_at: null, member_count: members.length, members, waiting: [], open_conversations: null, conversations: null, imported_from: null,
  updated_at: '2026-12-25T10:00:00Z', ...extra,
});
const billing = group(1, 'Billing', [ann, bob]);
const technical = group(2, 'Technical', [emi]);
const vip = group(3, 'VIP', []);

const conversation = (over: Partial<Conversation> = {}) => ({
  id: uuid(900), group: { id: billing.id, name: 'Billing', archived: false }, assignee_id: null, ...over,
}) as Conversation;

beforeEach(() => {
  vi.clearAllMocks();
  api.me.mockResolvedValue({ agent: { id: me } });
  api.agents.mockResolvedValue({ items: agents });
  api.groups.mockResolvedValue({ items: [billing, technical, vip], limit: 100 });
});

function renderFields(props: Partial<GroupFieldsProps> = {}, { permissions = permissionsOf('admin') as string[] } = {}) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  client.setQueryData(['me'], { agent: { id: me } });
  const onUpdate = props.onUpdate ?? vi.fn().mockResolvedValue(undefined);
  const node = (next: Partial<GroupFieldsProps>) => <QueryClientProvider client={client}><PermissionsContext.Provider value={permissions}>
    <GroupFields conversation={conversation()} assigneeRow={<div>the select</div>} {...next} onUpdate={onUpdate} /></PermissionsContext.Provider></QueryClientProvider>;
  const view = render(node(props));
  return { onUpdate, rerender: (next: Partial<GroupFieldsProps>) => view.rerender(node({ ...props, ...next })) };
}

const open = (name: string | RegExp) => {
  const summary = screen.getByLabelText(name, { selector: 'summary' });
  const details = summary.closest('details') as HTMLDetailsElement;
  details.open = true;
  fireEvent(details, new Event('toggle'));
  return details;
};
const options = (details: HTMLElement) => within(details).getAllByRole('button').map((button) => button.textContent);

test('with no group in the workspace there is no Group row and Assignee is as before', async () => {
  api.groups.mockResolvedValue({ items: [], limit: 100 });
  renderFields({ conversation: conversation({ group: null }) });
  expect(await screen.findByText('the select')).toBeInTheDocument();
  await waitFor(() => expect(api.groups).toHaveBeenCalled());
  expect(screen.queryByText('Group')).not.toBeInTheDocument();
});

test('in no group the menu says so, and Assignee stays the select', async () => {
  const { onUpdate } = renderFields({ conversation: conversation({ group: null }) });
  await screen.findByLabelText('Group No group', { selector: 'summary' });
  expect(screen.getByText('the select')).toBeInTheDocument();
  const menu = open('Group No group');
  expect(options(menu)).toEqual(['Billing', 'Technical', 'VIP', 'No group']);
  fireEvent.click(within(menu).getByRole('button', { name: 'Billing' }));
  await waitFor(() => expect(onUpdate).toHaveBeenCalledWith(uuid(900), { group_id: billing.id }));
});

test('past ten groups a search narrows them and No group stays', async () => {
  api.groups.mockResolvedValue({ items: Array.from({ length: 11 }, (_, index) => group(index + 1, `Region ${index + 1}`, [])), limit: 100 });
  renderFields({ conversation: conversation({ group: null }) });
  await screen.findByLabelText('Group No group', { selector: 'summary' });
  const menu = open('Group No group');
  const find = within(menu).getByRole('searchbox', { name: 'Find a group' });
  expect(find).toHaveFocus();
  fireEvent.change(find, { target: { value: 'region 1' } });
  expect(options(menu)).toEqual(['Region 1', 'Region 10', 'Region 11', 'No group']);
  fireEvent.change(find, { target: { value: 'zzz' } });
  expect(within(menu).getByText('No group matches.')).toBeInTheDocument();
  expect(options(menu)).toEqual(['No group']);
});

test('a group picked back before the first move is saved is sent too, and stays shown', async () => {
  const done: (() => void)[] = [];
  const onUpdate = vi.fn(() => new Promise<void>((resolve) => { done.push(resolve); }));
  renderFields({ onUpdate });
  await screen.findByLabelText('Assignee Unassigned', { selector: 'summary' });
  fireEvent.click(within(open('Group Billing')).getByRole('button', { name: 'Technical' }));
  await screen.findByLabelText('Group Technical', { selector: 'summary' });
  fireEvent.click(within(open('Group Technical')).getByRole('button', { name: 'Billing' }));
  await waitFor(() => expect(onUpdate).toHaveBeenCalledTimes(2));
  expect(onUpdate).toHaveBeenLastCalledWith(uuid(900), { group_id: billing.id });
  fireEvent.click(within(open('Group Billing')).getByRole('button', { name: 'VIP' }));
  await act(async () => done[0]());
  // The first answer does not take back what was picked after it.
  expect(screen.getByLabelText('Group VIP', { selector: 'summary' })).toBeInTheDocument();
});

test('a late refusal of an earlier pick says nothing once another was made', async () => {
  const refuse: ((error: Error) => void)[] = [];
  const onUpdate = vi.fn(() => new Promise<void>((_, reject) => { refuse.push(reject); }));
  renderFields({ onUpdate });
  await screen.findByLabelText('Assignee Unassigned', { selector: 'summary' });
  fireEvent.click(within(open('Group Billing')).getByRole('button', { name: 'Technical' }));
  await screen.findByLabelText('Group Technical', { selector: 'summary' });
  fireEvent.click(within(open('Group Technical')).getByRole('button', { name: 'VIP' }));
  await waitFor(() => expect(onUpdate).toHaveBeenCalledTimes(2));
  await act(async () => refuse[0](new Error('refused')));
  expect(screen.queryByRole('alert')).not.toBeInTheDocument();
  expect(screen.getByLabelText('Group VIP', { selector: 'summary' })).toBeInTheDocument();
});

test('an archived group with no group in use says only No group, not that none matches', async () => {
  api.groups.mockResolvedValue({ items: [], limit: 100 });
  renderFields({ conversation: conversation({ group: { id: billing.id, name: 'Billing', archived: true } }) });
  await screen.findByLabelText('Group Billing (archived)', { selector: 'summary' });
  const menu = open('Group Billing (archived)');
  expect(options(menu)).toEqual(['No group']);
  expect(within(menu).queryByText('No group matches.')).not.toBeInTheDocument();
});

describe('assigning within the group', () => {
  test('Me first, then the active members, Unassigned, and the way outside', async () => {
    api.groups.mockResolvedValue({ items: [group(1, 'Billing', [ann, bob, person(5, 'Old Account', { active: false })]), technical], limit: 100 });
    const { onUpdate } = renderFields();
    await screen.findByLabelText('Assignee Unassigned', { selector: 'summary' });
    expect(screen.queryByText('the select')).not.toBeInTheDocument();
    const menu = open('Assignee Unassigned');
    expect(options(menu)).toEqual(['Me', 'Bob Tran', 'Unassigned', 'Someone outside Billing…']);
    expect(within(menu).getByRole('button', { name: 'Unassigned' })).toHaveAttribute('aria-pressed', 'true');
    fireEvent.click(within(menu).getByRole('button', { name: 'Bob Tran' }));
    await waitFor(() => expect(onUpdate).toHaveBeenCalledWith(uuid(900), { assignee_id: bob.id }));
  });

  test('who holds it from outside is listed and ticked, named as outside', async () => {
    renderFields({ conversation: conversation({ assignee_id: sam.id }) });
    await screen.findByLabelText('Assignee Sam Lee', { selector: 'summary' });
    const menu = open('Assignee Sam Lee');
    const holder = within(menu).getByRole('button', { name: /Sam Lee/ });
    expect(holder).toHaveTextContent('Sam Lee not in Billing');
    expect(holder).toHaveAttribute('aria-pressed', 'true');
  });

  test('Someone outside the group changes the menu in place, keeps it open and takes the focus', async () => {
    const { onUpdate } = renderFields();
    await screen.findByLabelText('Assignee Unassigned', { selector: 'summary' });
    const menu = open('Assignee Unassigned');
    const outside = within(menu).getByRole('button', { name: 'Someone outside Billing…' });
    outside.focus();
    fireEvent.click(outside);
    expect(menu.open).toBe(true);
    expect(options(menu)).toEqual(['Me', 'Bob Tran', 'Emi Sato', 'Sam Lee', 'Unassigned']);
    expect(within(menu).getByRole('button', { name: 'Me' })).toHaveFocus();
    fireEvent.click(within(menu).getByRole('button', { name: 'Sam Lee' }));
    await waitFor(() => expect(onUpdate).toHaveBeenCalledWith(uuid(900), { assignee_id: sam.id }));
  });

  test('more than eight people get a search, and a press from it keeps the menu open', async () => {
    const many = Array.from({ length: 8 }, (_, index) => ({ id: uuid(20 + index), first_name: '', display_name: `Person ${index}`, email: 'p@acme.example', deactivated_at: null }));
    api.agents.mockResolvedValue({ items: [...agents, ...many] });
    const { onUpdate } = renderFields();
    await screen.findByLabelText('Assignee Unassigned', { selector: 'summary' });
    const menu = open('Assignee Unassigned');
    await waitFor(() => expect(within(menu).getByRole('button', { name: 'Someone outside Billing…' })).toBeInTheDocument());
    fireEvent.click(within(menu).getByRole('button', { name: 'Someone outside Billing…' }));
    const find = within(menu).getByRole('searchbox', { name: 'Find a person' });
    expect(find).toHaveFocus();
    // A press on a button that takes no focus (Safari) blurs the field to the box around the list, not out of the menu.
    fireEvent.blur(find, { relatedTarget: find.closest('.grp-menu') });
    expect(menu.open).toBe(true);
    fireEvent.change(find, { target: { value: 'person 3' } });
    expect(options(menu)).toEqual(['Person 3', 'Unassigned']);
    fireEvent.click(within(menu).getByRole('button', { name: 'Person 3' }));
    await waitFor(() => expect(onUpdate).toHaveBeenCalledWith(uuid(900), { assignee_id: uuid(23) }));
    // The next opening is the short list again.
    menu.open = false;
    fireEvent(menu, new Event('toggle'));
    expect(within(menu).queryByRole('searchbox')).not.toBeInTheDocument();
  });

  test('a group with no one active offers everyone, and says why', async () => {
    renderFields({ conversation: conversation({ group: { id: vip.id, name: 'VIP', archived: false } }) });
    await screen.findByLabelText('Assignee Unassigned', { selector: 'summary' });
    const menu = open('Assignee Unassigned');
    expect(within(menu).getByText('No one active in VIP, so everyone is listed.')).toBeInTheDocument();
    expect(options(menu)).toEqual(['Me', 'Bob Tran', 'Emi Sato', 'Sam Lee', 'Unassigned']);
  });

  test('without team:read, or without conversations:update, Assignee is as before', async () => {
    renderFields({}, { permissions: permissionsOf('agent').filter((name) => name !== 'team:read') });
    expect(await screen.findByText('the select')).toBeInTheDocument();
    expect(screen.getByLabelText('Group Billing', { selector: 'summary' })).toBeInTheDocument();
  });

  test('someone who may not change it reads the group as text', async () => {
    renderFields({}, { permissions: permissionsOf('agent').filter((name) => name !== 'conversations:update') });
    expect(await screen.findByText('the select')).toBeInTheDocument();
    expect(screen.getByText('Billing')).toHaveClass('grp-fixed');
    expect(screen.queryByRole('group')).not.toBeInTheDocument();
  });

  test('an archived group says so', async () => {
    renderFields({ conversation: conversation({ group: { id: billing.id, name: 'Billing', archived: true } }) });
    expect(await screen.findByLabelText('Group Billing (archived)', { selector: 'summary' })).toBeInTheDocument();
  });
});

describe('a move that unassigns', () => {
  const moved = (assignee: string | null = sam.id) => {
    const before = conversation({ assignee_id: assignee });
    const after = conversation({ group: { id: technical.id, name: 'Technical', archived: false }, assignee_id: null });
    const onUpdate = vi.fn().mockResolvedValue(after);
    return { before, after, onUpdate };
  };
  const move = async () => {
    await screen.findByLabelText('Group Billing', { selector: 'summary' });
    const menu = open('Group Billing');
    fireEvent.click(await within(menu).findByRole('button', { name: 'Technical' }));
  };

  test('says who lost it, and Undo puts both back', async () => {
    const { before, after, onUpdate } = moved();
    const view = renderFields({ conversation: before, onUpdate });
    await move();
    view.rerender({ conversation: after });
    expect(await screen.findByText('Moved to Technical. Sam Lee is not in it, so it is unassigned.')).toBeInTheDocument();
    api.conversation.mockResolvedValue(after);
    fireEvent.click(screen.getByRole('button', { name: 'Undo' }));
    await waitFor(() => expect(onUpdate).toHaveBeenLastCalledWith(before.id, { group_id: billing.id, assignee_id: sam.id }));
    view.rerender({ conversation: before });
    expect(await screen.findByText('Back in Billing, assigned to Sam Lee.')).toBeInTheDocument();
    expect(screen.getByLabelText('Group Billing', { selector: 'summary' })).toHaveFocus();
  });

  test('says you when it was yours', async () => {
    const { before, after, onUpdate } = moved(me);
    const view = renderFields({ conversation: before, onUpdate });
    await move();
    view.rerender({ conversation: after });
    expect(await screen.findByText('Moved to Technical. You are not in it, so it is unassigned.')).toBeInTheDocument();
  });

  test('a move that unassigns nobody says nothing', async () => {
    const after = conversation({ group: { id: technical.id, name: 'Technical', archived: false }, assignee_id: emi.id });
    const onUpdate = vi.fn().mockResolvedValue(after);
    const view = renderFields({ conversation: conversation({ assignee_id: emi.id }), onUpdate });
    await move();
    await act(async () => {});
    view.rerender({ conversation: after });
    expect(screen.queryByText(/Moved to/)).not.toBeInTheDocument();
  });

  test('a second press on Undo while the first runs does nothing', async () => {
    const onUpdate = vi.fn().mockResolvedValue(conversation({ group: { id: technical.id, name: 'Technical', archived: false }, assignee_id: null }));
    const { rerender } = renderFields({ onUpdate, conversation: conversation({ assignee_id: sam.id }) });
    await screen.findByLabelText('Assignee Sam Lee', { selector: 'summary' });
    fireEvent.click(within(open('Group Billing')).getByRole('button', { name: 'Technical' }));
    await waitFor(() => expect(onUpdate).toHaveBeenCalled());
    rerender({ conversation: conversation({ group: { id: technical.id, name: 'Technical', archived: false }, assignee_id: null }) });
    api.conversation.mockReturnValue(new Promise(() => {}));
    const undo = await screen.findByRole('button', { name: 'Undo' });
    fireEvent.click(undo);
    fireEvent.click(undo);
    expect(api.conversation).toHaveBeenCalledTimes(1);
  });

  test('Undo never takes it from someone who took it since, nor moves what moved again', async () => {
    const { before, after, onUpdate } = moved();
    const view = renderFields({ conversation: before, onUpdate });
    await move();
    view.rerender({ conversation: after });
    api.conversation.mockResolvedValue({ ...after, assignee_id: emi.id });
    fireEvent.click(await screen.findByRole('button', { name: 'Undo' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('Not undone: Emi Sato took it since.');
    expect(onUpdate).toHaveBeenCalledTimes(1);
  });

  test('Undo says so when the group changed again', async () => {
    const { before, after, onUpdate } = moved();
    const view = renderFields({ conversation: before, onUpdate });
    await move();
    view.rerender({ conversation: after });
    api.conversation.mockResolvedValue({ ...after, group: { id: vip.id, name: 'VIP', archived: false } });
    fireEvent.click(await screen.findByRole('button', { name: 'Undo' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('Not undone: someone moved it since.');
    expect(onUpdate).toHaveBeenCalledTimes(1);
  });

  test('a move that did not save says so', async () => {
    renderFields({ onUpdate: vi.fn().mockRejectedValue(new Error('offline')) });
    await move();
    expect(await screen.findByRole('alert')).toHaveTextContent('Group not saved. Try again.');
  });
});

test('the Assignee menu of a group names people by first name, by display name the two who share one', async () => {
  const named = (each: ReturnType<typeof person>, first_name: string) => ({ id: each.id, first_name, display_name: each.name, email: each.email, deactivated_at: null });
  api.agents.mockResolvedValue({ items: [named(ann, 'Ann'), named(bob, 'Bob'), named(sam, 'Sam'), named(emi, 'sam')] });
  renderFields({ conversation: conversation({ assignee_id: bob.id }) });
  await screen.findByLabelText('Assignee Bob', { selector: 'summary' });
  const menu = open('Assignee Bob');
  fireEvent.click(within(menu).getByRole('button', { name: 'Someone outside Billing…' }));
  expect(options(menu)).toEqual(['Me', 'Bob', 'Emi Sato', 'Sam Lee', 'Unassigned']);
});

test('a person listed by first name is still found by their full name', async () => {
  const many = Array.from({ length: 12 }, (_, index) => ({ id: uuid(20 + index), first_name: `Pat${index}`, display_name: `Pat${index} Stone`, email: `pat${index}@acme.example`, deactivated_at: null }));
  api.agents.mockResolvedValue({ items: [...many, { id: emi.id, first_name: 'Emi', display_name: 'Emi Sato', email: emi.email, deactivated_at: null }] });
  renderFields({ conversation: conversation() });
  await screen.findByLabelText('Assignee Unassigned', { selector: 'summary' });
  const menu = open('Assignee Unassigned');
  fireEvent.click(within(menu).getByRole('button', { name: 'Someone outside Billing…' }));
  fireEvent.change(within(menu).getByRole('searchbox'), { target: { value: 'sato' } });
  expect(options(menu)).toEqual(['Emi', 'Unassigned']);
});
