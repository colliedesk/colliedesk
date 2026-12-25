import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import type { ReactNode } from 'react';
import { afterEach, expect, test, vi } from 'vitest';
import { PermissionsContext } from '../../lib/permissions-context';
import { AutoDraftCard } from './ai-auto-draft';
import { ProcedureLine } from './ai-draft-procedure';
import type { AIDraft } from './ai-draft-api';
import { AIDraftPanel } from './ai-draft-panel';

const conversation = '22222222-2222-4222-8222-222222222222';
const agent = '33333333-3333-4333-8333-333333333333';
const refunds = '77777777-7777-4777-8777-777777777777';
const address = '88888888-8888-4888-8888-888888888888';

const followed = (change: Partial<NonNullable<AIDraft['procedure']>> = {}): NonNullable<AIDraft['procedure']> =>
  ({ id: refunds, name: 'Refund request', version: 3, chosen_by: 'ai', handed_off: false, handoff_reason: null, ...change });

function draft(change: Partial<AIDraft> = {}): AIDraft {
  return { id: '55555555-5555-4555-8555-555555555555', conversation_id: conversation, status: 'ready', source: 'ai', cc: null, written_by: null, files: [], error_code: null, prompt: '', text: 'Hi Maya, the refund is approved.',
    missing_info: null, sources: [], lookups: [], warnings: [], model: 'claude-sonnet-5-5', outcome: null, similarity: null, sent_message_id: null, requested_by_agent_id: agent, automatic: false,
    answers_message_id: null, reply_needed: null, created_at: '2026-12-24T10:00:00Z', ready_at: '2026-12-24T10:00:05Z', decided_at: null, decided_by_name: null, restored_at: null, auto_send_candidate: null,
    would_auto_send: null, auto_send_excluded: null, gate_snapshot: null, auto_send_at: null, auto_send_stopped_at: null, auto_send_stopped_reason: null, auto_send_stopped_by_name: null,
    procedure: followed(), procedure_pick: 'picked', procedure_chosen_by: change.procedure?.chosen_by ?? 'ai', ...change };
}

const listed = (name: string, id: string, live: number | null) => ({ id, name, use_when: 'x', steps: 'y', hand_off_when: '', tools: [], version: 3, live_version: live,
  numbers_30d: { drafts: 0, sent: 0, corrected: 0, handed_off: 0, resolved: 0, cost_micro_usd: null }, last_replay: null, last_change: null,
  created_at: '2026-12-01T00:00:00Z', updated_at: '2026-12-01T00:00:00Z', deleted_at: null, purges_at: null, origin: 'person', needs_confirmation: false, warnings: [], source_conversations: [] });
const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });

function serve({ drafts = [] as AIDraft[], procedures = [listed('Refund request', refunds, 3), listed('Change of address', address, null)], create }: {
  drafts?: AIDraft[]; procedures?: ReturnType<typeof listed>[]; create?: (body: Record<string, unknown>) => Response;
} = {}) {
  const sent: Record<string, unknown>[] = [];
  let lists = 0;
  vi.stubGlobal('fetch', vi.fn(async (input: string, init?: RequestInit) => {
    if (input.startsWith('/api/v1/ai/procedures')) { lists += 1; return json({ items: procedures, limit: 50, live_limit: 20, suggestion: null }); }
    if (init?.method === 'POST' && input.endsWith('/ai-drafts')) {
      const body = JSON.parse(String(init.body)) as Record<string, unknown>;
      sent.push(body);
      return create?.(body) ?? json(draft({ status: 'queued', text: null }), 202);
    }
    const one = drafts.find((item) => input.includes(`/ai-drafts/${item.id}`));
    return json(one ?? { items: drafts, next_before: null });
  }));
  return { sent, lists: () => lists };
}

afterEach(() => vi.unstubAllGlobals());

const wrap = (node: ReactNode, permissions = ['ai_assist:read', 'ai_settings:read']) => <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
  <PermissionsContext.Provider value={permissions}>{node}</PermissionsContext.Provider></QueryClientProvider>;
const panel = (permissions?: string[]) => render(wrap(<AIDraftPanel conversationId={conversation} agentId={agent} hasText={false} onUse={vi.fn()} onClose={vi.fn()} />, permissions));
const card = (props: { onTryAgain?: () => void } = {}) => <AutoDraftCard conversationId={conversation} customerName="Maya" timezone="UTC" hasText={false} onUse={vi.fn()} onTryAgain={props.onTryAgain} />;
const line = () => document.querySelector('.ai-procedure') as HTMLElement;

test('a draft says which procedure it follows, linking to it in a new tab', async () => {
  serve({ drafts: [draft()] });
  panel();
  expect(await screen.findByText('Hi Maya, the refund is approved.')).toBeInTheDocument();
  expect(line()).toHaveTextContent('Follows Refund request (opens in a new tab), version 3');
  const link = within(line()).getByRole('link', { name: /Refund request/ });
  expect(link).toHaveAttribute('href', `/settings/ai#procedure-${refunds}`);
  expect(link).toHaveAttribute('target', '_blank');
  // The line comes before the draft's text.
  expect(line().compareDocumentPosition(screen.getByText('Hi Maya, the refund is approved.')) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
});

test.each([
  ['a reader without the settings page', draft(), ['ai_assist:read'], 'Follows Refund request, version 3'],
  ['a deleted procedure', draft({ procedure: followed({ id: null }) }), undefined, 'Follows Refund request, version 3'],
  // The server keeps no pick for a procedure a person chose.
  ['their own choice', draft({ procedure: followed({ id: null, chosen_by: 'person' }), procedure_pick: null }), undefined, 'Follows Refund request, version 3, chosen by you'],
  ['nothing fitting', draft({ procedure: null, procedure_pick: 'none' }), undefined, 'No procedure fits this request'],
  ['their choice of none', draft({ procedure: null, procedure_pick: 'none', procedure_chosen_by: 'person' }), undefined, 'Written without a procedure, chosen by you'],
])('the line says %s', async (_name, item, permissions, words) => {
  serve({ drafts: [item] });
  panel(permissions);
  await screen.findByText('Hi Maya, the refund is approved.');
  expect(line().textContent).toBe(words);
  expect(within(line()).queryByRole('link')).toBeNull();
});

test('a draft no procedure was asked for has no line', async () => {
  serve({ drafts: [draft({ procedure: null, procedure_pick: null })] });
  panel();
  await screen.findByText('Hi Maya, the refund is approved.');
  expect(line()).toBeNull();
});

test('a hand-off says why, over the line, and the draft can still be used', async () => {
  serve({ drafts: [draft({ procedure: followed({ handed_off: true, handoff_reason: 'The order is over $500.' }) })] });
  panel();
  const alert = await screen.findByRole('alert');
  expect(alert).toHaveTextContent('This one is for a person. The order is over $500. Reply yourself, or use the draft as a start.');
  expect(alert.compareDocumentPosition(line()) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  expect(screen.getByRole('button', { name: 'Use draft' })).toBeInTheDocument();
});

test('when AI could not choose, Choose one opens the form with the Procedure field focused', async () => {
  serve({ drafts: [draft({ procedure: null, procedure_pick: 'failed' })] });
  panel();
  await screen.findByText('Hi Maya, the refund is approved.');
  expect(line()).toHaveTextContent('Could not choose a procedure. This draft follows none, and nothing was looked up.');
  fireEvent.click(screen.getByRole('button', { name: 'Choose one' }));
  await waitFor(() => expect(screen.getByLabelText('Procedure')).toHaveFocus());
});

test('the form offers only live procedures and sends the choice', async () => {
  const api = serve();
  panel();
  const select = await screen.findByLabelText('Procedure');
  expect(within(select).getAllByRole('option').map((o) => o.textContent)).toEqual(['Let AI choose', 'Refund request', 'No procedure']);
  fireEvent.click(screen.getByRole('button', { name: 'Write draft' }));
  await waitFor(() => expect(api.sent).toHaveLength(1));
  expect(api.sent[0]).toEqual({ prompt: '' });
});

test.each([[refunds, refunds], ['none', 'none']])('choosing %s sends it as procedure_id', async (value, wanted) => {
  const api = serve();
  panel();
  fireEvent.change(await screen.findByLabelText('Procedure'), { target: { value } });
  fireEvent.click(screen.getByRole('button', { name: 'Write draft' }));
  await waitFor(() => expect(api.sent).toEqual([{ prompt: '', procedure_id: wanted }]));
});

test('with no live procedure there is no field', async () => {
  serve({ procedures: [listed('Change of address', address, null)] });
  panel();
  await screen.findByRole('button', { name: 'Write draft' });
  await new Promise((resolve) => setTimeout(resolve, 20));
  expect(screen.queryByLabelText('Procedure')).toBeNull();
});

test('a procedure turned off meanwhile says so and the list is read again', async () => {
  const api = serve({ create: () => json({ error: { code: 'procedure_not_live', message: 'not live' } }, 409) });
  panel();
  fireEvent.change(await screen.findByLabelText('Procedure'), { target: { value: refunds } });
  const before = api.lists();
  fireEvent.click(screen.getByRole('button', { name: 'Write draft' }));
  expect(await screen.findByRole('alert')).toHaveTextContent('That procedure was just turned off. Pick another one.');
  await waitFor(() => expect(api.lists()).toBeGreaterThan(before));
});

test('a teammate’s choice is not called yours', () => {
  render(wrap(<ProcedureLine draft={draft({ procedure: followed({ chosen_by: 'person' }), procedure_chosen_by: 'person', requested_by_agent_id: '99999999-9999-4999-8999-999999999999' })} agentId={agent} />));
  expect(line()).toHaveTextContent('chosen by a person');
  expect(line()).not.toHaveTextContent('chosen by you');
});

test('New draft keeps the choice of the draft it replaces', async () => {
  serve({ drafts: [draft({ procedure: followed({ chosen_by: 'person' }) })] });
  panel();
  fireEvent.click(await screen.findByRole('button', { name: 'New draft' }));
  await waitFor(() => expect(screen.getByLabelText('Procedure')).toHaveValue(refunds));
});

test('New draft keeps the choice of no procedure', async () => {
  serve({ drafts: [draft({ procedure: null, procedure_pick: 'none', procedure_chosen_by: 'person' })] });
  panel();
  fireEvent.click(await screen.findByRole('button', { name: 'New draft' }));
  await waitFor(() => expect(screen.getByLabelText('Procedure')).toHaveValue('none'));
});

test('a failed draft tried again keeps the procedure a person chose', async () => {
  const failed = draft({ status: 'failed', text: null, error_code: 'refused', prompt: 'Be kind', procedure: followed({ chosen_by: 'person' }) });
  const api = serve({ drafts: [failed], create: () => json(failed, 202) });
  panel();
  fireEvent.change(await screen.findByLabelText('Procedure'), { target: { value: refunds } });
  fireEvent.click(screen.getByRole('button', { name: 'Write draft' }));
  fireEvent.click(await screen.findByRole('button', { name: 'Try again' }));
  await waitFor(() => expect(api.sent).toHaveLength(2));
  expect(api.sent[1]).toEqual({ prompt: 'Be kind', procedure_id: refunds });
});

const automatic = (change: Partial<AIDraft> = {}) => draft({ automatic: true, requested_by_agent_id: null, answers_message_id: '66666666-6666-4666-8666-666666666666', reply_needed: true, ...change });

test('an automatic draft shows its line, and a folded one for a person must be opened', async () => {
  serve({ drafts: [automatic({ procedure: followed({ handed_off: true, handoff_reason: 'A lawyer' }), reply_needed: false })] });
  render(wrap(card()));
  expect(await screen.findByText('This one is for a person')).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Use draft' })).toBeNull();
  fireEvent.click(screen.getByRole('button', { name: 'Show draft' }));
  expect(screen.getByRole('alert')).toHaveTextContent('This one is for a person. A lawyer. Reply yourself, or use the draft as a start.');
  expect(line()).toHaveTextContent('Follows Refund request');
});

test('a folded draft says AI could not choose a procedure', async () => {
  serve({ drafts: [automatic({ procedure: null, procedure_pick: 'failed', reply_needed: false })] });
  render(wrap(card()));
  expect(await screen.findByText('Could not choose a procedure')).toBeInTheDocument();
});

test.each([['procedure', 'it follows a procedure, so a person sends it.'], ['procedure_pick_failed', 'it could not choose a procedure.']] as const)(
  'AI did not send it because %s', async (reason, words) => {
    serve({ drafts: [automatic({ auto_send_stopped_at: '2026-12-24T10:00:10Z', auto_send_stopped_reason: reason })] });
    render(wrap(card()));
    expect(await screen.findByText('AI did not send this:')).toBeInTheDocument();
    expect(screen.getByText('AI did not send this:').parentElement).toHaveTextContent(words);
  });

test('Choose one on the automatic draft opens Draft with AI on the Procedure field', async () => {
  serve({ drafts: [automatic({ procedure: null, procedure_pick: 'failed' })] });
  const onTryAgain = vi.fn();
  const view = render(wrap(card({ onTryAgain })));
  fireEvent.click(await screen.findByRole('button', { name: 'Choose one' }));
  expect(onTryAgain).toHaveBeenCalled();
  view.unmount();
  serve({ drafts: [automatic({ procedure: null, procedure_pick: 'failed' })] });
  panel();
  await waitFor(() => expect(screen.getByLabelText('Procedure')).toHaveFocus());
});
