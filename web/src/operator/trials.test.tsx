import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, expect, test, vi } from 'vitest';
import type { ConsoleData } from './app';
import { Trials } from './trials';

afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
});

const data = (enabled = true, sender = 'Chinh <chinh@colliedesk.com>') => ({
  me: { operator: { id: 'o1', email: 'ops@example.com', totp_enabled: false }, session: { id: 's1' }, console: { origin: '', path_mode: true } },
  status: { desired_version: 4 },
  config: { version: 4, settings: [{ key: 'lifecycle.from', value: sender, default: '' }], bootstrap: [], key_ring: { configured: true, key_ids: [] },
    features: [{ name: 'trial_emails', label: 'Trial emails', switch_key: 'features.trial_emails', requested: enabled ? 'on' : 'off', enabled, missing: [] }] },
  reload: async () => {},
}) as unknown as ConsoleData;
const answer = (status: number, body: unknown) => Promise.resolve(new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } }));
const draft = { workspace_id: '11111111-1111-4111-8111-111111111111', workspace_name: 'Acme Support', workspace_slug: 'acme', key: 'E3', status: 'drafted',
  subject: 'Your help center', body: 'Hi Lan,\nThree links point nowhere.', to_name: 'Lan Nguyen', to_email: 'lan@acme.com', created_at: '2026-11-28T09:00:00Z', sent_at: null };
const trial = { workspace_id: draft.workspace_id, name: 'Acme Support', slug: 'acme', signed_up_at: '2026-11-20T09:00:00Z', plan: 'trial', trial_ends_at: '2026-12-04T09:00:00Z',
  internal: false, activated_at: null, paused_until: null, emails: [{ key: 'E0', status: 'sent', at: '2026-11-20T10:00:00Z' }, { key: 'E3', status: 'drafted', at: draft.created_at }] };

function server(overrides: Record<string, () => Promise<Response>> = {}) {
  return vi.spyOn(globalThis, 'fetch').mockImplementation((input, init) => {
    const url = String(input);
    const method = init?.method ?? 'GET';
    const own = Object.entries(overrides).find(([key]) => `${method} ${url}`.startsWith(key));
    if (own) return own[1]();
    if (url.startsWith('/api/v1/operator/trials/activation')) return answer(200, { from: '2026-09-28', to: '2026-11-29', weeks: [
      { week_start: '2026-10-05', signups: 8, activated_within_7_days: 3, share_within_7_days: 0.375, median_hours_to_activation: 28 },
      { week_start: '2026-11-23', signups: 2, activated_within_7_days: 0, share_within_7_days: 0, median_hours_to_activation: null }] });
    if (url.startsWith('/api/v1/operator/trials')) return answer(200, { items: [trial] });
    if (url.startsWith('/api/v1/operator/lifecycle-emails')) return answer(200, { items: [draft] });
    return answer(404, {});
  });
}

test('Trials shows activation by sign-up week, the drafts to review and the workspaces in a trial with their emails', async () => {
  // The week of 2026-11-23 counts as in progress only until 2026-12-07 (its 7 days plus 7 to activate): pin the clock.
  vi.useFakeTimers({ toFake: ['Date'] });
  vi.setSystemTime(new Date('2026-11-29T12:00:00Z'));
  server();
  render(<Trials data={data()} />);
  expect(screen.getByRole('heading', { level: 1, name: 'Trials' })).toBeInTheDocument();
  const activation = await screen.findByRole('region', { name: 'Activation' });
  const weeks = await within(activation).findAllByRole('row');
  expect(weeks[1]).toHaveTextContent('2026-10-058338%1 d 4 h');
  // A week whose 7 days are not over has no rate yet.
  expect(weeks[2]).toHaveTextContent('(in progress)');
  const drafts = screen.getByRole('region', { name: 'Drafts to review' });
  expect(await within(drafts).findByText('Lan Nguyen')).toBeInTheDocument();
  const list = screen.getByRole('region', { name: 'Workspaces in trial' });
  expect(await within(list).findByText('E0')).toBeInTheDocument();
  expect(within(list).getByText('Not yet')).toBeInTheDocument();
  expect(screen.queryByText(/Trial emails are off/)).not.toBeInTheDocument();
});

test('Trials says when the trial emails are off or have no sender', async () => {
  server();
  render(<Trials data={data(false, '')} />);
  expect(screen.getByText(/Trial emails are off/)).toBeInTheDocument();
  expect(screen.getByRole('link', { name: 'Features' })).toHaveAttribute('href', '/operator/config/features');
  expect(screen.getByText('Set lifecycle.from in Sign-ups to send trial emails.')).toBeInTheDocument();
  await screen.findByText('Lan Nguyen');
});

test('a draft is reviewed, edited and sent; it then leaves the list and the page says so', async () => {
  const fetch = server({ 'POST /api/v1/operator/lifecycle-emails/': () => answer(200, { ...draft, status: 'sent' }) });
  render(<Trials data={data()} />);
  fireEvent.click(await screen.findByRole('button', { name: 'Review' }));
  const dialog = screen.getByRole('dialog', { name: 'Help center check for Acme Support' });
  expect(dialog).toHaveTextContent('To: Lan Nguyen <lan@acme.com>');
  expect(dialog).toHaveTextContent('Pressing Send emails this to the customer now.');
  fireEvent.change(within(dialog).getByLabelText('Body'), { target: { value: 'Hi Lan, edited.' } });
  fireEvent.click(within(dialog).getByRole('button', { name: 'Send' }));
  await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
  const sent = fetch.mock.calls.find(([url, init]) => String(url).endsWith('/E3/send') && init?.method === 'POST');
  expect(JSON.parse(String(sent?.[1]?.body))).toEqual({ subject: 'Your help center', body: 'Hi Lan, edited.' });
  expect(screen.getByText('Sent to lan@acme.com.')).toHaveAttribute('role', 'status');
});

test('Discard asks once more, and a draft already sent says so', async () => {
  server({ 'POST /api/v1/operator/lifecycle-emails/': () => answer(409, { error: { code: 'not_drafted', message: 'Not a draft.' } }) });
  render(<Trials data={data()} />);
  fireEvent.click(await screen.findByRole('button', { name: 'Review' }));
  fireEvent.click(screen.getByRole('button', { name: 'Discard draft' }));
  expect(screen.getByText('Discard this draft? It will not be sent.')).toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Discard' }));
  expect(await screen.findByRole('alert')).toHaveTextContent('This draft was already sent.');
});

test('Pause 48 hours pauses a workspace\'s trial emails', async () => {
  const fetch = server({ 'PUT /api/v1/operator/trials/': () => answer(200, { workspace_id: trial.workspace_id, paused_until: '2026-12-01T09:00:00Z' }) });
  render(<Trials data={data()} />);
  fireEvent.click(await screen.findByRole('button', { name: 'Pause 48 hours' }));
  await waitFor(() => expect(fetch.mock.calls.some(([url, init]) => String(url) === `/api/v1/operator/trials/${trial.workspace_id}/pause` && init?.method === 'PUT')).toBe(true));
});

test('a draft the workspace may not get any more says to discard it, and an address the relay refused says nothing was sent', async () => {
  server({ 'POST /api/v1/operator/lifecycle-emails/': () => answer(409, { error: { code: 'not_sendable', message: 'Not sendable.' } }) });
  const { unmount } = render(<Trials data={data()} />);
  fireEvent.click(await screen.findByRole('button', { name: 'Review' }));
  fireEvent.click(screen.getByRole('button', { name: 'Send' }));
  expect(await screen.findByRole('alert')).toHaveTextContent('This workspace cannot get it any more');
  unmount();
  vi.restoreAllMocks();
  server({ 'POST /api/v1/operator/lifecycle-emails/': () => answer(200, { ...draft, status: 'rejected' }) });
  render(<Trials data={data()} />);
  fireEvent.click(await screen.findByRole('button', { name: 'Review' }));
  fireEvent.click(screen.getByRole('button', { name: 'Send' }));
  expect(await screen.findByRole('alert')).toHaveTextContent('The mail relay refused this address for good. Nothing was sent.');
  expect(screen.getByRole('dialog')).toBeInTheDocument();
});

test('a second press of the same review sends with the same Idempotency-Key, so the server sends once', async () => {
  const fetch = server({ 'POST /api/v1/operator/lifecycle-emails/': () => answer(502, { error: { code: 'mail_failed', message: 'Relay down.' } }) });
  render(<Trials data={data()} />);
  fireEvent.click(await screen.findByRole('button', { name: 'Review' }));
  fireEvent.click(screen.getByRole('button', { name: 'Send' }));
  await screen.findByRole('alert');
  fireEvent.click(screen.getByRole('button', { name: 'Send' }));
  await waitFor(() => expect(fetch.mock.calls.filter(([url]) => String(url).endsWith('/E3/send'))).toHaveLength(2));
  const keys = fetch.mock.calls.filter(([url]) => String(url).endsWith('/E3/send')).map(([, init]) => (init?.headers as Record<string, string>)['Idempotency-Key']);
  expect(keys[0]).toBe(keys[1]);
});
