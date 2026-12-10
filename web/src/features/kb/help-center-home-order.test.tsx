import { QueryClientProvider } from '@tanstack/react-query';
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, expect, test, vi } from 'vitest';
import { PermissionsContext } from '../../lib/permissions-context';
import { createQueryClient } from '../../query-client';
import { HelpCenterHomeOrderSection } from './help-center-home-order';
import { HelpCenterTarget } from './help-center-target';
import { collection, hardwareCenter, json, serve } from './kb.test.fixture';
import type { Call } from './kb.test.fixture';

afterEach(() => { cleanup(); vi.unstubAllGlobals(); });

const faq = '0a000000-0000-4000-8000-000000000001';
const returns = '0a000000-0000-4000-8000-000000000002';
const internal = '0a000000-0000-4000-8000-000000000003';
const onHardware = (id: string, name: string, count = 0) => ({ ...collection(id, name, null, count), help_center_ids: [hardwareCenter.id] });
const homeOf = (items: ReturnType<typeof onHardware>[]) => (call: Call) =>
  call.search.get('help_center_id') === hardwareCenter.id ? json(200, { items }) : json(404, { error: { code: 'not_found', message: 'Not found' } });

const withPublish = ['kb_articles:read', 'kb_articles:update', 'kb_articles:publish', 'help_center:update'];

function open(held: readonly string[] = withPublish) {
  const client = createQueryClient();
  render(<QueryClientProvider client={client}><PermissionsContext.Provider value={held}><HelpCenterTarget.Provider value={hardwareCenter.id}>
    <HelpCenterHomeOrderSection />
  </HelpCenterTarget.Provider></PermissionsContext.Provider></QueryClientProvider>);
  return client;
}

test('Home order lists the collections of this help center in its order, and a move is saved on it by id', async () => {
  let home = [onHardware(faq, 'FAQ', 3), onHardware(returns, 'Returns', 1), { ...onHardware(internal, 'Internal notes'), visibility: 'agents' as const, effective_visibility: 'agents' as const }];
  const calls = serve({
    'GET /api/v1/kb/collections': (call) => homeOf(home)(call),
    'PUT /api/v1/kb/order': (call) => {
      const ids = (call.body as { collection_ids: string[] }).collection_ids;
      home = ids.map((id) => home.find((row) => row.id === id)!);
      return json(200, call.body);
    },
  });
  open();
  const section = await screen.findByRole('region', { name: 'Home order' });
  expect(within(section).getByRole('heading', { name: /^Home order$/ })).toBeInTheDocument();
  const list = await within(section).findByRole('list', { name: 'Home order' });
  expect(within(list).getAllByRole('listitem').map((row) => within(row).getByRole('strong').textContent)).toEqual(['FAQ', 'Returns', 'Internal notes']);
  expect(within(list).getByText('Agents only')).toBeInTheDocument();
  expect(within(list).getByText('3 articles')).toBeInTheDocument();
  // The read names this help center; the full list of the knowledge base is never read here.
  expect(calls.filter((call) => call.path === '/api/v1/kb/collections').every((call) => call.search.get('help_center_id') === hardwareCenter.id)).toBe(true);
  // The first row cannot go up, the last cannot go down.
  expect(within(list).queryByRole('button', { name: 'Move FAQ up' })).not.toBeInTheDocument();
  expect(within(list).queryByRole('button', { name: 'Move Internal notes down' })).not.toBeInTheDocument();

  await act(async () => { fireEvent.click(within(list).getByRole('button', { name: 'Move FAQ down' })); });
  await waitFor(() => expect(within(list).getAllByRole('listitem').map((row) => within(row).getByRole('strong').textContent)).toEqual(['Returns', 'FAQ', 'Internal notes']));
  const saves = calls.filter((call) => call.method === 'PUT' && call.path === '/api/v1/kb/order');
  expect(saves).toHaveLength(1);
  expect(saves[0]!.body).toEqual({ parent_id: null, help_center_id: hardwareCenter.id, collection_ids: [returns, faq, internal], article_ids: [] });
  expect(screen.getByRole('status')).toHaveTextContent('Moved FAQ to place 2 of 3.');
});

test('a list gone stale is sent again with the server\'s ids, still on this help center', async () => {
  const added = '0a000000-0000-4000-8000-000000000004';
  const calls = serve({
    'GET /api/v1/kb/collections': homeOf([onHardware(faq, 'FAQ'), onHardware(returns, 'Returns')]),
    'PUT /api/v1/kb/order': (call) => {
      const sent = call.body as { collection_ids: string[] };
      return sent.collection_ids.length === 2
        ? json(409, { error: { code: 'order_stale', message: 'Something was added.', help_center_id: hardwareCenter.id, collection_ids: [faq, added, returns], article_ids: [] } })
        : json(200, call.body);
    },
  });
  open();
  const list = await screen.findByRole('list', { name: 'Home order' });
  await act(async () => { fireEvent.click(within(list).getByRole('button', { name: 'Move FAQ down' })); });
  await waitFor(() => expect(calls.filter((call) => call.method === 'PUT')).toHaveLength(2));
  const [first, second] = calls.filter((call) => call.method === 'PUT');
  expect((first!.body as { help_center_id: string }).help_center_id).toBe(hardwareCenter.id);
  expect(second!.body).toEqual({ parent_id: null, help_center_id: hardwareCenter.id, collection_ids: [added, faq, returns], article_ids: [] });
});

test('a move that fails says so under its row', async () => {
  serve({
    'GET /api/v1/kb/collections': homeOf([onHardware(faq, 'FAQ'), onHardware(returns, 'Returns')]),
    'PUT /api/v1/kb/order': () => json(500, { error: { code: 'internal', message: 'Boom' } }),
  });
  open();
  const list = await screen.findByRole('list', { name: 'Home order' });
  await act(async () => { fireEvent.click(within(list).getByRole('button', { name: 'Move Returns up' })); });
  const row = within(list).getAllByRole('listitem')[1]!;
  expect(await within(row).findByText('Could not be moved. Try again.')).toBeInTheDocument();
  expect(within(list).getAllByRole('listitem')[0]).not.toHaveTextContent('Could not be moved');
  expect(screen.getByRole('status')).toHaveTextContent('Returns could not be moved. Try again.');
});

test('with no collection shown yet, Home order says how to show one', async () => {
  serve({ 'GET /api/v1/kb/collections': homeOf([]) });
  open();
  const section = await screen.findByRole('region', { name: 'Home order' });
  expect(await within(section).findByText(/No collection is shown on this help center yet\./)).toBeInTheDocument();
  expect(within(section).getByRole('link', { name: 'Knowledge base' })).toHaveAttribute('href', '/knowledge');
  expect(within(section).queryByRole('list')).not.toBeInTheDocument();
});

test('without kb_articles:publish the order is read-only and the lock says why', async () => {
  serve({ 'GET /api/v1/kb/collections': homeOf([onHardware(faq, 'FAQ'), onHardware(returns, 'Returns')]) });
  open(['kb_articles:read', 'kb_articles:update', 'help_center:update']);
  const list = await screen.findByRole('list', { name: 'Home order' });
  expect(within(list).getAllByRole('listitem')).toHaveLength(2);
  expect(screen.queryByRole('button', { name: /^Move / })).not.toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Why Home order is locked' })).toHaveAccessibleDescription('Only a role that may publish articles changes it.');
});

test('one collection has nothing to move', async () => {
  serve({ 'GET /api/v1/kb/collections': homeOf([onHardware(faq, 'FAQ')]) });
  open();
  const list = await screen.findByRole('list', { name: 'Home order' });
  expect(within(list).getAllByRole('listitem')).toHaveLength(1);
  expect(screen.queryByRole('button', { name: /^Move / })).not.toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Why Home order is locked' })).not.toBeInTheDocument();
});

test('a home order that cannot be loaded says so and loads again on Try again', async () => {
  let fail = true;
  serve({ 'GET /api/v1/kb/collections': (call) => (fail ? json(500, { error: { code: 'internal', message: 'Boom' } }) : homeOf([onHardware(faq, 'FAQ')])(call)) });
  open();
  // The app retries a failed read once before it says so.
  expect(await screen.findByRole('alert', {}, { timeout: 5_000 })).toHaveTextContent('The home order could not be loaded.');
  fail = false;
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: 'Try again' })); });
  expect(await screen.findByRole('list', { name: 'Home order' })).toBeInTheDocument();
});

test('a row that left this help center meanwhile is said at the top, and the focus goes to the heading', async () => {
  let home = [onHardware(faq, 'FAQ'), onHardware(returns, 'Returns')];
  serve({
    'GET /api/v1/kb/collections': (call) => homeOf(home)(call),
    'PUT /api/v1/kb/order': () => {
      home = [onHardware(returns, 'Returns')];
      return json(409, { error: { code: 'order_stale', message: 'Something was removed.', help_center_id: hardwareCenter.id, collection_ids: [returns], article_ids: [] } });
    },
  });
  open();
  const section = await screen.findByRole('region', { name: 'Home order' });
  const list = await within(section).findByRole('list', { name: 'Home order' });
  await act(async () => { fireEvent.click(within(list).getByRole('button', { name: 'Move FAQ down' })); });
  expect(await within(section).findByText('FAQ is no longer in this list: someone else moved or deleted it.', { selector: 'p.error-copy' })).toBeInTheDocument();
  await waitFor(() => expect(within(list).getAllByRole('listitem')).toHaveLength(1));
  expect(within(section).queryByText('Could not be moved. Try again.')).not.toBeInTheDocument();
  expect(document.activeElement).toBe(within(section).getByRole('heading', { name: /^Home order$/ }));
});

test('a change in the knowledge base reads every help center\'s home order again', async () => {
  const { renderHook } = await import('@testing-library/react');
  const { useRefreshKB } = await import('./kb-refresh');
  const { homeOrderKey } = await import('./help-center-home-order');
  const client = createQueryClient();
  client.setQueryData(homeOrderKey(hardwareCenter.id), { items: [] });
  const { result } = renderHook(() => useRefreshKB(), { wrapper: ({ children }) => <QueryClientProvider client={client}>{children}</QueryClientProvider> });
  await act(async () => { await result.current(); });
  expect(client.getQueryState(homeOrderKey(hardwareCenter.id))?.isInvalidated).toBe(true);
});
