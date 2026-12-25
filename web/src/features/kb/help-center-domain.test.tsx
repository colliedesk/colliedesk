import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, expect, test, vi } from 'vitest';
import { HelpCenterDomainSection } from './help-center-domain';
import { json, serve } from './kb.test.fixture';

const scrollIntoView = Element.prototype.scrollIntoView;
afterEach(() => { vi.unstubAllGlobals(); Element.prototype.scrollIntoView = scrollIntoView; });

const none = {
  hostname: null, status: 'none', records: [], created_at: null, verified_at: null, checked_at: null, check_error: null, certificate_requested_at: null,
  failing_since: null, pending_reason: null, awaiting_payment: false, address_url: null, address_checked_at: null, address_error: null,
};
const records = [
  { type: 'CNAME', name: 'help.acme.example', value: 'hc-0123456789abcdef01234567.help.example.net', purpose: 'route_and_verify' },
  { type: 'TXT', name: '_help-center-verify.help.acme.example', value: '0123456789abcdef0123456789abcdef', purpose: 'verify' },
];
const pending = { ...none, hostname: 'help.acme.example', status: 'pending', records, created_at: '2026-10-22T08:00:00Z', address_url: 'https://help.acme.example' };
const active = { ...pending, status: 'active', verified_at: '2026-10-22T08:05:00Z', checked_at: '2026-10-22T08:05:00Z' };

function open(canManage: boolean, on = true) {
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
    <HelpCenterDomainSection canManage={canManage} on={on} timezone="Asia/Tokyo" /></QueryClientProvider>);
}

test('an admin sets a domain, sees the records to copy, checks it and it becomes active', async () => {
  const writeText = vi.fn(async () => undefined);
  vi.stubGlobal('navigator', { ...navigator, clipboard: { writeText } });
  let checks = 0;
  const calls = serve({
    'GET /api/v1/help-center/domain': () => json(200, none),
    'PUT /api/v1/help-center/domain': () => json(200, pending),
    'POST /api/v1/help-center/domain/check': () => json(200, ++checks === 1
      ? { ...pending, checked_at: '2026-10-22T08:01:00Z', check_error: 'help.acme.example has no CNAME record pointing at hc-0123456789abcdef01234567.help.example.net.' }
      : active),
  });
  open(true);
  expect(await screen.findByText('No custom domain is set.')).toHaveAttribute('role', 'status');
  fireEvent.change(screen.getByRole('textbox', { name: 'Host name' }), { target: { value: ' help.acme.example ' } });
  fireEvent.click(screen.getByRole('button', { name: 'Set domain' }));
  expect(await screen.findByText(/help.acme.example is waiting for its DNS records/)).toHaveAttribute('role', 'status');
  expect(calls.find((call) => call.method === 'PUT')?.body).toEqual({ hostname: 'help.acme.example' });

  const txt = screen.getByRole('group', { name: 'TXT record: proves the domain is yours' });
  expect(within(txt).getByRole('textbox', { name: 'Value' })).toHaveValue('0123456789abcdef0123456789abcdef');
  fireEvent.click(within(txt).getByRole('button', { name: 'Copy the value of the TXT record' }));
  await waitFor(() => expect(writeText).toHaveBeenCalledWith('0123456789abcdef0123456789abcdef'));
  const cname = screen.getByRole('group', { name: 'CNAME record: sends visitors here and proves the domain is yours' });
  fireEvent.click(within(cname).getByRole('button', { name: 'Copy the name of the CNAME record' }));
  await waitFor(() => expect(writeText).toHaveBeenCalledWith('help.acme.example'));

  fireEvent.click(screen.getByRole('button', { name: 'Check now' }));
  expect(await screen.findByText(/Last check: help.acme.example has no CNAME record/)).toBeInTheDocument();
  // The time of the check shows in the agent's timezone.
  expect(screen.getByText(/Last checked Oct 22.*5:01\sPM/)).toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Check now' }));
  expect(await screen.findByText('The help center is served on help.acme.example.')).toHaveAttribute('role', 'status');
  expect(screen.queryByText(/Last check:/)).not.toBeInTheDocument();
});

test('an active domain warns when the daily check fails, and Remove asks before it removes', async () => {
  const calls = serve({
    'GET /api/v1/help-center/domain': () => json(200, { ...active, check_error: 'help.acme.example points somewhere else.' }),
    'DELETE /api/v1/help-center/domain': () => json(200, none),
  });
  open(true);
  expect(await screen.findByText('Last check: help.acme.example points somewhere else.')).toHaveClass('warning-note');
  fireEvent.click(screen.getByRole('button', { name: 'Remove domain' }));
  const question = screen.getByRole('group', { name: 'Remove the custom domain?' });
  expect(within(question).getByRole('button', { name: 'Cancel' })).toHaveFocus();
  fireEvent.keyDown(question, { key: 'Escape' });
  await waitFor(() => expect(screen.getByRole('button', { name: 'Remove domain' })).toHaveFocus());
  expect(calls.some((call) => call.method === 'DELETE')).toBe(false);

  fireEvent.click(screen.getByRole('button', { name: 'Remove domain' }));
  fireEvent.click(within(screen.getByRole('group', { name: 'Remove the custom domain?' })).getByRole('button', { name: 'Remove' }));
  expect(await screen.findByText('No custom domain is set.')).toBeInTheDocument();
  expect(calls.filter((call) => call.method === 'DELETE')).toHaveLength(1);
});

test('a refused name shows the server reason; a check of a host another workspace still proves is named as taken', async () => {
  let attempt = 0;
  serve({
    'GET /api/v1/help-center/domain': () => json(200, none),
    'PUT /api/v1/help-center/domain': () => ++attempt === 1
      ? json(422, { error: { code: 'validation_failed', message: 'An IP address cannot be a custom domain. Nothing was saved.', fields: { hostname: 'An IP address cannot be a custom domain.' } } })
      : json(200, pending),
    'POST /api/v1/help-center/domain/check': () => json(409, { error: { code: 'domain_taken', message: "Another workspace's help center already serves on this host name." } }),
  });
  open(true);
  const input = await screen.findByRole('textbox', { name: 'Host name' });
  fireEvent.change(input, { target: { value: '192.0.2.1' } });
  fireEvent.click(screen.getByRole('button', { name: 'Set domain' }));
  expect(await screen.findByRole('alert')).toHaveTextContent('An IP address cannot be a custom domain. Nothing was saved.');
  fireEvent.change(input, { target: { value: 'help.acme.example' } });
  fireEvent.click(screen.getByRole('button', { name: 'Set domain' }));
  fireEvent.click(await screen.findByRole('button', { name: 'Check now' }));
  await waitFor(() => expect(screen.getByRole('alert')).toHaveTextContent("Another workspace's help center already serves on this host name."));
});

test('an active domain whose checks fail says when it stops serving; a released one says why', async () => {
  let state: object = { ...active, check_error: 'help.acme.example has no CNAME record.', failing_since: '2026-10-20T03:00:00Z' };
  serve({ 'GET /api/v1/help-center/domain': () => json(200, state) });
  open(true);
  // Dates show in the agent's timezone: 7 days after the first failed check.
  expect(await screen.findByText(/No DNS check has found these records since Oct 20.*12:00\sPM\. The help center stops serving on help\.acme\.example if none finds them by Oct 27.*12:00\sPM\./))
    .toHaveClass('warning-note');
  cleanup();
  state = { ...pending, check_error: 'help.acme.example has no CNAME record.', pending_reason: 'proof_lost' };
  open(true);
  expect(await screen.findByText('help.acme.example stopped serving the help center: no DNS check found its records for 7 days. Its other addresses serve it again until a check finds them.'))
    .toHaveClass('warning-note');
  cleanup();
  state = { ...pending, pending_reason: 'taken_over' };
  open(true);
  expect(await screen.findByText("help.acme.example stopped serving the help center: another workspace's DNS records proved this host name while these were missing. Set them again and press Check now."))
    .toHaveClass('warning-note');
});

test('an agent sees the domain and its records but cannot change it', async () => {
  serve({ 'GET /api/v1/help-center/domain': () => json(200, active) });
  open(false);
  expect(await screen.findByText('The help center is served on help.acme.example.')).toBeInTheDocument();
  expect(screen.getByRole('group', { name: 'TXT record: proves the domain is yours' })).toBeInTheDocument();
  expect(screen.queryByRole('textbox', { name: 'Host name' })).not.toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Check now' })).not.toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Remove domain' })).not.toBeInTheDocument();
  expect(screen.getByText('Only admins can set or remove the custom domain.')).toBeInTheDocument();
});

test('on the trial an admin verifies a domain, and the card says it serves there once the workspace is paid', async () => {
  serve({
    'GET /api/v1/help-center/domain': () => json(200, { ...none, awaiting_payment: true }),
    'PUT /api/v1/help-center/domain': () => json(200, { ...pending, awaiting_payment: true }),
    'POST /api/v1/help-center/domain/check': () => json(200, { ...active, awaiting_payment: true }),
  });
  open(true);
  expect(await screen.findByText(/Set and verify now; the help center serves here once paid/)).toBeInTheDocument();
  fireEvent.change(screen.getByRole('textbox', { name: 'Host name' }), { target: { value: 'help.acme.example' } });
  fireEvent.click(screen.getByRole('button', { name: 'Set domain' }));
  expect(await screen.findByText(/help.acme.example is waiting for its DNS records/)).toHaveAttribute('role', 'status');
  fireEvent.click(screen.getByRole('button', { name: 'Check now' }));
  expect(await screen.findByText('help.acme.example is verified. The help center serves there once you pay for a plan; until then it stays on its own address.'))
    .toHaveAttribute('role', 'status');
  expect(screen.queryByText('The help center is served on help.acme.example.')).not.toBeInTheDocument();
});

test('a paid workspace sees no payment note', async () => {
  serve({ 'GET /api/v1/help-center/domain': () => json(200, active) });
  open(true);
  expect(await screen.findByText('The help center is served on help.acme.example.')).toBeInTheDocument();
  expect(screen.queryByText(/once you pay for a plan/)).not.toBeInTheDocument();
});

test('the card says to verify by TXT first and then change the CNAME, before the domain is set and while it waits', async () => {
  serve({ 'GET /api/v1/help-center/domain': () => json(200, none) });
  open(true);
  expect(await screen.findByText(/Verify by TXT first, then change the CNAME/)).toBeInTheDocument();
  cleanup();
  serve({ 'GET /api/v1/help-center/domain': () => json(200, pending) });
  open(true);
  expect(await screen.findByText(/Verify by TXT first, then change the CNAME/)).toBeInTheDocument();
  cleanup();
  serve({ 'GET /api/v1/help-center/domain': () => json(200, active) });
  open(true);
  await screen.findByText('The help center is served on help.acme.example.');
  expect(screen.queryByText(/Verify by TXT first/)).not.toBeInTheDocument();
});

test.each([['opened', null], ['failed', 'https://help.acme.example has no valid certificate yet.']])('while the help center is off, a verified domain whose last check %s is neither linked nor said to serve', async (_name, found) => {
  serve({ 'GET /api/v1/help-center/domain': () => json(200, { ...active, address_checked_at: '2026-10-22T08:05:01Z', address_error: found }) });
  open(true, false);
  const state = await screen.findByText('help.acme.example is verified. The help center serves there once you turn it on.');
  expect(state).toHaveAttribute('role', 'status');
  expect(state).toHaveAttribute('data-on', 'false');
  expect(screen.queryByRole('link', { name: 'https://help.acme.example' })).not.toBeInTheDocument();
  expect(screen.queryByText(/served on|opens this help center|certificate/)).not.toBeInTheDocument();
});

test('under the status, one line says whether the address really opens with the help center, and what to do when not', async () => {
  let state: object = { ...active, address_checked_at: '2026-10-22T08:05:01Z' };
  serve({ 'GET /api/v1/help-center/domain': () => json(200, state) });
  open(true);
  const works = await screen.findByText((_, element) => element?.tagName === 'P' && element.textContent === 'HTTPS works: https://help.acme.example opens this help center.');
  const address = within(works).getByRole('link', { name: 'https://help.acme.example' });
  expect(address).toHaveAttribute('href', 'https://help.acme.example/?colliedesk_team=1');
  expect(address).toHaveAttribute('rel', 'noopener');
  expect(screen.getByRole('status').nextElementSibling).toBe(works);
  cleanup();
  state = { ...active, address_checked_at: '2026-10-22T08:05:01Z', address_error: 'https://help.acme.example has no valid certificate yet, so browsers refuse it. One is requested on the first visit: check again in a minute.' };
  open(true);
  expect(await screen.findByText(/^https:\/\/help\.acme\.example has no valid certificate yet.*check again in a minute\.$/)).toHaveClass('warning-note');
  expect(screen.queryByText(/HTTPS works/)).not.toBeInTheDocument();
  cleanup();
  // A server without TLS: the address opens over http, and the line does not claim HTTPS.
  state = { ...active, address_url: 'http://help.acme.example:8080', address_checked_at: '2026-10-22T08:05:01Z' };
  open(true);
  expect(await screen.findByText((_, element) => element?.tagName === 'P' && element.textContent === 'http://help.acme.example:8080 opens this help center.')).toBeInTheDocument();
  cleanup();
  // Not opened (during the trial, or before a check proved DNS): no line, and no failure.
  state = { ...active, awaiting_payment: true };
  open(true);
  await screen.findByText(/is verified\. The help center serves there once you pay/);
  expect(screen.queryByText(/opens this help center|certificate/)).not.toBeInTheDocument();
});

// Each row keeps one short line; the how and why sit in the tip next to it.
test('the card says what the domain is for in one line, with an example and where the other addresses go in a tip', async () => {
  serve({ 'GET /api/v1/help-center/domain': () => json(200, none) });
  open(true);
  const section = (await screen.findByRole('heading', { name: 'Custom domain' })).closest('section') as HTMLElement;
  expect(section).toHaveTextContent('Serve the help center on an address of your own.');
  expect(within(section).getByRole('button', { name: 'About Custom domain' })).toHaveAccessibleDescription('For example help.example.com. Your other help center addresses then move there.');
});

test('moving from Freshdesk is one line with the order of the two records, and the steps and a link to the guide in its tip', async () => {
  serve({ 'GET /api/v1/help-center/domain': () => json(200, pending) });
  open(true);
  expect(await screen.findByText('Moving from Freshdesk?')).toBeInTheDocument();
  const line = screen.getByText('Verify by TXT first, then change the CNAME.').closest('p') as HTMLElement;
  const tip = within(line).getByRole('button', { name: 'About moving from Freshdesk' });
  expect(tip).toHaveAccessibleDescription('Add only the TXT record and press Check now. Your visitors still reach Freshdesk. Change the CNAME afterwards, to the target below.');
  fireEvent.click(tip);
  expect(within(line).getByRole('link', { name: 'Learn more' })).toHaveAttribute('href', 'https://colliedesk.com/docs/knowledge-base#moving-from-freshdesk');
});

test('the records say what to do in one line, and what else to know in a tip, before and after the domain is active', async () => {
  serve({ 'GET /api/v1/help-center/domain': () => json(200, pending) });
  open(true);
  const records_ = (await screen.findByRole('group', { name: 'TXT record: proves the domain is yours' })).parentElement as HTMLElement;
  expect(records_).toHaveTextContent('Add these at your DNS provider, then press Check now.');
  expect(within(records_).getByRole('button', { name: 'About the DNS records' })).toHaveAccessibleDescription('One of the two proving records is enough. DNS changes can take a few minutes.');
  cleanup();
  serve({ 'GET /api/v1/help-center/domain': () => json(200, active) });
  open(true);
  const kept = (await screen.findByRole('group', { name: 'TXT record: proves the domain is yours' })).parentElement as HTMLElement;
  expect(kept).toHaveTextContent('Keep these records at your DNS provider.');
  expect(within(kept).getByRole('button', { name: 'About the DNS records' })).toHaveAccessibleDescription(
    'The daily check warns here if they change, and the help center stops serving on the domain after 7 days without them.');
});

test('a domain waiting for payment says when it serves in one line, and why in a tip', async () => {
  serve({ 'GET /api/v1/help-center/domain': () => json(200, { ...pending, awaiting_payment: true }) });
  open(true);
  const line = (await screen.findByText(/^Set and verify now; the help center serves here once paid\./)).closest('p') as HTMLElement;
  expect(within(line).getByRole('button', { name: 'About the trial' })).toHaveAccessibleDescription(
    'Trial pages are hidden from search engines, and serving them on your domain would cost it its place in search results.');
});

// The five address_error strings the server writes (server/internal/helpcenter/address-check.go), and the state
// each one gives: the first sentence of the error, what a visitor sees on the address.
const addressErrors: [string, string][] = [
  ['https://help.acme.example is not an address this server can open.', 'https://help.acme.example is not an address this server can open.'],
  ['https://help.acme.example answers, but not with this help center: its DNS, or a proxy in front of it such as a CDN, sends visitors to another server. Point help.acme.example at this server only.',
    'https://help.acme.example answers, but not with this help center.'],
  ['https://help.acme.example did not answer in time. Check again in a minute; if it keeps failing, make sure help.acme.example points at this server.',
    'https://help.acme.example did not answer in time.'],
  ['https://help.acme.example has no valid certificate yet, so browsers refuse it. One is requested on the first visit: check again in a minute. If it still fails, the reverse proxy in front of this server cannot get a certificate for help.acme.example.',
    'https://help.acme.example has no valid certificate yet, so browsers refuse it.'],
  ['http://help.acme.example:8080 could not be reached. Make sure help.acme.example points at this server and that nothing blocks visitors.',
    'http://help.acme.example:8080 could not be reached.'],
];

test.each(addressErrors)('an active domain whose address does not open says what visitors see there instead of served: %s', async (addressError, state) => {
  serve({ 'GET /api/v1/help-center/domain': () => json(200, { ...active, address_checked_at: '2026-10-22T08:05:01Z', address_error: addressError }) });
  open(false);
  const pill = await screen.findByRole('status');
  expect(pill).toHaveTextContent(state);
  expect(pill.textContent).toBe(state);
  expect(pill).toHaveAttribute('data-on', 'false');
  expect(screen.queryByText(/served on/)).not.toBeInTheDocument();
  // The warning under it keeps the whole error, remedy included.
  expect(screen.getAllByText(addressError).filter((line) => line.classList.contains('warning-note'))).toHaveLength(1);
});

test('the state still says served while the address is fine, not checked yet, or waits for payment', async () => {
  let state: object = { ...active, address_checked_at: '2026-10-22T08:05:01Z' };
  serve({ 'GET /api/v1/help-center/domain': () => json(200, state) });
  open(true);
  expect(await screen.findByRole('status')).toHaveAttribute('data-on', 'true');
  expect(screen.getByRole('status')).toHaveTextContent('The help center is served on help.acme.example.');
  cleanup();
  state = active;
  open(true);
  expect(await screen.findByText('The help center is served on help.acme.example.')).toHaveAttribute('data-on', 'true');
  cleanup();
  // An error left from before the domain waited for payment is not what the state says then.
  state = { ...active, awaiting_payment: true, address_error: addressErrors[2][0] };
  open(true);
  expect(await screen.findByText(/is verified\. The help center serves there once you pay/)).toHaveAttribute('data-on', 'false');
});

// Records where scrollIntoView was called, on which element; jsdom has no layout.
function watchScrolls() {
  const scrolled: Element[] = [];
  Element.prototype.scrollIntoView = vi.fn(function (this: Element) { scrolled.push(this); });
  return scrolled;
}

test('what a check found sits in one block under the state, before the records', async () => {
  serve({ 'GET /api/v1/help-center/domain': () => json(200, {
    ...active, checked_at: '2026-10-22T08:06:00Z', check_error: 'help.acme.example points somewhere else.', failing_since: '2026-10-21T03:00:00Z',
    address_checked_at: '2026-10-22T08:05:01Z', address_error: addressErrors[2][0],
  }) });
  open(true);
  const pill = await screen.findByRole('status');
  const block = pill.parentElement as HTMLElement;
  expect(block).toHaveClass('hc-domain-outcome');
  expect([...block.children].map((line) => line.textContent)).toEqual([
    addressErrors[2][1], addressErrors[2][0],
    expect.stringMatching(/^No DNS check has found these records since/), 'Last check: help.acme.example points somewhere else.',
    expect.stringMatching(/^Last checked /), expect.stringMatching(/^Verified /),
  ]);
  expect(block.children[1]).toHaveClass('warning-note');
  const records_ = screen.getByRole('group', { name: 'TXT record: proves the domain is yours' }).parentElement as HTMLElement;
  expect(block.compareDocumentPosition(records_) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  expect(screen.getAllByRole('status')).toHaveLength(1);
});

test('Check now brings what it found into view once and keeps the focus on the button; nothing scrolls on load, refetch, Set or Remove', async () => {
  const scrolled = watchScrolls();
  const calls = serve({
    'GET /api/v1/help-center/domain': () => json(200, pending),
    'PUT /api/v1/help-center/domain': () => json(200, pending),
    'POST /api/v1/help-center/domain/check': () => json(200, { ...active, address_checked_at: '2026-10-22T08:05:01Z',
      address_error: addressErrors[1][0] }),
    'DELETE /api/v1/help-center/domain': () => json(200, none),
  });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}><HelpCenterDomainSection canManage on timezone="Asia/Tokyo" /></QueryClientProvider>);
  await screen.findByText(/is waiting for its DNS records/);
  await client.refetchQueries();
  fireEvent.click(screen.getByRole('button', { name: 'Set domain' }));
  await waitFor(() => expect(calls.filter((call) => call.method === 'PUT')).toHaveLength(1));
  await screen.findByRole('button', { name: 'Set domain' });
  expect(scrolled).toHaveLength(0);

  const button = screen.getByRole('button', { name: 'Check now' });
  button.focus();
  fireEvent.click(button);
  // A browser drops the focus of a button that turns disabled while the request runs.
  (document.activeElement as HTMLElement).blur();
  expect(await screen.findByRole('status')).toHaveTextContent('https://help.acme.example answers, but not with this help center.');
  await waitFor(() => expect(scrolled).toHaveLength(1));
  expect(scrolled[0]).toHaveClass('hc-domain-outcome');
  expect(scrolled[0]).toHaveTextContent(addressErrors[1][0]);
  expect(screen.getByRole('button', { name: 'Check now' })).toHaveFocus();

  fireEvent.click(screen.getByRole('button', { name: 'Remove domain' }));
  fireEvent.click(within(screen.getByRole('group', { name: 'Remove the custom domain?' })).getByRole('button', { name: 'Remove' }));
  await screen.findByText('No custom domain is set.');
  expect(scrolled).toHaveLength(1);
});

test('a press that fails shows its reason under the row that was pressed and brings it into view', async () => {
  const scrolled = watchScrolls();
  let check = 0;
  serve({
    'GET /api/v1/help-center/domain': () => json(200, active),
    'PUT /api/v1/help-center/domain': () => json(409, { error: { code: 'domain_taken', message: "Another workspace's help center already serves on this host name." } }),
    'POST /api/v1/help-center/domain/check': () => ++check === 1
      ? json(429, { error: { code: 'rate_limited', message: 'The help center domain may be checked 10 times an hour. Try again later.' } })
      : json(500, { error: { code: 'internal', message: 'boom' } }),
    'DELETE /api/v1/help-center/domain': () => json(500, { error: { code: 'internal', message: 'boom' } }),
  });
  open(true);
  const form = (await screen.findByRole('textbox', { name: 'Host name' })).closest('form') as HTMLElement;
  const row = () => screen.getByRole('button', { name: 'Check now' }).closest('.button-row') as HTMLElement;

  fireEvent.click(screen.getByRole('button', { name: 'Set domain' }));
  const setAlert = await screen.findByRole('alert');
  expect(setAlert).toHaveTextContent("Another workspace's help center already serves on this host name.");
  expect(form.nextElementSibling).toBe(setAlert);
  expect(setAlert.nextElementSibling).toBe(row());
  await waitFor(() => expect(scrolled).toEqual([setAlert]));

  fireEvent.click(screen.getByRole('button', { name: 'Check now' }));
  await waitFor(() => expect(screen.getByRole('alert')).toHaveTextContent('The help center domain may be checked 10 times an hour. Try again later.'));
  const checkAlert = screen.getByRole('alert');
  expect(row().nextElementSibling).toBe(checkAlert);
  await waitFor(() => expect(scrolled).toEqual([setAlert, checkAlert]));
  expect(screen.getAllByRole('alert')).toHaveLength(1);

  fireEvent.click(screen.getByRole('button', { name: 'Remove domain' }));
  expect(screen.queryByRole('alert')).not.toBeInTheDocument();
  fireEvent.click(within(screen.getByRole('group', { name: 'Remove the custom domain?' })).getByRole('button', { name: 'Remove' }));
  await waitFor(() => expect(screen.getByRole('alert')).toHaveTextContent('The settings action failed. Try again.'));
  expect(row().nextElementSibling).toBe(screen.getByRole('alert'));
  await waitFor(() => expect(scrolled).toHaveLength(3));
  expect(scrolled[2]).toBe(screen.getByRole('alert'));
});

test('a person who moved the focus while Check now ran keeps it there when the check settles', async () => {
  watchScrolls();
  serve({
    'GET /api/v1/help-center/domain': () => json(200, pending),
    'POST /api/v1/help-center/domain/check': () => json(200, active),
  });
  open(true);
  fireEvent.click(await screen.findByRole('button', { name: 'Check now' }));
  const input = screen.getByRole('textbox', { name: 'Host name' });
  input.focus();
  expect(await screen.findByText('The help center is served on help.acme.example.')).toBeInTheDocument();
  await waitFor(() => expect(Element.prototype.scrollIntoView).toHaveBeenCalledTimes(1));
  expect(input).toHaveFocus();
});
