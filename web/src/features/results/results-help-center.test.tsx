import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { fireEvent, render, screen, within } from '@testing-library/react';
import { afterEach, expect, test, vi } from 'vitest';
import type { HelpCenterWindow } from '../../api/results';
import { json, serve } from '../kb/kb.test.fixture';
import { ResultsHelpCenter } from './results-help-center';

afterEach(() => { vi.unstubAllGlobals(); });

const jam = '33333333-3333-4333-8333-333333333333';
const wifi = '44444444-4444-4444-8444-444444444444';
const conversation = '55555555-5555-4555-8555-555555555555';
const asked = '88888888-8888-4888-8888-888888888888';
const toner = '99999999-9999-4999-8999-999999999999';
const dayViews: Record<string, number> = { '2026-11-14': 25, '2026-11-15': 15, '2026-11-16': 100, '2026-11-17': 80, '2026-11-18': 60, '2026-11-19': 55, '2026-11-20': 5 };

// Last 7 days in Berlin: Saturday 14 to Friday 20 November. The weekend had views and no request.
const lastWeek: HelpCenterWindow = {
  from: '2026-11-13T23:00:00Z', to: '2026-11-20T23:00:00Z', views: 340, requests: 30, requests_avoided: 7, score: 11.3,
  weeks: [
    { from: '2026-11-13T23:00:00Z', to: '2026-11-15T23:00:00Z', first_day: '2026-11-14', last_day: '2026-11-15', views: 40, requests: 0, requests_avoided: 0, score: null },
    { from: '2026-11-15T23:00:00Z', to: '2026-11-20T23:00:00Z', first_day: '2026-11-16', last_day: '2026-11-20', views: 300, requests: 30, requests_avoided: 7, score: 10 },
  ],
  days: Object.entries(dayViews).map(([day, views]) => ({ day, views, requests: day === '2026-11-20' ? 30 : 0, requests_avoided: day === '2026-11-20' ? 7 : 0 })),
  articles: [
    { id: jam, number: 3, title: 'Clear a paper jam', views: 120, helpful: 9, votes: 12, helpful_percent: 75, uses: 2, requests_opened: 3, requests_avoided: 4 },
    { id: wifi, number: 4, title: 'Join the wifi', views: 0, helpful: 0, votes: 0, helpful_percent: null, uses: 1, requests_opened: 0, requests_avoided: 0 },
    { id: toner, number: 5, title: 'Change the toner', views: 0, helpful: 0, votes: 0, helpful_percent: null, uses: 0, requests_opened: 1, requests_avoided: 3 },
  ],
  articles_total: 3,
};

function open() {
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
    <ResultsHelpCenter help={lastWeek} links={{
      requests: (range, children) => <a href={`/?status=all&source=native&created_after=${range.from}&created_before=${range.to}`}>{children}</a>,
      article: (id, children) => <a href={`/knowledge/articles/${id}`}>{children}</a>,
      conversation: (id, children) => <a href={`/conversations/${id}`}>{children}</a>,
    }} /></QueryClientProvider>);
  return screen.getByRole('region', { name: 'Help center' });
}

test('the help center shows its views next to the requests opened, and the score per week never divides by zero', () => {
  const box = open();
  expect(within(box).getByText('Nov 14 – Nov 20')).toBeVisible();
  expect(within(box).getByRole('link', { name: '30' })).toHaveAttribute('href', '/?status=all&source=native&created_after=2026-11-13T23:00:00Z&created_before=2026-11-20T23:00:00Z');
  expect(within(box).getByText('11.3')).toBeVisible();
  expect(within(box).getByText('340 views ÷ 30 requests')).toBeVisible();

  const weeks = within(within(box).getByRole('table', { name: 'Self-service score per week' })).getAllByRole('row');
  expect(weeks[1]).toHaveTextContent(/^Nov 14 – Nov 154000No requests$/);
  expect(weeks[2]).toHaveTextContent(/^Nov 16 – Nov 2030030710\.0$/);
});

test('requests avoided sit next to the requests opened, per week and per article, and stay out of the score', () => {
  const box = open();
  const tile = within(box).getByText('Requests avoided', { selector: '.results-cell-title' }).parentElement!;
  expect(tile).toHaveTextContent(/^Requests avoided7Customers said an article answered them$/);
  expect(within(box).getByText('340 views ÷ 30 requests')).toBeVisible();
  const weeks = within(box).getByRole('table', { name: 'Self-service score per week' });
  expect(within(weeks).getAllByRole('columnheader').map((head) => head.textContent)).toEqual(['Week', 'Article views', 'Requests opened', 'Requests avoided', 'Self-service score']);
  // A zero is a number, not a button: nothing opens from it.
  expect(within(box).queryByRole('button', { name: /avoided/i })).toBeNull();
  // The help tip says what the count is.
  fireEvent.click(within(box).getByRole('button', { name: 'About Help center' }));
  expect(within(box).getByText(/Requests avoided counts each time a customer pressed This answered my question/)).toBeInTheDocument();
});

test('with article suggestions off everywhere, the tile says how to turn them on', () => {
  render(<QueryClientProvider client={new QueryClient()}><ResultsHelpCenter help={{ ...lastWeek, requests_avoided: 0 }} suggestionsOff="/knowledge/settings#help-center-requests-heading"
    links={{ requests: (_range, children) => children, article: (_id, children) => children, conversation: (_id, children) => children }} /></QueryClientProvider>);
  const box = screen.getByRole('region', { name: 'Help center' });
  const tile = within(box).getByText('Requests avoided', { selector: '.results-cell-title' }).parentElement!;
  expect(tile).toHaveTextContent(/^Requests avoided0Article suggestions are off\. Turn them on$/);
  expect(within(tile).getByRole('link', { name: 'Turn them on' })).toHaveAttribute('href', '/knowledge/settings#help-center-requests-heading');
});

test('the views open their days', () => {
  const box = open();
  expect(within(box).queryByRole('table', { name: 'Article views per day' })).toBeNull();
  const views = within(box).getByRole('button', { name: '340' });
  expect(views).toHaveAttribute('aria-expanded', 'false');
  fireEvent.click(views);
  const days = within(within(box).getByRole('table', { name: 'Article views per day' })).getAllByRole('row');
  expect(days).toHaveLength(8);
  expect(days[1]).toHaveTextContent(/^Sat, Nov 1425$/);
  expect(days[7]).toHaveTextContent(/^Fri, Nov 205$/);
});

const jamStats = {
  article_id: jam, timezone: 'Europe/Berlin', from: lastWeek.from, to: lastWeek.to, first_day: '2026-11-14', last_day: '2026-11-20', views: 120, uses: 2,
  days: [], replies_total: 2, replies: [
    { conversation_id: conversation, display_ref: '#12', subject: 'Printer jam', message_id: '66666666-6666-4666-8666-666666666666', kinds: ['link'], at: '2026-11-19T10:00:00Z' },
    { conversation_id: conversation, display_ref: '#12', subject: 'Printer jam', message_id: '77777777-7777-4777-8777-777777777777', kinds: ['ai_source', 'link'], at: '2026-11-18T10:00:00Z' },
  ],
  requests_total: 3, requests: [
    { conversation_id: asked, display_ref: '#31', subject: 'Still jammed', via: 'help_chat', at: '2026-11-20T09:00:00Z' },
    { conversation_id: conversation, display_ref: '#12', subject: 'Question about: Clear a paper jam', via: 'email', at: '2026-11-17T09:00:00Z' },
  ],  requests_avoided: 4,
};

test('each article shows its views, helpful votes, the replies that used it and the requests it led to, each with its label for a phone', async () => {
  serve({});
  const box = open();
  const table = within(box).getByRole('table', { name: 'Articles' });
  expect(within(table).getAllByRole('columnheader').map((head) => head.textContent)).toEqual(['Article', 'Article views', 'Helpful', 'Used in replies', 'Led to requests', 'Requests avoided']);
  const rows = within(table).getAllByRole('row');
  expect(rows[1]).toHaveTextContent(/^Clear a paper jamArticle views120Helpful75% · 9 of 12Used in replies2Led to requests3Requests avoided4$/);
  expect(within(rows[1]!).getByRole('link', { name: 'Clear a paper jam' })).toHaveAttribute('href', `/knowledge/articles/${jam}`);
  expect(rows[2]).toHaveTextContent(/^Join the wifiArticle views0HelpfulNo votesUsed in replies1Led to requests0Requests avoided0$/);
  // A row is there for an article that only led to a request; a zero is words, not a button.
  expect(rows[3]).toHaveTextContent(/^Change the toner.*Led to requests1Requests avoided3$/);
  expect(within(rows[2]!).queryByRole('button', { name: /request/ })).toBeNull();
  expect(within(rows[1]!).getByRole('button', { name: '3 requests from Clear a paper jam' })).toHaveTextContent(/^3$/);
  expect(within(rows[3]!).getByRole('button', { name: '1 request from Change the toner' })).toBeVisible();
  expect(within(rows[1]!).getByRole('button', { name: 'Used in 2 replies: Clear a paper jam' })).toHaveTextContent(/^2$/);
});

test('the replies that used an article open their conversations', async () => {
  const calls = serve({ [`GET /api/v1/kb/articles/${jam}/stats`]: () => json(200, jamStats) });
  const box = open();
  fireEvent.click(within(box).getByRole('button', { name: 'Used in 2 replies: Clear a paper jam' }));
  const used = await within(box).findByRole('list', { name: 'Replies that used Clear a paper jam' });
  const replies = within(used).getAllByRole('link', { name: '#12 Printer jam' });
  expect(replies).toHaveLength(2);
  expect(replies[0]).toHaveAttribute('href', `/conversations/${conversation}`);
  const stats = calls.find((call) => call.path === `/api/v1/kb/articles/${jam}/stats`);
  expect(stats?.search.get('from')).toBe('2026-11-14');
  expect(stats?.search.get('to')).toBe('2026-11-21');
});

test('the requests an article led to open their conversations, saying how each came, and one list is open at a time', async () => {
  const calls = serve({ [`GET /api/v1/kb/articles/${jam}/stats`]: () => json(200, { ...jamStats, requests_total: 61 }) });
  const box = open();
  const count = within(box).getByRole('button', { name: '3 requests from Clear a paper jam' });
  expect(count).toHaveAttribute('aria-expanded', 'false');
  fireEvent.click(count);
  expect(count).toHaveAttribute('aria-expanded', 'true');
  const list = await within(box).findByRole('list', { name: 'Requests opened from Clear a paper jam' });
  const items = within(list).getAllByRole('listitem');
  expect(items).toHaveLength(2);
  expect(within(items[0]!).getByRole('link', { name: '#31 Still jammed' })).toHaveAttribute('href', `/conversations/${asked}`);
  expect(items[0]).toHaveTextContent(/Help chat · Nov 20$/);
  expect(items[1]).toHaveTextContent(/Email · Nov 17$/);
  expect(within(box).getByText('The newest 2 of 61 requests.')).toBeVisible();
  // The list sits in its own row right under the article's, across the six columns.
  const detail = list.closest('tr');
  expect(detail).toHaveAttribute('data-detail');
  expect(detail?.querySelector('td')).toHaveAttribute('colspan', '6');

  // Opening the replies closes the requests; the replies and the requests share one call.
  const uses = within(box).getByRole('button', { name: 'Used in 2 replies: Clear a paper jam' });
  fireEvent.click(uses);
  expect(within(box).queryByRole('list', { name: 'Requests opened from Clear a paper jam' })).toBeNull();
  expect(await within(box).findByRole('list', { name: 'Replies that used Clear a paper jam' })).toBeVisible();
  expect(count).toHaveAttribute('aria-expanded', 'false');
  expect(uses).toHaveAttribute('aria-expanded', 'true');
  expect(calls.filter((call) => call.path === `/api/v1/kb/articles/${jam}/stats`)).toHaveLength(1);

  // The open count closes its list.
  fireEvent.click(uses);
  expect(within(box).queryByRole('list', { name: 'Replies that used Clear a paper jam' })).toBeNull();
});

test('requests that cannot load say so', async () => {
  serve({ [`GET /api/v1/kb/articles/${toner}/stats`]: () => json(500, { error: { code: 'internal', message: 'Something broke.' } }) });
  const box = open();
  fireEvent.click(within(box).getByRole('button', { name: '1 request from Change the toner' }));
  expect(within(box).getByRole('status')).toHaveTextContent('Loading the requests…');
  expect(await within(box).findByRole('alert')).toHaveTextContent('Could not load the requests. Try again.');
});

test('a period without views or articles says so', () => {
  render(<QueryClientProvider client={new QueryClient()}><ResultsHelpCenter help={{ ...lastWeek, views: 0, requests: 0, requests_avoided: 0, score: null, weeks: [], articles: [], articles_total: 0,
    days: lastWeek.days.map((day) => ({ ...day, views: 0, requests: 0 })) }} links={{ requests: (_range, children) => children, article: (_id, children) => children, conversation: (_id, children) => children }} />
  </QueryClientProvider>);
  const box = screen.getByRole('region', { name: 'Help center' });
  expect(within(box).getByText('No requests')).toBeVisible();
  expect(within(box).getByText('No article was read, used in a reply or led to a request in this period.')).toBeVisible();
});
