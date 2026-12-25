import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, fireEvent, render, screen, within } from '@testing-library/react';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { AutoDraftCard } from './ai-auto-draft';
import type { AIDraft } from './ai-draft-api';

// A reply AI holds to send by itself (#281): when it goes, Stop, and Use draft or Discard stopping it first.

const conversation = '22222222-2222-4222-8222-222222222222';
const now = new Date('2026-11-29T15:43:00Z');

function draft(change: Partial<AIDraft> = {}): AIDraft {
  return { id: '55555555-5555-4555-8555-555555555555', conversation_id: conversation, status: 'ready', source: 'ai', cc: null, written_by: null, files: [], error_code: null, prompt: '',
    text: 'Hi Jordan, open tray two and pull the paper out.', missing_info: null, sources: [], lookups: [], warnings: [], model: 'claude-sonnet-5-5', outcome: null, similarity: null,
    sent_message_id: null, requested_by_agent_id: null, automatic: true, answers_message_id: '66666666-6666-4666-8666-666666666666', reply_needed: true,
    created_at: '2026-11-29T15:42:00Z', ready_at: '2026-11-29T15:42:10Z', decided_at: null, decided_by_name: null, restored_at: null, auto_send_candidate: null,
    would_auto_send: null, auto_send_excluded: null, gate_snapshot: null, auto_send_at: '2026-11-29T15:47:10Z', auto_send_stopped_at: null, auto_send_stopped_reason: null,
    auto_send_stopped_by_name: null, procedure: null, procedure_pick: null, procedure_chosen_by: null, ...change };
}

const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });

// serve answers the drafts list with each answer of lists in turn (the last one stays), and Stop with stop().
function serve(lists: AIDraft[][], stop: () => Response = () => json(draft({ auto_send_stopped_at: now.toISOString(), auto_send_stopped_reason: 'stopped', auto_send_stopped_by_name: 'Sam' }))) {
  let read = 0;
  const calls: { url: string; body?: string }[] = [];
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    calls.push({ url: String(url), body: init?.body as string | undefined });
    if (String(url).endsWith('/auto-send/stop')) return stop();
    if (String(url).endsWith('/discard')) return json(draft({ outcome: 'discarded' }));
    const items = lists[Math.min(read, lists.length - 1)];
    read += 1;
    return json({ items, next_before: null });
  }));
  return calls;
}

beforeEach(() => { vi.useFakeTimers({ shouldAdvanceTime: true, now }); });
afterEach(() => { vi.useRealTimers(); vi.unstubAllGlobals(); });

const show = (onUse = vi.fn()) => render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
  <AutoDraftCard conversationId={conversation} customerName="Jordan" timezone="UTC" hasText={false} onUse={onUse} /></QueryClientProvider>);

test('a held reply says when AI sends it, in whole minutes, with the whole text and Stop', async () => {
  serve([[draft()]]);
  show();
  const card = await screen.findByRole('region', { name: 'Automatic AI draft' });
  expect(within(card).getByText('AI sends this at 3:47 PM')).toBeVisible();
  expect(within(card).getByRole('timer')).toHaveTextContent('in 4 min');
  expect(within(card).getByText('Hi Jordan, open tray two and pull the paper out.')).toBeVisible();
  expect(within(card).getByRole('status')).toHaveTextContent('AI will send this reply at 3:47 PM unless someone stops it.');
  // Never folded: it goes out, so it is never behind Show draft.
  expect(within(card).queryByRole('button', { name: 'Show draft' })).toBeNull();
  expect(within(card).getByRole('button', { name: 'Stop AI sending this reply' })).toBeVisible();
});

test('Stop stops it, and the card turns into a draft that says who stopped it', async () => {
  const calls = serve([[draft()], [draft({ auto_send_stopped_at: now.toISOString(), auto_send_stopped_reason: 'stopped', auto_send_stopped_by_name: 'Sam' })]]);
  show();
  await act(async () => { fireEvent.click(await screen.findByRole('button', { name: 'Stop AI sending this reply' })); });
  expect(calls.find((call) => call.url.endsWith('/auto-send/stop'))?.body).toBe(JSON.stringify({ reason: 'stopped' }));
  expect(await screen.findByText('Stopped by Sam.')).toBeVisible();
  expect(screen.queryByRole('button', { name: 'Stop AI sending this reply' })).toBeNull();
  expect(screen.getByRole('button', { name: 'Use draft' })).toBeVisible();
});

test('Use draft stops it first, then puts it in the reply box', async () => {
  const calls = serve([[draft()]]);
  const onUse = vi.fn();
  show(onUse);
  await act(async () => { fireEvent.click(await screen.findByRole('button', { name: 'Use draft' })); });
  expect(calls.find((call) => call.url.endsWith('/auto-send/stop'))?.body).toBe(JSON.stringify({ reason: 'used_or_discarded' }));
  expect(onUse).toHaveBeenCalledWith('Hi Jordan, open tray two and pull the paper out.', 'replace', draft().id, []);
  expect(screen.getByText('In your reply box. AI will not send it.')).toBeVisible();
});

test('a Stop that comes after AI sent it says so and offers to reply again; a failed one offers Try again', async () => {
  serve([[draft()]], () => json({ error: { code: 'already_sent', message: 'AI already sent this reply.' } }, 409));
  const { unmount } = show();
  await act(async () => { fireEvent.click(await screen.findByRole('button', { name: 'Stop AI sending this reply' })); });
  expect(await screen.findByRole('alert')).toHaveTextContent('AI already sent this reply at 3:47 PM. Reply again to correct it.');
  expect(screen.getByRole('button', { name: 'Reply' })).toBeVisible();
  unmount();
  serve([[draft()]], () => { throw new TypeError('network'); });
  show();
  await act(async () => { fireEvent.click(await screen.findByRole('button', { name: 'Stop AI sending this reply' })); });
  expect(await screen.findByRole('alert')).toHaveTextContent('The reply could not be stopped. Try again.');
  expect(screen.getByRole('button', { name: 'Try again' })).toBeVisible();
});

test('a reply that did not go says why: Auto turned off, an article no longer ready', async () => {
  serve([[draft({ auto_send_stopped_at: now.toISOString(), auto_send_stopped_reason: 'switched_off' })]]);
  const { unmount } = show();
  expect(await screen.findByText(/Auto was turned off\./)).toBeVisible();
  unmount();
  serve([[draft({ auto_send_stopped_at: now.toISOString(), auto_send_stopped_reason: 'gate_closed' })]]);
  show();
  expect(await screen.findByText(/an article it cites is no longer ready\./)).toBeVisible();
});

test('a reply held back because the conversation is kept in sync with Freshdesk says so calmly, with no link', async () => {
  serve([[draft({ auto_send_stopped_at: now.toISOString(), auto_send_stopped_reason: 'synced_from_freshdesk' })]]);
  show();
  expect(await screen.findByText(/kept in sync with Freshdesk, so replies go out from Freshdesk until your team switches\./)).toBeVisible();
  expect(screen.queryByRole('link', { name: 'See readiness' })).not.toBeInTheDocument();
});

test('a reply that did not go because the workspace check no longer passes says so, with the way to readiness', async () => {
  serve([[draft({ auto_send_stopped_at: now.toISOString(), auto_send_stopped_reason: 'workspace_not_ready' })]]);
  show();
  expect(await screen.findByText(/the workspace check no longer passes\./)).toBeVisible();
  expect(screen.getByRole('link', { name: 'See readiness' })).toHaveAttribute('href', '/settings/ai');
});
