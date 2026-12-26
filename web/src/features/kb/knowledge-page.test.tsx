import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, expect, test, vi } from 'vitest';
import { KnowledgeRoute } from './knowledge-page';
import { PermissionsContext } from '../../lib/permissions-context';
import type { KnowledgeSearch } from './knowledge-page';
import { collection, collections, ids, json, me, refusal, serve, summary, withoutVotes } from './kb.test.fixture';

const navigate = vi.hoisted(() => vi.fn());
vi.mock('@tanstack/react-router', () => ({ useNavigate: () => navigate }));
afterEach(() => { navigate.mockReset(); vi.unstubAllGlobals(); vi.useRealTimers(); });

function open(search: KnowledgeSearch = {}) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const view = render(<QueryClientProvider client={client}><KnowledgeRoute search={search} /></QueryClientProvider>);
  return (next: KnowledgeSearch) => view.rerender(<QueryClientProvider client={client}><KnowledgeRoute search={next} /></QueryClientProvider>);
}

const base = {
  'GET /api/v1/auth/me': () => json(200, me),
  'GET /api/v1/kb/collections': () => json(200, { items: collections }),
  'GET /api/v1/kb/articles': () => json(200, { items: [summary(1, 'Reset your password', 'published'), summary(2, 'Add a teammate')], next_cursor: null }),
};

test('collections nest, and choosing one lists only its articles', async () => {
  const calls = serve(base);
  const show = open();
  const tree = await screen.findByRole('navigation', { name: 'Collections' });
  const guides = (await within(tree).findByRole('link', { name: /^Guides/ })).closest('li')!;
  const setup = within(guides).getByRole('link', { name: /^Setup/ }).closest('li')!;
  expect(within(setup).getByRole('link', { name: 'Email, 0 articles' })).toBeInTheDocument();
  expect(within(tree).getByRole('link', { name: 'All articles' })).toHaveAttribute('aria-current', 'page');
  expect(await screen.findByRole('link', { name: /Reset your password/ })).toHaveTextContent('Published');
  expect(within(tree).getByRole('link', { name: 'Setup, 2 articles' })).toHaveAttribute('href', `/knowledge?collection=${ids.setup}`);
  show({ collection: ids.setup });
  await waitFor(() => expect(calls.some((call) => call.path === '/api/v1/kb/articles' && call.search.get('collection_id') === ids.setup)).toBe(true));
  expect(within(tree).getByRole('link', { name: 'Setup, 2 articles' })).toHaveAttribute('aria-current', 'page');
  expect(screen.getByRole('button', { name: 'Add a collection inside Setup' })).toBeInTheDocument();
  show({ collection: ids.deep });
  expect(await screen.findByRole('button', { name: 'Add a collection inside Email' })).toBeInTheDocument();
});

test('a collection six levels deep takes no collection inside it', async () => {
  const levels = ['44444444-0000-4000-8000-000000000004', '55555555-0000-4000-8000-000000000005', '66666666-0000-4000-8000-000000000006'];
  const deeper = [collection(levels[0], 'Gmail', ids.deep), collection(levels[1], 'Filters', levels[0]), collection(levels[2], 'Labels', levels[1])];
  serve({ ...base, 'GET /api/v1/kb/collections': () => json(200, { items: [...collections, ...deeper] }) });
  open({ collection: levels[1] });
  expect(await screen.findByRole('button', { name: 'Add a collection inside Filters' })).toBeInTheDocument();
  cleanup();
  open({ collection: levels[2] });
  expect(await screen.findByText('Collections go six levels deep.')).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Add a collection inside Labels' })).not.toBeInTheDocument();
});

test('the search goes to the address a moment after typing stops, and asks the server with it', async () => {
  const calls = serve(base);
  const show = open();
  const box = await screen.findByRole('searchbox', { name: 'Search articles' });
  fireEvent.change(box, { target: { value: 'pass' } });
  fireEvent.change(box, { target: { value: 'password' } });
  await waitFor(() => expect(navigate).toHaveBeenCalledWith({ to: '/knowledge', search: { q: 'password' }, replace: true }));
  expect(navigate).toHaveBeenCalledTimes(1);
  // A status picked while the search waited keeps it.
  fireEvent.change(box, { target: { value: 'reset' } });
  show({ q: 'password', status: 'draft' });
  await waitFor(() => expect(navigate).toHaveBeenLastCalledWith({ to: '/knowledge', search: { q: 'reset', status: 'draft' }, replace: true }));
  await waitFor(() => expect(calls.some((call) => call.search.get('q') === 'password' && call.search.get('status') === 'draft')).toBe(true));
});

test('a workspace without collections is asked for one first, and the new one opens', async () => {
  const created = collection(ids.billing, 'Billing', null);
  const calls = serve({ ...base, 'GET /api/v1/kb/collections': () => json(200, { items: [] }), 'POST /api/v1/kb/collections': () => json(201, created) });
  open();
  expect(await screen.findByText(/Start with a collection/)).toBeInTheDocument();
  expect(screen.queryByRole('link', { name: 'New article' })).not.toBeInTheDocument();
  const form = screen.getByRole('form', { name: 'New collection' });
  fireEvent.change(within(form).getByRole('textbox', { name: 'Name' }), { target: { value: 'Billing' } });
  fireEvent.click(within(form).getByRole('button', { name: 'Create collection' }));
  await waitFor(() => expect(navigate).toHaveBeenCalledWith({ to: '/knowledge', search: { collection: ids.billing }, replace: false }));
  expect(calls.find((call) => call.method === 'POST')?.body).toEqual({ name: 'Billing', parent_id: null });
});

test('with no collection yet, Cancel closes the new collection form and New collection opens and closes it again', async () => {
  serve({ ...base, 'GET /api/v1/kb/collections': () => json(200, { items: [] }) });
  open();
  const form = await screen.findByRole('form', { name: 'New collection' });
  const toggle = screen.getByRole('button', { name: 'New collection' });
  fireEvent.click(within(form).getByRole('button', { name: 'Cancel' }));
  expect(screen.queryByRole('form', { name: 'New collection' })).not.toBeInTheDocument();
  expect(screen.getByText(/Start with a collection/)).toBeInTheDocument();
  expect(toggle).toHaveAttribute('aria-expanded', 'false');
  fireEvent.click(toggle);
  expect(screen.getByRole('form', { name: 'New collection' })).toBeInTheDocument();
  expect(toggle).toHaveAttribute('aria-expanded', 'true');
  fireEvent.click(toggle);
  expect(screen.queryByRole('form', { name: 'New collection' })).not.toBeInTheDocument();
  expect(toggle).toHaveAttribute('aria-expanded', 'false');
});

test.each([['left alone', false], ['cancelled', true]])('the new collection form that opened by itself and was %s is gone once collections exist', async (_name, cancels) => {
  let present: typeof collections = [];
  serve({ ...base, 'GET /api/v1/kb/collections': () => json(200, { items: present }) });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const visit = () => render(<QueryClientProvider client={client}><KnowledgeRoute search={{}} /></QueryClientProvider>);
  const first = visit();
  const form = await screen.findByRole('form', { name: 'New collection' });
  if (cancels) fireEvent.click(within(form).getByRole('button', { name: 'Cancel' }));
  first.unmount();
  // An import fills the knowledge base meanwhile; the page opens again on the empty list it still holds.
  present = collections;
  visit();
  expect(await screen.findByRole('link', { name: /^Guides/ })).toBeInTheDocument();
  expect(screen.queryByRole('form', { name: 'New collection' })).not.toBeInTheDocument();
});

test('the new collection form nobody touched goes away when a refetch brings collections', async () => {
  let present: typeof collections = [];
  serve({ ...base, 'GET /api/v1/kb/collections': () => json(200, { items: present }) });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}><KnowledgeRoute search={{}} /></QueryClientProvider>);
  await screen.findByRole('form', { name: 'New collection' });
  present = collections;
  await client.invalidateQueries({ queryKey: ['kb-collections'] });
  expect(await screen.findByRole('link', { name: /^Guides/ })).toBeInTheDocument();
  expect(screen.queryByRole('form', { name: 'New collection' })).not.toBeInTheDocument();
});

test('a person who may only read is not offered the new collection form when there is no collection', async () => {
  serve({ ...base, 'GET /api/v1/kb/collections': () => json(200, { items: [] }) });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}><PermissionsContext.Provider value={['kb_articles:read']}><KnowledgeRoute search={{}} /></PermissionsContext.Provider></QueryClientProvider>);
  expect(await screen.findByText('No collections yet.')).toBeInTheDocument();
  expect(screen.queryByRole('form', { name: 'New collection' })).not.toBeInTheDocument();
});

test('a new collection is asked where it goes only once there is a collection to put it in', async () => {
  serve({ ...base, 'GET /api/v1/kb/collections': () => json(200, { items: [] }) });
  open();
  const first = await screen.findByRole('form', { name: 'New collection' });
  expect(within(first).queryByRole('combobox', { name: 'Inside' })).not.toBeInTheDocument();
  // The form that opens on its own is the one New collection opens, so the button says it is open.
  expect(screen.getByRole('button', { name: 'New collection' })).toHaveAttribute('aria-expanded', 'true');
});

test('a new collection in a workspace with collections can go inside one of them', async () => {
  serve(base);
  open();
  fireEvent.click((await screen.findAllByRole('button', { name: 'New collection' }))[0]);
  const form = screen.getByRole('form', { name: 'New collection' });
  expect(within(within(form).getByRole('combobox', { name: 'Inside' })).getAllByRole('option').map((option) => option.textContent)).toEqual(['Top level', 'Guides', '\u2003Setup', '\u2003\u2003Email', 'Billing']);
});

test('changing a collection\'s address name warns that its old help center addresses stop working', async () => {
  const calls = serve({ ...base, 'PATCH /api/v1/kb/collections/22222222-2222-4222-8222-222222222222': () => json(200, collections[1]) });
  open({ collection: ids.setup });
  fireEvent.click(await screen.findByRole('button', { name: 'Edit Setup' }));
  const form = screen.getByRole('form', { name: 'Edit Setup' });
  expect(within(form).queryByRole('note')).not.toBeInTheDocument();
  fireEvent.change(within(form).getByRole('textbox', { name: 'Address name' }), { target: { value: 'getting-started' } });
  expect(within(form).getByRole('note')).toHaveTextContent('Old addresses are not redirected');
  // Setup may move to the top or into another collection, never into itself or a collection inside it.
  expect(within(within(form).getByRole('combobox', { name: 'Inside' })).getAllByRole('option').map((option) => option.textContent)).toEqual(['Top level', 'Guides', 'Billing']);
  fireEvent.click(within(form).getByRole('button', { name: 'Save collection' }));
  await waitFor(() => expect(calls.find((call) => call.method === 'PATCH')?.body).toEqual({ updated_at: collections[1].updated_at, slug: 'getting-started' }));
});

test('a collection that still holds articles is not deleted, and the reason is shown', async () => {
  serve({ ...base, 'DELETE /api/v1/kb/collections/22222222-2222-4222-8222-222222222222': () => refusal(409, 'collection_not_empty', 'Move or delete its articles first.') });
  open({ collection: ids.setup });
  fireEvent.click(await screen.findByRole('button', { name: 'Delete Setup' }));
  fireEvent.click(screen.getByRole('button', { name: 'Move to trash' }));
  expect(await screen.findByRole('alert')).toHaveTextContent('Move or delete its articles first.');
  expect(navigate).not.toHaveBeenCalled();
});

test('the trash restores an article with the version it shows', async () => {
  const trashed = { ...withoutVotes(summary(9, 'Old pricing')), deleted_at: '2026-10-10T00:00:00Z', deleted_by: { agent_id: null, name: 'Ada' }, purges_at: '2026-11-09T00:00:00Z' };
  const calls = serve({ ...base,
    'GET /api/v1/kb/articles/trash': () => json(200, { items: [trashed], next_cursor: null }),
    'GET /api/v1/kb/collections/trash': () => json(200, { items: [] }),
    'POST /api/v1/kb/articles/00000000-0000-4000-8000-000000000009/restore': () => json(200, { ...trashed, body_md: '', has_source_html: false, translations: [], deleted_at: null, ai_exclusion: null }) });
  open();
  fireEvent.click(await screen.findByRole('button', { name: 'Trash' }));
  const panel = await screen.findByRole('region', { name: 'Deleted articles' });
  expect(await screen.findByText('No deleted collections.')).toBeInTheDocument();
  fireEvent.click(await within(panel).findByRole('button', { name: 'Restore Old pricing' }));
  await waitFor(() => expect(calls.find((call) => call.path.endsWith('/restore'))?.body).toEqual({ updated_at: trashed.updated_at }));
});

test('while the help center is off, the page says published articles are not public, and how to turn it on', async () => {
  serve({ ...base, 'GET /api/v1/help-center': () => json(200, { enabled: false, title: '', locale: 'en', require_approval: false, content_version: 1, updated_at: null, show_tags: false, show_author: false, request_form: false, request_suggestions: true, feedback_conversations: false, url: 'https://desk.example.com/help/acme' }) });
  open();
  expect((await screen.findByText('The help center is off.')).closest('[role="status"]')).toHaveTextContent('only agents can read them');
  expect(screen.getByRole('link', { name: 'Turn on in Settings' })).toHaveAttribute('href', '/knowledge/settings#help-center-heading');
  const row = (await screen.findByRole('link', { name: /Reset your password/ })).closest('li')!;
  expect(row).toHaveTextContent('not public: help center off');
  expect(within(row).queryByRole('link', { name: 'Open Reset your password on the help center' })).not.toBeInTheDocument();
  expect((await screen.findByRole('link', { name: /Add a teammate/ })).closest('li')).toHaveTextContent('agents only');
});

test('while the help center is on, a published article opens on its public page', async () => {
  serve({ ...base, 'GET /api/v1/help-center': () => json(200, { enabled: true, title: '', locale: 'en', require_approval: false, content_version: 1, updated_at: null, show_tags: false, show_author: false, request_form: false, request_suggestions: true, feedback_conversations: false, url: 'https://desk.example.com/help/acme' }) });
  open();
  const link = await screen.findByRole('link', { name: 'Open Reset your password on the help center' });
  // Opened from the app, the help center knows it is the team's preview and does not count it as a view.
  const url = new URL(summary(1, 'Reset your password', 'published').url);
  url.searchParams.set('colliedesk_team', '1');
  expect(link).toHaveAttribute('href', url.toString());
  expect(link).toHaveAttribute('rel', 'noopener');
  expect(screen.queryByText('The help center is off.')).not.toBeInTheDocument();
});

test('a collection lists its articles in their order, and the buttons send a new one', async () => {
  const [reset, teammate] = [summary(1, 'Reset your password', 'published'), summary(2, 'Add a teammate')];
  const sent: { article_ids: string[] }[] = [];
  let listed = [reset, teammate];
  serve({
    ...base,
    'GET /api/v1/kb/articles': () => json(200, { items: listed, next_cursor: null }),
    'PUT /api/v1/kb/order': (call) => {
      const body = call.body as { article_ids: string[] };
      sent.push(body);
      if (body.article_ids.length) listed = body.article_ids.map((id) => [reset, teammate].find((item) => item.id === id)!);
      return json(200, body);
    },
  });
  const show = open({ collection: ids.setup });
  fireEvent.click(await screen.findByRole('button', { name: 'Move Reset your password down' }));
  // Setup holds Email too: the order names everything directly in it.
  await waitFor(() => expect(sent).toEqual([{ parent_id: ids.setup, collection_ids: [ids.deep], article_ids: [teammate.id, reset.id] }]));
  expect(await screen.findByText('Moved Reset your password to place 2 of 2.')).toHaveAttribute('aria-live', 'polite');
  expect(await screen.findByRole('button', { name: 'Move Reset your password up' })).toHaveFocus();
  expect(screen.queryByRole('button', { name: 'Move Reset your password down' })).not.toBeInTheDocument();
  // The collection itself moves among the collections beside it; Setup has none.
  expect(screen.queryByRole('button', { name: 'Move Setup up' })).not.toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Move Setup down' })).not.toBeInTheDocument();
  show({ collection: ids.billing });
  fireEvent.click(await screen.findByRole('button', { name: 'Move Billing up' }));
  await waitFor(() => expect(sent).toHaveLength(2));
  expect(sent[1]).toEqual({ parent_id: null, collection_ids: [ids.billing, ids.guides], article_ids: [] });
  // A filtered or searched list is not the whole order, and All articles has none: no buttons there.
  show({ collection: ids.setup, status: 'draft' });
  await screen.findByRole('heading', { name: 'Setup' });
  expect(screen.queryByRole('button', { name: /^Move Reset your password/ })).not.toBeInTheDocument();
  show({});
  await screen.findByRole('link', { name: /Reset your password/ });
  expect(screen.queryByRole('button', { name: /^Move / })).not.toBeInTheDocument();
});

const titled = (n: number, collectionId: string) => ({ ...summary(n, `Article ${n}`), collection_id: collectionId });

test('moving a collection sends its parent\'s articles read in full, in one request', async () => {
  const phone = '99999999-9999-4999-8999-999999999999';
  const tree = [collection(ids.guides, 'Guides', null, 0), collection(ids.setup, 'Setup', ids.guides, 3), collection(ids.deep, 'Email', ids.setup), collection(phone, 'Phone', ids.setup)];
  const [first, second, third] = [1, 2, 3].map((n) => titled(n, ids.setup));
  const sent: unknown[] = [];
  serve({
    ...base,
    'GET /api/v1/kb/collections': () => json(200, { items: tree }),
    // Setup's articles come in two pages: the order must name all three.
    'GET /api/v1/kb/articles': (call) => call.search.get('collection_id') !== ids.setup ? json(200, { items: [], next_cursor: null })
      : call.search.get('cursor') === 'next' ? json(200, { items: [third], next_cursor: null }) : json(200, { items: [first, second], next_cursor: 'next' }),
    'PUT /api/v1/kb/order': (call) => { sent.push(call.body); return json(200, call.body); },
  });
  open({ collection: ids.deep });
  fireEvent.click(await screen.findByRole('button', { name: 'Move Email down' }));
  expect(await screen.findByText('Moved Email to place 2 of 2.')).toBeInTheDocument();
  expect(sent).toEqual([{ parent_id: ids.setup, collection_ids: [phone, ids.deep], article_ids: [first.id, second.id, third.id] }]);
});

test('a row moved down past the loaded page is loaded and keeps the focus', async () => {
  const rows = [1, 2, 3].map((n) => titled(n, ids.setup));
  let order = rows.map((row) => row.id);
  const sent: unknown[] = [];
  const byId = (id: string) => rows.find((row) => row.id === id)!;
  serve({
    ...base,
    // Two rows a page, as 50 are on the real one; limit=200 reads the whole collection.
    'GET /api/v1/kb/articles': (call) => {
      if (call.search.get('limit') === '200') return json(200, { items: order.map(byId), next_cursor: null });
      return call.search.get('cursor') === 'next' ? json(200, { items: order.slice(2).map(byId), next_cursor: null })
        : json(200, { items: order.slice(0, 2).map(byId), next_cursor: 'next' });
    },
    'PUT /api/v1/kb/order': (call) => {
      sent.push(call.body);
      order = (call.body as { article_ids: string[] }).article_ids;
      return json(200, call.body);
    },
  });
  open({ collection: ids.setup });
  const down = await screen.findByRole('button', { name: 'Move Article 2 down' });
  down.focus();
  fireEvent.click(down);
  expect(await screen.findByText('Moved Article 2 to place 3 of 3.')).toBeInTheDocument();
  expect(sent).toEqual([{ parent_id: ids.setup, collection_ids: [ids.deep], article_ids: [rows[0].id, rows[2].id, rows[1].id] }]);
  await waitFor(() => expect(screen.getByRole('button', { name: 'Move Article 2 up' })).toHaveFocus());
});

// Every page shows its title (design.md: IBM Plex Serif page titles); the Knowledge page hid its h1.
test('the Knowledge page shows its title, not only to screen readers', async () => {
  serve(base);
  open();
  const title = await screen.findByRole('heading', { level: 1, name: 'Knowledge base' });
  expect(title).not.toHaveClass('sr-only');
  expect(title).toHaveClass('kb-page-title');
});

// A role that may read articles and nothing else is offered no way to make one, no Media tab, and the page
// does not ask about the help center it may not read.
test('a role that only reads articles sees them, with nothing to create and no Media tab', async () => {
  const calls = serve(base);
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}><PermissionsContext.Provider value={['kb_articles:read']}><KnowledgeRoute search={{}} /></PermissionsContext.Provider></QueryClientProvider>);
  await screen.findByRole('navigation', { name: 'Collections' });
  expect(screen.queryByRole('link', { name: /New article/ })).not.toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'New collection' })).not.toBeInTheDocument();
  expect(screen.queryByRole('link', { name: 'Media' })).not.toBeInTheDocument();
  expect(calls.map((call) => call.path)).not.toContain('/api/v1/help-center');
});

// Each row keeps one short line; the how and why sit in the tip next to it.
test('a workspace without collections is asked for one in one line, with examples in a tip', async () => {
  serve({ ...base, 'GET /api/v1/kb/collections': () => json(200, { items: [] }) });
  open();
  const line = (await screen.findByText(/^Start with a collection\./)).closest('p') as HTMLElement;
  expect(line).toHaveTextContent('Start with a collection. Every article belongs to one.');
  expect(within(line).getByRole('button', { name: 'About Collections' })).toHaveAccessibleDescription('For example "Getting started" or "Billing".');
});

test('a collection\'s address name asks for its shape in one line, and where it comes from in a tip', async () => {
  serve(base);
  open({ collection: ids.setup });
  fireEvent.click(await screen.findByRole('button', { name: 'Edit Setup' }));
  const field = within(screen.getByRole('form', { name: 'Edit Setup' })).getByRole('textbox', { name: 'Address name' }).closest('.field') as HTMLElement;
  expect(field).toHaveTextContent('Lowercase letters, digits and hyphens.');
  expect(within(field).getByRole('button', { name: 'About Address name' })).toHaveAccessibleDescription('Made from the name when left empty.');
});

test('the trash says when an item goes for good in one line and keeps the rest in a tip; each list says how long it holds its items', async () => {
  serve({ ...base,
    'GET /api/v1/kb/articles/trash': () => json(200, { items: [], next_cursor: null }),
    'GET /api/v1/kb/collections/trash': () => json(200, { items: [] }),
    'GET /api/v1/kb/translations/trash': () => json(200, { items: [], next_cursor: null }) });
  open();
  fireEvent.click(await screen.findByRole('button', { name: 'Trash' }));
  const dialog = await screen.findByRole('dialog', { name: 'Trash' });
  expect(dialog).toHaveTextContent('After 30 days an item is deleted for good.');
  expect(within(dialog).getByRole('button', { name: 'About the trash' })).toHaveAccessibleDescription(
    'It goes with its history. Deleted articles count toward the 2,000 articles of a workspace until then. Restore a collection before the articles that were in it. A translation is restored with its history.');
  expect(within(dialog).getByRole('region', { name: 'Deleted articles' })).toHaveTextContent('Deleted articles stay here for 30 days.');
  expect(within(dialog).getByRole('region', { name: 'Deleted collections' })).toHaveTextContent('Deleted collections stay here for 30 days.');
  expect(within(dialog).getByRole('region', { name: 'Translations' })).toHaveTextContent('Deleted translations stay here for 30 days.');
});

test('restoring an article whose collection is in the trash shows the server\'s reason, not a general failure', async () => {
  const trashed = { ...withoutVotes(summary(9, 'Old pricing')), deleted_at: '2026-10-10T00:00:00Z', deleted_by: { agent_id: null, name: 'Ada' }, purges_at: '2026-11-09T00:00:00Z' };
  serve({ ...base,
    'GET /api/v1/kb/articles/trash': () => json(200, { items: [trashed], next_cursor: null }),
    'GET /api/v1/kb/collections/trash': () => json(200, { items: [] }),
    'GET /api/v1/kb/translations/trash': () => json(200, { items: [], next_cursor: null }),
    'POST /api/v1/kb/articles/00000000-0000-4000-8000-000000000009/restore': () => refusal(409, 'collection_in_trash', 'The article\'s collection is in the trash; restore it first.') });
  open();
  fireEvent.click(await screen.findByRole('button', { name: 'Trash' }));
  const panel = await screen.findByRole('region', { name: 'Deleted articles' });
  fireEvent.click(await within(panel).findByRole('button', { name: 'Restore Old pricing' }));
  expect(await within(panel).findByRole('alert')).toHaveTextContent('The article\'s collection is in the trash; restore it first.');
});

test('deleting the last collection leaves the new collection form open, as in a knowledge base that never had one', async () => {
  const only = collection(ids.billing, 'Billing', null);
  let left = [only];
  serve({ ...base, 'GET /api/v1/kb/collections': () => json(200, { items: left }),
    [`DELETE /api/v1/kb/collections/${ids.billing}`]: () => { left = []; return new Response(null, { status: 204 }); } });
  const show = open({ collection: ids.billing });
  fireEvent.click(await screen.findByRole('button', { name: 'Delete Billing' }));
  fireEvent.click(screen.getByRole('button', { name: 'Move to trash' }));
  await waitFor(() => expect(navigate).toHaveBeenCalledWith({ to: '/knowledge', search: { collection: undefined }, replace: false }));
  show({});
  expect(await screen.findByRole('form', { name: 'New collection' })).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'New collection' })).toHaveAttribute('aria-expanded', 'true');
});

test('a collection restored from the trash leaves the new collection form as the person left it', async () => {
  const trashed = { ...collection(ids.billing, 'Billing', null), deleted_at: '2026-10-10T00:00:00Z', deleted_by: { agent_id: null, name: 'Ada' }, purges_at: '2026-11-09T00:00:00Z' };
  let present: ReturnType<typeof collection>[] = [];
  serve({ ...base, 'GET /api/v1/kb/collections': () => json(200, { items: present }),
    'GET /api/v1/kb/articles/trash': () => json(200, { items: [], next_cursor: null }),
    'GET /api/v1/kb/collections/trash': () => json(200, { items: present.length ? [] : [trashed] }),
    'GET /api/v1/kb/translations/trash': () => json(200, { items: [], next_cursor: null }),
    [`POST /api/v1/kb/collections/${ids.billing}/restore`]: () => { present = [collection(ids.billing, 'Billing', null)]; return json(200, present[0]); } });
  open();
  const form = await screen.findByRole('form', { name: 'New collection' });
  fireEvent.change(within(form).getByRole('textbox', { name: 'Name' }), { target: { value: 'Shipping' } });
  fireEvent.click(screen.getByRole('button', { name: 'Trash' }));
  const panel = await screen.findByRole('region', { name: 'Deleted collections' });
  fireEvent.click(await within(panel).findByRole('button', { name: 'Restore Billing' }));
  const tree = screen.getByRole('navigation', { name: 'Collections' });
  expect(await within(tree).findByRole('link', { name: /^Billing/ })).toBeInTheDocument();
  expect(within(screen.getByRole('form', { name: 'New collection' })).getByRole('textbox', { name: 'Name' })).toHaveValue('Shipping');
});

test('restoring a collection whose parent is in the trash shows the server\'s reason, not a general failure', async () => {
  const trashed = { ...collection(ids.billing, 'Billing', ids.guides), deleted_at: '2026-10-10T00:00:00Z', deleted_by: { agent_id: null, name: 'Ada' }, purges_at: '2026-11-09T00:00:00Z' };
  serve({ ...base,
    'GET /api/v1/kb/articles/trash': () => json(200, { items: [], next_cursor: null }),
    'GET /api/v1/kb/collections/trash': () => json(200, { items: [trashed] }),
    'GET /api/v1/kb/translations/trash': () => json(200, { items: [], next_cursor: null }),
    [`POST /api/v1/kb/collections/${ids.billing}/restore`]: () => refusal(409, 'parent_in_trash', 'The parent collection is in the trash; restore it first.') });
  open();
  fireEvent.click(await screen.findByRole('button', { name: 'Trash' }));
  const panel = await screen.findByRole('region', { name: 'Deleted collections' });
  fireEvent.click(await within(panel).findByRole('button', { name: 'Restore Billing' }));
  expect(await within(panel).findByRole('alert')).toHaveTextContent('The parent collection is in the trash; restore it first.');
});

test('a published article with unpublished changes says so in the list, and the list can keep only those', async () => {
  const changed = { ...summary(1, 'Reset your password', 'published'), has_draft: true };
  const calls = serve({ ...base, 'GET /api/v1/kb/articles': () => json(200, { items: [changed, summary(2, 'Add a teammate', 'published')], next_cursor: null }) });
  const show = open({ collection: ids.setup });
  expect(await screen.findByRole('link', { name: /Reset your password/ })).toHaveTextContent('Unpublished changes');
  expect(screen.getByRole('link', { name: /Add a teammate/ })).not.toHaveTextContent('Unpublished changes');
  const filter = screen.getByRole('group', { name: 'Status' });
  fireEvent.click(within(filter).getByRole('radio', { name: 'Unpublished changes' }));
  expect(navigate).toHaveBeenLastCalledWith({ to: '/knowledge', search: { collection: ids.setup, status: undefined, has_draft: 'true' }, replace: false });
  show({ collection: ids.setup, has_draft: 'true' });
  await waitFor(() => expect(calls.some((call) => call.path === '/api/v1/kb/articles' && call.search.get('has_draft') === 'true')).toBe(true));
  expect(within(filter).getByRole('radio', { name: 'Unpublished changes' })).toBeChecked();
  expect(within(filter).getByRole('radio', { name: 'Published' })).not.toBeChecked();
  // A filtered list is not the whole order: no buttons to move rows.
  expect(screen.queryByRole('button', { name: /^Move Reset your password/ })).not.toBeInTheDocument();
  fireEvent.click(within(filter).getByRole('radio', { name: 'Published' }));
  expect(navigate).toHaveBeenLastCalledWith({ to: '/knowledge', search: { collection: ids.setup, status: 'published', has_draft: undefined }, replace: false });
});

test('collections that fail to load say so once with Try again, and a retry never drops the focus', async () => {
  let fails = true;
  serve({ ...base, 'GET /api/v1/kb/collections': async () => {
    // An answer takes a moment, as a server's does: the message is gone while the retry is on its way.
    await new Promise((done) => setTimeout(done, 20));
    return fails ? refusal(500, 'internal', 'Something went wrong') : json(200, { items: collections });
  } });
  open();
  const failed = 'The collections could not be loaded.';
  expect(await screen.findByRole('alert')).toHaveTextContent(`${failed} Try again`);
  const retry = () => screen.getByRole('button', { name: 'Try again' });

  // It fails again: the person is back on Try again, and the message still stands once.
  const first = retry();
  first.focus();
  fireEvent.click(first);
  await waitFor(() => expect(first).not.toBeInTheDocument());
  await waitFor(() => expect(retry()).toHaveFocus());
  expect(screen.getAllByText(failed, { exact: false })).toHaveLength(1);

  // It works: the message goes, and the focus is on the collections (jsdom has no width, so on the phone's picker).
  fails = false;
  fireEvent.click(retry());
  await waitFor(() => expect(screen.getByRole('combobox', { name: 'Collection' })).toHaveFocus());
  expect(screen.queryByText(failed, { exact: false })).not.toBeInTheDocument();
});

test('a retry that brings the collections leaves the focus where the person moved it meanwhile', async () => {
  let answer: () => Response | Promise<Response> = () => refusal(500, 'internal', 'Something went wrong');
  serve({ ...base, 'GET /api/v1/kb/collections': () => answer() });
  open();
  const retry = await screen.findByRole('button', { name: 'Try again' });
  let arrive!: (response: Response) => void;
  answer = () => new Promise((done) => { arrive = done; });
  retry.focus();
  fireEvent.click(retry);
  const box = screen.getByRole('searchbox', { name: 'Search articles' });
  box.focus();
  await waitFor(() => expect(arrive).toBeDefined());
  arrive(json(200, { items: collections }));
  expect(await screen.findByRole('combobox', { name: 'Collection' })).toBeInTheDocument();
  expect(box).toHaveFocus();
});

test('a retry that fails while the old collections are still listed is over: nothing done later moves the focus to Try again', async () => {
  let fails = false;
  let asked = 0;
  serve({ ...base, 'GET /api/v1/kb/collections': () => { asked += 1; return fails ? refusal(500, 'internal', 'Something went wrong') : json(200, { items: collections }); } });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const page = (search: KnowledgeSearch) => <QueryClientProvider client={client}><KnowledgeRoute search={search} /></QueryClientProvider>;
  const { rerender } = render(page({}));
  await screen.findByRole('combobox', { name: 'Collection' });
  fails = true;
  await act(async () => { await client.invalidateQueries({ queryKey: ['kb-collections'] }); });
  const retry = await screen.findByRole('button', { name: 'Try again' });
  retry.focus();
  fireEvent.click(retry);
  await waitFor(() => expect(asked).toBe(3));
  await waitFor(() => expect(client.isFetching({ queryKey: ['kb-collections'] })).toBe(0));
  // The person taps an empty part of the page, then the page changes for another reason.
  act(() => (document.activeElement as HTMLElement).blur());
  rerender(page({ status: 'published' }));
  await screen.findByRole('button', { name: 'Try again' });
  expect(document.body).toHaveFocus();
});
