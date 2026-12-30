import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { useQuery } from '@tanstack/react-query';
import { beforeEach, describe, expect, test, vi } from 'vitest';
import type { ComponentProps } from 'react';
import { permissionsOf, rolesOf } from '../../test-roles';
import { LockedRoute } from './locked-route';

const api = vi.hoisted(() => ({ me: vi.fn(), billing: vi.fn(), startCheckout: vi.fn(), openBillingPortal: vi.fn(), logout: vi.fn() }));
vi.mock('../../api/client', () => ({ api, InvalidRequestError: class InvalidRequestError extends Error {} }));
const embed = vi.hoisted(() => ({ create: vi.fn() }));
vi.mock('@polar-sh/checkout/embed', () => ({ PolarEmbedCheckout: { create: embed.create } }));

const me = {
  agent: { id: '11111111-1111-4111-8111-111111111111', email: 'sam@example.com', first_name: '', last_name: '', display_name: '', roles: rolesOf('admin'), timezone_override: null, public_name: null },
  workspace: { id: '22222222-2222-4222-8222-222222222222', slug: 'beta-desk', name: 'Beta Desk', timezone: 'UTC', sandbox: false },
  timezone: 'UTC', token: null, permissions: permissionsOf('admin'), plan: null, ai_features: { triage: false, draft: false }, onboarding_goal: null, setup_guide_hidden: false, ask_name: false, trial_emails: true, kb_list_columns: { columns: ['status' as const, 'author' as const, 'updated' as const], default: true }, kb_editor: null,
};
const locked = {
  plan: 'none', trial_ends_at: '2026-10-01T09:00:00Z', locked: true, status: 'none', current_period_end: null, cancel_at_period_end: false, active_subscriptions: 0, checkout_refusals: [], storage_upgrade_plan: null, purchased_plan: null, checkout_plans: ['team_monthly', 'team_yearly'],
  limits: { agents: 10, replies_per_24h: 200, storage_bytes: 2147483648, storage_warn_bytes: 1717986918 }, usage: { agents: 1, pending_invites: 0, replies_last_24h: 0, storage_bytes: 0 },
};
const assign = vi.fn();

beforeEach(() => {
  vi.clearAllMocks();
  localStorage.clear();
  sessionStorage.clear();
  Object.defineProperty(window, 'location', { configurable: true, value: { assign } });
  api.billing.mockResolvedValue(locked);
  api.startCheckout.mockResolvedValue({ url: 'https://polar.example/checkout/9' });
  embed.create.mockResolvedValue({ addEventListener: vi.fn() });
});

const onSignOut = vi.fn();
const stay = () => {};

function renderLocked(props: Partial<ComponentProps<typeof LockedRoute>> = {}) {
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><LockedRoute me={me} paused={false} leaveTo={stay} onSignOut={onSignOut} {...props} /></QueryClientProvider>);
}

// An agent paused by a smaller plan is shown the paused screen from the same chunk.
describe('a paused seat', () => {
  const plan = { plan: 'solo' as const, trial_ends_at: '2026-10-01T09:00:00Z', locked: false, trial_extended: false, agents_over: 1, seat_paused: true, internal: false };

  test('says why and offers sign out, and reads no billing', async () => {
    renderLocked({ me: { ...me, permissions: permissionsOf('agent'), plan }, paused: true });
    expect(await screen.findByRole('heading', { level: 1, name: 'Your access is paused' })).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Sign out' }));
    expect(onSignOut).toHaveBeenCalled();
    expect(screen.queryByRole('button', { name: 'Manage billing' })).not.toBeInTheDocument();
    expect(api.billing).not.toHaveBeenCalled();
  });

  test('a paused admin opens the billing portal', async () => {
    const leave = vi.fn();
    api.openBillingPortal.mockResolvedValue({ url: 'https://polar.test/portal' });
    renderLocked({ me: { ...me, plan }, paused: true, leaveTo: leave });
    fireEvent.click(await screen.findByRole('button', { name: 'Manage billing' }));
    await waitFor(() => expect(leave).toHaveBeenCalledWith('https://polar.test/portal'));
  });
});

test('a locked workspace buys in the overlay, without leaving the app', async () => {
  renderLocked();
  fireEvent.click(await screen.findByRole('button', { name: /team, \$69 per month/i }));
  await waitFor(() => expect(embed.create).toHaveBeenCalledWith('https://polar.example/checkout/9', expect.anything()));
  expect(assign).not.toHaveBeenCalled();
});

test('a locked workspace still reaches the hosted checkout when the overlay cannot open', async () => {
  embed.create.mockRejectedValue(new Error('script blocked'));
  renderLocked();
  fireEvent.click(await screen.findByRole('button', { name: /team, \$69 per month/i }));
  await waitFor(() => expect(assign).toHaveBeenCalledWith('https://polar.example/checkout/9'));
});

test('a second click while the checkout is starting does not start another', async () => {
  embed.create.mockReturnValue(new Promise(() => {}));
  renderLocked();
  const button = await screen.findByRole('button', { name: /team, \$69 per month/i });
  fireEvent.click(button);
  await waitFor(() => expect(embed.create).toHaveBeenCalledTimes(1));
  expect(button).toBeDisabled();
  fireEvent.click(button);
  expect(api.startCheckout).toHaveBeenCalledTimes(1);
});

// The checkout comes back before the provider's webhook: the screen stays locked, and must not sell again.
describe('a payment that is not confirmed yet', () => {
  const mark = `colliedesk.checkout-wait.${me.workspace.id}`;
  const confirming = () => screen.findByRole('heading', { name: 'Confirming your payment' });
  const sold = () => screen.queryByRole('button', { name: /team, \$69 per month/i });
  const onSale = () => screen.findByRole('button', { name: /team, \$69 per month/i });
  const address = (search: string) => Object.defineProperty(window, 'location', { configurable: true, value: { assign, search } });

  test('back from the checkout it says so instead of selling, keeps the export, and still does after a reload', async () => {
    address('?checkout=success');
    renderLocked();
    expect(await confirming()).toBeVisible();
    expect(sold()).toBeNull();
    expect(screen.queryByText(/Choose a plan/)).toBeNull();
    expect(screen.getByRole('button', { name: /export/i })).toBeVisible();
    cleanup();
    address('');
    renderLocked();
    expect(await confirming()).toBeVisible();
    expect(sold()).toBeNull();
  });

  test('the workspace opens by itself when the plan arrives, and the mark goes', async () => {
    address('?checkout=success');
    const lockedMe = { ...me, plan: { locked: true } };
    api.me.mockResolvedValueOnce(lockedMe).mockResolvedValue({ ...me, plan: { locked: false } });
    api.billing.mockResolvedValueOnce(locked).mockResolvedValue({ ...locked, plan: 'team', locked: false, status: 'active' });
    function Shell() {
      const session = useQuery({ queryKey: ['me'], queryFn: api.me });
      if (!session.data) return null;
      return session.data.plan.locked ? <LockedRoute me={me} paused={false} leaveTo={stay} onSignOut={onSignOut} /> : <h1>The workspace</h1>;
    }
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><Shell /></QueryClientProvider>);
    await confirming();
    expect(await screen.findByRole('heading', { name: 'The workspace' }, { timeout: 4_000 })).toBeVisible();
    expect(localStorage.getItem(mark)).toBeNull();
  });

  test('after an hour the plan is sold again, also on the address the checkout came back to', async () => {
    localStorage.setItem(mark, String(Date.now() - 61 * 60_000));
    address('?checkout=success');
    renderLocked();
    expect(await onSale()).toBeVisible();
    expect(screen.queryByRole('heading', { name: 'Confirming your payment' })).toBeNull();
  });

  test('a checkout opened after that hour is waited for again', async () => {
    localStorage.setItem(mark, String(Date.now() - 61 * 60_000));
    sessionStorage.setItem('colliedesk.checkout-pending', JSON.stringify({ plan: 'team_monthly', at: Date.now() }));
    address('?checkout=success');
    renderLocked();
    expect(await confirming()).toBeVisible();
  });

  test('a checkout that was left unpaid keeps nothing', async () => {
    embed.create.mockReturnValue(new Promise(() => {}));
    address('');
    renderLocked();
    fireEvent.click(await onSale());
    await waitFor(() => expect(embed.create).toHaveBeenCalled());
    cleanup();
    renderLocked();
    expect(await onSale()).toBeVisible();
    expect(localStorage.getItem(mark)).toBeNull();
  });
});
