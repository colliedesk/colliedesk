import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { createRef } from 'react';
import type { ReactElement } from 'react';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, expect, test, vi } from 'vitest';
import type { Me, SetupProgress } from '../../api/schemas';
import { permissionsOf, rolesOf } from '../../test-roles';
import { noAnswers, setupProgress, setupStep } from '../../test-setup-progress';
import { AboutTeam } from './about-team';
import { renewalMonth } from './renewal-month';
import { SetupPlan } from './setup-plan';
import { SavedRepliesStep } from './setup-saved-replies-step';
import { TagsStep } from './setup-tags-step';
import { MoveMyData } from './move-my-data';

// The setup plan (#242): the plan page, About your team, Move my data for me and the two new steps, each with the
// server as the only stand-in (fetch).
const fetchMock = vi.fn();
vi.stubGlobal('fetch', fetchMock);
afterEach(() => fetchMock.mockReset());

const json = (status: number, body: unknown) => Promise.resolve(new Response(JSON.stringify(body), { status }));
const config = { cloud_sign_in: { enabled: false, publishable_key: null }, billing: { enabled: true }, signup: { enabled: false }, app_origin: '',
  limits: { outgoing_attachments_bytes: 10485760, outgoing_attachments_files: 10 }, product_analytics: { enabled: false, key: null, host: null, realm: null }, ai: { server_provider: false } };
const me = (role: 'admin' | 'agent' = 'admin') => ({
  agent: { id: '11111111-1111-4111-8111-111111111111', email: 'sam@example.com', display_name: 'Sam', roles: rolesOf(role), timezone_override: null, public_name: null },
  workspace: { id: '22222222-2222-4222-8222-222222222222', slug: 'beta-desk', name: 'Beta Desk', timezone: 'UTC' }, timezone: 'UTC', token: null,
  permissions: permissionsOf(role), plan: null, ai_features: { triage: false, draft: false }, onboarding_goal: null, setup_guide_hidden: false, trial_emails: true,
}) as Me;
type Call = { path: string; method: string; body?: unknown };
// serve answers the calls these screens make, and records every change.
function serve(answers: Record<string, (body: unknown) => Promise<Response>> = {}) {
  const calls: Call[] = [];
  fetchMock.mockImplementation((url: string, init?: RequestInit) => {
    const method = init?.method ?? 'GET';
    const body = typeof init?.body === 'string' ? JSON.parse(init.body) as unknown : undefined;
    if (method !== 'GET') calls.push({ path: url, method, body });
    const own = answers[`${method} ${url}`];
    if (own) return own(body);
    if (url === '/api/v1/config') return json(200, config);
    return json(404, { error: { code: 'not_found', message: 'Not found.' } });
  });
  return calls;
}
const wrap = (ui: ReactElement, client = new QueryClient({ defaultOptions: { queries: { retry: false } } })) =>
  ({ client, ...render(<QueryClientProvider client={client}>{ui}</QueryClientProvider>) });
const plan = (progress: SetupProgress, who = me(), navigate = vi.fn()) => wrap(<SetupPlan progress={progress} me={who} heading={createRef()} navigate={navigate} />);
const rows = () => within(screen.getByRole('list', { name: 'Plan steps' })).getAllByRole('listitem');

test('the plan says the answers back with Edit answers, counts done and dismissed, and puts Start on the next step', () => {
  serve();
  const progress = setupProgress({ email: 'working', tags: 'dismissed' }, { summary: '5 agents, moving from Freshdesk, renewal in December.',
    answers: { ...noAnswers, agent_count: 5, current_tool: 'freshdesk' } });
  plan(progress);
  expect(screen.getByRole('heading', { level: 1, name: 'Your setup plan' })).toBeInTheDocument();
  expect(screen.getByText('5 agents, moving from Freshdesk, renewal in December.')).toBeInTheDocument();
  expect(screen.getByRole('link', { name: 'Edit answers' })).toHaveAttribute('href', '/setup/about/agents?edit=1');
  expect(screen.getByText('2 of 6 done · 1 dismissed')).toBeInTheDocument();
  expect(screen.getByRole('progressbar', { name: 'Setup plan progress' })).toHaveAttribute('aria-valuenow', '2');
  expect(rows().map((row) => row.getAttribute('data-step'))).toEqual(['email', 'import', 'invite', 'saved_replies', 'tags', 'first_reply']);
  expect(rows().map((row) => row.getAttribute('data-status'))).toEqual(['done', 'not_started', 'not_started', 'not_started', 'dismissed', 'not_started']);
  expect(screen.getByRole('link', { name: 'Start: Import from Freshdesk' })).toHaveAttribute('href', '/setup/import');
  expect(screen.getByRole('link', { name: 'Invite your 4 teammates' })).toHaveAccessibleDescription('Just you so far');
  expect(screen.getByRole('link', { name: 'Add reason tags' })).toHaveAccessibleDescription('Dismissed');
  // A done step has no menu; a dismissed one offers Bring back.
  expect(within(rows()[0]).queryByRole('button', { name: /^Actions for/ })).not.toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Actions for Add reason tags' }));
  expect(screen.getByRole('menuitem', { name: 'Bring back' })).toBeInTheDocument();
  // The offers are Try more, without Start.
  const tryMore = screen.getByRole('region', { name: 'Try more' });
  expect(within(tryMore).getAllByRole('listitem').map((row) => row.getAttribute('data-step'))).toEqual(['ai_drafts', 'reply_targets', 'agent']);
  expect(within(tryMore).queryByRole('link', { name: /^Start/ })).not.toBeInTheDocument();
});

test('the plan shows minutes for the email step only on a server with forwarding addresses', async () => {
  const importFirst = setupProgress({}, { plan: ['import', 'email', 'invite'] });
  const emailRow = () => document.querySelector('[data-step="email"]') as HTMLElement;
  serve({ 'GET /api/v1/config': () => json(200, { ...config, features: { hosted_mail: { enabled: true } } }) });
  const hosted = plan(importFirst);
  await waitFor(() => expect(emailRow()).toHaveTextContent('5 min'));
  hosted.unmount();
  serve();
  const { client } = plan(importFirst);
  await waitFor(() => expect(client.getQueryData(['public-config'])).toBeDefined());
  expect(emailRow()).not.toHaveTextContent(/\d min/);
  expect(document.querySelector('[data-step="invite"]')).toHaveTextContent('1 min');
});

test('with a mailbox the plan starts with the test message, above the steps, and opens its conversation', async () => {
  const conversation = '77777777-7777-4777-8777-777777777777';
  const calls = serve({ 'POST /api/v1/channels/email/test-message': () => json(201, { conversation_id: conversation, message_id: '88888888-8888-4888-8888-888888888888', sent_to: 'sam@example.com' }) });
  const navigate = vi.fn();
  plan(setupProgress({ email: 'waiting' }), me('agent'), navigate);
  const card = screen.getByRole('region', { name: 'Send your first reply now' });
  expect(card.compareDocumentPosition(screen.getByRole('list', { name: 'Plan steps' })) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  const send = within(card).getByRole('button', { name: 'Send yourself a test message' });
  expect(send).toHaveClass('primary-action');
  fireEvent.click(send);
  fireEvent.click(send);
  await waitFor(() => expect(navigate).toHaveBeenCalledWith(`/conversations/${conversation}`));
  expect(calls.map((call) => `${call.method} ${call.path}`)).toEqual(['POST /api/v1/channels/email/test-message']);
});

test('while the test message is the main button, Start on the next step is a plain one', () => {
  serve();
  const { unmount } = plan(setupProgress({ email: 'waiting' }));
  expect(screen.getByRole('link', { name: /^Start/ })).not.toHaveClass('primary-action');
  unmount();
  plan(setupProgress({ email: 'working', first_reply: 'sent' }));
  expect(screen.getByRole('link', { name: /^Start/ })).toHaveClass('primary-action');
});

test('the plan offers no test message without a mailbox, after the first reply, or once that step is dismissed', () => {
  serve();
  for (const states of [{}, { email: 'working', first_reply: 'sent' }, { email: 'waiting', first_reply: 'dismissed' }] as const) {
    const { unmount } = plan(setupProgress(states));
    expect(screen.queryByRole('button', { name: 'Send yourself a test message' })).not.toBeInTheDocument();
    unmount();
  }
});

test('a mailbox that is off or cannot send gets no test message: Start on the email step stays the main button; one without its inbound secret gets it', () => {
  serve();
  const withDetail = (detail: string) => {
    const progress = setupProgress({ email: 'needs_attention' });
    return { ...progress, steps: progress.steps.map((step) => (step.key === 'email' ? { ...step, detail } : step)) };
  };
  for (const detail of ['off', 'cannot_send', 'sending_paused', 'gmail_broken', 'microsoft_broken', 'domain_unverified']) {
    const { unmount } = plan(withDetail(detail));
    expect(screen.queryByRole('button', { name: 'Send yourself a test message' }), detail).not.toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Start: Receive customer email' })).toHaveClass('primary-action');
    unmount();
  }
  // The test message needs no inbound secret.
  plan(withDetail('no_inbound_secret'));
  expect(screen.getByRole('button', { name: 'Send yourself a test message' })).toBeInTheDocument();
});

test('the test message goes to the default mailbox, or to one that works while the default is off', async () => {
  const [main, second] = ['44444444-4444-4444-8444-444444444444', '66666666-6666-4666-8666-666666666666'];
  const conversation = '77777777-7777-4777-8777-777777777777';
  const row = (id: string, state: string) => ({ id, type: 'email', name: id, status: { state, reason_code: null }, last_inbound_at: null });
  for (const [mainState, used] of [['off', second], ['waiting', main]] as const) {
    const made = () => json(201, { conversation_id: conversation, message_id: '88888888-8888-4888-8888-888888888888', sent_to: 'sam@example.com' });
    const calls = serve({ 'GET /api/v1/channels': () => json(200, { types: [{ type: 'email', available: true, count: 2, default_channel_id: main }], items: [row(second, 'waiting'), row(main, mainState)] }),
      [`POST /api/v1/channels/${main}/email/test-message`]: made, [`POST /api/v1/channels/${second}/email/test-message`]: made });
    const navigate = vi.fn();
    const { unmount } = plan(setupProgress({ email: 'waiting' }), me(), navigate);
    fireEvent.click(screen.getByRole('button', { name: 'Send yourself a test message' }));
    await waitFor(() => expect(navigate).toHaveBeenCalledWith(`/conversations/${conversation}`));
    expect(calls.map((call) => call.path)).toEqual([`/api/v1/channels/${used}/email/test-message`]);
    unmount();
  }
});

test('a test message that could not be sent says why on the plan', async () => {
  serve({ 'POST /api/v1/channels/email/test-message': () => json(500, {}) });
  plan(setupProgress({ email: 'waiting' }));
  fireEvent.click(screen.getByRole('button', { name: 'Send yourself a test message' }));
  expect(await screen.findByRole('alert')).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Send yourself a test message' })).toBeEnabled();
});

test('with no answer the plan says how to tailor it and still lists the steps', () => {
  serve();
  plan(setupProgress());
  expect(screen.getByText('Tell us about your team to tailor this plan.')).toBeInTheDocument();
  expect(screen.getByRole('link', { name: 'Answer 2 questions' })).toHaveAttribute('href', '/setup/about/agents');
  expect(screen.getByRole('link', { name: 'Import your history' })).toBeInTheDocument();
  expect(rows()).toHaveLength(6);
});

test('Dismiss sets a step aside with the server\'s answer and says so; a refusal says it under the row', async () => {
  const dismissed = setupProgress({ tags: 'dismissed' });
  const calls = serve({ 'PUT /api/v1/workspace/setup/steps/tags/dismissal': () => json(200, dismissed),
    'PUT /api/v1/workspace/setup/steps/invite/dismissal': () => json(500, {}) });
  const { client } = plan(setupProgress());
  fireEvent.click(screen.getByRole('button', { name: 'Actions for Add reason tags' }));
  fireEvent.click(screen.getByRole('menuitem', { name: 'Dismiss' }));
  await waitFor(() => expect(client.getQueryData(['setup'])).toEqual(dismissed));
  expect(screen.getByText('Dismissed: Add reason tags.')).toHaveAttribute('role', 'status');
  fireEvent.click(screen.getByRole('button', { name: 'Actions for Invite your team' }));
  fireEvent.click(screen.getByRole('menuitem', { name: 'Dismiss' }));
  expect(await screen.findByRole('alert')).toHaveTextContent('Could not dismiss this step. Try again.');
  expect(calls.map((call) => `${call.method} ${call.path}`)).toEqual(['PUT /api/v1/workspace/setup/steps/tags/dismissal', 'PUT /api/v1/workspace/setup/steps/invite/dismissal']);
});

test('a complete plan says so, keeps its rows and makes the inbox the main button', () => {
  serve();
  plan(setupProgress({ email: 'working', import: 'done', invite: 'joined', saved_replies: 'added', tags: 'dismissed', first_reply: 'sent' }));
  expect(screen.getByText('Your plan is complete.')).toBeInTheDocument();
  expect(screen.queryByRole('progressbar')).not.toBeInTheDocument();
  expect(screen.getByRole('link', { name: 'Open the inbox' })).toHaveClass('primary-action');
  expect(screen.queryByRole('link', { name: /^Start/ })).not.toBeInTheDocument();
});

test('an email-only team has no import step and no Move my data; a team of one no invite step', async () => {
  serve();
  plan(setupProgress({}, { plan: ['email', 'saved_replies', 'tags', 'first_reply'], answers: { ...noAnswers, agent_count: 1, current_tool: 'email_only' } }));
  expect(rows().map((row) => row.getAttribute('data-step'))).toEqual(['email', 'saved_replies', 'tags', 'first_reply']);
  await act(async () => { await Promise.resolve(); });
  expect(screen.queryByRole('region', { name: 'Move my data for me' })).not.toBeInTheDocument();
});

test('Move my data for me opens its form on the plan with the team\'s help desk, sends it, and the import step says when', async () => {
  const sent = { tool: 'helpscout', tool_name: null, freshdesk_address: null, times: 'Tue after 2 pm', requested_at: '2026-12-02T09:00:00Z' };
  const calls = serve({ 'POST /api/v1/billing/migration-request': () => json(201, sent) });
  const progress = setupProgress({}, { answers: { ...noAnswers, current_tool: 'helpscout' } });
  const { client } = plan(progress);
  const card = await screen.findByRole('region', { name: 'Move my data for me' });
  expect(card).toHaveTextContent('We move it for you and email you when it is done.');
  fireEvent.click(within(card).getByRole('button', { name: 'Move my data for me' }));
  expect(within(card).getByLabelText('Help desk')).toHaveValue('helpscout');
  expect(within(card).getByLabelText('Help desk')).toHaveFocus();
  // Help Scout needs no Freshdesk address.
  expect(within(card).queryByLabelText('Freshdesk address')).not.toBeInTheDocument();
  fireEvent.change(within(card).getByLabelText('Times that suit you (optional)'), { target: { value: 'Tue after 2 pm' } });
  const reread = vi.spyOn(client, 'invalidateQueries');
  fireEvent.click(within(card).getByRole('button', { name: 'Send to Colliedesk' }));
  await waitFor(() => expect(calls).toEqual([{ path: '/api/v1/billing/migration-request', method: 'POST', body: { tool: 'helpscout', times: 'Tue after 2 pm' } }]));
  await waitFor(() => expect(reread).toHaveBeenCalledWith({ queryKey: ['setup'] }));
});

test('a sent request shows on the plan: the card and the import step say when', () => {
  serve();
  const progress = setupProgress({ import: 'none' }, { answers: { ...noAnswers, current_tool: 'zendesk' }, migration_request: { tool: 'zendesk', tool_name: null, requested_at: '2026-12-02T09:00:00Z' } });
  progress.steps = progress.steps.map((step) => (step.key === 'import' ? { ...step, status: 'running' } : step));
  plan(progress);
  expect(screen.getByRole('link', { name: 'Move your Zendesk data' })).toHaveAccessibleDescription('Requested on Dec 2. We will email you.');
});

test('an import running or done takes Move my data for me away, a request sent or not', async () => {
  serve();
  const sent = { tool: 'freshdesk' as const, tool_name: null, requested_at: '2026-12-02T09:00:00Z' };
  plan(setupProgress({ import: 'done' }, { migration_request: sent }));
  await act(async () => { await Promise.resolve(); });
  expect(screen.queryByRole('region', { name: 'Move my data for me' })).not.toBeInTheDocument();
});

test('the move form asks for what each help desk needs and says why a send failed, keeping what was typed', async () => {
  serve({ 'POST /api/v1/billing/migration-request': () => json(503, { error: { code: 'mail_unavailable', message: 'No mail.' } }) });
  wrap(<MoveMyData progress={{ answers: noAnswers, migration_request: null }} canRequest canAnswer timezone="UTC" open />);
  // No answer starts on Freshdesk, whose address is needed.
  fireEvent.click(screen.getByRole('button', { name: 'Send to Colliedesk' }));
  expect(screen.getByLabelText('Freshdesk address')).toHaveAccessibleDescription('Enter your Freshdesk address.');
  fireEvent.change(screen.getByLabelText('Help desk'), { target: { value: 'other' } });
  fireEvent.click(screen.getByRole('button', { name: 'Send to Colliedesk' }));
  expect(screen.getByLabelText('Name of your help desk')).toHaveAccessibleDescription('Enter the name of your help desk.');
  fireEvent.change(screen.getByLabelText('Name of your help desk'), { target: { value: 'Kayako' } });
  fireEvent.click(screen.getByRole('button', { name: 'Send to Colliedesk' }));
  expect(await screen.findByRole('alert')).toHaveTextContent('We could not send it from here. Email support@colliedesk.com.');
  expect(screen.getByLabelText('Name of your help desk')).toHaveValue('Kayako');
});

test('the move form says to wait after five requests in an hour', async () => {
  serve({ 'POST /api/v1/billing/migration-request': () => json(429, { error: { code: 'rate_limited', message: 'Too many.' } }) });
  wrap(<MoveMyData progress={{ answers: { ...noAnswers, current_tool: 'zendesk' }, migration_request: null }} canRequest canAnswer timezone="UTC" open />);
  fireEvent.click(screen.getByRole('button', { name: 'Send to Colliedesk' }));
  expect(await screen.findByRole('alert')).toHaveTextContent('You just sent one. Try again in a minute.');
});

test('a person without billing:manage is told to ask an admin, with no form', () => {
  serve();
  wrap(<MoveMyData progress={{ answers: noAnswers, migration_request: null }} canRequest={false} canAnswer timezone="UTC" />);
  expect(screen.getByText('Ask an admin to request the move.')).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Move my data for me' })).not.toBeInTheDocument();
});

const about = (answers = noAnswers, edit = false) => {
  const navigate = vi.fn();
  const view = wrap(<AboutTeam progress={setupProgress({}, { answers })} edit={edit} timezone="UTC" navigate={navigate} heading={createRef()} />);
  return { navigate, ...view };
};

test('About your team asks how many people and which tool on one screen, saves both in one call and opens the plan', async () => {
  const calls = serve({ 'PATCH /api/v1/workspace/onboarding': () => json(200, { ...noAnswers, agent_count: 5, current_tool: 'freshdesk' }) });
  const { navigate } = about();
  expect(screen.getByRole('heading', { level: 1, name: 'About your team' })).toBeInTheDocument();
  const people = screen.getByRole('group', { name: 'How many people answer support?' });
  const tool = screen.getByRole('group', { name: 'What do you use for support today?' });
  // The other three questions wait for the moment they are of use: the form that asks us to move the data.
  for (const later of [/tickets/i, /renew/i, /hurts/i]) expect(screen.queryByText(later)).not.toBeInTheDocument();
  expect(screen.queryByRole('progressbar')).not.toBeInTheDocument();
  // Nothing chosen: the main button waits and says why; nothing to go back to.
  const main = screen.getByRole('button', { name: 'See your plan' });
  expect(main).toBeDisabled();
  expect(main).toHaveAccessibleDescription('Answer one to continue, or skip.');
  expect(screen.queryByRole('link', { name: 'Back' })).not.toBeInTheDocument();
  // A quick pick fills the number, which stays editable.
  fireEvent.click(within(people).getByRole('radio', { name: '4–6' }));
  expect(within(people).getByLabelText('Number of people')).toHaveValue(4);
  fireEvent.change(within(people).getByLabelText('Number of people'), { target: { value: '5' } });
  expect(within(people).getByRole('radio', { name: '4–6' })).toBeChecked();
  fireEvent.click(within(tool).getByRole('radio', { name: 'Freshdesk' }));
  fireEvent.click(main);
  await waitFor(() => expect(navigate).toHaveBeenCalledWith('/setup'));
  expect(calls).toEqual([{ path: '/api/v1/workspace/onboarding', method: 'PATCH', body: { agent_count: 5, current_tool: 'freshdesk' } }]);
});

test('one of the two answers is enough, and only that one is sent', async () => {
  const calls = serve({ 'PATCH /api/v1/workspace/onboarding': () => json(200, { ...noAnswers, current_tool: 'zendesk' }) });
  const { navigate } = about();
  fireEvent.click(screen.getByRole('radio', { name: 'Zendesk' }));
  fireEvent.click(screen.getByRole('button', { name: 'See your plan' }));
  await waitFor(() => expect(navigate).toHaveBeenCalledWith('/setup'));
  expect(calls[0].body).toEqual({ current_tool: 'zendesk' });
});

test('a number out of range is refused under the box, and a failed save keeps the answers with Try again', async () => {
  serve({ 'PATCH /api/v1/workspace/onboarding': () => json(500, {}) });
  about();
  fireEvent.click(screen.getByRole('radio', { name: 'Freshdesk' }));
  fireEvent.change(screen.getByLabelText('Number of people'), { target: { value: '0' } });
  fireEvent.click(screen.getByRole('button', { name: 'See your plan' }));
  expect(screen.getByLabelText('Number of people')).toHaveAccessibleDescription('Enter a number from 1 to 1000.');
  expect(screen.getByLabelText('Number of people')).toHaveFocus();
  fireEvent.change(screen.getByLabelText('Number of people'), { target: { value: '12' } });
  fireEvent.click(screen.getByRole('button', { name: 'See your plan' }));
  expect(await screen.findByRole('alert')).toHaveTextContent('Your answers were not saved. Try again, or skip.');
  expect(screen.getByRole('button', { name: 'Try again' })).toBeEnabled();
  expect(screen.getByLabelText('Number of people')).toHaveValue(12);
  expect(screen.getByRole('radio', { name: 'Freshdesk' })).toBeChecked();
});

test('Skip records that the questions were seen, which the welcome email waits for, and opens the plan', async () => {
  const calls = serve({ 'PATCH /api/v1/workspace/onboarding': () => json(200, noAnswers) });
  const { navigate } = about();
  fireEvent.click(screen.getByRole('button', { name: 'Skip' }));
  await waitFor(() => expect(navigate).toHaveBeenCalledWith('/setup'));
  expect(calls).toEqual([{ path: '/api/v1/workspace/onboarding', method: 'PATCH', body: {} }]);
});

test('Edit answers starts from the answers given, sends what changed and clears an emptied number', async () => {
  const calls = serve({ 'PATCH /api/v1/workspace/onboarding': () => json(200, noAnswers) });
  const { navigate } = about({ ...noAnswers, agent_count: 5, current_tool: 'zendesk', pain: 'cost' }, true);
  expect(screen.getByRole('radio', { name: 'Zendesk' })).toBeChecked();
  expect(screen.getByLabelText('Number of people')).toHaveValue(5);
  expect(screen.getByRole('link', { name: 'Back' })).toHaveAttribute('href', '/setup');
  expect(screen.queryByRole('button', { name: 'Skip' })).not.toBeInTheDocument();
  fireEvent.change(screen.getByLabelText('Number of people'), { target: { value: '' } });
  fireEvent.click(screen.getByRole('button', { name: 'Save and go back to your plan' }));
  await waitFor(() => expect(navigate).toHaveBeenCalledWith('/setup'));
  expect(calls).toEqual([{ path: '/api/v1/workspace/onboarding', method: 'PATCH', body: { agent_count: null } }]);
});

test('text the number box cannot read is refused instead of dropped', () => {
  const calls = serve();
  about({ ...noAnswers, agent_count: 5 }, true);
  const box = screen.getByLabelText('Number of people');
  // "2-3" in a number box: the browser reports an empty value and badInput.
  Object.defineProperty(box, 'validity', { value: { badInput: true } });
  fireEvent.change(box, { target: { value: '' } });
  fireEvent.click(screen.getByRole('button', { name: 'Save and go back to your plan' }));
  expect(box).toHaveAccessibleDescription('Enter a number from 1 to 1000.');
  expect(calls).toEqual([]);
});

test('an answer that arrives from elsewhere while About your team is open is shown and never cleared by saving another', async () => {
  const calls = serve({ 'PATCH /api/v1/workspace/onboarding': () => json(200, noAnswers) });
  const { rerender, client } = about();
  rerender(<QueryClientProvider client={client}><AboutTeam progress={setupProgress({}, { answers: { ...noAnswers, agent_count: 5 } })} edit={false} timezone="UTC" navigate={vi.fn()} heading={createRef()} /></QueryClientProvider>);
  expect(screen.getByLabelText('Number of people')).toHaveValue(5);
  fireEvent.click(screen.getByRole('radio', { name: 'Zendesk' }));
  fireEvent.click(screen.getByRole('button', { name: 'See your plan' }));
  await waitFor(() => expect(calls.map((call) => call.body)).toEqual([{ current_tool: 'zendesk' }]));
});

test.each([{ pain: 'cost' as const }, { renewal_month: '2027-03' }, { current_tool: 'zendesk' as const }])('one answer of any kind (%o) is enough for the plan to offer Edit answers, though the summary may leave it out', (answer) => {
  serve();
  plan(setupProgress({}, { answers: { ...noAnswers, ...answer }, summary: null }));
  expect(screen.getByRole('link', { name: 'Edit answers' })).toHaveAttribute('href', '/setup/about/agents?edit=1');
  expect(screen.queryByRole('link', { name: 'Answer 2 questions' })).not.toBeInTheDocument();
});

test('an answer taken back after a request that failed is cleared before the next one goes out', async () => {
  let fail = true;
  const sent = { tool: 'zendesk', tool_name: null, freshdesk_address: null, times: '', requested_at: '2026-12-02T09:00:00Z' };
  const calls = serve({ 'PATCH /api/v1/workspace/onboarding': () => json(200, noAnswers),
    'POST /api/v1/billing/migration-request': () => (fail ? json(500, {}) : json(201, sent)) });
  wrap(<MoveMyData progress={{ answers: { ...noAnswers, current_tool: 'zendesk' }, migration_request: null }} canRequest canAnswer timezone="UTC" open />);
  fireEvent.change(screen.getByLabelText(optional.pain), { target: { value: 'cost' } });
  fireEvent.click(screen.getByRole('button', { name: 'Send to Colliedesk' }));
  await screen.findByRole('alert');
  fail = false;
  fireEvent.change(screen.getByLabelText(optional.pain), { target: { value: '' } });
  fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
  await waitFor(() => expect(calls.map((call) => call.method)).toEqual(['PATCH', 'POST', 'PATCH', 'POST']));
  expect(calls[2].body).toEqual({ pain: null });
});

test('Edit answers shows every answer given, also those asked in Move my data, and each can be cleared', async () => {
  const calls = serve({ 'PATCH /api/v1/workspace/onboarding': () => json(200, noAnswers) });
  about({ ...noAnswers, current_tool: 'zendesk', renewal_month: '2027-03' }, true);
  expect(screen.getByLabelText(optional.renewal)).toHaveDisplayValue('March');
  // Not answered: still asked in Move my data only.
  expect(screen.queryByLabelText(optional.tickets)).not.toBeInTheDocument();
  expect(screen.queryByLabelText(optional.pain)).not.toBeInTheDocument();
  fireEvent.change(screen.getByLabelText(optional.renewal), { target: { value: '' } });
  expect(screen.getByLabelText(optional.renewal)).toBeInTheDocument();
  fireEvent.click(screen.getByRole('radio', { name: 'No answer' }));
  fireEvent.click(screen.getByRole('button', { name: 'Save and go back to your plan' }));
  await waitFor(() => expect(calls.map((call) => call.body)).toEqual([{ current_tool: null, renewal_month: null }]));
});

const optional = { tickets: 'Tickets a month (optional)', renewal: 'Month your current plan renews (optional)', pain: 'What hurts most today (optional)' };

test('Move my data asks tickets, renewal and what hurts most, and saves them before the request that carries them', async () => {
  const sent = { tool: 'zendesk', tool_name: null, freshdesk_address: null, times: '', requested_at: '2026-12-02T09:00:00Z' };
  const calls = serve({ 'PATCH /api/v1/workspace/onboarding': () => json(200, noAnswers), 'POST /api/v1/billing/migration-request': () => json(201, sent) });
  wrap(<MoveMyData progress={{ answers: { ...noAnswers, current_tool: 'zendesk', pain: 'cost' }, migration_request: null }} canRequest canAnswer timezone="UTC" open />);
  // An answer given before is there already, and is not sent again.
  expect(screen.getByLabelText(optional.pain)).toHaveValue('cost');
  fireEvent.change(screen.getByLabelText(optional.tickets), { target: { value: '100_500' } });
  fireEvent.change(screen.getByLabelText(optional.renewal), { target: { value: '3' } });
  fireEvent.click(screen.getByRole('button', { name: 'Send to Colliedesk' }));
  await waitFor(() => expect(calls).toHaveLength(2));
  expect(calls[0]).toEqual({ path: '/api/v1/workspace/onboarding', method: 'PATCH', body: { tickets_per_month: '100_500', renewal_month: renewalMonth(3, 'UTC') } });
  expect(calls[1]).toEqual({ path: '/api/v1/billing/migration-request', method: 'POST', body: { tool: 'zendesk', times: '' } });
});

test('Move my data sends only the request when the three questions are left out, and hides them from a person who may not answer', async () => {
  const sent = { tool: 'zendesk', tool_name: null, freshdesk_address: null, times: '', requested_at: '2026-12-02T09:00:00Z' };
  const calls = serve({ 'POST /api/v1/billing/migration-request': () => json(201, sent) });
  const progress = { answers: { ...noAnswers, current_tool: 'zendesk' as const }, migration_request: null };
  const { unmount } = wrap(<MoveMyData progress={progress} canRequest canAnswer timezone="UTC" open />);
  fireEvent.click(screen.getByRole('button', { name: 'Send to Colliedesk' }));
  await waitFor(() => expect(calls).toEqual([{ path: '/api/v1/billing/migration-request', method: 'POST', body: { tool: 'zendesk', times: '' } }]));
  unmount();
  wrap(<MoveMyData progress={progress} canRequest canAnswer={false} timezone="UTC" open />);
  for (const label of Object.values(optional)) expect(screen.queryByLabelText(label)).not.toBeInTheDocument();
});

test('answers that arrive from elsewhere while the plan is open are kept by the move request', async () => {
  const sent = { tool: 'zendesk', tool_name: null, freshdesk_address: null, times: '', requested_at: '2026-12-02T09:00:00Z' };
  const calls = serve({ 'PATCH /api/v1/workspace/onboarding': () => json(200, noAnswers), 'POST /api/v1/billing/migration-request': () => json(201, sent) });
  const card = (answers: typeof noAnswers) => <MoveMyData progress={{ answers: { ...answers, current_tool: 'zendesk' }, migration_request: null }} canRequest canAnswer timezone="UTC" open />;
  const { rerender, client } = wrap(card(noAnswers));
  rerender(<QueryClientProvider client={client}>{card({ ...noAnswers, tickets_per_month: '100_500', renewal_month: '2027-03', pain: 'cost' })}</QueryClientProvider>);
  expect(screen.getByLabelText(optional.tickets)).toHaveValue('100_500');
  fireEvent.click(screen.getByRole('button', { name: 'Send to Colliedesk' }));
  await waitFor(() => expect(calls.map((call) => call.method)).toEqual(['POST']));
});

test('answers that could not be saved stop the request with the reason, and Try again sends both', async () => {
  let fail = true;
  const sent = { tool: 'zendesk', tool_name: null, freshdesk_address: null, times: '', requested_at: '2026-12-02T09:00:00Z' };
  const calls = serve({ 'PATCH /api/v1/workspace/onboarding': () => (fail ? json(500, {}) : json(200, noAnswers)), 'POST /api/v1/billing/migration-request': () => json(201, sent) });
  wrap(<MoveMyData progress={{ answers: { ...noAnswers, current_tool: 'zendesk' }, migration_request: null }} canRequest canAnswer timezone="UTC" open />);
  fireEvent.change(screen.getByLabelText(optional.pain), { target: { value: 'slow_replies' } });
  fireEvent.click(screen.getByRole('button', { name: 'Send to Colliedesk' }));
  expect(await screen.findByRole('alert')).toBeInTheDocument();
  expect(calls.map((call) => call.method)).toEqual(['PATCH']);
  expect(screen.getByLabelText(optional.pain)).toHaveValue('slow_replies');
  fail = false;
  fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
  await waitFor(() => expect(calls.map((call) => call.method)).toEqual(['PATCH', 'PATCH', 'POST']));
});

test('the renewal month is the next time that month comes round, in the person\'s timezone', () => {
  const now = new Date('2026-11-29T12:00:00Z');
  expect(renewalMonth(12, 'UTC', now)).toBe('2026-12');
  expect(renewalMonth(11, 'UTC', now)).toBe('2026-11');
  expect(renewalMonth(1, 'UTC', now)).toBe('2027-01');
  // Already December 1 in Tokyo.
  expect(renewalMonth(11, 'Asia/Tokyo', new Date('2026-11-30T16:00:00Z'))).toBe('2027-11');
});

test('the saved replies step fills the form from an example and saves it at once', async () => {
  const reply = { id: '33333333-3333-4333-8333-333333333333', title: 'Ask for details', body: 'x', created_by_agent_id: null, created_at: '2026-11-01T00:00:00Z', updated_at: '2026-11-01T00:00:00Z', last_change: null };
  let items: unknown[] = [];
  const calls = serve({ 'GET /api/v1/saved-replies': () => json(200, { items }),
    'POST /api/v1/saved-replies': () => { items = [reply]; return json(201, reply); } });
  wrap(<SavedRepliesStep />);
  fireEvent.click(screen.getByRole('button', { name: 'Ask for details' }));
  expect(screen.getByLabelText('Title')).toHaveValue('Ask for details');
  expect(screen.getByLabelText('Text')).toHaveFocus();
  fireEvent.click(screen.getByRole('button', { name: 'Save reply' }));
  await waitFor(() => expect(screen.getByRole('status')).toHaveTextContent('Saved. Your team can use it in any reply.'));
  expect(calls).toEqual([{ path: '/api/v1/saved-replies', method: 'POST', body: { title: 'Ask for details', body: 'Thanks for reaching out. Could you send a screenshot and the steps that led to this?' } }]);
  expect(await screen.findByText('Imported')).toBeInTheDocument();
  expect(screen.getByLabelText('Title')).toHaveValue('');
});

test('the tags step makes a suggested tag with one press, takes it back with a second, and counts toward three', async () => {
  const billing = { id: '44444444-4444-4444-8444-444444444444', name: 'billing', color: 'gray' };
  let items: unknown[] = [{ id: '55555555-5555-4555-8555-555555555555', name: 'vip', color: 'gray' }];
  const calls = serve({ 'GET /api/v1/tags': () => json(200, { items }),
    'POST /api/v1/tags': () => { items = [...items, billing]; return json(201, billing); },
    [`DELETE /api/v1/tags/${billing.id}`]: () => { items = items.slice(0, 1); return Promise.resolve(new Response(null, { status: 204 })); } });
  wrap(<TagsStep />);
  expect(await screen.findByText('1 of 3 tags')).toBeInTheDocument();
  const chip = screen.getByRole('button', { name: '#billing' });
  expect(chip).toHaveAttribute('aria-pressed', 'false');
  fireEvent.click(chip);
  await waitFor(() => expect(screen.getByRole('button', { name: '#billing' })).toHaveAttribute('aria-pressed', 'true'));
  expect(await screen.findByText('2 of 3 tags')).toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: '#billing' }));
  await waitFor(() => expect(screen.getByRole('button', { name: '#billing' })).toHaveAttribute('aria-pressed', 'false'));
  expect(calls.map((call) => `${call.method} ${call.path}`)).toEqual(['POST /api/v1/tags', `DELETE /api/v1/tags/${billing.id}`]);
  expect(calls[0].body).toEqual({ name: 'billing' });
  expect(screen.getByRole('link', { name: 'Manage tags in Settings' })).toHaveAttribute('href', '/settings/tags');
});

test('the tags step adds a typed tag in lower case, and says when one could not be added', async () => {
  const calls = serve({ 'GET /api/v1/tags': () => json(200, { items: [] }), 'POST /api/v1/tags': () => json(500, {}) });
  wrap(<TagsStep />);
  expect(await screen.findByText('0 of 3 tags')).toBeInTheDocument();
  fireEvent.change(screen.getByRole('textbox', { name: 'Add a tag' }), { target: { value: 'Refunds ' } });
  fireEvent.click(screen.getByRole('button', { name: 'Add' }));
  expect(await screen.findByRole('alert')).toHaveTextContent('Could not add #refunds. Try again.');
  expect(calls[0].body).toEqual({ name: 'refunds' });
  expect(screen.getByRole('textbox', { name: 'Add a tag' })).toHaveValue('Refunds ');
});

test('a step the server reports running keeps its own words, and an invite counts the teammates the team named', () => {
  serve();
  const progress = setupProgress({ email: 'waiting' }, { answers: { ...noAnswers, agent_count: 5 } });
  progress.steps = progress.steps.map((step) => (step.key === 'invite' ? setupStep('invite', 'invited', { progress: { done: 1, total: 4 } }) : step));
  plan(progress);
  expect(screen.getByRole('link', { name: 'Receive customer email' })).toHaveAccessibleDescription('Waiting for the first email');
  expect(screen.getByRole('link', { name: 'Invite your 4 teammates' })).toHaveAccessibleDescription('1 of 4 joined');
  expect(rows()[0]).toHaveAttribute('data-status', 'running');
});

// A person whose roles may not change the workspace (no workspace:update) can neither dismiss a step nor answer About
// your team: the plan offers neither, rather than a press that can only fail with "Try again".
test('without workspace:update the plan has no step menu and no Edit answers', () => {
  serve();
  plan(setupProgress({ tags: 'dismissed' }, { summary: '5 agents, moving from Freshdesk.' }), me('agent'));
  expect(screen.getByText('5 agents, moving from Freshdesk.')).toBeInTheDocument();
  expect(screen.queryByRole('link', { name: 'Edit answers' })).not.toBeInTheDocument();
  expect(screen.queryByRole('button', { name: /^Actions for/ })).not.toBeInTheDocument();
  expect(screen.getByRole('link', { name: 'Add reason tags' })).toHaveAccessibleDescription('Dismissed');
});

test('without workspace:update an empty plan does not ask the questions either', () => {
  serve();
  plan(setupProgress(), me('agent'));
  expect(screen.queryByRole('link', { name: 'Answer 2 questions' })).not.toBeInTheDocument();
  expect(screen.queryByText('Tell us about your team to tailor this plan.')).not.toBeInTheDocument();
});
