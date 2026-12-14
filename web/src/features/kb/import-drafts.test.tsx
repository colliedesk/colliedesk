import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import type { ReactNode } from 'react';
import { afterEach, expect, test, vi } from 'vitest';
import { PermissionsContext } from '../../lib/permissions-context';
import { permissionsOf } from '../../test-roles';
import { GapsRoute } from './gaps-page';
import type { KBImportDrafts, KBImportDraftsTopic } from './gaps-api';
import { collection, json, me, refusal, serve } from './kb.test.fixture';

vi.mock('@tanstack/react-router', () => ({ useNavigate: () => vi.fn() }));
afterEach(() => { vi.unstubAllGlobals(); });

// The offer of drafts after an import (#349): three topics, the second customers' words masked.
const offerID = '00000000-0000-4000-8000-000000000901';
const refundID = '00000000-0000-4000-8000-000000000911';
const hoanID = '00000000-0000-4000-8000-000000000912';
const addressID = '00000000-0000-4000-8000-000000000913';
const articleID = '00000000-0000-4000-8000-000000000921';
const gettingStarted = '00000000-0000-4000-8000-000000000931';
const billing = '00000000-0000-4000-8000-000000000932';
const topic = (rank: number, gapId: string, title: string, conversations: number, askers: number, more: Partial<KBImportDraftsTopic> = {}): KBImportDraftsTopic => ({
  rank, gap_id: gapId, title, conversations, askers, status: 'pending', article: null, error_code: null, ...more,
});
const topics = [
  topic(1, refundID, 'Refund for an order cancelled before shipping', 14, 9),
  topic(2, hoanID, 'Hoàn tiền cho đơn hàng đã huỷ, khách hỏi qua email [email removed]', 11, 8),
  topic(3, addressID, 'Change the delivery address after the order is placed', 9, 7),
];
const offer = (more: Partial<KBImportDrafts> = {}): KBImportDrafts => ({
  id: offerID, source_name: 'freshdesk', import_finished_at: '2026-12-14T09:00:00Z', status: 'ready', stop_reason: null, hidden: false,
  conversations_read: 412, min_conversations: 20, topics,
  estimate: { drafts: 3, cost_micro_usd: 165_000, per_draft_micro_usd: 55_000, input_tokens: 6000, output_tokens: 1500, billed_to: 'server', allowance_left_micro_usd: 7_100_000, fits: 135 },
  ai: { on: true }, collection_id: null, started_at: null, finished_at: null, chosen: 0, ended: 0, stopped_by: null, ...more,
});
const twoCollections = { items: [collection(gettingStarted, 'Getting started', null), collection(billing, 'Billing', null)] };

function open(answer: () => KBImportDrafts | null, more: Parameters<typeof serve>[0] = {}, permissions?: string[]) {
  const calls = serve({
    'GET /api/v1/auth/me': () => json(200, me),
    'GET /api/v1/kb/gaps': () => json(200, { items: [], import_drafts: answer() }),
    'GET /api/v1/kb/collections': () => json(200, twoCollections),
    ...more,
  });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const wrap = (children: ReactNode) => permissions ? <PermissionsContext.Provider value={permissions}>{children}</PermissionsContext.Provider> : children;
  render(<QueryClientProvider client={client}>{wrap(<GapsRoute />)}</QueryClientProvider>);
  return calls;
}
const block = async () => screen.findByRole('region', { name: /Draft articles for your most frequent questions/ });

test('after an import, Gaps offers drafts for its most asked topics, with the cost of the ones chosen, and one press starts them', async () => {
  let current = offer();
  const calls = open(() => current, {
    [`POST /api/v1/kb/gaps/import-drafts/${offerID}/start`]: () => {
      current = offer({ status: 'running', chosen: 2, collection_id: billing, started_at: '2026-12-14T10:00:00Z',
        topics: [{ ...topics[0], status: 'queued' }, topics[1], { ...topics[2], status: 'queued' }] });
      return json(202, current);
    },
  });
  const card = await block();
  expect(within(card).getByText('From your Freshdesk import · Dec 14 · 412 solved conversations')).toBeInTheDocument();
  const list = within(card).getByRole('list', { name: 'Topics' });
  expect(within(list).getAllByRole('checkbox').map((box) => (box as HTMLInputElement).checked)).toEqual([true, true, true]);
  expect(within(card).getByText('3 of 3 chosen')).toBeInTheDocument();
  expect(within(card).getByText('About $0.17 for 3 drafts')).toBeInTheDocument();
  expect(within(card).getByText('$7.10 of AI left this month')).toBeInTheDocument();
  expect(within(card).getByText('Drafts stay unpublished until you publish them.')).toBeInTheDocument();

  fireEvent.click(within(list).getByRole('checkbox', { name: /Hoàn tiền/ }));
  expect(within(card).getByText('2 of 3 chosen')).toBeInTheDocument();
  expect(within(card).getByText('About $0.11 for 2 drafts')).toBeInTheDocument();
  expect((within(card).getByRole('checkbox', { name: /All topics/ }) as HTMLInputElement).indeterminate).toBe(true);
  fireEvent.change(await within(card).findByRole('combobox', { name: 'Into' }), { target: { value: billing } });
  const draft = within(card).getByRole('button', { name: 'Draft 2 articles' });
  draft.focus();
  fireEvent.click(draft);

  await waitFor(() => expect(within(card).getByRole('button', { name: 'Stop' })).toBeInTheDocument());
  const posts = calls.filter((call) => call.method === 'POST');
  expect(posts).toHaveLength(1);
  expect(posts[0].body).toEqual({ gap_ids: [refundID, addressID], collection_id: billing, cost_micro_usd: 110_000 });
  expect(posts[0].headers['Idempotency-Key']).toMatch(/.{16,}/);
  // The press keeps its place: Stop takes the button's place, and keeps the focus.
  expect(document.activeElement).toBe(within(card).getByRole('button', { name: 'Stop' }));
  expect(within(card).getByRole('progressbar', { name: 'Drafts written' })).toHaveAttribute('aria-valuetext', '0 of 2');
  expect(within(card).getByText('Drafting…')).toBeInTheDocument();
  expect(within(card).getByText('Not chosen')).toBeInTheDocument();
  expect(within(card).getByText('Drafting started.')).toBeInTheDocument();
});

test('nothing chosen, AI off, no collection or too little allowance: the action waits and says why, and the first that fit are one press away', async () => {
  let current = offer();
  open(() => current);
  let card = await block();
  fireEvent.click(within(card).getByRole('checkbox', { name: /All topics/ }));
  let draft = within(card).getByRole('button', { name: 'Draft articles' });
  expect(draft).toBeDisabled();
  expect(draft).toHaveAccessibleDescription('Choose at least one topic to draft.');
  expect(within(card).getByText('No topic chosen')).toBeInTheDocument();
  cleanupAndRender();

  current = offer({ ai: { on: false } });
  open(() => current);
  card = await block();
  expect(within(card).getByRole('button', { name: 'Draft 3 articles' })).toBeDisabled();
  expect(within(card).getByRole('link', { name: 'Open Built-in AI settings' })).toHaveAttribute('href', '/settings/ai');
  expect(within(card).getByText('Cost —')).toBeInTheDocument();
  cleanupAndRender();

  open(() => current, {}, permissionsOf('admin').filter((permission) => permission !== 'ai_settings:update'));
  card = await block();
  expect(within(card).getByText(/An admin can turn them on\./)).toBeInTheDocument();
  expect(within(card).queryByRole('link', { name: 'Open Built-in AI settings' })).toBeNull();
  cleanupAndRender();

  current = offer();
  open(() => current, { 'GET /api/v1/kb/collections': () => json(200, { items: [] }) });
  card = await block();
  await waitFor(() => expect(within(card).getByRole('link', { name: 'Make a collection first' })).toHaveAttribute('href', '/knowledge'));
  expect(within(card).getByRole('button', { name: 'Draft 3 articles' })).toHaveAccessibleDescription(/Drafts go into a collection\./);
  cleanupAndRender();

  current = offer({ estimate: { ...offer().estimate, allowance_left_micro_usd: 60_000, fits: 1 } });
  open(() => current);
  card = await block();
  draft = within(card).getByRole('button', { name: 'Draft 3 articles' });
  expect(draft).toBeDisabled();
  expect(within(card).getByText(/1 of 3 drafts fit this month’s AI allowance\. Choose 1 topic or fewer, or/)).toBeInTheDocument();
  fireEvent.click(within(card).getByRole('button', { name: 'Choose the first 1' }));
  draft = within(card).getByRole('button', { name: 'Draft 1 article' });
  expect(draft).toBeEnabled();
  expect(document.activeElement).toBe(draft);
  expect(within(card).getByText('About $0.06 for 1 draft')).toBeInTheDocument();
});

test('a price that changed since it was read is shown and asked again; a press after it goes under a new key', async () => {
  let current = offer();
  const answers = [refusal(409, 'estimate_changed', 'The model or the prices changed since the estimate was read.')];
  const calls = open(() => current, {
    [`POST /api/v1/kb/gaps/import-drafts/${offerID}/start`]: () => {
      const next = answers.shift();
      if (next) { current = offer({ estimate: { ...offer().estimate, per_draft_micro_usd: 60_000, cost_micro_usd: 180_000 } }); return next; }
      current = offer({ status: 'running', chosen: 3, topics: topics.map((one) => ({ ...one, status: 'queued' as const })) });
      return json(202, current);
    },
  });
  const card = await block();
  fireEvent.click(within(card).getByRole('button', { name: 'Draft 3 articles' }));
  await waitFor(() => expect(within(card).getByRole('alert')).toHaveTextContent('The price changed to about $0.18. Press Draft 3 articles again to start.'));
  expect(within(card).getByText('About $0.18 for 3 drafts')).toBeInTheDocument();
  fireEvent.click(within(card).getByRole('button', { name: 'Draft 3 articles' }));
  await waitFor(() => expect(within(card).getByRole('button', { name: 'Stop' })).toBeInTheDocument());
  const posts = calls.filter((call) => call.method === 'POST');
  expect(posts.map((call) => (call.body as { cost_micro_usd: number }).cost_micro_usd)).toEqual([165_000, 180_000]);
  expect(posts[0].headers['Idempotency-Key']).not.toBe(posts[1].headers['Idempotency-Key']);
});

test('a run is stopped with one press; what was drafted stays and the rest is offered again, with who stopped it', async () => {
  let current = offer({ status: 'running', chosen: 3, ended: 1, collection_id: gettingStarted,
    topics: [{ ...topics[0], status: 'drafted', article: { id: articleID, title: 'Refunds', status: 'draft' } }, { ...topics[1], status: 'queued' }, { ...topics[2], status: 'queued' }] });
  const calls = open(() => current, {
    [`PATCH /api/v1/kb/gaps/import-drafts/${offerID}`]: () => {
      current = { ...current, status: 'stopped', stop_reason: 'stopped', stopped_by: { agent_id: me.agent.id, name: 'Ada' },
        topics: current.topics.map((one) => (one.status === 'queued' ? { ...one, status: 'pending' as const } : one)),
        estimate: { ...current.estimate, drafts: 2, cost_micro_usd: 110_000 } };
      return json(200, current);
    },
  });
  const card = await block();
  expect(within(card).getByRole('link', { name: 'Refund for an order cancelled before shipping' })).toHaveAttribute('href', `/knowledge/articles/${articleID}`);
  expect(within(card).getByText('Drafting 1 of 3')).toBeInTheDocument();
  expect(within(card).getByText('Getting started')).toBeInTheDocument();
  const stop = within(card).getByRole('button', { name: 'Stop' });
  stop.focus();
  fireEvent.click(stop);
  expect(await within(card).findByText('Stopped by Ada at 1 of 3.')).toBeInTheDocument();
  // Stop gives its place to the press that drafts the rest, with the focus.
  expect(document.activeElement).toBe(within(card).getByRole('button', { name: 'Draft 2 more articles' }));
  expect(calls.find((call) => call.method === 'PATCH')?.body).toEqual({ status: 'stopped' });
  expect(within(card).getByRole('button', { name: 'Draft 2 more articles' })).toBeEnabled();
  expect(within(card).getAllByRole('checkbox', { checked: true })).toHaveLength(3);
});

test('a second run that stops counts only its own topics, never the drafts of the run before', async () => {
  const current = offer({ status: 'stopped', stop_reason: 'stopped', stopped_by: { agent_id: me.agent.id, name: 'Ada' }, chosen: 2, ended: 1, collection_id: gettingStarted,
    topics: [{ ...topics[0], status: 'drafted', article: { id: articleID, title: 'Refunds', status: 'draft' } },
      { ...topics[1], status: 'drafted', article: { id: '00000000-0000-4000-8000-000000000922', title: 'Hoàn tiền', status: 'draft' } }, topics[2]] });
  open(() => current);
  const card = await block();
  expect(within(card).getByText('Stopped by Ada at 1 of 2.')).toBeInTheDocument();
  expect(within(card).getByRole('button', { name: 'Draft 1 more article' })).toBeEnabled();
});

test('a topic whose gap a person closed says so when it is skipped, never that an article covers it', async () => {
  open(() => offer({ status: 'done', chosen: 3, ended: 3, collection_id: gettingStarted,
    topics: [{ ...topics[0], status: 'skipped_closed' }, { ...topics[1], status: 'skipped_closed' }, { ...topics[2], status: 'skipped_covered' }] }));
  const card = await block();
  expect(within(card).getAllByText('Skipped: its gap was fixed or dismissed')).toHaveLength(2);
  expect(within(card).getAllByText('Skipped: a published article covers it')).toHaveLength(1);
  expect(within(card).getAllByText('3 skipped')).toHaveLength(2);
});

test('a finished run links each draft, says what was skipped or failed and why, and offers the failed ones again', async () => {
  const current = offer({ status: 'done', chosen: 3, collection_id: gettingStarted, finished_at: '2026-12-14T10:05:00Z',
    estimate: { ...offer().estimate, drafts: 1, cost_micro_usd: 55_000 },
    topics: [{ ...topics[0], status: 'drafted', article: { id: articleID, title: 'Refunds', status: 'draft' } },
      { ...topics[1], status: 'skipped_covered' }, { ...topics[2], status: 'failed', error_code: 'overloaded' }] });
  const calls = open(() => current, { [`POST /api/v1/kb/gaps/import-drafts/${offerID}/start`]: () => json(202, { ...current, status: 'running', chosen: 1 }) });
  const card = await block();
  expect(within(card).getByText('1 draft ready to review · 1 skipped · 1 not drafted')).toBeInTheDocument();
  expect(within(card).getByText('Skipped: a published article covers it')).toBeInTheDocument();
  expect(within(card).getByText('Not drafted: the provider was busy')).toBeInTheDocument();
  expect(within(card).getByText('1 to draft again')).toBeInTheDocument();
  expect(within(card).getByRole('link', { name: 'Review and publish' })).toHaveAttribute('href', `/knowledge?status=draft&collection=${gettingStarted}`);
  fireEvent.click(within(card).getByRole('button', { name: 'Draft 1 again' }));
  await waitFor(() => expect(calls.filter((call) => call.method === 'POST')).toHaveLength(1));
  expect(calls.find((call) => call.method === 'POST')?.body).toEqual({ gap_ids: [addressID], collection_id: gettingStarted, cost_micro_usd: 55_000 });
});

test('"Not now" folds the offer to one line and "Show" opens it again; both are kept on the server', async () => {
  let current = offer();
  const calls = open(() => current, {
    [`PATCH /api/v1/kb/gaps/import-drafts/${offerID}`]: (call) => { current = { ...current, hidden: (call.body as { hidden: boolean }).hidden }; return json(200, current); },
  });
  const card = await block();
  const notNow = within(card).getByRole('button', { name: 'Not now' });
  notNow.focus();
  fireEvent.click(notNow);
  const line = await screen.findByRole('region', { name: 'Drafts for your Freshdesk import' });
  expect(within(line).getByText('3 topics')).toBeInTheDocument();
  expect(within(line).queryByRole('checkbox')).toBeNull();
  const show = within(line).getByRole('button', { name: 'Show' });
  expect(show).toHaveAttribute('aria-expanded', 'false');
  // The toggle keeps its place, so the focus stays on it: Not now becomes Show, and Show becomes Not now.
  expect(document.activeElement).toBe(show);
  fireEvent.click(show);
  expect(await block()).toBeInTheDocument();
  expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Not now' }));
  expect(calls.filter((call) => call.method === 'PATCH').map((call) => call.body)).toEqual([{ hidden: true }, { hidden: false }]);
});

test('reading, too few conversations, an own provider and a role that may not create articles each say so', async () => {
  let current = offer({ status: 'waiting', topics: [] });
  open(() => current);
  let card = await block();
  expect(within(card).getByText('Reading 412 solved conversations from your Freshdesk import…')).toBeInTheDocument();
  expect(within(card).getByText('Topics show here in a moment.')).toBeInTheDocument();
  cleanupAndRender();

  current = offer({ status: 'too_few', conversations_read: 12, topics: [] });
  open(() => current);
  card = await block();
  expect(within(card).getByText('Your Freshdesk import has 12 solved conversations from the last 90 days. Drafts need at least 20.')).toBeInTheDocument();
  expect(within(card).queryByRole('button', { name: /^Draft/ })).toBeNull();
  cleanupAndRender();

  current = offer({ estimate: { ...offer().estimate, billed_to: 'workspace', cost_micro_usd: null, per_draft_micro_usd: null, allowance_left_micro_usd: null, fits: null } });
  const calls = open(() => current, { [`POST /api/v1/kb/gaps/import-drafts/${offerID}/start`]: () => json(202, { ...current, status: 'running', chosen: 3 }) });
  card = await block();
  expect(within(card).getByText('About 22,500 tokens for 3 drafts')).toBeInTheDocument();
  expect(within(card).getByText('Billed to your own AI provider.')).toBeInTheDocument();
  fireEvent.click(within(card).getByRole('button', { name: 'Draft 3 articles' }));
  await waitFor(() => expect((calls.find((call) => call.method === 'POST')?.body as { cost_micro_usd: null }).cost_micro_usd).toBeNull());
  cleanupAndRender();

  current = offer();
  open(() => current, {}, permissionsOf('admin').filter((permission) => permission !== 'kb_articles:create'));
  card = await block();
  expect(within(card).queryByRole('checkbox')).toBeNull();
  expect(within(card).queryByRole('button', { name: 'Not now' })).toBeNull();
  expect(within(card).getByText('Someone who may create articles can draft these.')).toBeInTheDocument();
  expect(within(card).getByText('3 topics')).toBeInTheDocument();
});

test('while the collections load, the action never says that a collection is missing', async () => {
  let answer: (response: Response) => void = () => undefined;
  open(() => offer(), { 'GET /api/v1/kb/collections': () => new Promise<Response>((resolve) => { answer = resolve; }) });
  const card = await block();
  expect(within(card).queryByText(/Drafts go into a collection/)).toBeNull();
  expect(within(card).getByRole('button', { name: 'Draft 3 articles' })).toBeEnabled();
  answer(json(200, twoCollections));
  expect(await within(card).findByRole('combobox', { name: 'Into' })).toHaveValue(gettingStarted);
  expect(within(card).queryByText(/Drafts go into a collection/)).toBeNull();
});

test('a collection the last run used that is now in the trash is never sent: the person picks a live one', async () => {
  const trashed = '00000000-0000-4000-8000-000000000939';
  const current = offer({ status: 'stopped', stop_reason: 'stopped', chosen: 3, ended: 1, collection_id: trashed,
    topics: [{ ...topics[0], status: 'drafted', article: { id: articleID, title: 'Refunds', status: 'draft' } }, topics[1], topics[2]] });
  const calls = open(() => current, { [`POST /api/v1/kb/gaps/import-drafts/${offerID}/start`]: () => json(202, { ...current, status: 'running', chosen: 2, ended: 0 }) });
  const card = await block();
  fireEvent.change(await within(card).findByRole('combobox', { name: 'Into' }), { target: { value: billing } });
  fireEvent.click(within(card).getByRole('button', { name: 'Draft 2 more articles' }));
  await waitFor(() => expect(calls.find((call) => call.method === 'POST')?.body).toEqual({ gap_ids: [hoanID, addressID], collection_id: billing, cost_micro_usd: 110_000 }));
});

test('while the collections are not read yet, a press sends no collection and the server picks one', async () => {
  const current = offer();
  const calls = open(() => current, {
    'GET /api/v1/kb/collections': () => new Promise<Response>(() => undefined),
    [`POST /api/v1/kb/gaps/import-drafts/${offerID}/start`]: () => json(202, { ...current, status: 'running', chosen: 3 }),
  });
  const card = await block();
  fireEvent.click(within(card).getByRole('button', { name: 'Draft 3 articles' }));
  await waitFor(() => expect(calls.find((call) => call.method === 'POST')?.body).toEqual({ gap_ids: [refundID, hoanID, addressID], cost_micro_usd: 165_000 }));
});

test('a start that fails for no stated reason says so and can be pressed again', async () => {
  const current = offer();
  open(() => current, { [`POST /api/v1/kb/gaps/import-drafts/${offerID}/start`]: () => json(500) });
  const card = await block();
  fireEvent.click(within(card).getByRole('button', { name: 'Draft 3 articles' }));
  expect(await within(card).findByRole('alert')).toHaveTextContent('The drafts could not be started. Try again.');
  await waitFor(() => expect(within(card).getByRole('button', { name: 'Draft 3 articles' })).toBeEnabled());
});

// cleanupAndRender empties the page between the states one test walks through.
function cleanupAndRender() {
  cleanup();
  vi.unstubAllGlobals();
}
