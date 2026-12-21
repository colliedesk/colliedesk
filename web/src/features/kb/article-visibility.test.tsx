import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, expect, test, vi } from 'vitest';
import { ArticleRoute } from './article-editor';
import { article, collections, hardwareCenter, ids, json, me, primaryCenter, refusal, serve, noStats } from './kb.test.fixture';

const navigate = vi.hoisted(() => vi.fn());
vi.mock('@tanstack/react-router', () => ({ useNavigate: () => navigate, useBlocker: vi.fn() }));
vi.mock('./editor/codemirror-editor', () => import('./editor/fake-editor.test.fixture'));
afterEach(() => { navigate.mockReset(); vi.unstubAllGlobals(); });

function open(props: { articleId?: string; collectionId?: string }) {
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><ArticleRoute {...props} /></QueryClientProvider>);
}

const path = `/api/v1/kb/articles/${ids.article}`;
const noVotes = { article_id: ids.article, helpful: 0, not_helpful: 0, imported: { helpful: 0, not_helpful: 0 }, votes: [], resets: [] };
const base = { 'GET /api/v1/auth/me': () => json(200, me), 'GET /api/v1/kb/collections': () => json(200, { items: collections }),
  [`GET ${path}/votes`]: () => json(200, noVotes), [`GET ${path}/stats`]: () => json(200, noStats) };

test('who can see this offers four choices with one line each, and a saved article applies the choice at once', async () => {
  const calls = serve({ ...base, [`GET ${path}`]: () => json(200, article({ status: 'published' })),
    [`PATCH ${path}`]: () => json(200, article({ status: 'published', visibility: 'agents', effective_visibility: 'agents', updated_at: '2026-10-03T00:00:00Z' })) });
  open({ articleId: ids.article });
  const box = await screen.findByRole('radiogroup', { name: 'Who can see this' });
  expect(within(box).getByRole('radio', { name: /^Everyone/ })).toBeChecked();
  expect(within(box).getByText('The help center, help chat and your team.')).toBeInTheDocument();
  expect(within(box).getByText('Help chat quotes it without a link. Never on the help center.')).toBeInTheDocument();
  expect(within(box).getByText('Only your team: reply suggestions and AI drafts, never linked.')).toBeInTheDocument();
  expect(within(box).getAllByRole('radio').map((radio) => (radio as HTMLInputElement).value)).toEqual(['everyone', 'signed_in', 'help_chat', 'agents']);
  fireEvent.click(within(box).getByRole('radio', { name: /^Agents only/ }));
  await waitFor(() => expect(calls.filter((call) => call.method === 'PATCH')).toHaveLength(1));
  expect(calls.find((call) => call.method === 'PATCH')?.body).toEqual({ updated_at: '2026-10-02T00:00:00Z', visibility: 'agents' });
  await waitFor(() => expect(within(box).getByRole('radio', { name: /^Agents only/ })).toBeChecked());
  expect(await screen.findByText('Only your team can see this article now.')).toBeInTheDocument();
});

test('an article a collection restricts says which collection does', async () => {
  serve({ ...base, [`GET ${path}`]: () => json(200, article({ visibility: 'everyone', effective_visibility: 'agents',
    visibility_from: { id: ids.setup, name: 'Internal', visibility: 'agents' } })) });
  open({ articleId: ids.article });
  const box = await screen.findByRole('radiogroup', { name: 'Who can see this' });
  expect(within(box).getByRole('radio', { name: /^Everyone/ })).toBeChecked();
  expect(within(box).getByText('Agents only because of Internal.')).toBeInTheDocument();
});

test('a raise the server refuses says why and keeps the choice as it was', async () => {
  const reason = '1 article would be shown to more people without an approved review: 55555555-5555-4555-8555-555555555555.';
  serve({ ...base, [`GET ${path}`]: () => json(200, article({ status: 'published', visibility: 'agents', effective_visibility: 'agents' })),
    [`PATCH ${path}`]: () => refusal(409, 'approval_required', reason) });
  open({ articleId: ids.article });
  const box = await screen.findByRole('radiogroup', { name: 'Who can see this' });
  fireEvent.click(within(box).getByRole('radio', { name: /^Everyone/ }));
  expect(await screen.findByRole('alert')).toHaveTextContent(reason);
  expect(within(box).getByRole('radio', { name: /^Agents only/ })).toBeChecked();
});

test('a new article is created with the choice it was given', async () => {
  const calls = serve({ ...base, 'POST /api/v1/kb/articles': () => json(201, article({ visibility: 'help_chat', effective_visibility: 'help_chat' })) });
  open({ collectionId: ids.setup });
  fireEvent.change(await screen.findByRole('textbox', { name: 'Title' }), { target: { value: 'Reset your password' } });
  fireEvent.click(within(screen.getByRole('radiogroup', { name: 'Who can see this' })).getByRole('radio', { name: /^Help chat only/ }));
  fireEvent.click(screen.getByRole('button', { name: 'Save draft' }));
  await waitFor(() => expect(calls.find((call) => call.method === 'POST')).toBeDefined());
  expect(calls.find((call) => call.method === 'POST')?.body).toEqual({ collection_id: ids.setup, title: 'Reset your password', body_md: '', status: 'draft', visibility: 'help_chat' });
});

const centers = () => json(200, { help_centers: [primaryCenter, hardwareCenter], limit: 20 });

test('signed-in customers is a choice with its own tip, outside the radio name, and a saved article applies it', async () => {
  serve({ ...base, 'GET /api/v1/help-centers': centers, [`GET ${path}`]: () => json(200, article({ status: 'published' })),
    [`PATCH ${path}`]: () => json(200, article({ status: 'published', visibility: 'signed_in', effective_visibility: 'signed_in', updated_at: '2026-10-03T00:00:00Z' })) });
  open({ articleId: ids.article });
  const box = await screen.findByRole('radiogroup', { name: 'Who can see this' });
  const radio = within(box).getByRole('radio', { name: 'Signed-in customers Help center pages for customers who sign in.' });
  expect(within(box).getByText('Help center pages for customers who sign in.')).toBeInTheDocument();
  const tip = within(box).getByRole('button', { name: 'About Signed-in customers' });
  expect(tip).toHaveAccessibleDescription('Customers who sign in to My requests with their email: anyone who has written to you or sent a request. Help chat and auto-answers never use it. Not for secrets: use Agents only for those.');
  fireEvent.click(tip);
  expect(within(box).getByRole('link', { name: 'Learn more' })).toHaveAttribute('href', 'https://colliedesk.com/docs/help-center-requests#articles-for-signed-in-customers');
  fireEvent.click(within(box).getByText('Signed-in customers'));
  await waitFor(() => expect(radio).toBeChecked());
  expect(await screen.findByText('Only signed-in customers can see this article now.')).toBeInTheDocument();
});

test('an article nobody can sign in to read says why and leads to the help center that can let them', async () => {
  const warning = 'Nobody can sign in to Hardware yet: turn on Customer requests.';
  serve({ ...base, 'GET /api/v1/help-centers': centers, [`GET ${path}`]: () => json(200, article({ visibility: 'signed_in', effective_visibility: 'signed_in',
    visibility_warning: warning, visibility_warning_help_center_id: hardwareCenter.id })) });
  open({ articleId: ids.article });
  const box = (await screen.findByRole('radiogroup', { name: 'Who can see this' })).closest('section')!;
  expect(within(box).getByText(warning)).toBeInTheDocument();
  expect(await within(box).findByRole('link', { name: 'Open Hardware settings' })).toHaveAttribute('href', `/knowledge/settings/help-centers/${hardwareCenter.id}#help-center-requests-heading`);
});

test('the warning for the primary help center leads to its card, and for several to the help center settings', async () => {
  const one = 'Nobody can sign in to Acme help yet: turn on Customer requests.';
  serve({ ...base, 'GET /api/v1/help-centers': centers, [`GET ${path}`]: () => json(200, article({ visibility: 'signed_in', effective_visibility: 'signed_in',
    visibility_warning: one, visibility_warning_help_center_id: primaryCenter.id })) });
  open({ articleId: ids.article });
  expect(await screen.findByRole('link', { name: 'Open Acme help settings' })).toHaveAttribute('href', '/knowledge/settings#help-center-requests-heading');
});

test('a primary help center without a name of its own is called by its title', async () => {
  serve({ ...base, 'GET /api/v1/help-centers': () => json(200, { help_centers: [{ ...primaryCenter, name: '', title: 'Acme Support' }], limit: 20 }),
    [`GET ${path}`]: () => json(200, article({ visibility: 'signed_in', effective_visibility: 'signed_in',
      visibility_warning: 'Nobody can sign in to Acme Support yet: turn on Customer requests.', visibility_warning_help_center_id: primaryCenter.id })) });
  open({ articleId: ids.article });
  expect(await screen.findByRole('link', { name: 'Open Acme Support settings' })).toHaveAttribute('href', '/knowledge/settings#help-center-requests-heading');
});

test('a warning about several help centers leads to the help center settings', async () => {
  const several = 'None of the help centers that show it let customers sign in yet: turn on Customer requests.';
  serve({ ...base, 'GET /api/v1/help-centers': centers, [`GET ${path}`]: () => json(200, article({ visibility: 'signed_in', effective_visibility: 'signed_in',
    visibility_warning: several, visibility_warning_help_center_id: null })) });
  open({ articleId: ids.article });
  expect(await screen.findByText(several)).toBeInTheDocument();
  expect(screen.getByRole('link', { name: 'Open help center settings' })).toHaveAttribute('href', '/knowledge/settings');
});

test('signed-in customers in a collection for help chat only is agents only, and the panel says what mixed', async () => {
  serve({ ...base, [`GET ${path}`]: () => json(200, article({ visibility: 'signed_in', effective_visibility: 'agents',
    visibility_from: { id: ids.setup, name: 'Returns', visibility: 'help_chat' } })) });
  open({ articleId: ids.article });
  const box = await screen.findByRole('radiogroup', { name: 'Who can see this' });
  expect(within(box).getByText('Agents only: Signed-in customers here and Help chat only on Returns.')).toBeInTheDocument();
});

test('an article a collection keeps for signed-in customers says which collection does', async () => {
  serve({ ...base, [`GET ${path}`]: () => json(200, article({ visibility: 'everyone', effective_visibility: 'signed_in',
    visibility_from: { id: ids.setup, name: 'Partners', visibility: 'signed_in' } })) });
  open({ articleId: ids.article });
  const box = await screen.findByRole('radiogroup', { name: 'Who can see this' });
  expect(within(box).getByText('Signed-in customers because of Partners.')).toBeInTheDocument();
});

test('an article for everyone in a collection for signed-in customers and another for help chat only says it is agents only', async () => {
  serve({ ...base, [`GET ${path}`]: () => json(200, article({ visibility: 'everyone', effective_visibility: 'agents',
    visibility_from: { id: ids.setup, name: 'Partners', visibility: 'signed_in' }, visibility_from_also: { id: ids.billing, name: 'Chat answers', visibility: 'help_chat' } })) });
  open({ articleId: ids.article });
  const box = await screen.findByRole('radiogroup', { name: 'Who can see this' });
  expect(within(box).getByText('Agents only: Signed-in customers on Partners and Help chat only on Chat answers.')).toBeInTheDocument();
});
