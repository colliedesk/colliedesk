import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, fireEvent, render, screen, within } from '@testing-library/react';
import { noAnswers, setupProgress } from '../../test-setup-progress';
import { afterEach, expect, test, vi } from 'vitest';
import type { SetupProgress } from '../../api/schemas';
import { permissionsOf } from '../../test-roles';
import { InboxStart } from './inbox-start';
import type { InboxStartProps } from './inbox-start';

// The centre pane of a brand-new workspace (#267): one primary button to the next step, the other way in, the path off
// Freshdesk with what the plan gives the move, and who to ask for someone who cannot do it.
const fetchMock = vi.fn(() => new Promise<Response>(() => {}));
vi.stubGlobal('fetch', fetchMock);
afterEach(() => fetchMock.mockClear());

const setup = (states: Record<string, string> = {}): SetupProgress => {
  return setupProgress(states);
};
const admin = { permissions: permissionsOf('admin') };
const agent = { permissions: permissionsOf('agent') };
const trialPlan = { plan: 'trial', trial_extended: false, internal: false, agents_over: 0, seat_paused: false, trial_ends_at: '2026-12-13T00:00:00Z', locked: false };
const billing = (extra: Record<string, unknown> = {}) => ({ plan: 'trial', trial_ends_at: '2026-12-13T00:00:00Z', locked: false, status: 'none', current_period_end: null,
  cancel_at_period_end: false, active_subscriptions: 0, complimentary: false, complimentary_until: null, checkout_plans: [], migration_requested_at: null, ...extra });

// cloud: the hosted cloud's trial with billing read; self-hosted has no plan and no billing.
function show(props: Partial<InboxStartProps> & { cloud?: { billing?: unknown; founding?: unknown; extended?: boolean; timezone?: string } }) {
  const { cloud, ...rest } = props;
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const permissions = (rest.me ?? admin).permissions;
  client.setQueryData(['me'], { timezone: cloud?.timezone ?? 'UTC', permissions, plan: cloud ? { ...trialPlan, trial_extended: cloud.extended ?? false } : null });
  client.setQueryData(['public-config'], { billing: { enabled: Boolean(cloud) }, features: { hosted_mail: { enabled: Boolean(cloud) } } });
  if (cloud?.billing) client.setQueryData(['billing'], cloud.billing);
  if (cloud?.founding) client.setQueryData(['founding'], cloud.founding);
  const all: InboxStartProps = { setup: setup(), me: admin, ...rest };
  // The pane is given the progress the inbox read; the plan lines read the same query.
  client.setQueryData(['setup'], all.setup);
  render(<QueryClientProvider client={client}><InboxStart {...all} /></QueryClientProvider>);
  return screen.getByRole('region', { name: 'Get started' });
}
const primaries = (region: HTMLElement) => region.querySelectorAll('.primary-action');

test('the import step: one primary to the import, its time, the 30 days, the other way in and the path off Freshdesk', () => {
  const pane = show({ step: 'import', cloud: { billing: billing(), founding: { slots: 100, taken: 40, open: true } } });
  expect(within(pane).getByText('Next step')).toBeInTheDocument();
  expect(within(pane).getByRole('heading', { level: 2, name: 'Bring your Freshdesk history over' })).toBeInTheDocument();
  expect(within(pane).getByText('Tickets, contacts, saved replies. Freshdesk is not changed.')).toBeInTheDocument();
  expect(primaries(pane)).toHaveLength(1);
  expect(within(pane).getByRole('link', { name: 'Import from Freshdesk' })).toHaveAttribute('href', '/setup/import');
  expect(within(pane).getByText('10 min')).toBeInTheDocument();
  expect(within(pane).getByText('Your first import extends your trial to 30 days.')).toBeInTheDocument();
  expect(within(pane).getByRole('link', { name: 'Or connect your support email first' })).toHaveAttribute('href', '/setup/email');
  const move = within(pane).getByRole('region', { name: 'Move at your own pace' });
  expect(within(move).getAllByRole('listitem').map((item) => item.textContent)).toEqual([
    'Keep answering in Freshdesk while you try Colliedesk', 'Import again to bring over new replies', 'Forward your support email here to switch']);
  expect(within(move).getByRole('link', { name: 'Learn more' })).toHaveAttribute('href', 'https://colliedesk.com/docs/import-freshdesk#move-at-your-own-pace');
  // The 30 days are said once, above; the card's foot says what Founding does.
  expect(within(move).queryByText(/30 days/)).not.toBeInTheDocument();
  expect(within(move).getByText(/On Founding, we do the move for you\./)).toBeInTheDocument();
  expect(within(move).getByRole('link', { name: 'See Founding' })).toHaveAttribute('href', '/settings/billing');
});

test('the email step carries the gradual path in one line under the import link, and no Move steps card', () => {
  const pane = show({ step: 'email', cloud: { billing: billing() } });
  expect(within(pane).getByRole('heading', { level: 2, name: 'Receive customer email' })).toBeInTheDocument();
  expect(within(pane).getByRole('link', { name: 'Connect your support email' })).toHaveAttribute('href', '/setup/email');
  expect(within(pane).getByText('5 min')).toBeInTheDocument();
  expect(within(pane).getByRole('link', { name: 'Coming from Freshdesk? Import your history' })).toHaveAttribute('href', '/setup/import');
  expect(within(pane).getByText(/Keep Freshdesk, import again, forward email last\./)).toBeInTheDocument();
  expect(within(pane).getByRole('link', { name: 'Learn more' })).toHaveAttribute('href', 'https://colliedesk.com/docs/import-freshdesk#move-at-your-own-pace');
  expect(within(pane).getByText('Your first import extends your trial to 30 days.')).toBeInTheDocument();
  expect(within(pane).queryByRole('region', { name: 'Move at your own pace' })).not.toBeInTheDocument();
  expect(primaries(pane)).toHaveLength(1);
});

test('the email step on a server without forwarding addresses promises no minutes: a forwarder has to be set up first', () => {
  const pane = show({ step: 'email' });
  expect(within(pane).getByRole('link', { name: 'Connect your support email' })).toHaveAttribute('href', '/setup/email');
  expect(within(pane).queryByText('5 min')).not.toBeInTheDocument();
  expect(pane.querySelector('.inbox-start-time')).toBeNull();
});

test('the other way in shows only while its step is still to do', () => {
  const pane = show({ step: 'email', setup: setup({ import: 'done' }) });
  expect(within(pane).queryByRole('link', { name: /Import your history/ })).not.toBeInTheDocument();
  expect(within(pane).queryByText(/Keep Freshdesk/)).not.toBeInTheDocument();
});

test('a step already begun is opened to see how it goes: its state under the title, no minutes', () => {
  const waiting = show({ step: 'email', setup: setup({ email: 'waiting' }) });
  expect(within(waiting).getByText('Waiting for the first email')).toBeInTheDocument();
  expect(within(waiting).getByRole('link', { name: 'Open email setup' })).toHaveAttribute('href', '/setup/email');
  expect(within(waiting).queryByText('5 min')).not.toBeInTheDocument();
});

test('an import under way says so and its button opens it', () => {
  const pane = show({ step: 'import', setup: setup({ import: 'running' }) });
  expect(within(pane).getByText('Importing')).toBeInTheDocument();
  expect(within(pane).getByRole('link', { name: 'See the import' })).toHaveAttribute('href', '/setup/import');
});

test('a self-hosted workspace keeps the path off Freshdesk without any plan line', () => {
  const pane = show({ step: 'import' });
  expect(within(pane).getByRole('region', { name: 'Move at your own pace' })).toBeInTheDocument();
  expect(pane.querySelector('.plan-line')).toBeNull();
  // The card ends with its steps: an empty foot takes no room (move-steps.css).
  expect(pane.querySelector('.move-steps-foot')).toBeEmptyDOMElement();
});

test('a trial the first import extended already no longer promises the 30 days', () => {
  const pane = show({ step: 'import', cloud: { billing: billing(), extended: true } });
  expect(within(pane).queryByText(/30 days/)).not.toBeInTheDocument();
});

test('a paid Founding plan asks for the move from the pane, in Plan and billing\'s own form', async () => {
  const pane = show({ step: 'import', cloud: { billing: billing({ plan: 'founding', status: 'active' }) } });
  fireEvent.click(within(pane).getByRole('button', { name: 'Request the move' }));
  const dialog = await screen.findByRole('dialog');
  expect(within(dialog).getByRole('button', { name: 'Send to Colliedesk' })).toBeInTheDocument();
  expect(within(dialog).queryByRole('link', { name: /import it myself/i })).not.toBeInTheDocument();
});

test('a requested move says when, in the viewer\'s timezone, and when we answer', () => {
  // 23:30 UTC on Nov 28 is already Nov 29 in Ho Chi Minh City.
  const pane = show({ step: 'import', cloud: { billing: billing({ plan: 'founding', status: 'active', migration_requested_at: '2026-11-28T23:30:00Z' }), timezone: 'Asia/Ho_Chi_Minh' } });
  expect(within(pane).getByText('Move requested Nov 29.')).toBeInTheDocument();
  expect(within(pane).getByText('We reply by email within one working day.')).toBeInTheDocument();
  expect(within(pane).queryByRole('button', { name: 'Request the move' })).not.toBeInTheDocument();
});

test('someone who cannot connect email is told who can, by name, and answers the test message', async () => {
  const send = vi.fn().mockRejectedValue(new Error('A workspace can send itself 5 test messages an hour. Try again later.'));
  const pane = show({ me: agent, step: 'first_reply', admins: ['Nguyễn Thị Phương Thảo Lê', 'Trần Minh Quang'], onTestMessage: send });
  expect(within(pane).getByRole('heading', { level: 2, name: 'Answer your first email' })).toBeInTheDocument();
  expect(within(pane).getByText('Ask Nguyễn Thị Phương Thảo Lê or Trần Minh Quang to connect email or import from Freshdesk.')).toBeInTheDocument();
  expect(within(pane).queryByRole('link', { name: /import|email/i })).not.toBeInTheDocument();
  const button = within(pane).getByRole('button', { name: 'Send yourself a test message' });
  expect(button).toHaveClass('primary-action');
  fireEvent.click(button);
  expect(await within(pane).findByRole('alert')).toHaveTextContent('5 test messages an hour');
});

test('without a mailbox someone who cannot connect one has nothing to click, and is told to ask an admin', () => {
  const pane = show({ me: agent, step: 'first_reply' });
  expect(within(pane).getByRole('heading', { level: 2, name: 'Nothing to answer yet' })).toBeInTheDocument();
  expect(within(pane).getByText('Conversations show here once email is connected.')).toBeInTheDocument();
  expect(within(pane).getByText('Ask an admin to connect email or import from Freshdesk.')).toBeInTheDocument();
  expect(within(pane).queryByRole('button')).not.toBeInTheDocument();
  expect(within(pane).queryByRole('link')).not.toBeInTheDocument();
});

test.each([[['A'], 'Ask A to'], [['A', 'B', 'C'], 'Ask A, B or C to']])('the admins are named as a sentence (%j)', (names, words) => {
  const pane = show({ me: agent, admins: names });
  expect(within(pane).getByText(new RegExp(`^${words}`))).toBeInTheDocument();
});

test('with no step left, the test message is the one primary and its hint is said once', () => {
  const pane = show({ step: undefined, onTestMessage: vi.fn().mockResolvedValue(undefined) });
  expect(primaries(pane)).toHaveLength(1);
  expect(within(pane).getByRole('button', { name: 'Send yourself a test message' })).toHaveClass('primary-action');
  expect(within(pane).getAllByText("It arrives like a customer's email. Replies reach you.")).toHaveLength(1);
  expect(pane.querySelector('.inbox-start-foot')).toBeNull();
});

test('beside a step, the test message is a second button in the foot, sent once at a time', async () => {
  let finish: () => void = () => undefined;
  const send = vi.fn(() => new Promise<void>((resolve) => { finish = resolve; }));
  const pane = show({ step: 'email', onTestMessage: send });
  const button = within(pane).getByRole('button', { name: 'Send yourself a test message' });
  expect(button).not.toHaveClass('primary-action');
  expect(primaries(pane)).toHaveLength(1);
  fireEvent.click(button);
  fireEvent.click(button);
  expect(send).toHaveBeenCalledTimes(1);
  expect(button).toBeDisabled();
  await act(async () => finish());
  expect(button).toBeEnabled();
});

test('while billing is on its way, or refused, the pane shows without the lines it would give', () => {
  const pane = show({ step: 'import', cloud: {} });
  expect(within(pane).getByRole('link', { name: 'Import from Freshdesk' })).toBeInTheDocument();
  expect(within(pane).queryByText(/Founding|Your plan includes/)).not.toBeInTheDocument();
  expect(pane.querySelector('.move-steps-foot')).toBeEmptyDOMElement();
});

test('with email connected already, the import step offers no other way in', () => {
  const pane = show({ step: 'import', setup: setup({ email: 'working' }) });
  expect(within(pane).getByRole('link', { name: 'Import from Freshdesk' })).toBeInTheDocument();
  expect(within(pane).queryByRole('link', { name: 'Or connect your support email first' })).not.toBeInTheDocument();
});

// A team that named another help desk on About your team (#242) is offered its import by the server's name for it,
// never the Freshdesk words, the path off Freshdesk or the Freshdesk import.
test('a team moving from Help Scout is offered its import by name, without the Freshdesk words or path', () => {
  const progress = setupProgress({}, { answers: { ...noAnswers, current_tool: 'helpscout' } });
  progress.steps = progress.steps.map((item) => (item.key === 'import' ? { ...item, name: 'Import from Help Scout' } : item));
  const pane = show({ step: 'import', setup: progress, cloud: { billing: billing() } });
  expect(within(pane).getByRole('heading', { level: 2, name: 'Import from Help Scout' })).toBeInTheDocument();
  expect(within(pane).getByText('We move your Help Scout inbox for you.')).toBeInTheDocument();
  expect(within(pane).getByRole('link', { name: 'Import from Help Scout' })).toHaveAttribute('href', '/setup/import');
  expect(pane).not.toHaveTextContent(/Freshdesk/);
  expect(within(pane).queryByRole('region', { name: 'Move at your own pace' })).not.toBeInTheDocument();
});

test('beside the email step, a team moving from Zendesk is offered the move by its name', () => {
  const progress = setupProgress({}, { answers: { ...noAnswers, current_tool: 'zendesk' } });
  progress.steps = progress.steps.map((item) => (item.key === 'import' ? { ...item, name: 'Move your Zendesk data' } : item));
  const pane = show({ step: 'email', setup: progress });
  expect(within(pane).getByRole('link', { name: 'Move your Zendesk data' })).toHaveAttribute('href', '/setup/import');
  expect(within(pane).queryByText(/Coming from Freshdesk/)).not.toBeInTheDocument();
  expect(within(pane).queryByText(/Keep Freshdesk/)).not.toBeInTheDocument();
});
