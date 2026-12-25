import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, expect, test, vi } from 'vitest';
import { createQueryClient } from '../../query-client';
import { AutoDraftCard } from './ai-auto-draft';
import type { AIDraft } from './ai-draft-api';

const conversation = '22222222-2222-4222-8222-222222222222';

function draft(change: Partial<AIDraft> = {}): AIDraft {
  return { id: '55555555-5555-4555-8555-555555555555', conversation_id: conversation, status: 'ready', source: 'ai', cc: null, written_by: null, files: [], error_code: null, prompt: '', text: 'Hi Jordan, I refunded INV-20932.',
    missing_info: null, sources: [], lookups: [], warnings: [], model: 'claude-sonnet-5-5', outcome: null, similarity: null, sent_message_id: null, requested_by_agent_id: null,
    automatic: true, answers_message_id: '66666666-6666-4666-8666-666666666666', reply_needed: true, created_at: '2026-10-22T10:31:00Z', ready_at: '2026-10-22T10:31:20Z',
    decided_at: null, decided_by_name: null, restored_at: null, auto_send_candidate: null, would_auto_send: null, auto_send_excluded: null, gate_snapshot: null, auto_send_at: null, auto_send_stopped_at: null, auto_send_stopped_reason: null, auto_send_stopped_by_name: null, procedure: null, procedure_pick: null, procedure_chosen_by: null, ...change };
}

function serve(items: AIDraft[], onDiscard = vi.fn()) {
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    if (String(url).endsWith('/discard')) { onDiscard(); return new Response(JSON.stringify(items[0]), { status: 200, headers: { 'Content-Type': 'application/json' } }); }
    return new Response(JSON.stringify({ items, next_before: null }), { status: 200, headers: { 'Content-Type': 'application/json' } });
  }));
}

afterEach(() => vi.unstubAllGlobals());

const show = (props: { hasText?: boolean; onUse?: Parameters<typeof AutoDraftCard>[0]['onUse']; canManage?: boolean } = {}) => render(
  <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
    <AutoDraftCard conversationId={conversation} customerName="Jordan" timezone="UTC" hasText={props.hasText ?? false} canManage={props.canManage}
      onUse={props.onUse ?? vi.fn()} />
  </QueryClientProvider>);

test('a draft AI wrote for the customer waits above the reply box, and Use draft puts it in', async () => {
  serve([draft()]);
  const onUse = vi.fn();
  show({ onUse });
  expect(await screen.findByText(/Draft for Jordan’s message of/)).toBeInTheDocument();
  expect(screen.getByText('Written automatically · your team sees it')).toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Use draft' }));
  expect(onUse).toHaveBeenCalledWith('Hi Jordan, I refunded INV-20932.', 'replace', draft().id, []);
  // Once in the reply box it is not offered again.
  expect(screen.getByText('In your reply box. Edit it there, then send it.')).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Use draft' })).not.toBeInTheDocument();
});

test('Hide folds the draft to one line that still has its buttons; Show draft opens it', async () => {
  serve([draft()]);
  const onUse = vi.fn();
  show({ onUse });
  fireEvent.click(await screen.findByRole('button', { name: 'Hide' }));
  expect(screen.queryByText('Hi Jordan, I refunded INV-20932.')).not.toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Show draft' })).toHaveAttribute('aria-expanded', 'false');
  expect(screen.getByRole('button', { name: 'Show draft' })).toHaveFocus();
  fireEvent.click(screen.getByRole('button', { name: 'Show draft' }));
  expect(screen.getByText('Hi Jordan, I refunded INV-20932.')).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Hide' })).toHaveAttribute('aria-expanded', 'true');
  expect(screen.getByRole('button', { name: 'Hide' })).toHaveFocus();
  fireEvent.click(screen.getByRole('button', { name: 'Hide' }));
  fireEvent.click(screen.getByRole('button', { name: 'Use draft' }));
  expect(onUse).toHaveBeenCalledWith('Hi Jordan, I refunded INV-20932.', 'replace', draft().id, []);
});

test('what AI could not find is shown with the draft', async () => {
  serve([draft({ missing_info: 'Whether the printer is under warranty.' })]);
  show();
  expect(await screen.findByText('Whether the printer is under warranty.')).toBeInTheDocument();
  expect(screen.getByText('Not found by AI:')).toBeInTheDocument();
});

test('a newer draft stopped at a limit leaves the earlier one usable', async () => {
  serve([draft({ id: '77777777-7777-4777-8777-777777777777', status: 'cancelled', error_code: 'conversation_cap', text: null, ready_at: null }), draft()]);
  show();
  expect(await screen.findByText('No automatic draft for this message:')).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Use draft' })).toBeInTheDocument();
});

test('a failed draft can be tried again, which opens Draft with AI, or dismissed', async () => {
  const asked = vi.fn();
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    if (init?.method === 'POST') { asked(); return new Response(JSON.stringify(draft({ automatic: false, status: 'queued', text: null })), { status: 201, headers: { 'Content-Type': 'application/json' } }); }
    return new Response(JSON.stringify({ next_before: null, items: [draft({ status: 'failed', error_code: 'refused', text: null })] }), { status: 200, headers: { 'Content-Type': 'application/json' } });
  }));
  const onTryAgain = vi.fn();
  const { unmount } = render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
    <AutoDraftCard conversationId={conversation} timezone="UTC" hasText={false} onUse={vi.fn()} onTryAgain={onTryAgain} /></QueryClientProvider>);
  fireEvent.click(await screen.findByRole('button', { name: 'Try again' }));
  await waitFor(() => expect(onTryAgain).toHaveBeenCalled());
  expect(asked).toHaveBeenCalledTimes(1);
  unmount();
  show();
  fireEvent.click(await screen.findByRole('button', { name: 'Dismiss' }));
  expect(screen.queryByRole('alert')).not.toBeInTheDocument();
});

test('with text in the reply box nothing is replaced until a person picks', async () => {
  serve([draft()]);
  const onUse = vi.fn();
  show({ hasText: true, onUse });
  expect(await screen.findByText('Your reply box has text, so nothing was replaced.')).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Replace my text' })).toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Insert below' }));
  expect(onUse).toHaveBeenCalledWith(expect.any(String), 'below', draft().id, []);
  expect(screen.queryByRole('button', { name: 'Insert below' })).not.toBeInTheDocument();
});

test('while it is written, after the customer wrote again, and when no reply is needed', async () => {
  // The draft for the earlier message stays usable until the new one is written.
  serve([draft({ id: '77777777-7777-4777-8777-777777777777', status: 'queued', text: null, ready_at: null }), draft()]);
  const { unmount } = show();
  expect(await screen.findByText(/Jordan wrote again at/)).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Use draft' })).toBeInTheDocument();
  unmount();
  serve([draft({ reply_needed: false })]);
  show();
  expect(await screen.findByText('No reply needed')).toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Show draft' }));
  expect(screen.getByRole('button', { name: 'Use draft' })).toBeInTheDocument();
});

test('paused, capped, or failed: it says why and that Draft with AI still works; quiet when nobody needs it', async () => {
  serve([draft({ status: 'cancelled', error_code: 'allowance_reserved', text: null, ready_at: null })]);
  const { unmount } = show();
  expect(await screen.findByText(/they used their half of this month’s included AI/)).toBeInTheDocument();
  unmount();
  serve([draft({ status: 'failed', error_code: 'auth', text: null, ready_at: null })]);
  const failed = show({ canManage: true });
  expect(await screen.findByText(/the AI provider refused its key/)).toBeInTheDocument();
  expect(screen.getByRole('link', { name: 'Open AI settings' })).toBeInTheDocument();
  failed.unmount();
  serve([draft({ status: 'cancelled', error_code: 'answered', text: null, ready_at: null })]);
  const { container } = show();
  await waitFor(() => expect(container.querySelector('.ai-auto-draft')).toBeNull());
});

test('discard takes it away', async () => {
  const onDiscard = vi.fn();
  serve([draft()], onDiscard);
  show();
  fireEvent.click(await screen.findByRole('button', { name: 'Discard' }));
  await waitFor(() => expect(onDiscard).toHaveBeenCalled());
});

test('on a phone the draft starts folded whatever the screen height, so the conversation keeps the screen', async () => {
  // A 412×915 phone is taller than a short laptop (800 px), and still a phone: 44 rem wide or less.
  vi.stubGlobal('matchMedia', (query: string) => ({ matches: query.includes('max-width: 44rem'), media: query, addEventListener: vi.fn(), removeEventListener: vi.fn() }));
  serve([draft()]);
  show();
  expect(await screen.findByRole('button', { name: 'Show draft' })).toHaveAttribute('aria-expanded', 'false');
  expect(screen.queryByText('Hi Jordan, I refunded INV-20932.')).not.toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Use draft' })).toBeInTheDocument();
});

test('a tall wide screen still opens the draft', async () => {
  vi.stubGlobal('matchMedia', (query: string) => ({ matches: false, media: query, addEventListener: vi.fn(), removeEventListener: vi.fn() }));
  serve([draft()]);
  show();
  expect(await screen.findByText('Hi Jordan, I refunded INV-20932.')).toBeInTheDocument();
});

const writingID = '77777777-7777-4777-8777-777777777777';
const written = draft({ id: writingID, status: 'queued', text: null, ready_at: null });
const finished = draft({ id: writingID, text: 'Hi Jordan, the scanner is back too.' });
const answer = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });

// A server holding GET …/ai-drafts/{id}?wait=20 until the test answers it.
function holding(items: () => AIDraft[]) {
  const held: { resolve: (response: Response) => void; signal?: AbortSignal | null }[] = [];
  const lists = vi.fn();
  vi.stubGlobal('fetch', vi.fn((url: string, init?: RequestInit) => {
    if (String(url).includes(`/${writingID}`)) {
      expect(String(url)).toMatch(/\?wait=20$/);
      return new Promise<Response>((resolve) => held.push({ resolve, signal: init?.signal }));
    }
    lists();
    return Promise.resolve(answer({ items: items(), next_before: null }));
  }));
  return { held, lists };
}

test('a finished draft shows from the held request, with no poll', async () => {
  let items = [written];
  const server = holding(() => items);
  show();
  expect(await screen.findByText('AI is drafting a reply')).toBeInTheDocument();
  await waitFor(() => expect(server.held).toHaveLength(1));
  expect(server.lists).toHaveBeenCalledTimes(1);
  items = [finished];
  await act(async () => server.held[0].resolve(answer(finished)));
  expect(await screen.findByText('Hi Jordan, the scanner is back too.')).toBeInTheDocument();
});

test('the older ready draft is replaced by the one that finished', async () => {
  let items = [written, draft()];
  const server = holding(() => items);
  show();
  expect(await screen.findByText(/Jordan wrote again at/)).toBeInTheDocument();
  await waitFor(() => expect(server.held).toHaveLength(1));
  items = [finished, draft({ outcome: 'superseded' })];
  await act(async () => server.held[0].resolve(answer(finished)));
  expect(await screen.findByText('Hi Jordan, the scanner is back too.')).toBeInTheDocument();
  expect(screen.queryByText('Hi Jordan, I refunded INV-20932.')).not.toBeInTheDocument();
  expect(screen.queryByText(/Jordan wrote again at/)).not.toBeInTheDocument();
  // The list is read once more: the older draft is superseded there too.
  await waitFor(() => expect(server.lists).toHaveBeenCalledTimes(2));
});

test('a failed held request falls back to asking, then holds a request again', async () => {
  vi.useFakeTimers({ shouldAdvanceTime: true });
  try {
    let items = [written];
    const server = holding(() => items);
    show();
    await waitFor(() => expect(server.held).toHaveLength(1));
    await act(async () => server.held[0].resolve(answer({ error: { code: 'internal', message: 'no' } }, 500)));
    await act(() => vi.advanceTimersByTimeAsync(10_000));
    await waitFor(() => expect(server.held).toHaveLength(2));
    await waitFor(() => expect(server.lists.mock.calls.length).toBeGreaterThanOrEqual(2));
    items = [finished];
    await act(async () => server.held[1].resolve(answer(finished)));
    expect(await screen.findByText('Hi Jordan, the scanner is back too.')).toBeInTheDocument();
  } finally {
    vi.useRealTimers();
  }
});

test('leaving the conversation gives up its held request, so held requests never pile up', async () => {
  const server = holding(() => [written]);
  const { unmount } = show();
  await waitFor(() => expect(server.held).toHaveLength(1));
  unmount();
  expect(server.held[0].signal?.aborted).toBe(true);
});

// The customer wrote again while a draft was being written: a second one is queued behind it, which waits
// a minute for more messages. The one running ends first, so it is the one to wait for.
test('a draft still running is waited for, not the newer one queued behind it', async () => {
  const queued = draft({ id: '88888888-8888-4888-8888-888888888888', status: 'queued', text: null, ready_at: null });
  let items = [queued, { ...written, status: 'running' as const }];
  const server = holding(() => items);
  show();
  await waitFor(() => expect(server.held).toHaveLength(1));
  items = [queued, finished];
  await act(async () => server.held[0].resolve(answer(finished)));
  expect(await screen.findByText('Hi Jordan, the scanner is back too.')).toBeInTheDocument();
  expect(screen.getByText(/Jordan wrote again at/)).toBeInTheDocument();
});

// Leaving gives the held request up, so the draft cached for it may still say queued when the list says it
// runs. That old copy must not move the wait to the draft queued behind it.
test('back in the conversation, the running draft is still the one waited for', async () => {
  const behind = draft({ id: '88888888-8888-4888-8888-888888888888', status: 'queued', text: null, ready_at: null });
  let items = [written];
  const held: string[] = [];
  vi.stubGlobal('fetch', vi.fn((url: string, init?: RequestInit) => {
    const id = /ai-drafts\/([0-9a-f-]+)/.exec(url)?.[1];
    if (!id) return Promise.resolve(answer({ items, next_before: null }));
    held.push(id);
    return new Promise<Response>((_, reject) => init?.signal?.addEventListener('abort', () => reject(new DOMException('gone', 'AbortError'))));
  }));
  // The app's own client: what it keeps and when it reads again is what goes wrong here.
  const client = createQueryClient();
  const page = (shown: boolean) => <QueryClientProvider client={client}>
    {shown && <AutoDraftCard conversationId={conversation} customerName="Jordan" timezone="UTC" hasText={false} onUse={vi.fn()} />}</QueryClientProvider>;
  const view = render(page(true));
  await waitFor(() => expect(held).toEqual([writingID]));
  items = [behind, { ...written, status: 'running' }];
  await act(() => client.invalidateQueries({ queryKey: ['ai-drafts', conversation] }));
  view.rerender(page(false));
  view.rerender(page(true));
  await waitFor(() => expect(held.length).toBeGreaterThan(1));
  await act(() => client.invalidateQueries({ queryKey: ['ai-drafts', conversation] }));
  await act(() => new Promise<void>((resolve) => setTimeout(resolve, 100)));
  expect(held.at(-1)).toBe(writingID);
});

test('a folded draft that is for a person says so and must be opened before it is used', async () => {
  // On a phone or a short screen every draft starts folded.
  vi.stubGlobal('matchMedia', () => ({ matches: true }));
  serve([draft({ procedure: { id: '77777777-7777-4777-8777-777777777777', name: 'Refund request', version: 1, chosen_by: 'ai', handed_off: true, handoff_reason: 'Over $500' } })]);
  show();
  expect(await screen.findByText('This one is for a person')).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Use draft' })).not.toBeInTheDocument();
});
