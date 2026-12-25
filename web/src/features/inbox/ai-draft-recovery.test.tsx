import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, expect, test, vi } from 'vitest';
import { PermissionsContext } from '../../lib/permissions-context';
import { procedure } from '../settings/procedures/procedures-fixtures';
import { AIDraftPanel } from './ai-draft-panel';
afterEach(() => vi.unstubAllGlobals());
const c = '22222222-2222-4222-8222-222222222222', agent = '33333333-3333-4333-8333-333333333333', refunds = '77777777-7777-4777-8777-777777777777';
const json = (b: unknown, status = 200) => new Response(JSON.stringify(b), { status, headers: { 'Content-Type': 'application/json' } });
const draft = (x: object) => ({ id: '55555555-5555-4555-8555-555555555555', conversation_id: c, status: 'ready', source: 'ai', cc: null, written_by: null, files: [], error_code: null, prompt: 'p', text: 'Hi Maya.',
  missing_info: null, sources: [], lookups: [], warnings: [], model: 'm', outcome: null, similarity: null, sent_message_id: null, requested_by_agent_id: agent, automatic: false, answers_message_id: null, reply_needed: null,
  created_at: '2026-12-24T10:00:00Z', ready_at: '2026-12-24T10:00:05Z', decided_at: null, decided_by_name: null, restored_at: null, auto_send_candidate: null, would_auto_send: null, auto_send_excluded: null, gate_snapshot: null,
  auto_send_at: null, auto_send_stopped_at: null, auto_send_stopped_reason: null, auto_send_stopped_by_name: null, procedure: { id: refunds, name: 'Refund request', version: 3, chosen_by: 'person', handed_off: false, handoff_reason: null }, procedure_pick: null, procedure_chosen_by: 'person', ...x });
const show = () => render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><PermissionsContext.Provider value={['ai_assist:read']}>
  <AIDraftPanel conversationId={c} agentId={agent} hasText={false} onUse={vi.fn()} onClose={vi.fn()} /></PermissionsContext.Provider></QueryClientProvider>);
const serve = (first: object, retry: () => Response, items: unknown[] = []) => { let stored = first; vi.stubGlobal('fetch', vi.fn(async (u: string, i?: RequestInit) => {
  if (u.startsWith('/api/v1/ai/procedures')) return json({ items, limit: 50, live_limit: 20, suggestion: null });
  if (i?.method === 'POST' && u.endsWith('/ai-drafts')) return retry();
  if (u.includes('/ai-drafts/')) return json(stored = draft({ status: 'failed', text: null, error_code: 'timeout' }));
  return json({ items: [stored], next_before: null }); })); };
test('says so when Try again asks for a procedure turned off meanwhile', async () => {
  let posts = 0;
  vi.stubGlobal('fetch', vi.fn(async (u: string, i?: RequestInit) => {
    if (u.startsWith('/api/v1/ai/procedures')) return json({ items: [], limit: 50, live_limit: 20, suggestion: null });
    if (i?.method === 'POST') return ++posts === 1 ? json(draft({ status: 'running', text: null }), 201) : json({ error: { code: 'procedure_not_live', message: 'off' } }, 409);
    if (u.includes('/ai-drafts/')) return json(draft({ status: 'failed', text: null, error_code: 'timeout' }));
    return json({ items: [], next_before: null });
  }));
  show();
  fireEvent.click(await screen.findByRole('button', { name: 'Write draft' }));
  fireEvent.click(await screen.findByRole('button', { name: 'Try again' }));
  await waitFor(() => expect(screen.getByText(/That procedure was just turned off/)).toBeInTheDocument());
});
test('says why when Try again is refused for another reason', async () => {
  let posts = 0;
  vi.stubGlobal('fetch', vi.fn(async (u: string, i?: RequestInit) => {
    if (u.startsWith('/api/v1/ai/procedures')) return json({ items: [], limit: 50, live_limit: 20, suggestion: null });
    if (i?.method === 'POST') return ++posts === 1 ? json(draft({ status: 'running', text: null }), 201) : json({ error: { code: 'ai_busy', message: 'Too many drafts at once.' } }, 409);
    if (u.includes('/ai-drafts/')) return json(draft({ status: 'failed', text: null, error_code: 'timeout' }));
    return json({ items: [], next_before: null });
  }));
  show();
  fireEvent.click(await screen.findByRole('button', { name: 'Write draft' }));
  fireEvent.click(await screen.findByRole('button', { name: 'Try again' }));
  expect(await screen.findByText('Too many drafts at once.')).toBeInTheDocument();
});
test('gives Choose one a focus when no procedure is live any more', async () => {
  serve(draft({ procedure: null, procedure_pick: 'failed', procedure_chosen_by: 'ai' }), () => json({}));
  show();
  fireEvent.click(await screen.findByRole('button', { name: 'Choose one' }));
  await act(async () => { await new Promise((r) => setTimeout(r, 30)); });
  expect(document.activeElement).not.toBe(document.body);
});
test('Choose one on a draft written a moment ago focuses the Procedure field', async () => {
  vi.stubGlobal('fetch', vi.fn(async (u: string, i?: RequestInit) => {
    if (u.startsWith('/api/v1/ai/procedures')) return json({ items: [procedure({ id: refunds, live_version: 1 })], limit: 50, live_limit: 20, suggestion: null });
    if (i?.method === 'POST') return json(draft({ status: 'running', text: null }), 201);
    if (u.includes('/ai-drafts/')) return json(draft({ procedure: null, procedure_pick: 'failed', procedure_chosen_by: 'ai' }));
    return json({ items: [], next_before: null });
  }));
  show();
  await screen.findByLabelText('Procedure');
  fireEvent.click(screen.getByRole('button', { name: 'Write draft' }));
  fireEvent.click(await screen.findByRole('button', { name: 'Choose one' }));
  await act(async () => { await new Promise((done) => setTimeout(done, 30)); });
  expect(screen.getByLabelText('Procedure')).toHaveFocus();
});
