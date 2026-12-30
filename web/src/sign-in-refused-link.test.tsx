import { QueryClientProvider } from '@tanstack/react-query';
import { RouterProvider, createMemoryHistory, createRouter } from '@tanstack/react-router';
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { routeTree } from './app';
import { giveFirstName } from './features/auth/test-signup-answers';
import { createQueryClient } from './query-client';

// A one-time link the server refuses is dead for good: the page stops offering it and says what works instead, the
// sign-in form where the server has one, else whom to ask (#417). A call that failed on the way says nothing about
// the link, so trying again stays.
const refused = 'This link is invalid, expired, or already used. Ask your workspace admin for a new link.';
const json = (status: number, body: unknown) => new Response(JSON.stringify(body), { status });
const refusal = () => json(401, { error: { code: 'invalid_link', message: 'This link is invalid, expired, revoked, or already used.' } });
const limits = { outgoing_attachments_bytes: 1, outgoing_attachments_files: 1 };
const off = { product_analytics: { enabled: false, key: null, host: null, realm: null }, ai: { server_provider: false }, workspace_hosts: false, app_origin: window.location.origin, limits };
const selfHosted = { ...off, cloud_sign_in: { enabled: false, publishable_key: null }, billing: { enabled: false }, signup: { enabled: false } };
const cloud = { ...off, cloud_sign_in: { enabled: true, publishable_key: 'pk' }, billing: { enabled: true }, signup: { enabled: true } };
const invite = { state: 'pending', workspace_name: 'Beta Desk', invited_by: 'Mai Tran', email: 'sam@example.com', roles: ['Agent'], expires_at: '2099-11-12T14:30:00Z' };

const fetchMock = vi.fn();
vi.stubGlobal('fetch', fetchMock);
beforeEach(() => { document.cookie = '__client_uat=0'; });
afterEach(() => { cleanup(); vi.useRealTimers(); fetchMock.mockReset(); });

function open(path: string, { config = selfHosted, preview = refusal, redeem = refusal }: { config?: object; preview?: () => Response | Promise<Response>; redeem?: () => Response | Promise<Response> } = {}) {
  fetchMock.mockImplementation((url: string) => {
    const at = url.split('?')[0];
    if (at === '/api/v1/config') return Promise.resolve(json(200, config));
    if (at === '/api/v1/auth/invite-preview') return Promise.resolve().then(preview);
    if (at === '/api/v1/auth/redeem') return Promise.resolve().then(redeem);
    return Promise.resolve(json(401, { error: { code: 'unauthorized', message: 'Sign in.' } }));
  });
  const router = createRouter({ routeTree, history: createMemoryHistory({ initialEntries: [path] }) });
  render(<QueryClientProvider client={createQueryClient()}><RouterProvider router={router} /></QueryClientProvider>);
  return router;
}
const redeems = () => fetchMock.mock.calls.filter(([url]) => String(url) === '/api/v1/auth/redeem').length;
// An invite's Join asks for a first name.
const press = async (name: string) => {
  const button = await screen.findByRole('button', { name });
  if (name.startsWith('Join')) giveFirstName();
  fireEvent.click(button);
};

test('a refused link on a self-hosted server says whom to ask and offers no button that sends it again', async () => {
  open('/sign-in?token=dead');
  await press('Continue to Colliedesk');
  expect(await screen.findByRole('alert')).toHaveTextContent(refused);
  expect(screen.getByRole('alert')).toHaveFocus();
  expect(screen.queryByRole('button')).not.toBeInTheDocument();
  expect(redeems()).toBe(1);
});

test('a refused link on Colliedesk Cloud turns into the sign-in form, and the dead token leaves the address', async () => {
  const router = open('/sign-in?token=dead&next=%2Foauth%2Fauthorize%3Fclient_id%3Dx', { config: cloud });
  await press('Continue to Colliedesk');
  expect(await screen.findByRole('textbox', { name: 'Email address' })).toBeInTheDocument();
  expect(screen.getByRole('alert')).toHaveTextContent(refused);
  expect(screen.getByRole('heading', { level: 1, name: 'Sign in to Colliedesk' })).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Continue to Colliedesk' })).not.toBeInTheDocument();
  // The identity provider returns to this address: with the token in it, the page would be the dead link's again.
  await waitFor(() => expect(router.state.location.search).toEqual({ next: '/oauth/authorize?client_id=x' }));
  // Someone invited to a team is not nudged into a workspace of their own, nor told to open the link again.
  expect(screen.queryByText(/start a 14-day trial/)).not.toBeInTheDocument();
  expect(screen.queryByText(/Got a one-time link/)).not.toBeInTheDocument();
});

test('a call that never reached the server is not a refusal: the link stays usable', async () => {
  let online = false;
  open('/sign-in?token=good', { config: cloud, redeem: () => { if (!online) throw new TypeError('Failed to fetch'); return refusal(); } });
  await press('Continue to Colliedesk');
  const alert = await screen.findByRole('alert');
  expect(alert).toHaveTextContent('This link could not be opened just now. Check your connection, then try again.');
  expect(alert).not.toHaveTextContent(/invalid|expired|already used/);
  online = true;
  await press('Continue to Colliedesk');
  await waitFor(() => expect(redeems()).toBe(2));
  expect(await screen.findByText(refused)).toBeInTheDocument();
});

test('a server failure is not a refusal: the button and the token in the address stay', async () => {
  const router = open('/sign-in?token=good', { config: cloud, redeem: () => json(500, { error: { code: 'internal_error', message: 'The request could not be completed. Try again.' } }) });
  await press('Continue to Colliedesk');
  expect(await screen.findByRole('alert')).toHaveTextContent('This link could not be opened just now. Check your connection, then try again.');
  expect(screen.getByRole('button', { name: 'Continue to Colliedesk' })).toBeEnabled();
  expect(router.state.location.search).toEqual({ token: 'good' });
});

test('a server that asks to wait says so in its own words, and the link stays', async () => {
  open('/sign-in?token=good', { redeem: () => json(429, { error: { code: 'rate_limited', message: 'Too many links that do not exist were tried from this network. Try again in a minute.' } }) });
  await press('Continue to Colliedesk');
  expect(await screen.findByRole('alert')).toHaveTextContent('Too many links that do not exist were tried from this network. Try again in a minute.');
  expect(screen.getByRole('button', { name: 'Continue to Colliedesk' })).toBeEnabled();
});

test('an invite refused at Join no longer offers Join, and leads to the sign-in', async () => {
  open('/sign-in?token=lapsed', { config: cloud, preview: () => json(200, invite) });
  await press('Join Beta Desk');
  expect(await screen.findByRole('alert')).toHaveTextContent(refused);
  expect(screen.getByRole('heading', { level: 1, name: 'This invite no longer works' })).toBeInTheDocument();
  expect(screen.queryByRole('button')).not.toBeInTheDocument();
  expect(screen.queryByRole('list', { name: 'Invite' })).not.toBeInTheDocument();
  expect(screen.getByRole('link', { name: 'Already joined? Sign in' })).toHaveAttribute('href', '/');
});

test('an invite whose Join never reached the server can be tried again', async () => {
  open('/sign-in?token=good', { preview: () => json(200, invite), redeem: () => { throw new TypeError('Failed to fetch'); } });
  await press('Join Beta Desk');
  expect(await screen.findByRole('alert')).toHaveTextContent('This link could not be opened just now. Check your connection, then try again.');
  expect(screen.getByRole('button', { name: 'Join Beta Desk' })).toBeEnabled();
});

const still = 'Still working. This can take a few more seconds.';
const never = () => new Promise<Response>(() => undefined);
test.each([
  ['asking what the link is', { preview: never }, undefined],
  ['opening a pairing link', { redeem: never }, 'Continue to Colliedesk'],
  ['joining from an invite', { preview: () => json(200, invite), redeem: never }, 'Join Beta Desk'],
] as const)('a long wait while %s says it is still working', async (_wait, answers, button) => {
  vi.useFakeTimers({ shouldAdvanceTime: true });
  open('/sign-in?token=slow', answers);
  if (button) await press(button);
  else await waitFor(() => expect(document.querySelector('.invite-page[aria-busy]')).toBeInTheDocument());
  await act(() => vi.advanceTimersByTimeAsync(3_000));
  expect(screen.queryByText(still)).not.toBeInTheDocument();
  await act(() => vi.advanceTimersByTimeAsync(3_000));
  expect(screen.getByText(still)).toBeInTheDocument();
});
