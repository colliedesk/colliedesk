import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, expect, test, vi } from 'vitest';
import { ArticleLinkPicker } from './article-link-picker';
import { article, json, linked, serve, summary } from './kb.test.fixture';

afterEach(() => { vi.unstubAllGlobals(); });

const center = { enabled: true, title: '', locale: 'en', require_approval: false, content_version: 3, updated_at: null, show_tags: false, show_author: false, request_form: false, request_suggestions: true, feedback_conversations: false, url: 'https://desk.example.com/help/acme' };
const reset = linked(summary(7, 'Reset your password', 'published'));
const internal = { ...linked(summary(8, 'Refund rules', 'published'), 'restricted'), id: '88888888-8888-4888-8888-888888888888', effective_visibility: 'agents' as const };
const botOnly = { ...linked(summary(9, 'Plan limits', 'published'), 'restricted'), id: '99999999-9999-4999-8999-999999999999', visibility: 'help_chat' as const, effective_visibility: 'help_chat' as const };
const members = { ...linked(summary(10, 'Distributor credit notes', 'published')), id: '10101010-1010-4010-8010-101010101010', visibility: 'signed_in' as const, effective_visibility: 'signed_in' as const };
const lockedOut = { ...linked(summary(11, 'Partner price list', 'published'), 'no_sign_in'), id: '11111111-1111-4011-8011-111111111111', visibility: 'signed_in' as const, effective_visibility: 'signed_in' as const,
  visibility_warning: 'Nobody can sign in to Acme help yet: turn on Customer requests.' };
const handlers = {
  'GET /api/v1/help-center': () => json(200, center),
  'GET /api/v1/kb/articles': () => json(200, { items: [reset, internal, botOnly], next_cursor: null }),
  [`GET /api/v1/kb/articles/${internal.id}`]: () => json(200, article({ ...internal, body_md: 'Refunds over 30 days need a lead.' })),
};

function open(props: Partial<Parameters<typeof ArticleLinkPicker>[0]>) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}><ArticleLinkPicker onClose={vi.fn()} {...props} /></QueryClientProvider>);
}

test('in a reply, an article not everyone sees says who sees it and inserts its text instead of a link', async () => {
  const calls = serve(handlers);
  const onInsert = vi.fn();
  open({ onInsert });
  const option = await screen.findByRole('option', { name: 'Refund rules' });
  expect(option).toHaveAccessibleDescription('Agents only Inserts its text: this article has no public page to link.');
  expect(screen.getByRole('option', { name: 'Plan limits' })).toHaveAccessibleDescription('Help chat only Inserts its text: this article has no public page to link.');
  expect(screen.getByRole('option', { name: 'Reset your password' })).toHaveAccessibleDescription('desk.example.com/help/acme/a/7-reset-your-password');
  fireEvent.click(option);
  await waitFor(() => expect(onInsert).toHaveBeenCalledExactlyOnceWith('Refunds over 30 days need a lead.'));
  expect(calls.some((call) => call.path === `/api/v1/kb/articles/${internal.id}`)).toBe(true);
});

test('an article that links another offers only the ones with a public page', async () => {
  serve(handlers);
  const onPick = vi.fn();
  open({ onPick });
  expect(await screen.findByRole('option', { name: 'Reset your password' })).toBeInTheDocument();
  expect(screen.queryByRole('option', { name: 'Refund rules' })).not.toBeInTheDocument();
  expect(screen.queryByRole('option', { name: 'Plan limits' })).not.toBeInTheDocument();
});

test('in a reply, an article for signed-in customers links when someone can sign in to read it, and inserts its text when nobody can', async () => {
  serve({ ...handlers, 'GET /api/v1/help-center': () => json(200, { ...center, request_form: true }), 'GET /api/v1/kb/articles': () => json(200, { items: [members, lockedOut], next_cursor: null }),
    [`GET /api/v1/kb/articles/${lockedOut.id}`]: () => json(200, article({ ...lockedOut, body_md: 'Prices for partners.' })) });
  const onInsert = vi.fn();
  open({ onInsert });
  const link = await screen.findByRole('option', { name: 'Distributor credit notes' });
  expect(link).toHaveAccessibleDescription('Signed-in customers Links to a page the customer reads after signing in.');
  const text = screen.getByRole('option', { name: 'Partner price list' });
  expect(text).toHaveAccessibleDescription('Signed-in customers Inserts its text: this customer can’t sign in to read it.');
  fireEvent.click(link);
  expect(onInsert).toHaveBeenLastCalledWith(`Distributor credit notes\n${members.url}`);
  fireEvent.click(text);
  await waitFor(() => expect(onInsert).toHaveBeenLastCalledWith('Prices for partners.'));
});

test('an article that links another leaves out the ones for signed-in customers', async () => {
  serve({ ...handlers, 'GET /api/v1/kb/articles': () => json(200, { items: [reset, members], next_cursor: null }) });
  open({ onPick: vi.fn() });
  expect(await screen.findByRole('option', { name: 'Reset your password' })).toBeInTheDocument();
  expect(screen.queryByRole('option', { name: 'Distributor credit notes' })).not.toBeInTheDocument();
});

test('an article for signed-in customers links only while the help center its address is on lets customers sign in', async () => {
  // Another help center it is on takes requests, so it carries no warning; the one of this conversation does not.
  serve({ ...handlers, 'GET /api/v1/help-center': () => json(200, { ...center, request_form: true }),
    'GET /api/v1/kb/articles': () => json(200, { items: [linked(members, 'no_sign_in')], next_cursor: null }) });
  open({ onInsert: vi.fn() });
  expect(await screen.findByRole('option', { name: 'Distributor credit notes' })).toHaveAccessibleDescription('Signed-in customers Inserts its text: this customer can’t sign in to read it.');
});
