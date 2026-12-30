import { QueryClientProvider } from '@tanstack/react-query';
import { RouterProvider, createMemoryHistory, createRouter } from '@tanstack/react-router';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { setupProgress } from './test-setup-progress';
import { afterEach, beforeAll, expect, test, vi } from 'vitest';
import { routeTree } from './app';
import { createQueryClient } from './query-client';
import { presenceViewPart } from './features/inbox/presence-part';
import { autofixPart } from './features/autofix/autofix-part';
import { leaveTo } from './lib/leave-to';
import { answerSignupQuestions, giveFirstName } from './features/auth/test-signup-answers';
import { permissionsOf, rolesOf } from './test-roles';
import { readPlanIntent } from './features/settings/plan-intent';

// Each workspace's desk runs on its own host; APP_ORIGIN finds workspaces and signs new teams up. Clerk
// is the identity provider and leaving the page is the browser's: both are external boundaries here.
// A signed-in Clerk session has written its __client_uat cookie (0 once signed out): the sign-in page reads it to
// load Clerk at once, so the stand-in's session state writes it too.
const clerk = vi.hoisted(() => {
  let signedIn = false;
  return {
    get signedIn() { return signedIn; },
    set signedIn(value: boolean) { signedIn = value; document.cookie = `__client_uat=${value ? 1766600000 : 0}`; },
  };
});
vi.mock('@clerk/clerk-react', () => ({
  ClerkProvider: ({ children }: { children: React.ReactNode }) => children,
  SignIn: () => <div>Clerk widget</div>,
  useAuth: () => ({ getToken: () => Promise.resolve('clerk-session-token'), isLoaded: true, isSignedIn: clerk.signedIn }),
  useClerk: () => ({ signOut: vi.fn() }),
}));
vi.mock('./lib/leave-to', () => ({ leaveTo: vi.fn() }));
// Each time the setup flow's first page after sign-up (About your team) is put on screen (not drawn again): once per arrival.
const setupMounts = vi.hoisted(() => ({ bare: 0 }));
vi.mock('./features/onboarding/setup-flow', async (original) => {
  const actual = await original<typeof import('./features/onboarding/setup-flow')>();
  const { createElement, useEffect } = await import('react');
  return { ...actual, SetupFlowRoute: (props: Parameters<typeof actual.SetupFlowRoute>[0]) => {
    useEffect(() => { if (props.step === 'about') setupMounts.bare += 1; }, [props.step]);
    return createElement(actual.SetupFlowRoute, props);
  } };
});

const fetchMock = vi.fn();
vi.stubGlobal('fetch', fetchMock);
afterEach(() => { setupMounts.bare = 0; fetchMock.mockReset(); vi.mocked(leaveTo).mockReset(); clerk.signedIn = false; window.sessionStorage.clear(); });

beforeAll(async () => {
  presenceViewPart.preload();
  await import('./features/inbox/presence-view');
  autofixPart.preload();
  await import('./features/autofix/autofix-chunk');
  // A sign-up lands on the setup flow, whose first step embeds the email setup.
  await Promise.all([import('./features/onboarding/setup-flow'), import('./channels/email/panels')]);
});

const json = (status: number, body: unknown) => new Response(JSON.stringify(body), { status });
const me = {
  agent: { id: '11111111-1111-4111-8111-111111111111', email: 'sam@example.com', display_name: '', roles: rolesOf('agent'), timezone_override: null, public_name: null },
  workspace: { id: '22222222-2222-4222-8222-222222222222', slug: 'beta-desk', name: 'Beta Desk', timezone: 'UTC' },
  timezone: 'UTC', token: null, permissions: permissionsOf('agent'), plan: null,
};
const handoffURL = 'https://beta-desk.example.com/sign-in?next=%2Fsettings#handoff=one-time';
// appOrigin is where this page runs (jsdom's origin) on APP_ORIGIN, or another origin on a workspace host.
function config(workspaceHosts: boolean, appOrigin = window.location.origin) {
  return { app_origin: appOrigin, workspace_hosts: workspaceHosts, cloud_sign_in: { enabled: true, publishable_key: 'pk' }, billing: { enabled: true }, signup: { enabled: true },
    limits: { outgoing_attachments_bytes: 10485760, outgoing_attachments_files: 10 }, product_analytics: { enabled: false, key: null, host: null, realm: null }, ai: { server_provider: false } };
}

function serve(options: { signedIn: boolean; config: ReturnType<typeof config>; exchange?: Response; signup?: Response }) {
  // On APP_ORIGIN of a server with workspace hosts the sign-in answers where the browser continues.
  const continueURL = options.config.workspace_hosts && options.config.app_origin === window.location.origin ? { continue_url: handoffURL } : {};
  let signedIn = options.signedIn;
  // A sign-up makes its person the new workspace's admin.
  let agent = me.agent;
  let permissions = me.permissions;
  fetchMock.mockImplementation((url: string) => {
    const path = url.split('?')[0];
    if (path === '/api/v1/auth/cloud/exchange') {
      const answer = options.exchange ?? json(200, { agent: me.agent, workspace: me.workspace, ...continueURL });
      if (answer.ok) signedIn = true;
      return Promise.resolve(answer);
    }
    if (path === '/api/v1/auth/cloud/signup') {
      if (options.signup) return Promise.resolve(options.signup);
      signedIn = true;
      agent = { ...me.agent, roles: rolesOf('admin') };
      permissions = permissionsOf('admin');
      return Promise.resolve(json(201, { agent, workspace: me.workspace, ...continueURL }));
    }
    if (path === '/api/v1/auth/redeem') { signedIn = true; return Promise.resolve(json(200, { agent: me.agent, workspace: me.workspace })); }
    if (path === '/api/v1/workspace/setup') return Promise.resolve(json(200, setupProgress({}, { keys: ['email', 'first_reply'], plan: ['email', 'first_reply'] })));
    if (path === '/api/v1/channels') return Promise.resolve(json(200, { items: [], types: [] }));
    if (path === '/api/v1/auth/me') return Promise.resolve(signedIn ? json(200, { ...me, agent, permissions }) : json(401, { error: { code: 'unauthorized', message: 'Sign in.' } }));
    if (path === '/api/v1/config') return Promise.resolve(json(200, options.config));
    if (path === '/api/v1/inbox/activity') return Promise.resolve(json(200, { now: '2026-10-15T10:00:00Z', new_conversations: [], assigned_to_me: [], updated: [] }));
    return Promise.resolve(json(200, { items: [], page: 1, page_size: 50 }));
  });
}

function open(path: string) {
  const router = createRouter({ routeTree, history: createMemoryHistory({ initialEntries: [path] }) });
  render(<QueryClientProvider client={createQueryClient()}><RouterProvider router={router} /></QueryClientProvider>);
  return router;
}

const calls = (path: string) => fetchMock.mock.calls.filter(([url]) => String(url) === path);

test('on a workspace host, the hand-off in the address signs in once and opens the page it names', async () => {
  serve({ signedIn: false, config: config(true, 'https://app.example.com') });
  const router = open('/sign-in?next=%2Fsettings#handoff=one-time');
  await waitFor(() => expect(router.state.location.pathname).toBe('/settings'));
  expect(calls('/api/v1/auth/redeem')).toHaveLength(1);
  expect(JSON.parse(String(calls('/api/v1/auth/redeem')[0][1].body))).toMatchObject({ token: 'one-time', session_type: 'cookie' });
  expect(await screen.findByRole('region', { name: 'Signed in as' })).toHaveTextContent('Beta Desk');
});

test('a hand-off naming another host opens the inbox instead', async () => {
  serve({ signedIn: false, config: config(true, 'https://app.example.com') });
  const router = open('/sign-in?next=%2F%2Fevil.example#handoff=one-time');
  expect(await screen.findByRole('region', { name: 'Signed in as' })).toHaveTextContent('Beta Desk');
  expect(router.state.location.pathname).toBe('/');
});

test('after signing in on APP_ORIGIN the browser continues on its workspace host', async () => {
  clerk.signedIn = true;
  serve({ signedIn: false, config: config(true) });
  open('/sign-in');
  await waitFor(() => expect(leaveTo).toHaveBeenCalledWith(handoffURL));
  expect(screen.queryByRole('region', { name: 'Signed in as' })).not.toBeInTheDocument();
});

test('a buyer signing in on APP_ORIGIN takes the plan to the workspace host in the address', async () => {
  clerk.signedIn = true;
  serve({ signedIn: false, config: config(true) });
  open('/sign-in?buy=team_monthly');
  await waitFor(() => expect(leaveTo).toHaveBeenCalledWith(handoffURL));
  expect(JSON.parse(String(calls('/api/v1/auth/cloud/exchange')[0][1].body))).toMatchObject({ next: '/settings/billing?buy=team_monthly' });
});

test('a visitor from the Team 25 trial link takes the plan to the workspace host in the address', async () => {
  clerk.signedIn = true;
  serve({ signedIn: false, config: config(true) });
  open('/sign-in?intent=trial&plan=team25');
  await waitFor(() => expect(leaveTo).toHaveBeenCalledWith(handoffURL));
  expect(JSON.parse(String(calls('/api/v1/auth/cloud/exchange')[0][1].body))).toMatchObject({ next: '/?plan=team25' });
  expect(readPlanIntent()).toBe('team25');
});

test('a plan other than team25 in the trial link is ignored', async () => {
  clerk.signedIn = true;
  serve({ signedIn: false, config: config(true) });
  open('/sign-in?intent=trial&plan=solo');
  await waitFor(() => expect(leaveTo).toHaveBeenCalledWith(handoffURL));
  expect(JSON.parse(String(calls('/api/v1/auth/cloud/exchange')[0][1].body)).next).toBeUndefined();
  expect(readPlanIntent()).toBeUndefined();
});

test('a buyer of Founding keeps the checkout page in the address, not the Team 25 plan', async () => {
  clerk.signedIn = true;
  serve({ signedIn: false, config: config(true) });
  open('/sign-in?buy=founding&plan=team25');
  await waitFor(() => expect(leaveTo).toHaveBeenCalledWith(handoffURL));
  expect(JSON.parse(String(calls('/api/v1/auth/cloud/exchange')[0][1].body))).toMatchObject({ next: '/settings/billing?buy=founding' });
});

test('on a workspace host, a hand-off that names Team 25 remembers it and opens the inbox without it in the address', async () => {
  serve({ signedIn: false, config: config(true, 'https://app.example.com') });
  const router = open('/sign-in?next=%2F%3Fplan%3Dteam25#handoff=one-time');
  expect(await screen.findByRole('region', { name: 'Signed in as' })).toHaveTextContent('Beta Desk');
  expect(router.state.location.pathname).toBe('/');
  expect(router.state.location.search).not.toHaveProperty('plan');
  expect(readPlanIntent()).toBe('team25');
  expect(calls('/api/v1/billing')).toHaveLength(0);
});

test('on a workspace host, a hand-off naming any other plan remembers nothing', async () => {
  serve({ signedIn: false, config: config(true, 'https://app.example.com') });
  open('/sign-in?next=%2F%3Fplan%3Dsolo#handoff=one-time');
  expect(await screen.findByRole('region', { name: 'Signed in as' })).toHaveTextContent('Beta Desk');
  expect(readPlanIntent()).toBeUndefined();
});

test('a pairing link with the Team 25 plan signs in to the inbox and remembers the plan', async () => {
  serve({ signedIn: false, config: config(false) });
  const router = open('/sign-in?token=pairing-token&plan=team25');
  fireEvent.click(await screen.findByRole('button', { name: /sign in|continue|open/i }));
  expect(await screen.findByRole('region', { name: 'Signed in as' })).toHaveTextContent('Beta Desk');
  expect(router.state.location.pathname).toBe('/');
  expect(JSON.parse(String(calls('/api/v1/auth/redeem')[0][1].body))).toMatchObject({ token: 'pairing-token', next: '/?plan=team25' });
  expect(readPlanIntent()).toBe('team25');
});

test('on a workspace host, an email that is not an agent there is told so and pointed to find its workspace', async () => {
  clerk.signedIn = true;
  serve({ signedIn: false, config: config(true, 'https://app.example.com'), exchange: json(403, { error: { code: 'forbidden', message: 'no' } }) });
  open('/sign-in');
  const finder = await screen.findByRole('link', { name: /find your workspace/i });
  expect(finder).toHaveAttribute('href', 'https://app.example.com/sign-in');
  expect(screen.queryByRole('textbox', { name: /workspace name|team name/i })).not.toBeInTheDocument();
});

test('a server without workspace hosts keeps the browser where it is', async () => {
  clerk.signedIn = true;
  serve({ signedIn: false, config: config(false) });
  const router = open('/sign-in');
  expect(await screen.findByRole('region', { name: 'Signed in as' })).toHaveTextContent('Beta Desk');
  expect(router.state.location.pathname).toBe('/');
  expect(leaveTo).not.toHaveBeenCalled();
});

test('a new team that signs up without a plan lands on About your team', async () => {
  clerk.signedIn = true;
  serve({ signedIn: false, config: config(false), exchange: json(403, { error: { code: 'forbidden', message: 'no' } }) });
  const router = open('/sign-in?intent=trial');
  fireEvent.change(await screen.findByLabelText(/workspace name/i), { target: { value: 'Beta Desk' } });
  giveFirstName();
  answerSignupQuestions();
  fireEvent.click(screen.getByRole('button', { name: 'Start free trial' }));
  expect(await screen.findByRole('heading', { level: 1, name: 'About your team' })).toBeInTheDocument();
  expect(router.state.location.pathname).toBe('/setup/about/agents');
  expect(leaveTo).not.toHaveBeenCalled();
});

// The server refuses the exchange until the sign-up made the email an agent; from then on the same Clerk session
// signs in. The page must not exchange again after the sign-up, or the setup flow loses to the inbox (#267).
test('a new team that signs up lands on the setup flow and stays there, though its identity now signs in', async () => {
  clerk.signedIn = true;
  serve({ signedIn: false, config: config(false) });
  let agentNow = false;
  const served = fetchMock.getMockImplementation()!;
  fetchMock.mockImplementation((url: string, init?: RequestInit) => {
    const path = url.split('?')[0];
    if (path === '/api/v1/auth/cloud/exchange' && !agentNow) return Promise.resolve(json(403, { error: { code: 'forbidden', message: 'no' } }));
    if (path === '/api/v1/auth/cloud/signup') agentNow = true;
    return served(url, init);
  });
  const router = open('/sign-in?intent=trial');
  fireEvent.change(await screen.findByLabelText(/workspace name/i), { target: { value: 'Beta Desk' } });
  giveFirstName();
  const seen: string[] = [];
  router.subscribe('onResolved', ({ toLocation }) => { seen.push(toLocation.pathname); });
  answerSignupQuestions();
  fireEvent.click(screen.getByRole('button', { name: 'Start free trial' }));
  const first = await screen.findByRole('heading', { level: 1, name: 'About your team' });
  await new Promise((resolve) => { setTimeout(resolve, 200); });
  expect(router.state.location.pathname).toBe('/setup/about/agents');
  expect(calls('/api/v1/auth/cloud/exchange')).toHaveLength(1);
  // Every page opened after Start free trial is the setup flow: the inbox never shows in between.
  expect(seen.filter((at) => !at.startsWith('/setup'))).toEqual([]);
  // The setup flow opens once, in its own frame: never first in the sign-in page's frame and then again.
  expect(first).toBe(screen.getByRole('heading', { level: 1, name: 'About your team' }));
  expect(setupMounts.bare).toBe(1);
});

test('on a server with workspace hosts, a new team that signs up without a plan continues to the setup flow on its own host', async () => {
  clerk.signedIn = true;
  serve({ signedIn: false, config: config(true), exchange: json(403, { error: { code: 'forbidden', message: 'no' } }) });
  open('/sign-in?intent=trial');
  fireEvent.change(await screen.findByLabelText(/workspace name/i), { target: { value: 'Beta Desk' } });
  giveFirstName();
  answerSignupQuestions();
  fireEvent.click(screen.getByRole('button', { name: 'Start free trial' }));
  await waitFor(() => expect(leaveTo).toHaveBeenCalledWith(handoffURL));
  const [, init] = calls('/api/v1/auth/cloud/signup')[0];
  expect(JSON.parse(String((init as RequestInit).body))).toMatchObject({ next: '/setup/about/agents' });
});

test('on a server with workspace hosts, a new team that signs up with a plan opens the setup flow with that plan on its own host', async () => {
  clerk.signedIn = true;
  serve({ signedIn: false, config: config(true), exchange: json(403, { error: { code: 'forbidden', message: 'no' } }) });
  open('/sign-in?intent=trial&plan=team25');
  fireEvent.change(await screen.findByLabelText(/workspace name/i), { target: { value: 'Beta Desk' } });
  giveFirstName();
  fireEvent.click(screen.getByRole('button', { name: 'Start free trial' }));
  await waitFor(() => expect(leaveTo).toHaveBeenCalledWith(handoffURL));
  const [, init] = calls('/api/v1/auth/cloud/signup')[0];
  expect(JSON.parse(String((init as RequestInit).body))).toMatchObject({ next: '/setup/about/agents?plan=team25' });
});

test("a new team that signs up from an AI app's consent page goes back to that page, not to the setup flow", async () => {
  clerk.signedIn = true;
  serve({ signedIn: false, config: config(false), exchange: json(403, { error: { code: 'forbidden', message: 'no' } }) });
  const router = open('/sign-in?intent=trial&next=%2Foauth%2Fauthorize%3Fclient_id%3Dcdk_client_x%26state%3Ds1');
  fireEvent.change(await screen.findByLabelText(/workspace name/i), { target: { value: 'Beta Desk' } });
  giveFirstName();
  answerSignupQuestions();
  fireEvent.click(screen.getByRole('button', { name: 'Start free trial' }));
  await waitFor(() => expect(router.state.location.pathname).toBe('/oauth/authorize'));
  expect(router.state.location.searchStr).toBe('?client_id=cdk_client_x&state=s1');
  const [, init] = calls('/api/v1/auth/cloud/signup')[0];
  expect(JSON.parse(String((init as RequestInit).body))).toMatchObject({ next: '/oauth/authorize?client_id=cdk_client_x&state=s1' });
});

// An identity no workspace uses yet is offered the sign-up form; a visitor with an intent is asked for the name only.
const notAnAgent = () => json(403, { error: { code: 'forbidden', message: 'no' } });
async function submitSignup(button: string) {
  fireEvent.change(await screen.findByLabelText(/workspace name/i), { target: { value: 'Acme Support' } });
  giveFirstName();
  fireEvent.click(screen.getByRole('button', { name: button }));
  await waitFor(() => expect(calls('/api/v1/auth/cloud/signup')).toHaveLength(1));
  return JSON.parse(String(calls('/api/v1/auth/cloud/signup')[0][1].body)) as Record<string, unknown>;
}

test.each([
  ['a Founding buyer', '/sign-in?buy=founding', 'Create workspace and continue to payment'],
  ['a Team 25 trial visitor', '/sign-in?intent=trial&plan=team25', 'Start free trial'],
])('%s signs up with their first name and the workspace name alone', async (_who, address, button) => {
  clerk.signedIn = true;
  serve({ signedIn: false, config: config(false), exchange: notAnAgent() });
  open(address);
  expect(await screen.findByText('Tell us about your team (optional)')).toBeInTheDocument();
  const body = await submitSignup(button);
  expect(body).toMatchObject({ workspace_name: 'Acme Support', first_name: 'Paul' });
  for (const answer of ['goal', 'role', 'source']) expect(body).not.toHaveProperty(answer);
});

test('a sign-up from an ad link sends the post and the click it came from, then forgets them', async () => {
  clerk.signedIn = true;
  serve({ signedIn: false, config: config(false), exchange: notAnAgent() });
  open('/sign-in?intent=trial&plan=team25&utm_source=tiktok&utm_content=post-07&fbclid=IwAR_x&token_like=drop%20me');
  const body = await submitSignup('Start free trial');
  expect(body.attribution).toEqual({ utm_source: 'tiktok', utm_content: 'post-07', fbclid: 'IwAR_x', click_id_seen_at: expect.stringMatching(/^\d{4}-\d{2}-\d{2}T/) as unknown });
  await waitFor(() => expect(window.sessionStorage.getItem('colliedesk.signup-attribution')).toBeNull());
});

test('a Founding buyer from an ad link signs up with the click it came from', async () => {
  clerk.signedIn = true;
  serve({ signedIn: false, config: config(false), exchange: notAnAgent() });
  const router = open('/settings/billing?buy=founding&utm_source=meta&fbclid=IwAR_y');
  await waitFor(() => expect(router.state.location.pathname).toBe('/sign-in'));
  const body = await submitSignup('Create workspace and continue to payment');
  expect(body.attribution).toEqual({ utm_source: 'meta', fbclid: 'IwAR_y', click_id_seen_at: expect.stringMatching(/^\d{4}-\d{2}-\d{2}T/) as unknown });
});

test('a sign-up without an ad link sends no attribution', async () => {
  clerk.signedIn = true;
  serve({ signedIn: false, config: config(false), exchange: notAnAgent() });
  open('/sign-in?intent=trial&plan=team25');
  expect(await submitSignup('Start free trial')).not.toHaveProperty('attribution');
});

test('a plain trial sign-up shows the three questions and goes on without them (#242: every question can be skipped)', async () => {
  clerk.signedIn = true;
  serve({ signedIn: false, config: config(false), exchange: notAnAgent() });
  open('/sign-in?intent=trial');
  fireEvent.change(await screen.findByLabelText(/workspace name/i), { target: { value: 'Acme Support' } });
  giveFirstName();
  expect(screen.queryByText(/\(optional\)/i)).not.toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Start free trial' }));
  await waitFor(() => expect(calls('/api/v1/auth/cloud/signup')).toHaveLength(1));
});

test('while the hand-off signs in, the page holds the sign-in card and names the wait for screen readers', async () => {
  serve({ signedIn: false, config: config(true, 'https://app.example.com') });
  const answer = fetchMock.getMockImplementation()!;
  fetchMock.mockImplementation((url: string) => url.split('?')[0] === '/api/v1/auth/redeem' ? new Promise(() => undefined) : answer(url));
  open('/sign-in?next=%2Fsettings#handoff=one-time');
  const status = await screen.findByRole('status');
  expect(status).toHaveTextContent('Loading sign in…');
  expect(status).toHaveClass('sr-only');
  expect(status.closest('.redeem-panel')).not.toBeNull();
});

// The page after the code, through the real sign-in page and form (#267): whichever way the person came in, one
// title names the step, the email step's words are gone, and another account brings the email step back.
test.each([
  ['the trial link', '/sign-in?intent=trial', 'Start your free trial'],
  ['a plain sign-in', '/sign-in', 'Sign in to Colliedesk'],
  ['a Founding buy link', '/sign-in?buy=founding', 'Join Founding'],
])('after the code, %s names the workspace under one title', async (_way, path, emailTitle) => {
  clerk.signedIn = true;
  serve({ signedIn: false, config: config(false), exchange: notAnAgent() });
  open(path);
  expect(await screen.findByLabelText(/workspace name/i)).toBeInTheDocument();
  const title = await screen.findByRole('heading', { level: 1, name: 'Create your workspace' });
  expect(screen.getAllByRole('heading').map((heading) => heading.textContent)).toEqual(['Create your workspace']);
  await waitFor(() => expect(title).toHaveFocus());
  expect(document.body.textContent).not.toMatch(/one-time code|same form signs you in|one-time link/i);
  if (path.includes('founding')) expect(screen.getByText(/\$99 every 3 months/)).toBeInTheDocument();
  clerk.signedIn = false;
  fireEvent.click(screen.getByRole('button', { name: 'Use another account' }));
  expect(await screen.findByRole('heading', { level: 1, name: emailTitle })).toBeInTheDocument();
  expect(screen.queryByRole('heading', { name: 'Create your workspace' })).not.toBeInTheDocument();
});
