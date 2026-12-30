import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import type { ImportPerson } from '../../api/imports';
import type { InviteBatch, InviteBatchItem } from '../../api/invites';
import type { Invite, TeamMember } from '../../api/schemas';
import { builtInRoles, rolesOf } from '../../test-roles';
import { ImportPeople } from './import-people';
import type { ImportPeopleProps } from './import-people';
import { useInvites } from './use-invites';

const { api, invitesApi } = vi.hoisted(() => ({
  api: { roles: vi.fn() },
  invitesApi: { list: vi.fn(), bulk: vi.fn(), create: vi.fn(), resend: vi.fn(), revoke: vi.fn(), opened: vi.fn() },
}));
vi.mock('../../api/client', async (load) => ({ ...(await load<typeof import('../../api/client')>()), api }));
vi.mock('../../api/invites', async (load) => ({ ...(await load<typeof import('../../api/invites')>()), invitesApi }));

const person = (change: Partial<ImportPerson>): ImportPerson => ({
  external_id: '101', name: 'Alice', email: 'alice@acme.example', active: true, linked_agent_id: null, linked_by_email: false, pending: false,
  updated_at: '2026-10-22T08:00:00Z', ...change,
});
const sam: TeamMember = { id: '33333333-3333-4333-8333-333333333333', email: 'sam@acme.example', first_name: '', last_name: '', display_name: 'Sam', roles: rolesOf('admin'), manageable: true, timezone_override: null, public_name: null,
  deactivated_at: null, last_active_at: null, open_conversations: 0 };
const invite = (email: string, change: Partial<Invite> = {}): Invite => ({
  id: `id-${email}`, email, roles: rolesOf('agent'), created_by_email: 'sam@acme.example', created_at: '2026-10-22T08:00:00Z',
  expires_at: '2099-01-01T00:00:00Z', used_at: null, revoked_at: null, state: 'sent', sent_at: '2026-10-22T08:00:00Z', opened_at: null, send_error: null, ...change,
});
const item = (email: string, change: Partial<InviteBatchItem> = {}): InviteBatchItem => ({
  input: email, email, outcome: 'invited', message: '', invite: invite(email), url: null, member: null, ...change,
});
const batch = (items: InviteBatchItem[], delivery: 'email' | 'link' = 'email'): InviteBatch => ({ delivery, items, seats_left: null });
const list = (items: Invite[] = [], change: { can_email?: boolean; seats_left?: number | null } = {}) => ({ items, can_email: true, seats_left: null, ...change });

type Extra = Partial<Omit<ImportPeopleProps, 'data' | 'people'>>;
function Harness({ people, ...props }: Extra & { people: ImportPerson[] }) {
  const { section } = useInvites(true);
  const handlers = { onLink: vi.fn(), onUnlink: vi.fn(), onRetry: vi.fn() };
  return <ImportPeople data={section} people={people} agents={[sam]} imported timezone="UTC" canInvite canRevoke {...handlers} {...props} />;
}
function show(people: ImportPerson[], props: Extra = {}) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  render(<QueryClientProvider client={client}><Harness people={people} {...props} /></QueryClientProvider>);
}
const team = [
  person({ external_id: '101', name: 'Sam F', email: 'sam@acme.example', linked_agent_id: sam.id, linked_by_email: true }),
  person({ external_id: '102', name: 'Bob', email: 'bob@acme.example' }),
  person({ external_id: '103', name: 'Carol', email: 'carol@acme.example' }),
  person({ external_id: '104', name: 'Dan', email: 'dan@acme.example' }),
  person({ external_id: '105', name: 'Old', email: 'old@acme.example', active: false }),
];
const rowOf = (name: string) => screen.getByText(name, { selector: '.import-person-name' }).closest('li') as HTMLElement;
const clipboard = (write: ReturnType<typeof vi.fn>) => Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText: write } });

beforeEach(() => {
  api.roles.mockResolvedValue({ items: builtInRoles });
  invitesApi.list.mockResolvedValue(list());
  for (const mock of [invitesApi.bulk, invitesApi.create, invitesApi.resend, invitesApi.revoke]) mock.mockReset();
});
afterEach(cleanup);

test('each Freshdesk agent says whether an agent here takes over their replies, and offers the next step', async () => {
  const onUnlink = vi.fn();
  const onLink = vi.fn();
  invitesApi.list.mockResolvedValue(list([invite('carol@acme.example')]));
  show([...team.slice(0, 3), person({ external_id: '104', name: 'Dan', email: 'dan@acme.example', linked_agent_id: sam.id, pending: true })], { onUnlink, onLink });
  await screen.findByText('Invite sent');
  expect(rowOf('Sam F')).toHaveTextContent('Linked to Sam');
  fireEvent.click(within(rowOf('Sam F')).getByRole('button', { name: 'Unlink Sam F' }));
  expect(onUnlink).toHaveBeenCalledWith('101');
  const bob = rowOf('Bob');
  expect(within(bob).getByRole('button', { name: 'Invite Bob by email' })).toBeInTheDocument();
  expect(within(bob).getByRole('button', { name: 'Link Bob to the chosen agent' })).toBeDisabled();
  fireEvent.change(within(bob).getByRole('combobox', { name: 'Link Bob to' }), { target: { value: sam.id } });
  fireEvent.click(within(bob).getByRole('button', { name: 'Link Bob to the chosen agent' }));
  expect(onLink).toHaveBeenCalledWith('102', sam.id);
  const carol = rowOf('Carol');
  expect(within(carol).queryByRole('button', { name: /^Invite/ })).not.toBeInTheDocument();
  expect(within(carol).getByRole('button', { name: 'Resend the invite of Carol' })).toBeInTheDocument();
  expect(within(carol).getByRole('button', { name: 'Revoke the invite of Carol' })).toBeInTheDocument();
  expect(rowOf('Dan')).toHaveTextContent('Moving their imported replies');
  // A row's state is not a live region: fifty of them would read fifty sentences every few seconds.
  expect(within(rowOf('Dan')).queryByRole('status')).not.toBeInTheDocument();
  expect(screen.queryByText(/sends a real invitation/)).not.toBeInTheDocument();
});

test('Invite all invites those still not here, not the inactive ones, and says so', async () => {
  invitesApi.bulk.mockResolvedValue(batch(['bob', 'carol', 'dan'].map((name) => item(`${name}@acme.example`, { invite: invite(`${name}@acme.example`, { state: 'sending', sent_at: null }) }))));
  show(team);
  expect(await screen.findByText('3 people are not in Colliedesk yet. They join as Agent.')).toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Invite all 3' }));
  const said = await screen.findByText('3 invites on their way. Each person is linked when they join.');
  expect(said).toHaveFocus();
  expect(invitesApi.bulk).toHaveBeenCalledWith({ emails: ['bob@acme.example', 'carol@acme.example', 'dan@acme.example'], delivery: 'email' }, expect.any(String));
});

test('a person who could not be invited says why in their row', async () => {
  invitesApi.bulk.mockResolvedValue(batch([item('bob@acme.example'), item('carol@acme.example', { outcome: 'no_seat', invite: null }), item('dan@acme.example', { outcome: 'email_limit', invite: null })]));
  show(team);
  fireEvent.click(await screen.findByRole('button', { name: 'Invite all 3' }));
  expect(await screen.findByText(/1 invite sent\. Each person is linked when they join\. 2 were not invited, see the list\./)).toBeInTheDocument();
  expect(rowOf('Carol')).toHaveTextContent('No seat left.');
  expect(rowOf('Dan')).toHaveTextContent('We cannot email this address right now. Make a link and send it yourself.');
  expect(within(rowOf('Dan')).getByRole('button', { name: 'Make a link for Dan' })).toBeInTheDocument();
});

test('one seat left warns before the press, none stops it', async () => {
  invitesApi.list.mockResolvedValue(list([], { seats_left: 1 }));
  show(team, { billingLink: true });
  expect(await screen.findByText('Only 1 seat left.')).toBeInTheDocument();
  expect(screen.getByRole('link', { name: 'Change the plan' })).toHaveAttribute('href', '/settings/billing');
  cleanup();
  invitesApi.list.mockResolvedValue(list([], { seats_left: 0 }));
  show(team);
  expect(await screen.findByText('No seats left.')).toBeInTheDocument();
  const all = screen.getByRole('button', { name: 'Invite all 3' });
  expect(all).toHaveAttribute('aria-disabled', 'true');
  fireEvent.click(all);
  expect(invitesApi.bulk).not.toHaveBeenCalled();
});

test('a server without mail makes links for all, shows them in the rows and copies them all', async () => {
  invitesApi.list.mockResolvedValue(list([], { can_email: false }));
  invitesApi.bulk.mockResolvedValue(batch(['bob', 'carol', 'dan'].map((name) => item(`${name}@acme.example`, { url: `https://desk.example.com/join?token=${name}` })), 'link'));
  const write = vi.fn().mockResolvedValue(undefined);
  clipboard(write);
  show(team);
  expect(await screen.findByText('This server cannot send email, so send each person their link yourself.')).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Make a link for Bob' })).toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Make links for all 3' }));
  expect(await screen.findByText('3 links made. Each shows only once, so copy them now.')).toBeInTheDocument();
  expect(invitesApi.bulk.mock.calls[0]![0].delivery).toBe('link');
  expect(within(rowOf('Bob')).getByRole('textbox', { name: 'Invite link for bob@acme.example' })).toHaveValue('https://desk.example.com/join?token=bob');
  const all = screen.getByRole('button', { name: 'Copy all' });
  expect(all).toHaveFocus();
  fireEvent.click(all);
  await waitFor(() => expect(write).toHaveBeenCalledWith(['bob', 'carol', 'dan'].map((name) => `${name}@acme.example: https://desk.example.com/join?token=${name}`).join('\n')));
});

test('Invite in a row moves the focus to what the row now says, with the name', async () => {
  invitesApi.bulk.mockResolvedValue(batch([item('bob@acme.example', { invite: invite('bob@acme.example', { state: 'sending', sent_at: null }) })]));
  show(team.slice(1, 2));
  const button = await screen.findByRole('button', { name: 'Invite Bob by email' });
  invitesApi.list.mockResolvedValue(list([invite('bob@acme.example', { state: 'sending', sent_at: null })]));
  fireEvent.click(button);
  const state = await screen.findByText('Invite sending', { exact: false });
  await waitFor(() => expect(state.closest('.import-person-state')).toHaveFocus());
  expect(state.closest('.import-person-state')).toHaveTextContent('Bob: Invite sending');
});

test('Copy new link shows the link in the row and takes its own button away', async () => {
  invitesApi.list.mockResolvedValue(list([invite('bob@acme.example', { state: 'link_made', sent_at: null })], { can_email: false }));
  invitesApi.resend.mockResolvedValue({ invite: invite('bob@acme.example', { state: 'link_made' }), url: 'https://desk.example.com/join?token=new' });
  clipboard(vi.fn().mockResolvedValue(undefined));
  show(team.slice(1, 2));
  fireEvent.click(await screen.findByRole('button', { name: 'Copy a new link for Bob' }));
  expect(await screen.findByRole('textbox', { name: 'Invite link for bob@acme.example' })).toHaveFocus();
  expect(screen.queryByRole('button', { name: 'Copy a new link for Bob' })).not.toBeInTheDocument();
});

test('a refused press shows its words in the row and keeps the button', async () => {
  invitesApi.list.mockResolvedValue(list([invite('bob@acme.example')]));
  invitesApi.resend.mockRejectedValue(new Error('API 502'));
  show(team.slice(1, 2));
  fireEvent.click(await screen.findByRole('button', { name: 'Resend the invite of Bob' }));
  expect(await within(rowOf('Bob')).findByRole('alert')).toHaveTextContent('The settings action failed. Try again.');
  expect(within(rowOf('Bob')).getByRole('button', { name: 'Resend the invite of Bob' })).toBeInTheDocument();
});

test('Revoke invite brings Invite back to the same row, focused', async () => {
  invitesApi.list.mockResolvedValueOnce(list([invite('bob@acme.example')])).mockResolvedValue(list([invite('bob@acme.example', { state: 'revoked', revoked_at: '2026-10-22T09:00:00Z' })]));
  invitesApi.revoke.mockResolvedValue(undefined);
  show(team.slice(1, 2));
  fireEvent.click(await screen.findByRole('button', { name: 'Revoke the invite of Bob' }));
  const back = await screen.findByRole('button', { name: 'Invite Bob by email' });
  await waitFor(() => expect(back).toHaveFocus());
});

test('before the import a link has nothing to move, so it shows as linked', async () => {
  show([person({ linked_agent_id: sam.id, linked_by_email: true, pending: true })], { imported: false });
  expect(await screen.findByText('Linked to Sam')).toBeInTheDocument();
  expect(screen.queryByText(/Moving/)).not.toBeInTheDocument();
});

test('agents that could not be loaded say so and can be asked again', () => {
  const onRetry = vi.fn();
  show([], { failed: true, onRetry });
  expect(screen.getByRole('alert')).toHaveTextContent('could not be loaded');
  fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
  expect(onRetry).toHaveBeenCalled();
});

test('the heading keeps one line; how linking works is the heading\'s tip', () => {
  show(team.slice(1, 2));
  expect(screen.getByText('Link each to a Colliedesk agent.')).toBeVisible();
  expect(screen.getByRole('button', { name: 'About Freshdesk agents' })).toHaveAccessibleDescription(
    /Their imported replies and the tickets they held then show that agent\. An agent links by itself when they join Colliedesk with the same email as in Freshdesk\./);
});

test('nothing is offered until both the team and the invites are read', async () => {
  invitesApi.list.mockReturnValue(new Promise(() => undefined));
  show(team);
  await waitFor(() => expect(api.roles).toHaveBeenCalled());
  expect(screen.queryByRole('button', { name: /^Invite|^Make/ })).not.toBeInTheDocument();
  expect(screen.queryByText(/not in Colliedesk yet/)).not.toBeInTheDocument();
  cleanup();
  invitesApi.list.mockResolvedValue(list());
  show(team, { agents: undefined });
  await screen.findByText('Bob');
  await new Promise((resolve) => { setTimeout(resolve, 20); });
  expect(screen.queryByRole('button', { name: /^Invite|^Make/ })).not.toBeInTheDocument();
  expect(screen.queryByText(/not in Colliedesk yet/)).not.toBeInTheDocument();
});

test('a list that cannot be read says so and is asked for again', async () => {
  invitesApi.list.mockRejectedValueOnce(new Error('API 500')).mockResolvedValue(list());
  show(team);
  expect(await screen.findByRole('alert')).toHaveTextContent('Invites could not be loaded.');
  expect(screen.queryByRole('button', { name: /^Invite/ })).not.toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
  expect(await screen.findByRole('button', { name: 'Invite all 3' })).toBeInTheDocument();
  cleanup();
  const onRetryAgents = vi.fn();
  show(team, { agents: undefined, agentsFailed: true, onRetryAgents });
  expect(await screen.findByRole('alert')).toHaveTextContent('Invites could not be loaded.');
  fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
  expect(onRetryAgents).toHaveBeenCalled();
});

test('a revoked invite takes its link out of Copy all and the count', async () => {
  const names = ['bob', 'carol', 'dan'];
  const pending = names.map((name) => invite(`${name}@acme.example`, { state: 'link_made', sent_at: null }));
  invitesApi.list.mockResolvedValue(list([], { can_email: false }));
  invitesApi.bulk.mockResolvedValue(batch(names.map((name) => item(`${name}@acme.example`, { url: `https://desk.example.com/join?token=${name}` })), 'link'));
  invitesApi.revoke.mockResolvedValue(undefined);
  const write = vi.fn().mockResolvedValue(undefined);
  clipboard(write);
  show(team);
  const all = await screen.findByRole('button', { name: 'Make links for all 3' });
  invitesApi.list.mockResolvedValue(list(pending, { can_email: false }));
  fireEvent.click(all);
  await screen.findByText('3 links made. Each shows only once, so copy them now.');
  invitesApi.list.mockResolvedValue(list([{ ...pending[0]!, state: 'revoked', revoked_at: '2026-10-22T09:00:00Z' }, ...pending.slice(1)], { can_email: false }));
  fireEvent.click(within(rowOf('Bob')).getByRole('button', { name: 'Revoke the invite of Bob' }));
  expect(await screen.findByText('2 links made. Each shows only once, so copy them now.')).toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Copy all' }));
  await waitFor(() => expect(write).toHaveBeenCalledWith(['carol', 'dan'].map((name) => `${name}@acme.example: https://desk.example.com/join?token=${name}`).join('\n')));
});

test('a row never speaks of a box this page does not have', async () => {
  invitesApi.bulk.mockResolvedValue(batch([item('bob@acme.example', { outcome: 'invalid_email', invite: null }), item('carol@acme.example', { outcome: 'no_seat', invite: null }),
    item('dan@acme.example', { outcome: 'already_invited' })]));
  show(team);
  fireEvent.click(await screen.findByRole('button', { name: 'Invite all 3' }));
  await screen.findByText(/were not invited, see the list/);
  expect(rowOf('Bob')).toHaveTextContent('Not an email address.');
  expect(rowOf('Carol')).toHaveTextContent('No seat left.');
  expect(rowOf('Dan')).toHaveTextContent('Already invited. No second email was sent.');
  expect(screen.queryByText(/above/)).not.toBeInTheDocument();
});

test('a Make link that fails keeps its button and the focus on it', async () => {
  invitesApi.bulk.mockResolvedValueOnce(batch([item('bob@acme.example', { outcome: 'email_limit', invite: null })])).mockRejectedValue(new Error('API 502'));
  show(team.slice(1, 2));
  fireEvent.click(await screen.findByRole('button', { name: 'Invite Bob by email' }));
  const make = await screen.findByRole('button', { name: 'Make a link for Bob' });
  make.focus();
  fireEvent.click(make);
  expect(await within(rowOf('Bob')).findByRole('alert')).toBeInTheDocument();
  expect(within(rowOf('Bob')).getByRole('button', { name: 'Make a link for Bob' })).toHaveFocus();
});

test('what a person may not do is not offered, and who is here or invited is not counted', async () => {
  invitesApi.list.mockResolvedValue(list([invite('bob@acme.example', { roles: rolesOf('admin') })]));
  const unlinkedSam = person({ external_id: '106', name: 'Sam F', email: 'SAM@acme.example' });
  show([...team.slice(1, 3), unlinkedSam], { canRevoke: false, myPermissions: ['team:invite'] });
  expect(await screen.findByRole('button', { name: 'Invite 1 person' })).toBeInTheDocument();
  await waitFor(() => expect(within(rowOf('Bob')).queryByRole('button', { name: /Resend/ })).not.toBeInTheDocument());
  expect(within(rowOf('Bob')).queryByRole('button', { name: /Revoke/ })).not.toBeInTheDocument();
  expect(within(rowOf('Sam F')).queryByRole('button', { name: /^Invite/ })).not.toBeInTheDocument();
  cleanup();
  invitesApi.list.mockResolvedValue(list([invite('carol@acme.example')]));
  show(team, { canInvite: false });
  // Carol's state shows once the list was read.
  await screen.findByText('Invite sent');
  expect(screen.queryByRole('button', { name: /^Invite/ })).not.toBeInTheDocument();
});
