import { QueryClientProvider } from '@tanstack/react-query';
import { RouterProvider, createMemoryHistory, createRouter } from '@tanstack/react-router';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeAll, expect, test, vi } from 'vitest';
import { routeTree } from '../../app';
import { createQueryClient } from '../../query-client';
import { presenceViewPart } from '../inbox/presence-part';
import { autofixPart } from '../autofix/autofix-part';
import { builtInRoles, permissionsOf, rolesOf } from '../../test-roles';
import { noAnswers, setupProgress } from '../../test-setup-progress';
import type { SetupProgress } from '../../api/schemas';

// The setup flow through the app's own routes: the server is the only stand-in (fetch).
const fetchMock = vi.fn();
vi.stubGlobal('fetch', fetchMock);
afterEach(() => { fetchMock.mockReset(); });

// The flow and the parts it embeds load from their own chunks; they are there before the tests start, so
// no test ends while one is still on its way (vitest refuses a module asked for after the environment is gone).
beforeAll(async () => {
  presenceViewPart.preload();
  autofixPart.preload();
  await Promise.all([import('./setup-flow'), import('../../channels/email/panels'), import('../settings/import-route'),
    import('../inbox/presence-view'), import('../autofix/autofix-chunk'), import('./setup-checklist')]);
});

type Key = 'email' | 'import' | 'agent' | 'invite' | 'saved_replies' | 'tags' | 'first_reply';
type Progress = SetupProgress;
// The server's progress for these steps: those that are not offers make the plan, in this order.
function progress(states: Partial<Record<Key, string>> = {}, recommended: 'email' | 'import' | 'invite' | 'agent' | null = null, keys: Key[] = ['email', 'import', 'invite', 'first_reply'], extra: Partial<SetupProgress> = {}): Progress {
  return setupProgress(states, { keys, plan: keys.filter((key) => key !== 'agent'), recommended, answers: { ...noAnswers, current_tool: 'freshdesk' }, ...extra });
}

const json = (status: number, body: unknown) => Promise.resolve(new Response(JSON.stringify(body), { status }));
const config = { cloud_sign_in: { enabled: false, publishable_key: null }, billing: { enabled: false }, signup: { enabled: false },
  limits: { outgoing_attachments_bytes: 10485760, outgoing_attachments_files: 10 }, product_analytics: { enabled: false, key: null, host: null, realm: null }, ai: { server_provider: false } };
// A token of this person's, as the sessions list returns it.
const agentToken = { id: '66666666-6666-4666-8666-666666666666', agent_id: '11111111-1111-4111-8111-111111111111', agent_email: 'sam@example.com', agent_name: 'Sam',
  label: 'Nightly tagging', token: { kind: 'custom', role: null, role_held: true, permissions: ['conversations:read'], legacy_tier: null }, role: null, permissions: ['conversations:read'],
  current: false, created_at: '2026-11-01T00:00:00Z', last_seen_at: '2026-11-01T00:00:00Z', expires_at: '2099-12-01T00:00:00Z', revoked_at: null, app: null };
const invite = { id: '33333333-3333-4333-8333-333333333333', email: 'kim@example.com', roles: rolesOf('agent'), created_by_email: 'sam@example.com',
  created_at: '2026-10-30T04:00:00Z', expires_at: '2026-11-06T04:00:00Z', used_at: null, revoked_at: null, state: 'sent', sent_at: '2026-10-30T04:00:00Z', opened_at: null, send_error: null };
// What the server answers to an invite made as a link, on a server that sends no mail.
const madeLink = { delivery: 'link', seats_left: null, items: [{ input: 'kim@example.com', email: 'kim@example.com', outcome: 'invited', message: '',
  invite: { ...invite, state: 'link_made', sent_at: null }, url: 'https://desk.example.com/sign-in?token=one-time-invite', member: null }] };

// world is what the server holds; creating an invite moves the invite step on, as the server does.
// permissions replaces what the role holds, for a custom role.
// appOrigin is the server's APP_ORIGIN: Colliedesk Cloud's is https://app.colliedesk.com. cloud is the config
// Colliedesk Cloud sends (cloud sign-in with billing); configDown answers the public config with an error.
// sessions are the person's sessions and tokens; creating a token connects the AI agent step, as the server does.
function serve(world: { role?: 'admin' | 'agent'; permissions?: string[]; setup: Progress; signedOut?: boolean; setupDown?: boolean; invites?: unknown[]; appOrigin?: string;
  cloud?: boolean; configDown?: boolean; sessions?: unknown[]; token?: unknown; mailbox?: { channel: { id: string }; settings: unknown } }) {
  fetchMock.mockImplementation((url: string, init?: RequestInit) => {
    const path = url.split('?')[0];
    const method = init?.method ?? 'GET';
    if (world.signedOut && path !== '/api/v1/config') return json(401, { error: { code: 'unauthorized', message: 'Sign in.' } });
    if (path === '/api/v1/auth/me') return json(200, {
      agent: { id: '11111111-1111-4111-8111-111111111111', email: 'sam@example.com', display_name: '', roles: rolesOf(world.role ?? 'admin'), timezone_override: null, public_name: null },
      workspace: { id: '22222222-2222-4222-8222-222222222222', slug: 'beta-desk', name: 'Beta Desk', timezone: 'UTC' }, timezone: 'UTC', token: null, permissions: world.permissions ?? permissionsOf(world.role ?? 'admin'), plan: null,
    });
    if (path === '/api/v1/config') return world.configDown ? json(503, { error: { code: 'unavailable', message: 'down' } })
      : json(200, { ...config, app_origin: world.appOrigin ?? '', ...(world.cloud ? { cloud_sign_in: { enabled: true, publishable_key: 'pk' }, billing: { enabled: true }, signup: { enabled: true } } : {}) });
    if (path === '/api/v1/auth/tokens' && method === 'POST') {
      world.setup = { ...world.setup, steps: world.setup.steps.map((step) => (step.key === 'agent' ? { ...step, state: 'connected' } : step)) };
      return json(201, { token: 'cdk_agent_7Qm2vK9xT4pLw8RzN1cY5bH3sJ6dF0aE', session: { ...agentToken, label: 'Claude Code' } });
    }
    if (path === '/api/v1/auth/sessions') return json(200, { items: world.sessions ?? [] });
    if (path === '/api/v1/workspace/setup') return world.setupDown ? json(503, { error: { code: 'unavailable', message: 'down' } }) : json(200, world.setup);
    if (world.mailbox && path === '/api/v1/channels') return json(200, { items: [world.mailbox.channel], types: [{ type: 'email', available: true, count: 1, default_channel_id: world.mailbox.channel.id }] });
    if (world.mailbox && path === `/api/v1/channels/${world.mailbox.channel.id}/email`) return json(200, world.mailbox.settings);
    if (path === '/api/v1/channels') return json(200, { items: [], types: [{ type: 'email', available: true, count: 0, default_channel_id: null }] });
    if (path === '/api/v1/imports') return json(200, { items: [] });
    if (path === '/api/v1/auth/invites/bulk' && method === 'POST') {
      world.setup = { ...world.setup, steps: world.setup.steps.map((step) => (step.key === 'invite' ? { ...step, state: 'invited' } : step)) };
      return json(201, madeLink);
    }
    if (path === '/api/v1/auth/invites') return json(200, { items: world.invites ?? [], can_email: false, seats_left: null });
    if (path === '/api/v1/roles') return json(200, { items: builtInRoles });
    return json(404, { error: { code: 'not_found', message: 'no' } });
  });
}

function open(path: string) {
  const router = createRouter({ routeTree, history: createMemoryHistory({ initialEntries: [path] }) });
  render(<QueryClientProvider client={createQueryClient()}><RouterProvider router={router} /></QueryClientProvider>);
  return router;
}
const title = (name: string) => screen.findByRole('heading', { level: 1, name });
// The moves between steps are one navigation. Its main button names the step it opens, so it never reads like
// the Continue of the email setup inside, which moves between that setup's own parts.
const flow = () => within(screen.getByRole('navigation', { name: 'Setup flow' }));
const continueButton = () => flow().getByRole('button', { name: /^(Next: |Finish setup$)/ });

test('a step opens from its address, full screen, with its title, its place in the flow and the workspace it acts in', async () => {
  serve({ setup: progress() });
  open('/setup/import');
  expect(await title('Import from Freshdesk')).toBeInTheDocument();
  expect(screen.getByRole('progressbar', { name: 'Setup progress' })).toHaveTextContent('Step 2 of 4');
  const identity = screen.getByRole('region', { name: 'Signed in as' });
  expect(identity).toHaveTextContent('Beta Desk');
  expect(identity).toHaveTextContent('sam@example.com');
  expect(screen.queryByRole('navigation', { name: 'Main' })).not.toBeInTheDocument();
  // The step is done here: the import form is on this screen, not behind a link to Settings.
  expect(await screen.findByLabelText('Freshdesk address')).toBeInTheDocument();
  expect(screen.queryByRole('navigation', { name: 'Settings sections' })).not.toBeInTheDocument();
});

test('the step the sign-up goal recommends is marked', async () => {
  serve({ setup: progress({}, 'import') });
  open('/setup/import');
  await title('Import from Freshdesk');
  expect(screen.getByText('Recommended')).toBeInTheDocument();
});

test('Continue waits for the person\'s own part of the step, says what is missing, then opens the next step', async () => {
  serve({ setup: progress() });
  const router = open('/setup/invite');
  await title('Invite your team');
  expect(continueButton()).toBeDisabled();
  expect(screen.getByText('Send an invite above to continue.')).toBeInTheDocument();
  fireEvent.change(await screen.findByRole('textbox', { name: 'Email addresses' }), { target: { value: 'kim@example.com' } });
  await screen.findByRole('button', { name: 'Roles Agent' });
  fireEvent.click(await screen.findByRole('button', { name: 'Make 1 link' }));
  // The server reports the invite as sent; the link stays on screen while the person is on this step.
  await waitFor(() => expect(continueButton()).toBeEnabled());
  expect(screen.getByRole('textbox', { name: 'Invite link for kim@example.com' })).toHaveValue('https://desk.example.com/sign-in?token=one-time-invite');
  expect(screen.queryByText('Send an invite above to continue.')).not.toBeInTheDocument();
  expect(continueButton()).toHaveAccessibleName('Next: Answer your first email');
  fireEvent.click(continueButton());
  await waitFor(() => expect(router.state.location.pathname).toBe('/setup/first_reply'));
});

test('"I\'ll do this later" opens the next step, Back the one before; the first step has no Back', async () => {
  serve({ setup: progress() });
  const router = open('/setup/email');
  await title('Receive customer email');
  expect(flow().queryByRole('link', { name: 'Back' })).not.toBeInTheDocument();
  fireEvent.click(flow().getByRole('link', { name: 'I\'ll do this later' }));
  await title('Import from Freshdesk');
  expect(router.state.location.pathname).toBe('/setup/import');
  fireEvent.click(flow().getByRole('link', { name: 'Back' }));
  await title('Receive customer email');
  expect(router.state.location.pathname).toBe('/setup/email');
});

test('on the last step the main button reads Finish setup, and both it and "I\'ll do this later" open the summary', async () => {
  serve({ setup: progress({ first_reply: 'sent' }) });
  const router = open('/setup/first_reply');
  await title('Answer your first email');
  expect(continueButton()).toHaveAccessibleName('Finish setup');
  expect(flow().getByRole('link', { name: 'I\'ll do this later' })).toHaveAttribute('href', '/setup/done');
  fireEvent.click(continueButton());
  await waitFor(() => expect(router.state.location.pathname).toBe('/setup/done'));
});

test('/setup is the plan: the steps in order, Start on the first one whose own part is not done, and the inbox', async () => {
  serve({ setup: progress({ email: 'waiting' }) });
  const router = open('/setup');
  await title('Your setup plan');
  expect(router.state.location.pathname).toBe('/setup');
  await screen.findByRole('list', { name: 'Plan steps' });
  expect(screen.getByRole('link', { name: 'Start: Import from Freshdesk' })).toHaveAttribute('href', '/setup/import');
  expect(within(screen.getByRole('list', { name: 'Plan steps' })).getAllByRole('listitem').map((row) => row.getAttribute('data-step'))).toEqual(['email', 'import', 'invite', 'first_reply']);
  expect(screen.getByRole('link', { name: 'Open the inbox' })).toHaveAttribute('href', '/');
});

test('a dismissed step still opens from its address, and Next passes over the others dismissed', async () => {
  serve({ setup: progress({ import: 'dismissed', invite: 'dismissed' }) });
  const router = open('/setup/import');
  expect(await title('Import from Freshdesk')).toBeInTheDocument();
  expect(router.state.location.pathname).toBe('/setup/import');
  expect(flow().getByRole('link', { name: 'I\'ll do this later' })).toHaveAttribute('href', '/setup/first_reply');
});

test('About your team opens the plan for a person who may not change the workspace', async () => {
  serve({ role: 'agent', setup: progress() });
  const router = open('/setup/about/agents');
  await screen.findByRole('list', { name: 'Plan steps' });
  expect(router.state.location.pathname).toBe('/setup');
});

test('the address of a question asked before on a screen of its own opens the one About your team screen', async () => {
  serve({ setup: progress() });
  const router = open('/setup/about/renewal');
  await title('About your team');
  expect(router.state.location.pathname).toBe('/setup/about/renewal');
});

test('an unknown step opens the plan', async () => {
  serve({ setup: progress() });
  const router = open('/setup/nothing-here');
  await title('Your setup plan');
  expect(router.state.location.pathname).toBe('/setup');
});

test('an agent who is not an admin sees only the steps they can take; an admin step opens theirs instead', async () => {
  serve({ role: 'agent', setup: progress() });
  const router = open('/setup/email');
  expect(within(await screen.findByRole('list', { name: 'Plan steps' })).getAllByRole('listitem').map((row) => row.getAttribute('data-step'))).toEqual(['first_reply']);
  expect(router.state.location.pathname).toBe('/setup');
  fireEvent.click(screen.getByRole('link', { name: 'Start: Answer your first email' }));
  await title('Answer your first email');
  expect(screen.getByRole('progressbar', { name: 'Setup progress' })).toHaveTextContent('Step 1 of 1');
});

// Inviting is its own permission, as in Settings → Team: a role may invite without managing channels, or the other way round.
test('a person who may invite but not manage channels gets the invite step, with the invite form', async () => {
  serve({ role: 'agent', permissions: [...permissionsOf('agent'), 'team:invite'], setup: progress() });
  const router = open('/setup/invite');
  expect(await title('Invite your team')).toBeInTheDocument();
  expect(router.state.location.pathname).toBe('/setup/invite');
  expect(screen.getByRole('progressbar', { name: 'Setup progress' })).toHaveTextContent('Step 1 of 2');
  expect(await screen.findByRole('button', { name: 'Make links' })).toBeInTheDocument();
});

test('a person who manages channels but may not invite never gets the invite step, and the invites are not asked for', async () => {
  serve({ role: 'admin', permissions: permissionsOf('admin').filter((name) => name !== 'team:invite'), setup: progress() });
  const router = open('/setup/invite');
  await screen.findByRole('list', { name: 'Plan steps' });
  expect(router.state.location.pathname).toBe('/setup');
  expect(screen.queryByRole('link', { name: /Invite your team/ })).not.toBeInTheDocument();
  const asked = fetchMock.mock.calls.map(([url]) => String(url).split('?')[0]);
  expect(asked).not.toContain('/api/v1/auth/invites');
  expect(asked).not.toContain('/api/v1/roles');
});

test('a person who may invite but not read the team never gets the invite step, and the invites and roles are not asked for', async () => {
  serve({ role: 'admin', permissions: permissionsOf('admin').filter((name) => name !== 'team:read'), setup: progress() });
  const router = open('/setup/invite');
  await screen.findByRole('list', { name: 'Plan steps' });
  expect(router.state.location.pathname).toBe('/setup');
  expect(screen.queryByRole('link', { name: /Invite your team/ })).not.toBeInTheDocument();
  const asked = fetchMock.mock.calls.map(([url]) => String(url).split('?')[0]);
  expect(asked).not.toContain('/api/v1/auth/invites');
  expect(asked).not.toContain('/api/v1/roles');
});

test('a person who may invite but not revoke sees a pending invite without Revoke', async () => {
  serve({ role: 'agent', permissions: [...permissionsOf('agent'), 'team:invite'], setup: progress({ invite: 'invited' }), invites: [{ ...invite, expires_at: '2099-01-01T00:00:00Z' }] });
  open('/setup/invite');
  await title('Invite your team');
  expect(await screen.findByText('kim@example.com')).toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Actions for kim@example.com' }));
  expect(screen.queryByRole('menuitem', { name: 'Revoke' })).not.toBeInTheDocument();
});

test('a person who may invite and revoke can revoke a pending invite in the setup flow', async () => {
  serve({ role: 'agent', permissions: [...permissionsOf('agent'), 'team:invite', 'team:revoke'], setup: progress({ invite: 'invited' }), invites: [{ ...invite, expires_at: '2099-01-01T00:00:00Z' }] });
  open('/setup/invite');
  await title('Invite your team');
  fireEvent.click(await screen.findByRole('button', { name: 'Actions for kim@example.com' }));
  expect(screen.getByRole('menuitem', { name: 'Revoke' })).toBeInTheDocument();
});

test('the summary lists every step with its state, links back to each unfinished one and opens the inbox', async () => {
  serve({ setup: progress({ email: 'working', import: 'running' }) });
  const router = open('/setup/done');
  await title('You\'re ready to answer customers');
  const rows = within(screen.getByRole('list', { name: 'Setup steps' })).getAllByRole('listitem');
  expect(rows.map((row) => row.textContent)).toEqual([
    expect.stringMatching(/Receive customer email.*Done/), expect.stringMatching(/Import from Freshdesk.*Importing/),
    expect.stringMatching(/Invite your team.*To do/), expect.stringMatching(/Answer your first email.*To do/),
  ]);
  expect(within(rows[0]).queryByRole('link')).not.toBeInTheDocument();
  expect(screen.getByText('Finish the rest any time; the setup guide keeps track.')).toBeInTheDocument();
  expect(within(rows[1]).getByRole('link', { name: 'Import from Freshdesk' })).toHaveAttribute('href', '/setup/import');
  expect(within(rows[2]).getByRole('link', { name: 'Invite your team' })).toHaveAttribute('href', '/setup/invite');
  fireEvent.click(screen.getByRole('link', { name: 'Open the inbox' }));
  await waitFor(() => expect(router.state.location.pathname).toBe('/'));
});

test('Exit setup goes to the inbox', async () => {
  serve({ setup: progress() });
  const router = open('/setup/email');
  await title('Receive customer email');
  const exit = screen.getByRole('link', { name: 'Exit setup' });
  expect(exit).toHaveAttribute('data-tip', 'Exit setup');
  fireEvent.click(exit);
  await waitFor(() => expect(router.state.location.pathname).toBe('/'));
});

test('signed out, the setup flow shows the way back in, as every page does, and not a step', async () => {
  serve({ setup: progress(), signedOut: true });
  open('/setup/email');
  expect(await screen.findByText(/You are signed out/)).toBeInTheDocument();
  expect(screen.queryByRole('heading', { level: 1, name: 'Receive customer email' })).not.toBeInTheDocument();
  expect(screen.queryByRole('region', { name: 'Signed in as' })).not.toBeInTheDocument();
});

test('a check of the setup that fails while a step is on screen leaves the step, and its one-time invite link, in place', async () => {
  vi.useFakeTimers({ shouldAdvanceTime: true });
  try {
    const world: Parameters<typeof serve>[0] = { setup: progress() };
    serve(world);
    open('/setup/invite');
    await title('Invite your team');
    fireEvent.change(await screen.findByRole('textbox', { name: 'Email addresses' }), { target: { value: 'kim@example.com' } });
    await screen.findByRole('button', { name: 'Roles Agent' });
    fireEvent.click(await screen.findByRole('button', { name: 'Make 1 link' }));
    const link = await screen.findByRole('textbox', { name: 'Invite link for kim@example.com' });
    world.setupDown = true;
    // The flow checks every 5 seconds and retries once.
    await act(async () => { await vi.advanceTimersByTimeAsync(5_000); });
    await act(async () => { await vi.advanceTimersByTimeAsync(3_000); });
    await waitFor(() => expect(fetchMock.mock.calls.filter(([url]) => String(url) === '/api/v1/workspace/setup').length).toBeGreaterThanOrEqual(3));
    expect(screen.queryByText('The setup could not be loaded.')).not.toBeInTheDocument();
    expect(link).toBeInTheDocument();
    expect(link).toHaveValue('https://desk.example.com/sign-in?token=one-time-invite');
  } finally {
    vi.useRealTimers();
  }
});

test('the last step leads to the inbox, where imported conversations wait to be answered, with or without a mailbox', async () => {
  serve({ setup: progress({ import: 'done' }) });
  open('/setup/first_reply');
  await title('Answer your first email');
  expect(await screen.findByRole('link', { name: 'Open the inbox' })).toHaveAttribute('href', '/');
});

test('with no mailbox the last step leads to the email setup, where a test message gives a first conversation', async () => {
  serve({ setup: progress({ import: 'done' }) });
  open('/setup/first_reply');
  await title('Answer your first email');
  expect(await screen.findByText('Save your address, then send yourself a test message.')).toBeInTheDocument();
  // The way to a first conversation is the main button; the inbox, empty until then, is a plain one.
  const email = screen.getByRole('link', { name: 'Set up email first' });
  expect(email).toHaveAttribute('href', '/setup/email');
  expect(email).toHaveClass('primary-action');
  expect(screen.getByRole('link', { name: 'Open the inbox' })).not.toHaveClass('primary-action');
});

// A mailbox on a server of its own (no hosted forwarding address) whose address is saved and whose forwarding is not set up.
const mailbox = (reason: string) => ({
  channel: { id: '44444444-4444-4444-8444-444444444444', type: 'email', name: 'support@acme.com', enabled: true, is_default: true, status: { state: 'needs_attention', reason_code: reason, message: null },
    summary: 'support@acme.com', capabilities: ['threads'], held_count: 0, unsent_count: 0, last_inbound_at: null, created_at: '2026-10-14T08:00:00Z', updated_at: '2026-10-14T09:00:00Z' },
  settings: {
    channel: { support_address: 'support@acme.com', sender_name: 'Acme', secret_set: false, secret_rotated_at: null, domain: 'acme.com', domain_verified_at: null, dns_record_name: '_colliedesk.acme.com',
      dns_record_value: 'colliedesk-verification=abc', dns_records: [], dns_records_expired_at: null, created_at: '2026-10-14T08:00:00Z', updated_at: '2026-10-14T09:00:00Z' },
    inbound_url: 'https://desk.example.com/api/v1/channels/email/inbound', smtp: { configured: true, host: 'smtp.example.net', port: 587, starttls: true, authenticated: true },
    from_policy: 'any', sending_from: 'support@acme.com', hosted_address: null, domain_verification: 'txt', sending_pause: null, mail_through_mailbox: false,
    gmail: { available: false, missing_settings: [], redirect_uri: 'https://desk.example.com/gmail', connection: null },
    microsoft: { available: false, missing_settings: [], redirect_uri: 'https://desk.example.com/microsoft', admin_consent_redirect_uri: 'https://desk.example.com/consent', admin_consent_url: null, large_attachment_bytes: 3145728, server_credentials_refused: false, connection: null },
  },
});

test('skipping the forwarding opens the way to the next step: nothing says to finish what was skipped', async () => {
  localStorage.clear();
  serve({ setup: progress({ email: 'needs_attention' }), mailbox: mailbox('no_inbound_secret') });
  const router = open('/setup/email');
  const skip = await screen.findByRole('button', { name: 'Skip for now' });
  expect(continueButton()).toBeDisabled();
  expect(screen.getByText(/Your email needs attention/)).toBeInTheDocument();
  fireEvent.click(skip);
  await waitFor(() => expect(continueButton()).toBeEnabled());
  expect(screen.queryByText(/Your email needs attention/)).not.toBeInTheDocument();
  fireEvent.click(continueButton());
  await waitFor(() => expect(router.state.location.pathname).toBe('/setup/import'));
});

test('a mailbox that broke still holds the step after the forwarding was skipped', async () => {
  localStorage.setItem('colliedesk.email-setup.44444444-4444-4444-8444-444444444444', JSON.stringify({ skipped: ['forward'] }));
  serve({ setup: progress({ email: 'needs_attention' }), mailbox: mailbox('gmail_broken') });
  open('/setup/email');
  expect(await screen.findByText('Skipped')).toBeInTheDocument();
  expect(continueButton()).toBeDisabled();
  expect(screen.getByText(/Your email needs attention/)).toBeInTheDocument();
});

test('an address under /setup that names no screen is the not-found page of every page, with the rail and the workspace', async () => {
  serve({ setup: progress() });
  open('/setup/email/extra');
  expect(await screen.findByRole('navigation', { name: 'Main' })).toBeInTheDocument();
  expect(await screen.findByRole('region', { name: 'Signed in as' })).toHaveTextContent('Beta Desk');
});

// The AI agent step, as a team that signed up to let AI agents work gets it first.
const agentFirst: Key[] = ['agent', 'email', 'import', 'invite', 'first_reply'];

test('on Colliedesk Cloud the AI agent step leads with Add to Claude, then the address for any app with OAuth, then a token', async () => {
  // The page runs on the workspace's own host; the address is APP_ORIGIN's, written with a trailing slash.
  serve({ setup: progress({}, 'agent', agentFirst), appOrigin: 'https://app.colliedesk.com/', cloud: true });
  open('/setup/agent');
  expect(await title('Connect your AI agent')).toBeInTheDocument();
  expect(screen.getByText('Recommended')).toBeInTheDocument();
  expect(screen.getByRole('progressbar', { name: 'Setup progress' })).toHaveTextContent('Step 1 of 5 · AI agent');
  const addToClaude = await screen.findByRole('link', { name: /Add to Claude/ });
  expect(addToClaude).toHaveAttribute('href', 'https://claude.ai/directory/connectors/colliedesk');
  expect(addToClaude).toHaveAttribute('target', '_blank');
  // Any other app signs in with OAuth at the MCP address: no token to copy.
  const address = screen.getByText('https://app.colliedesk.com/mcp');
  expect(screen.getByText(/Leave any token field empty/)).toBeInTheDocument();
  // The token route is the second choice, below both, with the same steps as Settings.
  const tokenRoute = screen.getByText('Use an agent token instead');
  expect(addToClaude.compareDocumentPosition(address) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  expect(address.compareDocumentPosition(tokenRoute) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  fireEvent.click(tokenRoute);
  expect(await screen.findByRole('radiogroup', { name: 'Agent app' })).toBeInTheDocument();
  // Nothing is connected yet: Continue waits, and the step can wait too.
  expect(continueButton()).toBeDisabled();
  expect(screen.getByText('Connect an AI app above to continue.')).toBeInTheDocument();
  expect(flow().getByRole('link', { name: 'I\'ll do this later' })).toHaveAttribute('href', '/setup/email');
});

test('on a server of its own the AI agent step has no Add to Claude: the app is added with this server\'s address', async () => {
  serve({ setup: progress({}, null, ['email', 'import', 'agent', 'invite', 'first_reply']), appOrigin: 'https://desk.example.com' });
  open('/setup/agent');
  await title('Connect your AI agent');
  expect(await screen.findByText('https://desk.example.com/mcp')).toBeInTheDocument();
  expect(screen.queryByRole('link', { name: /Add to Claude/ })).not.toBeInTheDocument();
});

test('a server that names no APP_ORIGIN gets no address made up from the page\'s own host', async () => {
  serve({ setup: progress({}, null, agentFirst) });
  open('/setup/agent');
  await title('Connect your AI agent');
  expect(await screen.findByText('Use an agent token instead')).toBeInTheDocument();
  await waitFor(() => expect(fetchMock.mock.calls.some(([url]) => String(url).startsWith('/api/v1/config'))).toBe(true));
  await act(async () => { await Promise.resolve(); });
  expect(screen.queryByText(`${window.location.origin}/mcp`)).not.toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Copy MCP address' })).not.toBeInTheDocument();
});

test('with an AI agent connected the step says so, where to disconnect it, and Continue opens the next step', async () => {
  serve({ setup: progress({ agent: 'connected' }, null, agentFirst), appOrigin: 'https://app.colliedesk.com', cloud: true });
  const router = open('/setup/agent');
  await title('Connect your AI agent');
  expect(screen.getByRole('status')).toHaveTextContent('An AI agent is connected to this workspace.');
  expect(screen.getByRole('link', { name: 'Connected AI apps' })).toHaveAttribute('href', '/settings/account');
  expect(screen.getByRole('link', { name: 'agent tokens' })).toHaveAttribute('href', '/settings/ai?tab=external#agent-tokens-heading');
  // Not recommended any more, the offer comes after the plan's steps: the last step of the flow.
  expect(continueButton()).toHaveAccessibleName('Finish setup');
  fireEvent.click(continueButton());
  await waitFor(() => expect(router.state.location.pathname).toBe('/setup/done'));
});

test('a server of its own at app.colliedesk.com is still not Colliedesk Cloud: no Add to Claude', async () => {
  serve({ setup: progress({}, null, agentFirst), appOrigin: 'https://app.colliedesk.com' });
  open('/setup/agent');
  await title('Connect your AI agent');
  expect(await screen.findByText('https://app.colliedesk.com/mcp')).toBeInTheDocument();
  expect(screen.queryByRole('link', { name: /Add to Claude/ })).not.toBeInTheDocument();
});

test('while the server\'s address is unknown the AI agent step shows no address to copy and no Add to Claude', async () => {
  serve({ setup: progress({}, 'agent', agentFirst), configDown: true });
  open('/setup/agent');
  await title('Connect your AI agent');
  expect(await screen.findByText('Use an agent token instead')).toBeInTheDocument();
  expect(screen.getByRole('link', { name: 'Read the AI agent guide' })).toBeInTheDocument();
  expect(screen.queryByText(/\/mcp$/)).not.toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Copy MCP address' })).not.toBeInTheDocument();
  expect(screen.queryByRole('link', { name: /Add to Claude/ })).not.toBeInTheDocument();
});

test('the token card loads only once its route is opened', async () => {
  serve({ setup: progress({}, 'agent', agentFirst), appOrigin: 'https://desk.example.com' });
  open('/setup/agent');
  await title('Connect your AI agent');
  expect(await screen.findByText('https://desk.example.com/mcp')).toBeInTheDocument();
  const asked = (path: string) => fetchMock.mock.calls.filter(([url]) => String(url).split('?')[0] === path).length;
  expect(asked('/api/v1/auth/sessions')).toBe(0);
  expect(asked('/api/v1/roles')).toBe(0);
  fireEvent.click(screen.getByText('Use an agent token instead'));
  expect(await screen.findByRole('radiogroup', { name: 'Agent app' })).toBeInTheDocument();
  await waitFor(() => expect(asked('/api/v1/auth/sessions')).toBeGreaterThan(0));
});

test('a token created on the AI agent step connects it at once: Continue does not wait for the next check', async () => {
  serve({ setup: progress({}, 'agent', agentFirst), appOrigin: 'https://desk.example.com' });
  open('/setup/agent');
  await title('Connect your AI agent');
  fireEvent.click(await screen.findByText('Use an agent token instead'));
  fireEvent.click(await screen.findByRole('button', { name: 'Create token' }));
  const dialog = await screen.findByRole('dialog', { name: 'Create a token' });
  fireEvent.change(within(dialog).getByRole('textbox', { name: 'Name' }), { target: { value: 'Claude Code' } });
  fireEvent.click(within(dialog).getByRole('button', { name: 'Create token' }));
  await waitFor(() => expect(continueButton()).toBeEnabled());
  expect(screen.getByRole('status')).toHaveTextContent('An AI agent is connected to this workspace.');
});

test('someone who holds a token but may neither create nor revoke tokens still finds the token route, and the link to their tokens', async () => {
  const permissions = permissionsOf('agent').filter((name) => name !== 'team:create_tokens');
  serve({ permissions, setup: progress({ agent: 'connected' }, null, agentFirst), appOrigin: 'https://desk.example.com', sessions: [agentToken] });
  open('/setup/agent');
  await title('Connect your AI agent');
  expect(await screen.findByText('Use an agent token instead')).toBeInTheDocument();
  expect(screen.getByRole('link', { name: 'agent tokens' })).toBeInTheDocument();
});

test('someone with no token route sees only their own connected apps linked from the connected step', async () => {
  const permissions = permissionsOf('agent').filter((name) => name !== 'team:create_tokens');
  serve({ permissions, setup: progress({ agent: 'connected' }, null, agentFirst), appOrigin: 'https://desk.example.com' });
  open('/setup/agent');
  await title('Connect your AI agent');
  expect(screen.getByRole('status')).toHaveTextContent('An AI agent is connected to this workspace.');
  expect(screen.getByRole('link', { name: 'Connected AI apps' })).toHaveAttribute('href', '/settings/account');
  await waitFor(() => expect(fetchMock.mock.calls.some(([url]) => String(url).startsWith('/api/v1/auth/sessions'))).toBe(true));
  expect(screen.queryByRole('link', { name: 'agent tokens' })).not.toBeInTheDocument();
  expect(screen.queryByText('Use an agent token instead')).not.toBeInTheDocument();
});
