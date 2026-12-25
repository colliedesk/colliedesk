import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import type { ReactNode } from 'react';
import { beforeEach, expect, test, vi } from 'vitest';
import { SatisfactionSection } from './satisfaction-section';

// Settings → General · Customer satisfaction: the switch saves when flipped, and the section says why nothing goes.
const mocks = vi.hoisted(() => ({ request: vi.fn(), listAll: vi.fn() }));
vi.mock('../../api/client', async (actual) => ({ ...(await actual<typeof import('../../api/client')>()), request: mocks.request }));
vi.mock('../../api/channels', () => ({ channelsApi: { listAll: mocks.listAll } }));
vi.mock('@tanstack/react-router', () => ({ Link: ({ to, children }: { to: string; children: ReactNode }) => <a href={to}>{children}</a> }));

const on = { enabled: true, sends: true, blocked_reason: null, delay_minutes: 60, link_days: 30, repeat_days: 7 };
const email = { id: 'c1', type: 'email', name: 'Support email', enabled: true };
beforeEach(() => {
  mocks.request.mockReset();
  mocks.listAll.mockResolvedValue({ items: [email, { ...email, id: 'c2', type: 'zalo', name: 'Zalo' }], types: [] });
});
const renderSection = (settings: Parameters<typeof SatisfactionSection>[0]['settings']) =>
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><SatisfactionSection settings={settings} /></QueryClientProvider>);

test('on and sending, it names the email channel a request goes from', async () => {
  renderSection(on);
  expect(screen.getByRole('heading', { name: 'Customer satisfaction' })).toBeInTheDocument();
  expect(screen.getByRole('switch', { name: 'Send a rating request' })).toBeChecked();
  expect(await screen.findByText('Sent by Support email, an hour after resolving.')).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'About rating requests' })).toBeInTheDocument();
});

test('turning it off saves at once and says the waiting requests are cancelled when some were', async () => {
  let finish: (value: unknown) => void = () => {};
  mocks.request.mockReturnValue(new Promise((resolve) => { finish = resolve; }));
  renderSection(on);
  const toggle = screen.getByRole('switch', { name: 'Send a rating request' });
  fireEvent.click(toggle);
  await waitFor(() => expect(mocks.request).toHaveBeenCalledWith('/api/v1/workspace/satisfaction', expect.anything(), { method: 'PATCH', body: JSON.stringify({ enabled: false }) }));
  await waitFor(() => expect(toggle).toBeDisabled());
  expect(screen.getByText('Saving…')).toBeInTheDocument();
  expect(toggle).not.toBeChecked();
  finish({ ...on, enabled: false, sends: false, cancelled: 2 });
  expect(await screen.findByRole('status')).toHaveTextContent('Saved. Waiting requests are cancelled.');
});

test('a refused save says so and the switch goes back', async () => {
  mocks.request.mockRejectedValue(new Error('down'));
  renderSection({ ...on, enabled: false, sends: false });
  const toggle = screen.getByRole('switch', { name: 'Send a rating request' });
  fireEvent.click(toggle);
  expect(await screen.findByRole('alert')).toBeInTheDocument();
  expect(toggle).not.toBeChecked();
});

test('on but blocked, it says why nothing is sent and links the fix, described on the switch', () => {
  const { unmount } = renderSection({ ...on, sends: false, blocked_reason: 'no_email_channel' });
  const toggle = screen.getByRole('switch', { name: 'Send a rating request' });
  expect(toggle).toHaveAccessibleDescription('Nothing is sent: connect an email channel first.Set up email');
  expect(screen.getByRole('link', { name: 'Set up email' })).toHaveAttribute('href', '/settings/channels');
  unmount();
  renderSection({ ...on, sends: false, blocked_reason: 'no_public_address' });
  expect(screen.getByText('Nothing is sent: this server has no public address for the links.')).toBeInTheDocument();
  expect(screen.getByRole('link', { name: 'How to set it' })).toHaveAttribute('target', '_blank');
});

test('off, nothing more is said', () => {
  renderSection({ ...on, enabled: false, sends: false });
  expect(screen.getByRole('switch', { name: 'Send a rating request' })).not.toBeChecked();
  expect(screen.queryByText(/Sent by/)).not.toBeInTheDocument();
  expect(screen.queryByText(/Nothing is sent/)).not.toBeInTheDocument();
});
