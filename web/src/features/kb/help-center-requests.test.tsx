import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, expect, test, vi } from 'vitest';
import { PermissionsContext } from '../../lib/permissions-context';
import { HelpCenterSettings } from './help-center-card';
import { HelpCenterRequests } from './help-center-requests';
import { json, primaryCenter, serve } from './kb.test.fixture';

afterEach(() => vi.unstubAllGlobals());

const settings = { enabled: true, title: '', locale: 'en', require_approval: false, content_version: 3, updated_at: null, show_tags: false, show_author: false, request_form: false, request_suggestions: true,
  feedback_conversations: false, url: primaryCenter.url };
const centerPath = `/api/v1/help-centers/${primaryCenter.id}`;
const channelID = '12121212-1212-4121-8121-121212121212';
const channel = { id: channelID, type: 'help_center_request', name: 'Help center requests', enabled: true, status: { state: 'working', reason_code: null, message: null }, summary: '',
  capabilities: ['form'], held_count: 0, unsent_count: 0, last_inbound_at: null, help_center_id: primaryCenter.id, help_center_name: 'Acme help',
  created_at: '2026-12-17T00:00:00Z', updated_at: '2026-12-17T00:00:00Z' };
const waiting = (n: number) => ({
  id: `00000000-0000-4000-8000-${String(n).padStart(12, '0')}`, email: `visitor${n}@example.com`, subject: `Request ${n}`,
  created_at: '2026-12-15T09:00:00Z', expires_at: '2026-12-22T09:00:00Z', file_count: n === 1 ? 2 : 0,
});

function open(node: React.ReactNode, permissions?: string[]) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}>{permissions ? <PermissionsContext.Provider value={permissions}>{node}</PermissionsContext.Provider> : node}</QueryClientProvider>);
}

test('an admin turns Customer requests on from the primary card in one click: the primary is changed by id, and the two pages and the channel are linked', async () => {
  let on = false;
  const calls = serve({
    'GET /api/v1/help-center': () => json(200, { ...settings, request_form: on }),
    'GET /api/v1/help-centers': () => json(200, { help_centers: [{ ...primaryCenter, request_form: on }], limit: 20 }),
    [`PATCH ${centerPath}`]: (call) => { on = (call.body as { request_form: boolean }).request_form; return json(200, { ...primaryCenter, request_form: on }); },
    [`GET ${centerPath}/pending-requests`]: () => json(200, { count: 0, requests: [] }),
    'GET /api/v1/channels': () => json(200, { items: on ? [channel] : [], types: [] }),
  });
  open(<HelpCenterSettings canManage workspaceName="Acme" timezone="UTC" />);
  const box = await screen.findByRole('checkbox', { name: 'Show Submit a request and My requests' });
  expect(box).not.toBeChecked();
  expect(box).toHaveAccessibleDescription('Adds Submit a request and My requests to the help center. A request reaches the inbox once the customer confirms their email.');
  expect(screen.getByRole('heading', { name: 'Customer requests' })).toBeInTheDocument();
  fireEvent.click(box);
  await waitFor(() => expect(calls.find((call) => call.method === 'PATCH')?.body).toEqual({ request_form: true }));
  await waitFor(() => expect(screen.getByRole('checkbox', { name: 'Show Submit a request and My requests' })).toBeChecked());
  expect(await screen.findByRole('link', { name: 'Submit a request' })).toHaveAttribute('href', `${primaryCenter.url}/requests/new?colliedesk_team=1`);
  expect(screen.getByRole('link', { name: 'My requests' })).toHaveAttribute('href', `${primaryCenter.url}/requests?colliedesk_team=1`);
  expect(await screen.findByRole('link', { name: 'Help center requests' })).toHaveAttribute('href', `/settings/channels/${channelID}`);
  expect(await screen.findByText('No request is waiting for its email to be confirmed.')).toBeInTheDocument();
});

test('while the help center is off its two request pages answer a 404, so they are linked only once the card turns it on', async () => {
  let enabled = false;
  serve({
    'GET /api/v1/help-center': () => json(200, { ...settings, enabled, request_form: true }),
    'PUT /api/v1/help-center': (call) => { enabled = (call.body as { enabled: boolean }).enabled; return json(200, { ...settings, enabled, request_form: true }); },
    'GET /api/v1/help-centers': () => json(200, { help_centers: [{ ...primaryCenter, enabled, request_form: true }], limit: 20 }),
    [`GET ${centerPath}/pending-requests`]: () => json(200, { count: 0, requests: [] }),
    'GET /api/v1/channels': () => json(200, { items: [channel], types: [] }),
  });
  open(<HelpCenterSettings canManage workspaceName="Acme" timezone="UTC" />);
  expect(await screen.findByRole('link', { name: 'Help center requests' })).toBeInTheDocument();
  expect(screen.queryByRole('link', { name: 'Submit a request' })).not.toBeInTheDocument();
  expect(screen.queryByRole('link', { name: 'My requests' })).not.toBeInTheDocument();
  expect(screen.getByText('Turn the help center on to open its public page.')).toBeInTheDocument();
  fireEvent.click(screen.getByRole('checkbox', { name: 'Publish the help center' }));
  fireEvent.click(screen.getByRole('button', { name: 'Save help center' }));
  expect(await screen.findByRole('link', { name: 'Submit a request' })).toHaveAttribute('href', `${primaryCenter.url}/requests/new?colliedesk_team=1`);
  expect(screen.queryByText(/Turn the help center on/)).not.toBeInTheDocument();
});

test('a server that sends no email refuses it: the box goes back to off and says what is missing, with the guide', async () => {
  serve({
    [`PATCH ${centerPath}`]: () => json(409, { error: { code: 'request_form_needs_email', message: 'needs email' } }),
    [`GET ${centerPath}/pending-requests`]: () => json(200, { count: 0, requests: [] }),
  });
  open(<HelpCenterRequests center={primaryCenter} canManage timezone="UTC" />);
  fireEvent.click(screen.getByRole('checkbox', { name: 'Show Submit a request and My requests' }));
  const alert = await screen.findByRole('alert');
  expect(alert).toHaveTextContent('Customer requests need outgoing email, which this server cannot send yet.');
  expect(within(alert).getByRole('link', { name: 'Learn more' })).toHaveAttribute('href', 'https://github.com/colliedesk/colliedesk/blob/main/docs/self-host/email.md');
  expect(screen.getByRole('checkbox', { name: 'Show Submit a request and My requests' })).not.toBeChecked();
  expect(screen.queryByRole('link', { name: 'Submit a request' })).not.toBeInTheDocument();
});

test('the waiting requests show the newest 10, read-only, with when each expires and its files, and how many more', async () => {
  serve({ [`GET ${centerPath}/pending-requests`]: () => json(200, { count: 12, requests: Array.from({ length: 12 }, (_, i) => waiting(i + 1)) }) });
  open(<HelpCenterRequests center={{ ...primaryCenter, request_form: true }} canManage timezone="UTC" />);
  const list = await screen.findByRole('list', { name: 'Requests waiting for confirmation' });
  const rows = within(list).getAllByRole('listitem');
  expect(rows).toHaveLength(10);
  expect(rows[0]).toHaveTextContent('visitor1@example.com');
  expect(rows[0]).toHaveTextContent('Request 1');
  expect(rows[0]).toHaveTextContent(/Expires Dec 22( 2026)? · 2 files/);
  expect(rows[1]).toHaveTextContent(/Expires Dec 22( 2026)?$/);
  expect(within(list).queryByRole('button')).not.toBeInTheDocument();
  expect(screen.getByRole('heading', { name: 'Waiting for confirmation 12' })).toBeInTheDocument();
  expect(screen.getByText('And 2 more. Each one expires 7 days after it was sent.')).toBeInTheDocument();
});

test('a role without channels:update reads the state; one without contacts:read sees no addresses and asks for none', async () => {
  const calls = serve({ [`GET ${centerPath}/pending-requests`]: () => json(200, { count: 1, requests: [waiting(1)] }) });
  open(<HelpCenterRequests center={{ ...primaryCenter, request_form: true }} canManage timezone="UTC" />, ['help_center:read', 'help_center:update', 'contacts:read']);
  expect(screen.getByText('Customers can submit requests and see them in My requests.')).toBeInTheDocument();
  expect(screen.queryByRole('checkbox', { name: 'Show Submit a request and My requests' })).not.toBeInTheDocument();
  expect(await screen.findByText('visitor1@example.com')).toBeInTheDocument();
  vi.unstubAllGlobals();
  const quiet = serve({});
  open(<HelpCenterRequests center={{ ...primaryCenter, request_form: false, id: '99999999-9999-4999-8999-999999999993' }} canManage={false} timezone="UTC" />, ['help_center:read']);
  expect(screen.getByText('Customers can’t submit requests on the help center.')).toBeInTheDocument();
  expect(quiet.some((call) => call.path.endsWith('/pending-requests'))).toBe(false);
  expect(calls.filter((call) => call.path.endsWith('/pending-requests'))).toHaveLength(1);
});

test('turned off, requests still waiting stay listed until they expire', async () => {
  serve({ [`GET ${centerPath}/pending-requests`]: () => json(200, { count: 1, requests: [waiting(3)] }) });
  open(<HelpCenterRequests center={primaryCenter} canManage timezone="UTC" />);
  expect(await screen.findByText('visitor3@example.com')).toBeInTheDocument();
});

const suggestHelp = 'When a customer writes a request, up to 3 articles that may answer it show before it is sent. Customers who say one answered them count as requests avoided in Results.';

test('while requests are on, Suggest articles before a request is sent saves on the click, under the requests switch', async () => {
  let suggest = true;
  const calls = serve({
    'GET /api/v1/help-centers': () => json(200, { help_centers: [{ ...primaryCenter, request_form: true, request_suggestions: suggest }], limit: 20 }),
    [`PATCH ${centerPath}`]: (call) => { suggest = (call.body as { request_suggestions: boolean }).request_suggestions; return json(200, { ...primaryCenter, request_form: true, request_suggestions: suggest }); },
    [`GET ${centerPath}/pending-requests`]: () => json(200, { count: 0, requests: [] }),
    'GET /api/v1/channels': () => json(200, { items: [], types: [] }),
  });
  open(<HelpCenterRequests center={{ ...primaryCenter, request_form: true, request_suggestions: true }} canManage timezone="UTC" />);
  const box = screen.getByRole('checkbox', { name: 'Suggest articles before a request is sent' });
  expect(box).toBeChecked();
  expect(box).toHaveAccessibleDescription(suggestHelp);
  expect(box.closest('.field-nested')).not.toBeNull();
  fireEvent.click(box);
  await waitFor(() => expect(calls.find((call) => call.method === 'PATCH')?.body).toEqual({ request_suggestions: false }));
  expect(screen.queryByRole('alert')).toBeNull();
});

test('the suggestions switch is not there while requests are off, and a refusal says why and goes back', async () => {
  serve({
    [`PATCH ${centerPath}`]: () => json(422, { error: { code: 'invalid_request', message: 'The help center could not be changed.' } }),
    [`GET ${centerPath}/pending-requests`]: () => json(200, { count: 0, requests: [] }),
    'GET /api/v1/channels': () => json(200, { items: [], types: [] }),
  });
  open(<HelpCenterRequests center={{ ...primaryCenter, request_form: false }} canManage timezone="UTC" />);
  expect(screen.queryByRole('checkbox', { name: 'Suggest articles before a request is sent' })).toBeNull();
  cleanup();
  open(<HelpCenterRequests center={{ ...primaryCenter, request_form: true, request_suggestions: true }} canManage timezone="UTC" />);
  fireEvent.click(screen.getByRole('checkbox', { name: 'Suggest articles before a request is sent' }));
  expect(await screen.findByRole('alert')).toHaveTextContent('The help center could not be changed.');
  expect(screen.getByRole('checkbox', { name: 'Suggest articles before a request is sent' })).toBeChecked();
});

test('a role that changes the help center but not channels still switches suggestions', () => {
  serve({ [`GET ${centerPath}/pending-requests`]: () => json(200, { count: 0, requests: [] }) });
  open(<HelpCenterRequests center={{ ...primaryCenter, request_form: true, request_suggestions: false }} canManage timezone="UTC" />, ['help_center:read', 'help_center:update']);
  expect(screen.queryByRole('checkbox', { name: 'Show Submit a request and My requests' })).toBeNull();
  expect(screen.getByRole('checkbox', { name: 'Suggest articles before a request is sent' })).not.toBeChecked();
});
