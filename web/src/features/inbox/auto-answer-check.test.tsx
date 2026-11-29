import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, fireEvent, render, screen, within } from '@testing-library/react';
import { afterEach, expect, test, vi } from 'vitest';
import type { Message } from '../../api/schemas';
import { PermissionsContext } from '../../lib/permissions-context';
import { TimelinePanel } from './timeline-panel';

// A reply AI sent by itself (#281): its byline names AI and the article, and the check line under it asks a person.

const conversation = '11111111-1111-4111-8111-111111111111';
const draftID = '44444444-4444-4444-8444-444444444444';
const long = 'Clear a paper jam on the office printer in tray two';
const base = { reply_number: null, conversation_id: conversation, author_agent_id: null, author_name: null, body_html: null, origin: null, attachments: [], cc: [],
  delivery: null, email: null, agent_token: null, ai_draft_source: 'ai' as const, drafted_by: null, agent_request_id: null, kind: 'outgoing' as const };
type AutoAnswer = NonNullable<Message['auto_answer']>;
const sent = (auto: Partial<AutoAnswer> = {}, articles = [{ id: '00000000-0000-4000-8000-000000000001', number: 4, title: long }]): Message => ({
  ...base, id: '33333333-3333-4333-8333-333333333333', body: 'Open tray two.', created_at: '2026-11-29T10:05:00Z', ai_draft_id: draftID, ai_draft_outcome: 'auto_sent',
  auto_answer: { draft_id: draftID, check: 'needed', verdict: null, checked_by_name: null, checked_at: null, articles, feedback: null, feedback_at: null,
    feedback_changed_from: null, feedback_unassigned: false, resolution: null, resolved_at: null, ...auto } });

afterEach(() => vi.unstubAllGlobals());

function serve() {
  const calls: { url: string; method?: string; body?: string }[] = [];
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    calls.push({ url: String(url), method: init?.method, body: init?.body as string | undefined });
    if (init?.method === 'DELETE') return new Response(null, { status: 204 });
    return new Response(JSON.stringify({ draft_id: draftID, verdict: JSON.parse(String(init?.body ?? '{}')).verdict ?? 'right', checked_by_name: 'Sam', checked_at: '2026-11-29T10:10:00Z' }),
      { status: 200, headers: { 'Content-Type': 'application/json' } });
  }));
  return calls;
}

const show = (items: Message[], permissions?: string[], next?: { left: number; onNext: () => void }) => render(
  <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
    <PermissionsContext.Provider value={permissions}><TimelinePanel items={items} timezone="UTC" checkNext={next} /></PermissionsContext.Provider>
  </QueryClientProvider>);

test('the byline says AI sent it and cites the article, cut to 28 characters with the full title on hover', () => {
  serve();
  show([sent()]);
  const reply = screen.getByRole('article');
  expect(within(reply).getByText('Sent by AI')).toBeVisible();
  const link = within(reply).getByRole('link', { name: 'Clear a paper jam on the of…' });
  expect(link).toHaveAttribute('href', '/knowledge/articles/00000000-0000-4000-8000-000000000001');
  expect(link).toHaveAttribute('title', long);
  expect(within(reply).queryByText(/From an AI draft/)).toBeNull();
});

test('to check: Right saves the check, names who and when, and Undo takes it back', async () => {
  const calls = serve();
  const { rerender } = show([sent()]);
  const group = await screen.findByRole('group', { name: 'Check AI’s answer' });
  expect(screen.getByText(/was this answer right\?/)).toBeVisible();
  await act(async () => { fireEvent.click(within(group).getByRole('button', { name: 'Right' })); });
  expect(calls[0]).toMatchObject({ url: `/api/v1/conversations/${conversation}/ai-drafts/${draftID}/check`, method: 'PUT', body: JSON.stringify({ verdict: 'right' }) });
  expect(screen.getByText('Checked right.', { selector: '[role="status"]' })).toBeInTheDocument();
  rerender(<QueryClientProvider client={new QueryClient()}><TimelinePanel items={[sent({ verdict: 'right', checked_by_name: 'Sam', checked_at: '2026-11-29T10:10:00Z' })]} timezone="UTC" /></QueryClientProvider>);
  expect(await screen.findByText(/^Checked right by Sam · /)).toBeVisible();
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: 'Undo' })); });
  expect(calls.at(-1)).toMatchObject({ method: 'DELETE' });
});

test('wrong says AI stopped sending from the article, with the ways to correct it', async () => {
  serve();
  show([sent({ verdict: 'wrong', checked_by_name: 'Sam', checked_at: '2026-11-29T10:10:00Z' })]);
  expect(await screen.findByText(`Checked wrong by Sam. AI stopped sending from “${long}” until 10 more drafts from it are sent as written.`)).toBeVisible();
  expect(screen.getByRole('button', { name: 'Reply to correct' })).toBeVisible();
  expect(screen.getByRole('link', { name: 'Edit article' })).toHaveAttribute('href', '/knowledge/articles/00000000-0000-4000-8000-000000000001');
  expect(screen.getByRole('button', { name: 'Undo' })).toBeVisible();
});

test('not picked for a check can still be checked; someone who cannot send sees only the words', async () => {
  serve();
  const { unmount } = show([sent({ check: 'not_needed' })]);
  fireEvent.click(await screen.findByRole('button', { name: 'Check anyway' }));
  expect(screen.getByRole('button', { name: 'Right' })).toBeVisible();
  unmount();
  show([sent()], ['messages:read']);
  expect(await screen.findByText(/was this answer right\?/)).toBeVisible();
  expect(screen.queryByRole('button', { name: 'Right' })).toBeNull();
});

test('inside the list to check, a check offers the next one', async () => {
  serve();
  const onNext = vi.fn();
  show([sent()], undefined, { left: 2, onNext });
  await act(async () => { fireEvent.click(await screen.findByRole('button', { name: 'Wrong' })); });
  fireEvent.click(await screen.findByRole('button', { name: 'Next to check (2 left)' }));
  expect(onNext).toHaveBeenCalled();
});
