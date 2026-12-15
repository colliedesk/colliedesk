import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, expect, test, vi } from 'vitest';
import type { Me, SetupProgress } from '../../api/schemas';
import { defaultPlan, noAnswers, setupProgress } from '../../test-setup-progress';
import { permissionsOf, rolesOf } from '../../test-roles';
import { QuickStart } from './quick-start';

// Evaluating the module is the browser asking for the checklist's chunk.
const chunk = vi.hoisted(() => ({ requested: false }));
vi.mock('./setup-checklist', async (original) => { chunk.requested = true; return original(); });
vi.mock('../../lib/product-analytics', () => ({ track: vi.fn() }));

const me = {
  agent: { id: '11111111-1111-4111-8111-111111111111', email: 'sam@example.com', display_name: 'Sam', roles: rolesOf('admin'), timezone_override: null, public_name: null },
  workspace: { id: '22222222-2222-4222-8222-222222222222', slug: 'beta-desk', name: 'Beta Desk', timezone: 'UTC' }, timezone: 'UTC', token: null,
  permissions: permissionsOf('admin'), plan: null, ai_features: { triage: false, draft: false }, onboarding_goal: null, setup_guide_hidden: false, trial_emails: true,
} as Me;

// The plan's six steps, then two offers (no AI agent, to keep the counts short).
const progress = (states: Record<string, string> = {}, options: Parameters<typeof setupProgress>[1] = {}) =>
  setupProgress(states, { keys: [...defaultPlan, 'ai_drafts', 'reply_targets'], ...options });
const planDone = { email: 'working', import: 'done', invite: 'joined', saved_replies: 'added', tags: 'done', first_reply: 'sent' };

const show = (value: SetupProgress | undefined, who: Me = me) =>
  render(<QueryClientProvider client={new QueryClient()}><QuickStart progress={value} me={who} /></QueryClientProvider>);

afterEach(() => localStorage.clear());

test('the checklist chunk is asked for as soon as a step is left, before the icon is pressed', async () => {
  show(progress());
  await waitFor(() => expect(chunk.requested).toBe(true));
});

test('the icon counts the steps left in its name and shows the amber dot while a plan step is left', () => {
  const { container } = show(progress({ email: 'working', import: 'done' }));
  const button = screen.getByRole('button', { name: 'Quick start, 6 steps left' });
  expect(button).toHaveAttribute('data-tip', 'Quick start');
  expect(button).toHaveAttribute('aria-pressed', 'false');
  expect(container.querySelector('.quick-start-dot')).not.toBeNull();
});

test('one step left reads in the singular', () => {
  show(progress({ ...planDone, first_reply: 'none', ai_drafts: 'on', reply_targets: 'on' }));
  expect(screen.getByRole('button', { name: 'Quick start, 1 step left' })).toBeInTheDocument();
});

test('the icon is pressed while its checklist is open under it, and Escape closes it and gives the focus back', async () => {
  show(progress({ email: 'working', import: 'done' }));
  const button = screen.getByRole('button', { name: /^Quick start/ });
  fireEvent.click(button);
  expect(button).toHaveAttribute('aria-pressed', 'true');
  const popover = screen.getByRole('dialog', { name: 'Get Beta Desk ready' });
  expect(await within(popover).findByText('2 of 8')).toBeInTheDocument();
  expect(within(popover).getByRole('progressbar', { name: 'Setup progress' })).toHaveAttribute('aria-valuenow', '2');
  expect(within(popover).getAllByRole('heading', { level: 3 }).map((heading) => heading.textContent)).toEqual(['Set up', 'Try more']);
  fireEvent.keyDown(within(popover).getByRole('link', { name: /Answer your first email/ }), { key: 'Escape' });
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  expect(button).toHaveAttribute('aria-pressed', 'false');
  expect(button).toHaveFocus();
});

test('a press outside the checklist closes it', () => {
  show(progress());
  fireEvent.click(screen.getByRole('button', { name: /^Quick start/ }));
  fireEvent.pointerDown(document.body);
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
});

test('choosing a step closes the checklist, so the step opens on a clear page', async () => {
  show(progress());
  fireEvent.click(screen.getByRole('button', { name: /^Quick start/ }));
  fireEvent.click(await screen.findByRole('link', { name: /Receive customer email/ }));
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
});

test('Quick start is gone once the plan is complete, offers left or not, and while the person hid the setup guide', () => {
  const { unmount } = show(progress({ ...planDone, tags: 'dismissed' }));
  expect(screen.queryByRole('button', { name: /^Quick start/ })).not.toBeInTheDocument();
  unmount();
  show(progress(), { ...me, setup_guide_hidden: true });
  expect(screen.queryByRole('button', { name: /^Quick start/ })).not.toBeInTheDocument();
});

test('nothing shows before the steps are known', () => {
  show(undefined);
  expect(screen.queryByRole('button', { name: /^Quick start/ })).not.toBeInTheDocument();
});

test('Skip these leaves Try more out of the list and the count, Show these brings it back, and the browser keeps the choice', async () => {
  const { unmount } = show(progress({ email: 'working', import: 'done' }));
  fireEvent.click(screen.getByRole('button', { name: /^Quick start/ }));
  const popover = screen.getByRole('dialog', { name: 'Get Beta Desk ready' });
  fireEvent.click(await within(popover).findByRole('button', { name: 'Skip these' }));
  expect(within(popover).getByText('2 of 6')).toBeInTheDocument();
  expect(within(popover).queryByRole('link', { name: /Turn on AI drafts/ })).not.toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Quick start, 4 steps left' })).toBeInTheDocument();
  unmount();
  show(progress({ email: 'working', import: 'done' }));
  expect(screen.getByRole('button', { name: 'Quick start, 4 steps left' })).toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: /^Quick start/ }));
  fireEvent.click(await screen.findByRole('button', { name: 'Show these' }));
  expect(screen.getByRole('link', { name: /Turn on AI drafts/ })).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Quick start, 6 steps left' })).toBeInTheDocument();
});

test('the checklist opens the whole plan, and a step is dismissed from its menu: it reads Dismissed and counts as done', async () => {
  const fetchMock = vi.fn((url: string, init?: RequestInit) => Promise.resolve(new Response(JSON.stringify(
    progress({ email: 'working', tags: 'dismissed' })), { status: url.endsWith('/steps/tags/dismissal') && init?.method === 'PUT' ? 200 : 404 })));
  vi.stubGlobal('fetch', fetchMock);
  const client = new QueryClient();
  client.setQueryData(['setup'], progress({ email: 'working' }));
  const { rerender } = render(<QueryClientProvider client={client}><QuickStart progress={progress({ email: 'working' })} me={me} /></QueryClientProvider>);
  fireEvent.click(screen.getByRole('button', { name: /^Quick start/ }));
  const popover = screen.getByRole('dialog', { name: 'Get Beta Desk ready' });
  expect(await within(popover).findByRole('link', { name: 'Open your setup plan' })).toHaveAttribute('href', '/setup');
  // A done step has no menu; an open one offers Dismiss.
  expect(within(popover).queryByRole('button', { name: 'Actions for Receive customer email' })).not.toBeInTheDocument();
  fireEvent.click(within(popover).getByRole('button', { name: 'Actions for Add reason tags' }));
  fireEvent.click(within(popover).getByRole('menuitem', { name: 'Dismiss' }));
  await waitFor(() => expect(fetchMock).toHaveBeenCalledWith('/api/v1/workspace/setup/steps/tags/dismissal', expect.objectContaining({ method: 'PUT' })));
  await waitFor(() => expect(within(popover).getByRole('status')).toHaveTextContent('Dismissed: Add reason tags.'));
  // The shell passes the progress the server answered.
  rerender(<QueryClientProvider client={client}><QuickStart progress={client.getQueryData(['setup'])} me={me} /></QueryClientProvider>);
  const row = screen.getByRole('link', { name: /Add reason tags/ }).closest('li')!;
  expect(row).toHaveAttribute('data-state', 'dismissed');
  expect(within(row).getByText('Dismissed')).toBeInTheDocument();
  expect(screen.getByText('2 of 8')).toBeInTheDocument();
  vi.unstubAllGlobals();
});

test('the invite step says how many of the teammates the team named have joined', async () => {
  const value = progress({ email: 'working' }, { answers: { ...noAnswers, agent_count: 5 } });
  value.steps = value.steps.map((step) => (step.key === 'invite' ? { ...step, state: 'invited', status: 'running', progress: { done: 1, total: 4 } } : step));
  show(value);
  fireEvent.click(screen.getByRole('button', { name: /^Quick start/ }));
  expect(await screen.findByRole('link', { name: /Invite your 4 teammates/ })).toHaveTextContent('1 of 4 joined');
});
