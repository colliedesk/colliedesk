import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { setupProgress } from '../../test-setup-progress';
import { afterEach, expect, test, vi } from 'vitest';
import { permissionsOf } from '../../test-roles';
import { ImportPlanLines } from './import-plan-lines';

// What the plan gives the import, beside it (#267): the trial's 30 days, the move Founding does for the team, and a
// paid plan's move asked for in place. Billing is read only for an admin who sees Plan and billing.
const fetchMock = vi.fn((url: string) => {
  if (url === '/api/v1/billing/migration-request') return Promise.resolve(new Response(JSON.stringify({ freshdesk_address: 'acme.freshdesk.com', times: '', requested_at: '2026-11-29T09:00:00Z' }), { status: 201 }));
  return new Promise<Response>(() => {});
});
vi.stubGlobal('fetch', fetchMock);
afterEach(() => fetchMock.mockClear());

const billing = (extra: Record<string, unknown> = {}) => ({ plan: 'trial', trial_ends_at: '2026-12-13T00:00:00Z', locked: false, status: 'none', current_period_end: null,
  cancel_at_period_end: false, active_subscriptions: 0, complimentary: false, complimentary_until: null, checkout_plans: [], migration_requested_at: null, ...extra });
const importStep = (state: string) => setupProgress({ import: state }, { keys: ['import'], plan: ['import'] });

function show(options: { billing?: unknown; founding?: unknown; extended?: boolean; role?: 'admin' | 'agent'; cloud?: boolean; imported?: boolean; setupLoading?: boolean; timezone?: string } = {}, props: Parameters<typeof ImportPlanLines>[0] = {}) {
  const { cloud = true, role = 'admin' } = options;
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  client.setQueryData(['me'], { timezone: options.timezone ?? 'UTC', permissions: permissionsOf(role),
    plan: cloud ? { plan: (options.billing as { plan?: string } | undefined)?.plan ?? 'trial', trial_extended: options.extended ?? false, internal: false, agents_over: 0, seat_paused: false, trial_ends_at: '2026-12-13T00:00:00Z', locked: false } : null });
  client.setQueryData(['public-config'], { billing: { enabled: cloud } });
  if (options.billing) client.setQueryData(['billing'], options.billing);
  if (options.founding) client.setQueryData(['founding'], options.founding);
  if (!options.setupLoading) client.setQueryData(['setup'], importStep(options.imported ? 'done' : 'none'));
  const view = render(<QueryClientProvider client={client}><ImportPlanLines {...props} /></QueryClientProvider>);
  return { client, ...view };
}
const places = { slots: 100, taken: 40, open: true };

test('a trial with Founding on sale: the 30 days, and the move Founding does with a link to it', () => {
  show({ billing: billing(), founding: places });
  expect(screen.getByText('Your first import extends your trial to 30 days.')).toBeInTheDocument();
  expect(screen.getByText(/On Founding, we do the move for you\./)).toBeInTheDocument();
  expect(screen.getByRole('link', { name: 'See Founding' })).toHaveAttribute('href', '/settings/billing');
});

test('Founding sold out leaves only the 30 days; an extended trial leaves only Founding', () => {
  const { unmount } = show({ billing: billing(), founding: { slots: 100, taken: 100, open: true } });
  expect(screen.getByText('Your first import extends your trial to 30 days.')).toBeInTheDocument();
  expect(screen.queryByText(/On Founding/)).not.toBeInTheDocument();
  unmount();
  show({ billing: billing(), founding: places, extended: true });
  expect(screen.queryByText(/30 days/)).not.toBeInTheDocument();
  expect(screen.getByText(/On Founding/)).toBeInTheDocument();
});

test('withTrial false leaves the 30 days to the place that says them already', () => {
  show({ billing: billing(), founding: places }, { withTrial: false });
  expect(screen.queryByText(/30 days/)).not.toBeInTheDocument();
});

test('Founding paid: Request the move opens Plan and billing\'s form in place, with the imported account, and then says when', async () => {
  const { client } = show({ billing: billing({ plan: 'founding', status: 'active' }) }, { freshdeskAddress: 'acme.freshdesk.com' });
  expect(screen.getByText(/Your plan includes the move, done for you\./)).toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Request the move' }));
  const dialog = await screen.findByRole('dialog');
  expect(within(dialog).getByLabelText('Freshdesk address')).toHaveValue('acme.freshdesk.com');
  expect(within(dialog).queryByRole('link', { name: 'Import it myself' })).not.toBeInTheDocument();
  // The answer is read again from billing, as Plan and billing does.
  const reread = vi.spyOn(client, 'invalidateQueries');
  fireEvent.click(within(dialog).getByRole('button', { name: 'Send to Colliedesk' }));
  await waitFor(() => expect(fetchMock).toHaveBeenCalledWith('/api/v1/billing/migration-request', expect.anything()));
  await waitFor(() => expect(reread).toHaveBeenCalledWith({ queryKey: ['billing'] }));
});

test('Team 25 paid plans the import with the team, in the same form', async () => {
  show({ billing: billing({ plan: 'team25', status: 'active' }) });
  expect(screen.getByText(/Your plan includes the import, done with you\./)).toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Plan it' }));
  expect(await screen.findByText('We run the import with you on a short call. Send your Freshdesk address and times that suit you.')).toBeInTheDocument();
});

test('a requested move says the day in the viewer\'s timezone, and when we answer', () => {
  show({ billing: billing({ plan: 'founding', status: 'active', migration_requested_at: '2026-11-28T23:30:00Z' }), timezone: 'Asia/Ho_Chi_Minh' });
  expect(screen.getByText('Move requested Nov 29.')).toBeInTheDocument();
  expect(screen.getByText('We reply by email within one working day.')).toBeInTheDocument();
});

test.each([
  ['a self-hosted server', { cloud: false }],
  ['a plan without the move', { billing: billing({ plan: 'team', status: 'active' }) }],
  ['a complimentary Founding plan', { billing: billing({ plan: 'founding', complimentary: true }) }],
  ['a paid plan whose import finished', { billing: billing({ plan: 'founding', status: 'active' }), imported: true }],
  ['someone who cannot read billing', { billing: billing(), founding: places, role: 'agent' as const, extended: true }],
] as const)('%s shows no plan line', (_case, options) => {
  const { container } = show(options as Parameters<typeof show>[0]);
  expect(container.querySelector('.plan-line')).toBeNull();
});

// Until the setup progress says whether a Freshdesk import has finished, a paid plan's line waits: offering the move
// and taking it back a moment later would make the line flash.
test('while the setup progress is on its way a paid plan offers no move yet', () => {
  const { container } = show({ billing: billing({ plan: 'founding', status: 'active' }), setupLoading: true });
  expect(screen.queryByRole('button', { name: 'Request the move' })).not.toBeInTheDocument();
  expect(container.querySelector('.plan-line')).toBeNull();
});
