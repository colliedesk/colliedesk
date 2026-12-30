import { giveFirstName } from './features/auth/test-signup-answers';
import { QueryClientProvider } from '@tanstack/react-query';
import { RouterProvider, createMemoryHistory, createRouter } from '@tanstack/react-router';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, expect, test, vi } from 'vitest';
import { routeTree } from './app';
import { createQueryClient } from './query-client';
import { leaveTo } from './lib/leave-to';
import { rolesOf } from './test-roles';

// A person who already has a workspace opens the website's "Start free trial" link. Clerk (the identity provider)
// and leaving the page are external boundaries here; Clerk's session is live, as right after the emailed code.
vi.mock('@clerk/clerk-react', () => ({
  ClerkProvider: ({ children }: { children: React.ReactNode }) => children,
  SignIn: () => <div>Clerk widget</div>,
  useAuth: () => ({ getToken: () => Promise.resolve('clerk-session-token'), isLoaded: true, isSignedIn: true }),
  useClerk: () => ({ signOut: vi.fn() }),
}));
vi.mock('./lib/leave-to', () => ({ leaveTo: vi.fn() }));

const fetchMock = vi.fn();
vi.stubGlobal('fetch', fetchMock);
afterEach(() => { fetchMock.mockReset(); vi.mocked(leaveTo).mockReset(); window.sessionStorage.clear(); });

const json = (status: number, body: unknown) => new Response(JSON.stringify(body), { status });
const alpha = { slug: 'alpha-desk', name: 'Alpha Desk', host: 'alpha-desk.example.com', roles: ['Agent'], sandbox: false };
const beta = { slug: 'beta-desk', name: 'Beta Desk', host: 'beta-desk.example.com', roles: ['Agent'], sandbox: false };
const continueURL = 'https://new-team.example.com/sign-in#handoff=one-time';

function serve({ workspaces = [alpha, beta], trialAvailable = true, signup }: { workspaces?: typeof alpha[]; trialAvailable?: boolean; signup?: Response } = {}) {
  document.cookie = '__client_uat=1766600000';
  const signedIn = { agent: { id: '11111111-1111-4111-8111-111111111111', email: 'sam@example.com', display_name: 'Sam', roles: rolesOf('admin'), timezone_override: null, public_name: null },
    workspace: { id: '22222222-2222-4222-8222-222222222222', slug: 'new-team', name: 'New Team', timezone: 'UTC' }, continue_url: continueURL };
  fetchMock.mockImplementation((url: string) => {
    const path = url.split('?')[0];
    if (path === '/api/v1/config') return Promise.resolve(json(200, { app_origin: window.location.origin, workspace_hosts: true, cloud_sign_in: { enabled: true, publishable_key: 'pk' }, billing: { enabled: true },
      signup: { enabled: true }, limits: { outgoing_attachments_bytes: 10485760, outgoing_attachments_files: 10 }, product_analytics: { enabled: false, key: null, host: null, realm: null }, ai: { server_provider: false } }));
    if (path === '/api/v1/auth/cloud/exchange') return Promise.resolve(json(409, { email: 'sam@example.com', workspaces, trial_available: trialAvailable }));
    if (path === '/api/v1/auth/cloud/signup') return Promise.resolve(signup ?? json(201, signedIn));
    return Promise.resolve(json(401, { error: { code: 'unauthorized', message: 'Sign in.' } }));
  });
}

function open(path: string) {
  const router = createRouter({ routeTree, history: createMemoryHistory({ initialEntries: [path] }) });
  render(<QueryClientProvider client={createQueryClient()}><RouterProvider router={router} /></QueryClientProvider>);
}
const bodies = (path: string) => fetchMock.mock.calls.filter(([url]) => url === path).map(([, init]) => JSON.parse(String((init as RequestInit).body)) as Record<string, unknown>);

test('beside the workspaces of an email, Create a workspace names a new one and starts its trial', async () => {
  serve();
  open('/sign-in?intent=trial');
  fireEvent.click(await screen.findByRole('button', { name: 'Create a workspace' }));
  expect(await screen.findByRole('textbox', { name: 'Workspace name' })).toBeInTheDocument();
  expect(screen.getByRole('heading', { level: 1, name: 'Create your workspace' })).toBeInTheDocument();
  // The email has workspaces: the page neither denies it nor asks for the email again.
  expect(screen.getByText('14-day free trial, no card.')).toBeInTheDocument();
  expect(screen.queryByText(/No workspace uses this email/)).not.toBeInTheDocument();
  expect(screen.queryByText(/Enter your work email/)).not.toBeInTheDocument();
  fireEvent.change(screen.getByRole('textbox', { name: 'Workspace name' }), { target: { value: 'New Team' } });
  giveFirstName();
  fireEvent.click(screen.getByRole('button', { name: 'Start free trial' }));
  await waitFor(() => expect(leaveTo).toHaveBeenCalledWith(continueURL));
  expect(bodies('/api/v1/auth/cloud/signup')).toMatchObject([{ workspace_name: 'New Team' }]);
});

test('the form that names a new workspace leads back to the list', async () => {
  serve();
  open('/sign-in?intent=trial');
  fireEvent.click(await screen.findByRole('button', { name: 'Create a workspace' }));
  fireEvent.click(await screen.findByRole('button', { name: 'Choose a workspace' }));
  expect(await screen.findByRole('button', { name: 'Alpha Desk' })).toBeEnabled();
  await waitFor(() => expect(screen.getByRole('heading', { level: 1, name: 'Choose a workspace' })).toHaveFocus());
  expect(screen.queryByRole('textbox', { name: 'Workspace name' })).not.toBeInTheDocument();
});

test('an email that already had its trial is offered its workspaces only', async () => {
  serve({ trialAvailable: false });
  open('/sign-in?intent=trial');
  expect(await screen.findByRole('button', { name: 'Alpha Desk' })).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Create a workspace' })).not.toBeInTheDocument();
});

test('a trial used up meanwhile leads back to the workspaces, not to another email', async () => {
  serve({ signup: json(409, { error: { code: 'trial_already_used', message: 'Used.' } }) });
  open('/sign-in?intent=trial');
  fireEvent.click(await screen.findByRole('button', { name: 'Create a workspace' }));
  fireEvent.change(await screen.findByRole('textbox', { name: 'Workspace name' }), { target: { value: 'New Team' } });
  giveFirstName();
  fireEvent.click(screen.getByRole('button', { name: 'Start free trial' }));
  fireEvent.click(await screen.findByRole('button', { name: 'Sign in to your workspace' }));
  expect(await screen.findByRole('button', { name: 'Beta Desk' })).toBeInTheDocument();
});

test('only the trial link asks to choose beside a new trial', async () => {
  serve({ workspaces: [alpha] });
  open('/sign-in?intent=trial');
  expect(await screen.findByRole('button', { name: 'Alpha Desk' })).toBeInTheDocument();
  expect(bodies('/api/v1/auth/cloud/exchange')).toMatchObject([{ start_trial: true }]);
});

test('a plain sign-in does not ask for a trial', async () => {
  serve();
  open('/sign-in');
  await screen.findByRole('button', { name: 'Alpha Desk' });
  expect(bodies('/api/v1/auth/cloud/exchange')[0]).not.toHaveProperty('start_trial');
});
