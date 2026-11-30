import { readFileSync } from 'node:fs';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, expect, test, vi } from 'vitest';
import { InvalidRequestError, UnauthorizedError } from '../../api/client';
import { OAuthConsent, oauthRequestFrom } from './oauth-consent';

const api = vi.hoisted(() => ({ describeOAuthClient: vi.fn(), me: vi.fn(), config: vi.fn(), allowOAuthClient: vi.fn() }));
vi.mock('../../api/client', async (actual) => ({ ...(await actual<object>()), api }));
const leaveTo = vi.hoisted(() => vi.fn());
vi.mock('../../lib/leave-to', () => ({ leaveTo }));

const request = oauthRequestFrom(new URLSearchParams({
  client_id: 'cdk_client_x', redirect_uri: 'http://localhost:4567/callback', response_type: 'code', code_challenge: 'c'.repeat(43),
  code_challenge_method: 'S256', state: 'st', resource: 'https://desk.example.com/mcp',
}));
const app = { client_id: 'cdk_client_x', name: 'Claude Code', redirect_uri: 'http://localhost:4567/callback', host: 'localhost', client_host: '', verified: false };
const role = (name: string, system: 'admin' | 'agent' | null) => ({ id: crypto.randomUUID(), name, system });
const adminPermissions = ['conversations:read', 'messages:read', 'messages:note', 'messages:send', 'ai_assist:create', 'contacts:read', 'workspace:update'];
const me = {
  agent: { email: 'ada@example.com', display_name: 'Ada', roles: [role('Admin', 'admin'), role('Agent', 'agent')] },
  workspace: { name: 'Acme Support' }, plan: null, permissions: adminPermissions,
};

function show() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(<QueryClientProvider client={client}><OAuthConsent request={request} here="/oauth/authorize?client_id=cdk_client_x" /></QueryClientProvider>);
}

beforeEach(() => {
  vi.clearAllMocks();
  api.describeOAuthClient.mockResolvedValue(app);
  api.me.mockResolvedValue(me);
  api.config.mockResolvedValue({ app_origin: 'https://desk.example.com', cloud_sign_in: { enabled: false } });
});

test('a signed-in person sees the app, the workspace and themselves, and Allow takes the code back to the app', async () => {
  api.allowOAuthClient.mockResolvedValue({ redirect_to: 'http://localhost:4567/callback?code=cdk_oac_1&state=st' });
  show();
  expect(await screen.findByRole('heading', { name: 'Use Colliedesk from Claude Code' })).toBeTruthy();
  expect(screen.getByText('Claude Code works in your inbox as you. It can do what your roles allow, nothing more.')).toBeTruthy();
  expect(screen.getByText('Acme Support')).toBeTruthy();
  expect(screen.getByText('Signed in as Ada · Admin, Agent')).toBeTruthy();
  expect(screen.getByText('Returns to localhost')).toBeTruthy();
  fireEvent.click(screen.getByRole('button', { name: 'Allow' }));
  await waitFor(() => expect(leaveTo).toHaveBeenCalledWith('http://localhost:4567/callback?code=cdk_oac_1&state=st'));
  expect(api.allowOAuthClient).toHaveBeenCalledWith(expect.objectContaining({ client_id: 'cdk_client_x', code_challenge_method: 'S256', state: 'st' }), expect.any(String));
});

// The list says what the grant can do in words, from what the person holds now: the grant follows their roles.
test('what the app can do is listed from the person\'s permissions, and replying to customers says it sends email', async () => {
  show();
  const list = await screen.findByRole('list', { name: 'What Claude Code can do' });
  const rows = within(list).getAllByRole('listitem').map((row) => row.textContent);
  expect(rows).toEqual([
    'Read conversations and customersInbox, messages, contacts, help center articles',
    'Write notes and reply draftsOnly your team sees them until someone sends',
    'Reply to customersReplies go out from your support addressSends email',
    'Manage the workspaceTags, saved replies, channels and settings',
  ]);
});

test('what the person\'s roles do not hold is shown locked with who can give it, never as an upgrade', async () => {
  api.me.mockResolvedValue({ ...me, agent: { ...me.agent, display_name: 'Linh', roles: [role('Agent', 'agent')] }, permissions: ['conversations:read', 'messages:read', 'messages:note'] });
  show();
  const list = await screen.findByRole('list', { name: 'What Claude Code can do' });
  const reply = within(list).getByText('Reply to customers').closest('li')!;
  expect(reply).toHaveTextContent('Not in your roles. Ask an admin.');
  expect(reply).not.toHaveTextContent('Sends email');
  expect(within(list).getByText('Manage the workspace').closest('li')).toHaveTextContent('Not in your roles. Ask an admin.');
  expect(within(list).getByText('Write notes and reply drafts').closest('li')).not.toHaveTextContent('Not in your roles');
  expect(screen.queryByText(/upgrade/i)).toBeNull();
});

test('a locked workspace says so and Allow cannot be pressed', async () => {
  api.me.mockResolvedValue({ ...me, plan: { locked: true } });
  show();
  expect(await screen.findByRole('alert')).toHaveTextContent('This workspace is locked');
  expect(screen.getByRole('button', { name: 'Allow' })).toBeDisabled();
});

// A name is the app's own word; only a trusted vendor host earns that vendor's mark.
test('a known vendor\'s app shows its mark; an app that only calls itself Claude shows its initial', async () => {
  api.describeOAuthClient.mockResolvedValue({ ...app, client_id: 'https://claude.ai/oauth/mcp-oauth-client-metadata', client_host: 'claude.ai', name: 'Claude', verified: true });
  const { unmount } = show();
  expect(await screen.findByRole('img', { name: 'Claude' })).toBeTruthy();
  unmount();
  api.describeOAuthClient.mockResolvedValue({ ...app, client_id: 'https://evil.example/x', client_host: 'evil.example', name: 'Claude' });
  show();
  await screen.findByRole('heading', { name: 'Use Colliedesk from Claude' });
  expect(screen.queryByRole('img', { name: 'Claude' })).toBeNull();
});

test('three first prompts sit beside the page, and each one copies', async () => {
  const writeText = vi.fn().mockResolvedValue(undefined);
  Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true });
  show();
  expect(await screen.findByRole('heading', { name: 'After you connect, ask Claude Code' })).toBeTruthy();
  const copies = screen.getAllByRole('button', { name: /^Copy:/ });
  expect(copies).toHaveLength(3);
  fireEvent.click(copies[0]);
  await waitFor(() => expect(writeText).toHaveBeenCalledWith('Summarize the conversations still open today and who is waiting longest.'));
});

test('Cancel sends the app access_denied with its state, on the redirect the server confirmed', async () => {
  show();
  fireEvent.click(await screen.findByRole('button', { name: 'Cancel' }));
  expect(leaveTo).toHaveBeenCalledWith('http://localhost:4567/callback?error=access_denied&state=st&iss=https%3A%2F%2Fdesk.example.com');
  expect(api.allowOAuthClient).not.toHaveBeenCalled();
});

test('an app the server does not know explains itself and never redirects', async () => {
  api.describeOAuthClient.mockRejectedValue(new InvalidRequestError('The app asked to return to an address it did not register.', { code: 'invalid_redirect_uri' }));
  show();
  expect(await screen.findByRole('alert')).toHaveTextContent('did not register');
  expect(screen.queryByRole('button', { name: 'Allow' })).toBeNull();
  expect(screen.queryByRole('button', { name: 'Cancel' })).toBeNull();
});

test('signed out on a self-hosted server: open the sign-in link here, then come back', async () => {
  api.me.mockRejectedValue(new UnauthorizedError());
  show();
  expect(await screen.findByText('Open your Colliedesk sign-in link in this browser, then come back to this page.')).toBeTruthy();
  expect(screen.getByRole('button', { name: 'I signed in' })).toBeTruthy();
});

test('signed out on Cloud: the sign-in page chooses the workspace and comes back here', async () => {
  api.me.mockRejectedValue(new UnauthorizedError());
  api.config.mockResolvedValue({ app_origin: 'https://app.colliedesk.com', cloud_sign_in: { enabled: true } });
  show();
  const link = await screen.findByRole('link', { name: 'Sign in' });
  expect(link.getAttribute('href')).toBe('https://app.colliedesk.com/sign-in?next=%2Foauth%2Fauthorize%3Fclient_id%3Dcdk_client_x');
});

test('an app published by a client ID metadata document names its host; only a known vendor host is not warned about', async () => {
  api.describeOAuthClient.mockResolvedValue({ ...app, client_id: 'https://evil.example/x', client_host: 'evil.example', name: 'Claude' });
  const { unmount } = show();
  expect(await screen.findByText('Returns to localhost · Published by evil.example')).toBeTruthy();
  expect(screen.getByRole('status')).toHaveTextContent('The app named itself. Check it is the one you connected.');
  unmount();
  api.describeOAuthClient.mockResolvedValue({ ...app, client_id: 'https://claude.ai/oauth/claude-code-client-metadata', client_host: 'claude.ai', verified: true });
  show();
  expect(await screen.findByText('Returns to localhost · Published by claude.ai')).toBeTruthy();
  expect(screen.queryByText('The app named itself. Check it is the one you connected.')).toBeNull();
});

// The page's text and its two buttons keep the app's spacing: the layout stylesheet spaces the actions
// from the text above them and the buttons from each other.
test('Allow and Cancel sit apart from the text and from each other', async () => {
  const style = document.createElement('style');
  style.textContent = readFileSync('src/styles/layout.css', 'utf8');
  document.head.append(style);
  show();
  const actions = (await screen.findByRole('button', { name: 'Allow' })).parentElement!;
  const rules = [...style.sheet!.cssRules].filter((rule): rule is CSSStyleRule => rule instanceof CSSStyleRule && actions.matches(rule.selectorText));
  style.remove();
  expect(rules.some((rule) => rule.style.getPropertyValue('gap'))).toBe(true);
  expect(rules.some((rule) => rule.style.getPropertyValue('margin-top'))).toBe(true);
});

// Any program on the computer can listen on a loopback port and claim to be the app (MCP authorization,
// "Localhost Redirect URI Risks"), so a loopback return is warned about above Allow; a web callback is not.
test('an app that returns to this computer is warned about; one that returns to its website is not', async () => {
  const { unmount } = show();
  expect(await screen.findByRole('status')).toHaveTextContent('The answer goes to a program on this computer. Allow only if you just started connecting from an app on this computer.');
  unmount();
  api.describeOAuthClient.mockResolvedValue({ ...app, redirect_uri: 'https://claude.ai/api/mcp/auth_callback', host: 'claude.ai', client_host: 'claude.ai', verified: true });
  show();
  expect(await screen.findByText('Returns to claude.ai · Published by claude.ai')).toBeTruthy();
  expect(screen.queryByText(/a program on this computer/)).toBeNull();
  expect(screen.queryByRole('status')).toBeNull();
});

test('the app following the roles is said in the open, beside what it can do, before anyone allows it', async () => {
  show();
  expect(await screen.findByText('Claude Code works in your inbox as you. It can do what your roles allow, nothing more.')).toBeVisible();
  expect(screen.getByText('Follows your roles. Disconnect any time in Settings → Connected AI apps.')).toBeVisible();
  expect(screen.queryByRole('button', { name: /About/ })).toBeNull();
});

test('on a self-hosted server another workspace is one short line', async () => {
  show();
  expect(await screen.findByText('Sign in to that workspace here, then connect from the app.')).toBeTruthy();
});

test('on Cloud another workspace is a link in the workspace card', async () => {
  api.config.mockResolvedValue({ app_origin: 'https://app.colliedesk.com', cloud_sign_in: { enabled: true } });
  show();
  const link = await screen.findByRole('link', { name: 'Use another workspace' });
  expect(link.getAttribute('href')).toBe('https://app.colliedesk.com/sign-in?next=%2Foauth%2Fauthorize%3Fclient_id%3Dcdk_client_x');
});
