import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, within } from '@testing-library/react';
import { afterEach, expect, test, vi } from 'vitest';
import { ArticleStatsBox } from './article-stats';
import { ids, json, refusal, serve } from './kb.test.fixture';

afterEach(() => { vi.unstubAllGlobals(); });

const path = `/api/v1/kb/articles/${ids.article}/stats`;
const conversation = '55555555-5555-4555-8555-555555555555';
const lastMonth = {
  article_id: ids.article, timezone: 'Europe/Berlin', from: '2026-10-21T22:00:00Z', to: '2026-11-20T23:00:00Z', first_day: '2026-10-22', last_day: '2026-11-20',
  views: 4, uses: 1, days: [], replies_total: 1,
  replies: [{ conversation_id: conversation, display_ref: '#12', subject: 'Printer jam', message_id: '66666666-6666-4666-8666-666666666666', kinds: ['link'], at: '2026-11-19T10:00:00Z' }],
  requests_total: 0, requests: [], requests_avoided: 0,
};
const asked = '77777777-7777-4777-8777-777777777777';
const mailed = '88888888-8888-4888-8888-888888888888';

function open() {
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
    <ArticleStatsBox articleId={ids.article} headingId="stats" conversationLink={(id, children) => <a href={`/conversations/${id}`}>{children}</a>} />
  </QueryClientProvider>);
  return screen.getByRole('region', { name: 'Last 30 days' });
}

test('the editor shows the article\'s views and the replies that used it in the last 30 days', async () => {
  const calls = serve({ [`GET ${path}`]: () => json(200, lastMonth) });
  const box = open();
  expect(await within(box).findByText('4 views on the help center')).toBeInTheDocument();
  expect(within(box).getByText('Used in 1 reply')).toBeInTheDocument();
  const replies = within(box).getByRole('list', { name: 'Replies that used this article' });
  expect(within(replies).getByRole('link', { name: '#12 Printer jam' })).toHaveAttribute('href', `/conversations/${conversation}`);
  const call = calls.find((each) => each.path === path);
  expect(call?.search.has('from')).toBe(false);
});

test('an article nobody read or used says so', async () => {
  serve({ [`GET ${path}`]: () => json(200, { ...lastMonth, views: 0, uses: 0, replies_total: 0, replies: [] }) });
  const box = open();
  expect(await within(box).findByText('No views on the help center')).toBeInTheDocument();
  expect(within(box).getByText('Not used in a reply')).toBeInTheDocument();
  expect(within(box).getByText('Led to no requests')).toBeInTheDocument();
  expect(within(box).getByText('Avoided no requests')).toBeInTheDocument();
  expect(within(box).queryByRole('list')).toBeNull();
});

test('the editor lists the requests opened from the article under their own line, each saying how it came, and says when it shows only the newest', async () => {
  serve({ [`GET ${path}`]: () => json(200, { ...lastMonth, requests_total: 52, requests: [
    { conversation_id: asked, display_ref: '#31', subject: 'Still jammed', via: 'help_chat', at: '2026-11-20T09:00:00Z' },
    { conversation_id: mailed, display_ref: '#30', subject: 'Question about: Clear a paper jam', via: 'email', at: '2026-11-19T09:00:00Z' },
  ] }) });
  const box = open();
  expect(await within(box).findByText('Led to 52 requests')).toBeInTheDocument();
  const requests = within(box).getByRole('list', { name: 'Requests opened from this article' });
  const items = within(requests).getAllByRole('listitem');
  expect(items).toHaveLength(2);
  expect(within(items[0]!).getByRole('link', { name: '#31 Still jammed' })).toHaveAttribute('href', `/conversations/${asked}`);
  expect(items[0]).toHaveTextContent(/Help chat$/);
  expect(within(items[1]!).getByRole('link', { name: '#30 Question about: Clear a paper jam' })).toHaveAttribute('href', `/conversations/${mailed}`);
  expect(items[1]).toHaveTextContent(/Email$/);
  expect(within(box).getByText('The newest 2 of 52 requests.')).toBeInTheDocument();
  // The replies keep their own list, above the requests' line.
  expect(within(box).getByRole('list', { name: 'Replies that used this article' })).toBeInTheDocument();
});

test('one request reads in the singular', async () => {
  serve({ [`GET ${path}`]: () => json(200, { ...lastMonth, requests_total: 1, requests: [
    { conversation_id: asked, display_ref: '#31', subject: 'Still jammed', via: 'help_chat', at: '2026-11-20T09:00:00Z' }] }) });
  const box = open();
  expect(await within(box).findByText('Led to 1 request')).toBeInTheDocument();
  expect(within(box).queryByText(/The newest/)).toBeNull();
});

test('stats that cannot load say what is missing', async () => {
  serve({ [`GET ${path}`]: () => refusal(500, 'internal', 'Something broke.') });
  const box = open();
  expect(await within(box).findByRole('alert')).toHaveTextContent('Could not load the views, replies and requests.');
});

test('the requests customers said the article answered come last, in the singular for one', async () => {
  serve({ [`GET ${path}`]: () => json(200, { ...lastMonth, requests_avoided: 9 }) });
  const box = open();
  const avoided = await within(box).findByText('Avoided 9 requests');
  expect(within(box).getByText('Led to no requests').compareDocumentPosition(avoided) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  cleanup();
  serve({ [`GET ${path}`]: () => json(200, { ...lastMonth, requests_avoided: 1 }) });
  expect(await within(open()).findByText('Avoided 1 request')).toBeInTheDocument();
});
