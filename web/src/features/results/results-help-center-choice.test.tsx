import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import { afterEach, expect, test, vi } from 'vitest';
import type { HelpCenterWindow, Results } from '../../api/results';
import { hardwareCenter, json, primaryCenter, serve } from '../kb/kb.test.fixture';
import { ResultsHelpCenterChoice } from './results-help-center-choice';

afterEach(() => { vi.unstubAllGlobals(); });

const quiet = (views: number, requests: number, title: string): HelpCenterWindow => ({
  from: '2026-11-13T23:00:00Z', to: '2026-11-20T23:00:00Z', views, requests, requests_avoided: 0, score: null, weeks: [], days: [],
  articles: [{ id: '33333333-3333-4333-8333-333333333333', number: 3, title, views, helpful: 0, votes: 0, helpful_percent: null, uses: 0, requests_opened: 0, requests_avoided: 0 }], articles_total: 1,
});
const block = (window: HelpCenterWindow): Results['help_center'] => ({ timezone: 'UTC', windows: { '30d': window, '7d': window } });
const answer = (window: HelpCenterWindow): Results => ({
  help_center: block(window), current: null, baseline: null, baseline_state: 'none', hours_saved: {}, error: null, weekly_email: null,
});
const workspace = block(quiet(130, 5, 'Clear a paper jam'));

function open(readsHelpCenters = true) {
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
    <ResultsHelpCenterChoice workspace={workspace} window="7d" readsHelpCenters={readsHelpCenters} links={{
      requests: (range, children, search) => <a href={`/?created_after=${range.from}${search ? `&search=${search}` : ''}`}>{children}</a>,
      article: (_id, children) => children, conversation: (_id, children) => children,
    }} /></QueryClientProvider>);
  return screen.getByRole('region', { name: 'Help center' });
}

test('with two help centers the section reads one of them, and its requests open the inbox on that help center', async () => {
  const calls = serve({
    'GET /api/v1/help-centers': () => json(200, { help_centers: [primaryCenter, hardwareCenter], limit: 20 }),
    'GET /api/v1/results': (call) => json(200, answer(call.search.get('help_center_id') === hardwareCenter.id
      ? quiet(30, 2, 'Swap a cable') : quiet(100, 3, 'Clear a paper jam'))),
  });
  const box = open();
  const choice = await within(box).findByRole('combobox', { name: 'Help center' });
  expect(within(choice).getAllByRole('option').map((option) => option.textContent)).toEqual(['All help centers', 'Acme help', 'Hardware']);
  expect(within(box).getByRole('link', { name: '5' })).toHaveAttribute('href', '/?created_after=2026-11-13T23:00:00Z');
  expect(calls.some((call) => call.path === '/api/v1/results')).toBe(false);

  fireEvent.change(choice, { target: { value: hardwareCenter.id } });
  expect(await within(box).findByRole('link', { name: '2' })).toHaveAttribute('href', '/?created_after=2026-11-13T23:00:00Z&search=help_center:hardware');
  expect(within(box).getByText('Swap a cable')).toBeVisible();
  expect(within(box).queryByText('Clear a paper jam')).toBeNull();

  fireEvent.change(choice, { target: { value: primaryCenter.id } });
  expect(await within(box).findByRole('link', { name: '3' })).toHaveAttribute('href', '/?created_after=2026-11-13T23:00:00Z&search=help_center:primary');
  expect(calls.filter((call) => call.path === '/api/v1/results').map((call) => call.search.get('help_center_id'))).toEqual([hardwareCenter.id, primaryCenter.id]);

  fireEvent.change(choice, { target: { value: '' } });
  expect(await within(box).findByRole('link', { name: '5' })).toBeVisible();
});

test('one help center, or a role that cannot read help centers, shows the workspace without a choice', async () => {
  const calls = serve({ 'GET /api/v1/help-centers': () => json(200, { help_centers: [primaryCenter], limit: 20 }) });
  let box = open();
  await vi.waitFor(() => expect(calls.some((call) => call.path === '/api/v1/help-centers')).toBe(true));
  expect(within(box).queryByRole('combobox', { name: 'Help center' })).toBeNull();
  expect(within(box).getByRole('link', { name: '5' })).toBeVisible();
  cleanup();

  calls.length = 0;
  box = open(false);
  expect(within(box).getByRole('link', { name: '5' })).toBeVisible();
  expect(within(box).queryByRole('combobox', { name: 'Help center' })).toBeNull();
  expect(calls).toEqual([]);
});

const webForm = '66666666-6666-4666-8666-666666666666';
const channel = (id: string, type: string, enabled = true) => ({
  id, type, name: type, enabled, status: { state: 'working', reason_code: null, message: null }, summary: '', capabilities: [], held_count: 0, unsent_count: 0,
  last_inbound_at: null, created_at: '2026-10-01T00:00:00Z', updated_at: '2026-10-01T00:00:00Z',
});
const formDetail = (suggest: boolean) => ({ ...channel(webForm, 'web_form'), config: {
  channel_id: webForm, enabled: true, allowed_origins: ['https://acme.example'], submit_path: `/api/v1/public/web-forms/${webForm}`, request_suggestions: suggest } });
function openReading() {
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
    <ResultsHelpCenterChoice workspace={workspace} window="7d" readsHelpCenters readsChannels links={{
      requests: (_range, children) => children, article: (_id, children) => children, conversation: (_id, children) => children,
    }} /></QueryClientProvider>);
  return screen.getByRole('region', { name: 'Help center' });
}

test('requests avoided say suggestions are off only when no help center and no web form suggests articles', async () => {
  const off = { ...primaryCenter, request_form: true, request_suggestions: false };
  let suggest = false;
  const calls = serve({
    'GET /api/v1/help-centers': () => json(200, { help_centers: [off, { ...hardwareCenter, request_form: false }], limit: 20 }),
    'GET /api/v1/channels': () => json(200, { items: [channel(webForm, 'web_form'), channel('77777777-7777-4777-8777-777777777777', 'web_form', false)], types: [] }),
    [`GET /api/v1/channels/${webForm}`]: () => json(200, formDetail(suggest)),
  });
  const box = openReading();
  const link = await within(box).findByRole('link', { name: 'Turn them on' });
  expect(link).toHaveAttribute('href', '/knowledge/settings#help-center-requests-heading');
  expect(within(box).getByText(/Article suggestions are off\./)).toBeVisible();
  // A web form that is off is not read.
  expect(calls.filter((call) => call.path.startsWith('/api/v1/channels/')).map((call) => call.path)).toEqual([`/api/v1/channels/${webForm}`]);
  cleanup();

  suggest = true;
  const on = openReading();
  await vi.waitFor(() => expect(calls.filter((call) => call.path === `/api/v1/channels/${webForm}`)).toHaveLength(2));
  expect(within(on).getByText('Customers said an article answered them')).toBeVisible();
  expect(within(on).queryByRole('link', { name: 'Turn them on' })).toBeNull();
});

test('a help center that suggests articles keeps the plain line and reads no channel', async () => {
  const calls = serve({ 'GET /api/v1/help-centers': () => json(200, { help_centers: [{ ...primaryCenter, request_form: true, request_suggestions: true }], limit: 20 }) });
  const box = openReading();
  await vi.waitFor(() => expect(calls.some((call) => call.path === '/api/v1/help-centers')).toBe(true));
  expect(within(box).getByText('Customers said an article answered them')).toBeVisible();
  expect(calls.some((call) => call.path.startsWith('/api/v1/channels'))).toBe(false);
});
