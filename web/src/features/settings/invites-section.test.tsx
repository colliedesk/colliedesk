import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { ConflictError, PlanLimitError } from '../../api/client';
import type { Invite, Role } from '../../api/schemas';
import type { InviteBatch, InviteBatchItem } from '../../api/invites';
import { builtInRoles, rolesOf } from '../../test-roles';
import { InvitesSection } from './invites-section';
import { useInviteDraft } from './use-invite-draft';
import { useInvites } from './use-invites';

const { api, invitesApi } = vi.hoisted(() => ({
  api: { roles: vi.fn(), agents: vi.fn() },
  invitesApi: { list: vi.fn(), bulk: vi.fn(), create: vi.fn(), resend: vi.fn(), revoke: vi.fn(), opened: vi.fn() },
}));
vi.mock('../../api/client', async (load) => ({ ...(await load<typeof import('../../api/client')>()), api }));
vi.mock('../../api/invites', async (load) => ({ ...(await load<typeof import('../../api/invites')>()), invitesApi }));

const agentRole = builtInRoles.find((role: Role) => role.system === 'agent')!;
const invite = (email: string, change: Partial<Invite> = {}): Invite => ({
  id: `id-${email}`, email, roles: rolesOf('agent'), created_by_email: 'sam@acme.example', created_at: '2026-12-25T10:41:00Z',
  expires_at: '2099-01-01T22:41:00Z', used_at: null, revoked_at: null, state: 'sent', sent_at: '2026-12-25T10:41:00Z', opened_at: null, send_error: null, ...change,
});
const item = (input: string, change: Partial<InviteBatchItem> = {}): InviteBatchItem => ({
  input, email: input, outcome: 'invited', message: '', invite: invite(input, { state: 'sending' }), url: null, member: null, ...change,
});
const batch = (items: InviteBatchItem[], delivery: 'email' | 'link' = 'email'): InviteBatch => ({ delivery, items, seats_left: null });
const list = (items: Invite[], change: { can_email?: boolean; seats_left?: number | null } = {}) => ({ items, can_email: true, seats_left: null, ...change });

interface Options { canCreate?: boolean; canRevoke?: boolean; canManageRoles?: boolean; billingLink?: boolean; permissions?: readonly string[]; onPeople?: () => void }

function Harness({ canCreate = true, canRevoke = true, canManageRoles = true, billingLink = false, permissions, onPeople }: Options) {
  const draft = useInviteDraft();
  const { section, revokeError } = useInvites(true);
  return <>
    {revokeError && <p role="alert">{revokeError}</p>}
    <InvitesSection {...section} timezone="UTC" canCreateInvites={canCreate} canRevokeInvites={canRevoke} canManageRoles={canManageRoles}
      billingLink={billingLink} myPermissions={permissions} onPeople={onPeople} draft={draft} />
  </>;
}

function show(options: Options = {}) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  render(<QueryClientProvider client={client}><Harness {...options} /></QueryClientProvider>);
}

// ready waits for the roles the press gives.
const ready = () => screen.findByRole('button', { name: 'Roles Agent' });
const box = () => screen.findByRole('textbox', { name: 'Email addresses' }) as Promise<HTMLTextAreaElement>;
const type = async (text: string) => { await ready(); const field = await box(); fireEvent.change(field, { target: { value: text } }); return field; };
const five = ['ann', 'bob', 'chi', 'dev', 'emi'].map((name) => `${name}@acme.example`);
const press = (name: string | RegExp) => fireEvent.click(screen.getByRole('button', { name }));
// choose picks an entry of the open ⋯ menu.
const choose = (name: string) => fireEvent.click(screen.getByRole('menuitem', { name }));
const clipboard = (write: ReturnType<typeof vi.fn>) => Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText: write } });

beforeEach(() => {
  api.roles.mockResolvedValue({ items: builtInRoles });
  api.agents.mockResolvedValue({ items: [] });
  invitesApi.list.mockResolvedValue(list([]));
  for (const mock of [invitesApi.bulk, invitesApi.create, invitesApi.resend, invitesApi.revoke]) mock.mockReset();
});
afterEach(() => { cleanup(); vi.useRealTimers(); });

test('five pasted addresses take one press: every one goes in one call, and the box empties', async () => {
  invitesApi.bulk.mockResolvedValue(batch(five.map((email) => item(email))));
  show();
  await type(five.join(', '));
  expect(screen.getByText('5 people')).toBeInTheDocument();
  press('Send 5 invites');
  expect(await screen.findByText('5 invites on their way.')).toBeInTheDocument();
  expect(invitesApi.bulk).toHaveBeenCalledTimes(1);
  expect(invitesApi.bulk).toHaveBeenCalledWith({ emails: five, role_ids: [agentRole.id], delivery: 'email' }, expect.stringMatching(/^[\x21-\x7e]{1,200}$/));
  expect(await box()).toHaveValue('');
});

test('a mixed answer leaves only what can still be invited in the box, and says what happened to each', async () => {
  invitesApi.bulk.mockResolvedValue(batch([
    item('bob@acme', { email: null, outcome: 'invalid_email', invite: null }),
    item('emi@acme.example', { outcome: 'no_seat', invite: null }),
    item('joy@mail.example', { outcome: 'email_limit', invite: null }),
    item('gus@acme.example', { outcome: 'already_invited', invite: invite('gus@acme.example') }),
    item('hoa@acme.example', { outcome: 'already_member', invite: null, member: { id: 'm1', role_ids: ['r1'] } }),
    item('ian@acme.example', { outcome: 'deactivated', invite: null }),
    item('ann@acme.example'),
  ]));
  show();
  await type('bob@acme\nemi@acme.example\njoy@mail.example\ngus@acme.example\nhoa@acme.example\nian@acme.example\nann@acme.example');
  press('Send 6 invites');
  const head = await screen.findByText('1 invite on its way. 6 addresses were not invited.');
  expect(head).toHaveFocus();
  expect(await box()).toHaveValue('bob@acme\nemi@acme.example\njoy@mail.example');
  const result = screen.getByRole('region', { name: 'Last invites' });
  for (const text of ['Not an email address. Fix it above and send again.', 'No seat left. Still in the box above.', 'We cannot email this address right now. Make a link and send it yourself.',
    'Already invited. No second email was sent.', 'Deactivated. Reactivate them in']) expect(within(result).getByText(text, { exact: false })).toBeInTheDocument();
  expect(within(result).getByRole('button', { name: 'Resend the invite of gus@acme.example' })).toBeInTheDocument();
  // ann was invited: the list below shows her, so the result does not repeat her.
  expect(within(result).queryByText('ann@acme.example')).not.toBeInTheDocument();
});

test('a lost answer says nobody is invited twice, keeps the box, and sends the same key again', async () => {
  invitesApi.bulk.mockRejectedValueOnce(new Error('API 502')).mockResolvedValue(batch([item('ann@acme.example')]));
  show();
  await type('ann@acme.example');
  press('Send 1 invite');
  expect(await screen.findByRole('alert')).toHaveTextContent('Could not tell whether the invites went out. Send again: nobody is invited twice.');
  expect(await box()).toHaveValue('ann@acme.example');
  press('Send 1 invite');
  expect(await screen.findByText('1 invite on its way.')).toBeInTheDocument();
  expect(invitesApi.bulk.mock.calls[0]![1]).toBe(invitesApi.bulk.mock.calls[1]![1]);
});

test('a refusal says the server\'s words', async () => {
  invitesApi.bulk.mockRejectedValue(new PlanLimitError('The plan has no seat left.'));
  show();
  await type('ann@acme.example');
  press('Send 1 invite');
  expect(await screen.findByRole('alert')).toHaveTextContent('The plan has no seat left.');
});

test('pressing with an empty box says what to type, and Ctrl+Enter sends', async () => {
  invitesApi.bulk.mockResolvedValue(batch([item('ann@acme.example')]));
  show();
  await ready();
  press('Send invites');
  expect(screen.getByRole('alert')).toHaveTextContent('Type or paste at least one email address.');
  expect(await box()).toHaveFocus();
  expect(await box()).toHaveAttribute('aria-invalid', 'true');
  expect(invitesApi.bulk).not.toHaveBeenCalled();
  const field = await type('ann@acme.example');
  expect(screen.queryByRole('alert')).not.toBeInTheDocument();
  fireEvent.keyDown(field, { key: 'Enter', ctrlKey: true });
  expect(await screen.findByText('1 invite on its way.')).toBeInTheDocument();
});

test('while the invites go, the box is read only and pressing again does nothing', async () => {
  let answer!: (value: InviteBatch) => void;
  invitesApi.bulk.mockReturnValue(new Promise((resolve) => { answer = resolve; }));
  show();
  await type('ann@acme.example');
  press('Send 1 invite');
  const sending = await screen.findByRole('button', { name: 'Sending…' });
  expect(sending).toHaveAttribute('aria-disabled', 'true');
  expect(sending).not.toBeDisabled();
  expect(await box()).toHaveAttribute('readonly');
  fireEvent.click(sending);
  press('Make links instead');
  answer(batch([item('ann@acme.example')]));
  expect(await screen.findByText('1 invite on its way.')).toBeInTheDocument();
  expect(invitesApi.bulk).toHaveBeenCalledTimes(1);
});

test('seats go in the order typed: fewer than the list warns, none stops the press', async () => {
  invitesApi.list.mockResolvedValue(list([], { seats_left: 3 }));
  show({ billingLink: true });
  await type(five.join('\n'));
  expect(screen.getByText('5 people · 3 seats left')).toBeInTheDocument();
  expect(screen.getByText('Only 3 seats left.')).toBeInTheDocument();
  expect(screen.getByRole('link', { name: 'Change the plan' })).toHaveAttribute('href', '/settings/billing');
  expect(screen.getByRole('button', { name: 'Send 5 invites' })).not.toHaveAttribute('aria-disabled');
  cleanup();
  invitesApi.list.mockResolvedValue(list([], { seats_left: 0 }));
  show();
  await type('ann@acme.example');
  expect(screen.getByText('No seats left.')).toBeInTheDocument();
  expect(screen.getByText('Revoke a waiting invite, or ask an admin to change the plan.')).toBeInTheDocument();
  const send = screen.getByRole('button', { name: 'Send 1 invite' });
  expect(send).toHaveAttribute('aria-disabled', 'true');
  fireEvent.click(send);
  expect(invitesApi.bulk).not.toHaveBeenCalled();
});

test('over fifty goes fifty at a time and leaves the rest in the box', async () => {
  const many = Array.from({ length: 62 }, (_, at) => `p${at}@acme.example`);
  invitesApi.bulk.mockResolvedValue(batch(many.slice(0, 50).map((email) => item(email))));
  show();
  await type(many.join('\n'));
  expect(screen.getByText('50 people at a time.')).toBeInTheDocument();
  expect(screen.getByText('The other 12 stay in the box for the next press.')).toBeInTheDocument();
  press('Send first 50 invites');
  await screen.findByText('50 invites on their way.');
  expect(invitesApi.bulk.mock.calls[0]![0].emails).toHaveLength(50);
  expect((await box()).value.split('\n')).toEqual(many.slice(50));
});

test('Make links instead shows each link once, and Copy all copies one line per person', async () => {
  const links = ['ann', 'bob'].map((name) => item(`${name}@acme.example`, { url: `https://desk.example.com/join?token=${name}` }));
  invitesApi.bulk.mockResolvedValue(batch(links, 'link'));
  const write = vi.fn().mockResolvedValue(undefined);
  clipboard(write);
  show();
  await type('ann@acme.example\nbob@acme.example');
  press('Make links instead');
  expect(await screen.findByText('2 links made. Each shows only once, so copy them now.')).toBeInTheDocument();
  expect(invitesApi.bulk.mock.calls[0]![0].delivery).toBe('link');
  expect(screen.getByRole('textbox', { name: 'Invite link for ann@acme.example' })).toHaveValue('https://desk.example.com/join?token=ann');
  expect(screen.getByRole('button', { name: 'Copy the link for bob@acme.example' })).toBeInTheDocument();
  const all = screen.getByRole('button', { name: 'Copy all' });
  expect(all).toHaveFocus();
  fireEvent.click(all);
  expect(await screen.findByText('Copied 2 links.')).toBeInTheDocument();
  expect(write).toHaveBeenCalledWith('ann@acme.example: https://desk.example.com/join?token=ann\nbob@acme.example: https://desk.example.com/join?token=bob');
});

test('a repeat of a link press says the links were shown once, and each row can make a new one', async () => {
  invitesApi.bulk.mockResolvedValue(batch([item('ann@acme.example')], 'link'));
  invitesApi.resend.mockResolvedValue({ invite: invite('ann@acme.example', { state: 'link_made' }), url: 'https://desk.example.com/join?token=new' });
  clipboard(vi.fn().mockRejectedValue(new Error('denied')));
  show();
  await type('ann@acme.example');
  press('Make links instead');
  expect(await screen.findByText('These links were made by an earlier press, and links show only once.')).toBeInTheDocument();
  expect(screen.getByText('To get a link, make a new one.')).toBeInTheDocument();
  press('Copy a new link for ann@acme.example');
  const field = await screen.findByRole('textbox', { name: 'Invite link for ann@acme.example' });
  expect(field).toHaveFocus();
  expect(await screen.findByText('Shown only once. Press Copy to copy it.')).toBeInTheDocument();
  expect(invitesApi.resend).toHaveBeenCalledWith('id-ann@acme.example', 'link', expect.any(String));
});

test('a server without mail offers only links, and no email in any menu', async () => {
  invitesApi.list.mockResolvedValue(list([invite('emi@acme.example', { state: 'link_made', sent_at: null })], { can_email: false }));
  show();
  await type('ann@acme.example');
  expect(screen.getByText('This server cannot send email, so send each person their link yourself.')).toBeInTheDocument();
  expect(screen.getByRole('link', { name: /Set up email/ })).toHaveAttribute('href', 'https://colliedesk.com/docs/self-host/email');
  expect(screen.getByRole('button', { name: 'Make 1 link' })).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Make links instead' })).not.toBeInTheDocument();
  press('Actions for emi@acme.example');
  expect(screen.getAllByRole('menuitem').map((entry) => entry.textContent)).toEqual(['Copy new link', 'Revoke']);
});

test('email_limit offers a link made with the roles of that press, and the address leaves the box', async () => {
  invitesApi.bulk.mockResolvedValueOnce(batch([item('joy@mail.example', { outcome: 'email_limit', invite: null })]))
    .mockResolvedValue(batch([item('joy@mail.example', { url: 'https://desk.example.com/join?token=joy' })], 'link'));
  clipboard(vi.fn().mockResolvedValue(undefined));
  show();
  await type('joy@mail.example');
  press('Send 1 invite');
  fireEvent.click(await screen.findByRole('button', { name: 'Make a link for joy@mail.example' }));
  expect(await screen.findByRole('textbox', { name: 'Invite link for joy@mail.example' })).toHaveValue('https://desk.example.com/join?token=joy');
  expect(await screen.findByText('Copied. Shown only once.')).toBeInTheDocument();
  expect(invitesApi.bulk.mock.calls[1]![0]).toEqual({ emails: ['joy@mail.example'], role_ids: [agentRole.id], delivery: 'link' });
  expect(await box()).toHaveValue('');
});

test('Make sign-in link keeps the roles the member holds and says what the link does', async () => {
  api.agents.mockResolvedValue({ items: [{ id: 'm1', manageable: true }] });
  invitesApi.bulk.mockResolvedValue(batch([item('hoa@acme.example', { outcome: 'already_member', invite: null, member: { id: 'm1', role_ids: ['r-admin', 'r-kb'] } })]));
  invitesApi.create.mockResolvedValue({ invite: invite('hoa@acme.example', { state: 'link_made' }), url: 'https://desk.example.com/join?token=hoa' });
  clipboard(vi.fn().mockResolvedValue(undefined));
  show();
  await type('hoa@acme.example');
  press('Send 1 invite');
  fireEvent.click(await screen.findByRole('button', { name: 'Make a sign-in link for hoa@acme.example' }));
  expect(await screen.findByText('It signs in as them. Works once, for 15 minutes. Send it only to them.')).toBeInTheDocument();
  expect(invitesApi.create).toHaveBeenCalledWith('hoa@acme.example', ['r-admin', 'r-kb'], expect.any(String));
});

test('without team:manage_roles, or for a member the caller may not manage, there is no sign-in link', async () => {
  api.agents.mockResolvedValue({ items: [{ id: 'm1', manageable: false }] });
  invitesApi.bulk.mockResolvedValue(batch([item('hoa@acme.example', { outcome: 'already_member', invite: null, member: { id: 'm1', role_ids: [] } })]));
  show();
  await type('hoa@acme.example');
  press('Send 1 invite');
  await screen.findByText('Already a member. Nothing changed.', { exact: false });
  await waitFor(() => expect(api.agents).toHaveBeenCalled());
  expect(screen.queryByRole('button', { name: /sign-in link/ })).not.toBeInTheDocument();
});

test('Open People goes to the People tab', async () => {
  invitesApi.bulk.mockResolvedValue(batch([item('ian@acme.example', { outcome: 'deactivated', invite: null })]));
  const onPeople = vi.fn();
  show({ onPeople });
  await type('ian@acme.example');
  press('Send 1 invite');
  fireEvent.click(await screen.findByRole('button', { name: 'People' }));
  expect(onPeople).toHaveBeenCalled();
});

const every = [
  invite('ann@acme.example', { state: 'sending', sent_at: null }),
  invite('bob@acme.example', { state: 'sent' }),
  invite('chi@acme.example', { state: 'opened', opened_at: '2026-12-25T11:02:00Z' }),
  invite('dev@acme.example', { state: 'not_sent', send_error: 'refused', sent_at: null }),
  invite('fay@acme.example', { state: 'not_sent', send_error: 'gave_up', sent_at: null }),
  invite('emi@acme.example', { state: 'link_made', sent_at: null }),
  invite('kai@acme.example', { state: 'not_sent', send_error: 'inviter_changed', sent_at: null }),
  invite('gus@acme.example', { state: 'joined', used_at: '2026-12-24T09:15:00Z' }),
  invite('hoa@acme.example', { state: 'expired', expires_at: '2026-12-20T16:30:00Z', sent_at: null }),
  invite('ian@acme.example', { state: 'revoked', revoked_at: '2026-12-19T08:05:00Z' }),
];

test('each row says what the server knows, never Delivered, and offers only what fits', async () => {
  invitesApi.list.mockResolvedValue(list(every));
  show();
  const rows = within(await screen.findByRole('list', { name: 'Invites' })).getAllByRole('listitem');
  expect(rows.map((row) => row.textContent)).toEqual([
    expect.stringMatching(/ann@acme\.example.*Sending.*Link works until/),
    expect.stringMatching(/bob@acme\.example.*Sent Dec 25.*Link works until/),
    expect.stringMatching(/chi@acme\.example.*Opened Dec 25/),
    expect.stringMatching(/dev@acme\.example.*Not sent.*The mail server refused this email\./),
    expect.stringMatching(/fay@acme\.example.*Not sent.*It could not be sent for 24 hours\./),
    expect.stringMatching(/emi@acme\.example.*Link made Dec 25/),
    expect.stringMatching(/kai@acme\.example.*Not sent.*The person who invited them can no longer give this role\. Resend to send it yourself\./),
    expect.stringMatching(/gus@acme\.example.*Joined Dec 24/),
    expect.stringMatching(/hoa@acme\.example.*Expired Dec 20/),
    expect.stringMatching(/ian@acme\.example.*Revoked Dec 19/),
  ]);
  expect(document.body.textContent).not.toMatch(/Delivered/);
  const menu = (email: string) => {
    const button = screen.queryByRole('button', { name: `Actions for ${email}` });
    if (!button) return [];
    fireEvent.click(button);
    const items = screen.getAllByRole('menuitem').map((entry) => entry.textContent);
    fireEvent.click(button);
    return items;
  };
  expect(menu('ann@acme.example')).toEqual(['Copy new link', 'Revoke']);
  expect(menu('bob@acme.example')).toEqual(['Resend', 'Copy new link', 'Revoke']);
  expect(menu('emi@acme.example')).toEqual(['Send by email', 'Copy new link', 'Revoke']);
  expect(menu('dev@acme.example')).toEqual(['Resend', 'Copy new link', 'Revoke']);
  expect(menu('hoa@acme.example')).toEqual(['Send by email', 'Copy new link']);
  expect(menu('gus@acme.example')).toEqual([]);
  expect(menu('ian@acme.example')).toEqual([]);
});

test('an invite with roles beyond the caller offers no new link, and Revoke needs team:revoke', async () => {
  invitesApi.list.mockResolvedValue(list([invite('bob@acme.example', { roles: rolesOf('admin') })]));
  show({ permissions: ['team:invite'], canRevoke: false });
  await screen.findByRole('list', { name: 'Invites' });
  await waitFor(() => expect(screen.queryByRole('button', { name: 'Actions for bob@acme.example' })).not.toBeInTheDocument());
});

test('Resend says until when the new link works; too soon says how long to wait', async () => {
  invitesApi.list.mockResolvedValue(list([invite('bob@acme.example')]));
  invitesApi.resend.mockRejectedValueOnce(new ConflictError('This invite was emailed less than a minute ago.', { code: 'resend_too_soon', retry_after: '40' }))
    .mockResolvedValue({ invite: invite('bob@acme.example', { state: 'sending', expires_at: '2099-01-01T22:41:00Z' }), url: null });
  show();
  await screen.findByRole('list', { name: 'Invites' });
  press('Actions for bob@acme.example');
  choose('Resend');
  expect(await screen.findByRole('alert')).toHaveTextContent('Emailed less than a minute ago. Wait 40 seconds, then resend.');
  press('Actions for bob@acme.example');
  invitesApi.list.mockResolvedValue(list([invite('bob@acme.example', { state: 'sending' })]));
  choose('Resend');
  expect(await screen.findByText(/^On its way again\. The link works until Jan 1, 2099, 10:41 PM\.$/)).toBeInTheDocument();
  expect(screen.queryByRole('alert')).not.toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Actions for bob@acme.example' })).toHaveFocus();
});

test('Copy new link shows it under the row, focused, with the note about earlier links', async () => {
  invitesApi.list.mockResolvedValue(list([invite('bob@acme.example')]));
  invitesApi.resend.mockResolvedValue({ invite: invite('bob@acme.example'), url: 'https://desk.example.com/join?token=new' });
  clipboard(vi.fn().mockResolvedValue(undefined));
  show();
  await screen.findByRole('list', { name: 'Invites' });
  press('Actions for bob@acme.example');
  choose('Copy new link');
  const field = await screen.findByRole('textbox', { name: 'Invite link for bob@acme.example' });
  expect(field).toHaveFocus();
  expect(screen.getByText('Earlier links also work until one is used. Revoke stops them all.')).toBeInTheDocument();
  expect(await screen.findByText('Copied. Shown only once.')).toBeInTheDocument();
});

test('Revoke says so to a screen reader', async () => {
  invitesApi.list.mockResolvedValueOnce(list([invite('bob@acme.example')])).mockResolvedValue(list([invite('bob@acme.example', { state: 'revoked', revoked_at: '2026-12-25T11:00:00Z' })]));
  invitesApi.revoke.mockResolvedValue(undefined);
  show();
  await screen.findByRole('list', { name: 'Invites' });
  press('Actions for bob@acme.example');
  choose('Revoke');
  expect(await screen.findByText('Invite for bob@acme.example revoked.')).toBeInTheDocument();
  expect(invitesApi.revoke).toHaveBeenCalledWith('id-bob@acme.example');
});

test('Revoke on a person who joined meanwhile says why and reads the list again', async () => {
  const bob = 'bob@acme.example';
  invitesApi.list.mockResolvedValueOnce(list([invite(bob)])).mockResolvedValue(list([invite(bob, { state: 'joined', used_at: '2026-12-25T11:00:00Z' })]));
  invitesApi.revoke.mockRejectedValue(new ConflictError('They already joined. Deactivate them to end their access.', { code: 'invite_joined' }));
  show();
  await screen.findByRole('list', { name: 'Invites' });
  press(`Actions for ${bob}`);
  choose('Revoke');
  expect(await screen.findByRole('alert')).toHaveTextContent('They already joined. Deactivate them to end their access.');
  await waitFor(() => expect(screen.queryByRole('button', { name: `Actions for ${bob}` })).not.toBeInTheDocument());
});

test('the list is read again while an email is on its way, and the headline follows once', async () => {
  vi.useFakeTimers({ shouldAdvanceTime: true });
  const ann = 'ann@acme.example';
  invitesApi.list.mockResolvedValue(list([]));
  invitesApi.bulk.mockResolvedValue(batch([item(ann)]));
  show();
  await type(ann);
  invitesApi.list.mockResolvedValue(list([invite(ann, { state: 'sending', sent_at: null })]));
  press('Send 1 invite');
  expect(await screen.findByText('1 invite on its way.')).toBeInTheDocument();
  invitesApi.list.mockResolvedValue(list([invite(ann, { state: 'sent' })]));
  await act(() => vi.advanceTimersByTimeAsync(5100));
  expect(await screen.findByText('1 invite sent.')).toBeInTheDocument();
  const calls = invitesApi.list.mock.calls.length;
  await act(() => vi.advanceTimersByTimeAsync(11000));
  expect(invitesApi.list.mock.calls.length).toBe(calls);
});

test('one that could not be sent is counted apart', async () => {
  const two = ['ann@acme.example', 'bob@acme.example'];
  invitesApi.list.mockResolvedValue(list([invite(two[0]!), invite(two[1]!, { state: 'not_sent', send_error: 'refused', sent_at: null })]));
  invitesApi.bulk.mockResolvedValue(batch(two.map((email) => item(email))));
  show();
  await type(two.join('\n'));
  press('Send 2 invites');
  expect(await screen.findByText('1 invite sent. 1 could not be sent, see the list.')).toBeInTheDocument();
});

test('without team:invite there is no form, only the list without new links', async () => {
  invitesApi.list.mockResolvedValue(list([invite('bob@acme.example')]));
  show({ canCreate: false, canRevoke: false });
  expect(await screen.findByText('Your role cannot invite people. An admin can.')).toBeInTheDocument();
  expect(screen.queryByRole('textbox')).not.toBeInTheDocument();
  expect(screen.queryByRole('button', { name: /Actions for/ })).not.toBeInTheDocument();
});

test('an empty list says where invites show, and a list that cannot load says so', async () => {
  show();
  expect(await screen.findByText('No invites yet. The people you invite show here.')).toBeInTheDocument();
  cleanup();
  invitesApi.list.mockRejectedValueOnce(new Error('API 500')).mockResolvedValue(list([]));
  show();
  expect(await screen.findByText('Invites could not be loaded.')).toBeInTheDocument();
  press('Try again');
  expect(await screen.findByText('No invites yet. The people you invite show here.')).toBeInTheDocument();
});

const linkTo = (name: string) => `https://desk.example.com/join?token=${name}`;

test('a reread that fails keeps the list, and the link that shows only once', async () => {
  invitesApi.list.mockResolvedValueOnce(list([invite('bob@acme.example')])).mockRejectedValue(new Error('API 502'));
  invitesApi.resend.mockResolvedValue({ invite: invite('bob@acme.example'), url: linkTo('new') });
  clipboard(vi.fn().mockResolvedValue(undefined));
  show();
  await screen.findByRole('list', { name: 'Invites' });
  press('Actions for bob@acme.example');
  choose('Copy new link');
  expect(await screen.findByText('Invites could not be loaded.')).toBeInTheDocument();
  expect(await screen.findByRole('textbox', { name: 'Invite link for bob@acme.example' })).toHaveFocus();
  expect(screen.getByRole('list', { name: 'Invites' })).toBeInTheDocument();
});

test('a revoked invite takes its link off the result and out of Copy all', async () => {
  const names = ['ann', 'bob', 'chi'];
  const pending = names.map((name) => invite(`${name}@acme.example`, { state: 'link_made', sent_at: null }));
  invitesApi.bulk.mockResolvedValue(batch(names.map((name) => item(`${name}@acme.example`, { url: linkTo(name) })), 'link'));
  invitesApi.revoke.mockResolvedValue(undefined);
  const write = vi.fn().mockResolvedValue(undefined);
  clipboard(write);
  show();
  await type(names.map((name) => `${name}@acme.example`).join('\n'));
  invitesApi.list.mockResolvedValue(list(pending));
  press('Make links instead');
  await screen.findByText('3 links made. Each shows only once, so copy them now.');
  invitesApi.list.mockResolvedValue(list([{ ...pending[0]!, state: 'revoked', revoked_at: '2026-12-25T11:00:00Z' }, ...pending.slice(1)]));
  press('Actions for ann@acme.example');
  choose('Revoke');
  expect(await screen.findByText('2 links made. Each shows only once, so copy them now.')).toBeInTheDocument();
  expect(screen.queryByRole('textbox', { name: 'Invite link for ann@acme.example' })).not.toBeInTheDocument();
  press('Copy all');
  await waitFor(() => expect(write).toHaveBeenCalledWith(`bob@acme.example: ${linkTo('bob')}\nchi@acme.example: ${linkTo('chi')}`));
});

test('a revoked invite of the last press is left out of the count', async () => {
  const two = ['ann@acme.example', 'bob@acme.example'];
  invitesApi.bulk.mockResolvedValue(batch(two.map((email) => item(email))));
  show();
  await type(two.join('\n'));
  invitesApi.list.mockResolvedValue(list([invite(two[0]!), invite(two[1]!, { state: 'revoked', revoked_at: '2026-12-25T11:00:00Z' })]));
  press('Send 2 invites');
  expect(await screen.findByText('1 invite sent.')).toBeInTheDocument();
});

test('a role picked while the invites go stays for the next press', async () => {
  let answer!: (value: InviteBatch) => void;
  invitesApi.bulk.mockReturnValue(new Promise((resolve) => { answer = resolve; }));
  show();
  await type('ann@acme.example');
  press('Send 1 invite');
  press('Roles Agent');
  fireEvent.click(screen.getByRole('checkbox', { name: /^Admin/ }));
  await act(async () => { answer(batch([item('ann@acme.example')])); });
  expect(await screen.findByText('1 invite on its way.')).toBeInTheDocument();
  expect(screen.getByRole('button', { name: /^Roles/ })).toHaveTextContent('Admin');
});

test('an address already invited with roles beyond the caller offers no Resend', async () => {
  invitesApi.bulk.mockResolvedValue(batch([item('gus@acme.example', { outcome: 'already_invited', invite: invite('gus@acme.example', { roles: rolesOf('admin') }) })]));
  show({ permissions: ['team:invite'] });
  await type('gus@acme.example');
  press('Send 1 invite');
  const result = screen.getByRole('region', { name: 'Last invites' });
  expect(await within(result).findByText('Already invited. No second email was sent.')).toBeInTheDocument();
  expect(within(result).queryByRole('button', { name: /Resend/ })).not.toBeInTheDocument();
});

test('with no seat left Make link does nothing and says why', async () => {
  invitesApi.list.mockResolvedValueOnce(list([], { seats_left: 1 })).mockResolvedValue(list([], { seats_left: 0 }));
  invitesApi.bulk.mockResolvedValue(batch([item('joy@mail.example', { outcome: 'email_limit', invite: null })]));
  show();
  await type('joy@mail.example');
  press('Send 1 invite');
  const make = await screen.findByRole('button', { name: 'Make a link for joy@mail.example' });
  await waitFor(() => expect(make).toHaveAttribute('aria-disabled', 'true'));
  expect(make).toHaveAccessibleDescription(/No seats left/);
  fireEvent.click(make);
  expect(invitesApi.bulk).toHaveBeenCalledTimes(1);
});

test.each([['by email', /^Send 2 invites$/], ['by link', /^Make links instead$/]] as const)('every invite of the press revoked, %s: the people not invited stay in view', async (_way, button) => {
  const byLink = String(button).includes('links');
  const ann = invite('ann@acme.example', byLink ? { state: 'link_made', sent_at: null } : {});
  invitesApi.bulk.mockResolvedValue(batch([item('ann@acme.example', byLink ? { url: linkTo('ann') } : {}),
    item('hoa@acme.example', { outcome: 'already_member', invite: null, member: { id: 'm1', role_ids: ['r'] } })], byLink ? 'link' : 'email'));
  show();
  await type('ann@acme.example\nhoa@acme.example');
  invitesApi.list.mockResolvedValue(list([{ ...ann, state: 'revoked', revoked_at: '2026-12-25T11:00:00Z' }]));
  press(button);
  const result = screen.getByRole('region', { name: 'Last invites' });
  expect(await within(result).findByText('1 address was not invited.')).toBeInTheDocument();
  expect(result).not.toHaveClass('sr-only');
});

// The line a resend leaves says what may change, so it follows the list.
test('the line under a resent row follows the list: on its way, then sent, or not sent', async () => {
  vi.useFakeTimers({ shouldAdvanceTime: true });
  const bob = 'bob@acme.example';
  const until = '2099-01-01T22:41:00Z';
  for (const [state, line] of [['sent', /^Sent again\. The link works until Jan 1, 2099, 10:41 PM\.$/], ['not_sent', /^The email could not be sent\.$/]] as const) {
    invitesApi.list.mockResolvedValue(list([invite(bob)]));
    invitesApi.resend.mockResolvedValue({ invite: invite(bob, { state: 'sending', expires_at: until }), url: null });
    show();
    await screen.findByRole('list', { name: 'Invites' });
    press(`Actions for ${bob}`);
    invitesApi.list.mockResolvedValue(list([invite(bob, { state: 'sending' })]));
    choose('Resend');
    expect(await screen.findByText(/^On its way again\./)).toBeInTheDocument();
    invitesApi.list.mockResolvedValue(list([invite(bob, { state, send_error: state === 'not_sent' ? 'refused' : null })]));
    await act(() => vi.advanceTimersByTimeAsync(5100));
    expect(await screen.findByText(line)).toBeInTheDocument();
    expect(screen.queryByText(/On its way/)).not.toBeInTheDocument();
    cleanup();
  }
});

test('the line in a result row follows the list too', async () => {
  vi.useFakeTimers({ shouldAdvanceTime: true });
  const gus = 'gus@acme.example';
  invitesApi.list.mockResolvedValue(list([invite(gus)]));
  invitesApi.bulk.mockResolvedValue(batch([item(gus, { outcome: 'already_invited', invite: invite(gus) })]));
  invitesApi.resend.mockResolvedValue({ invite: invite(gus, { state: 'sending' }), url: null });
  show();
  await type(gus);
  press('Send 1 invite');
  invitesApi.list.mockResolvedValue(list([invite(gus, { state: 'sending' })]));
  fireEvent.click(await screen.findByRole('button', { name: `Resend the invite of ${gus}` }));
  const result = screen.getByRole('region', { name: 'Last invites' });
  const said = await within(result).findByText(/^On its way again\./);
  expect(said).toHaveFocus();
  invitesApi.list.mockResolvedValue(list([invite(gus)]));
  await act(() => vi.advanceTimersByTimeAsync(5100));
  await waitFor(() => expect(said).toHaveTextContent(/^Sent again\. The link works until /));
  expect(said).toHaveFocus();
});
