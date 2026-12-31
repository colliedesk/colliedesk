import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, expect, test, vi } from 'vitest';
import { AutoDraftCard } from './ai-auto-draft';
import type { AIDraft, AIDraftLookup } from './ai-draft-api';
import { AILookups, warningTexts } from './ai-draft-lookups';
import { AIDraftPanel } from './ai-draft-panel';

const conversation = '22222222-2222-4222-8222-222222222222';
const agent = '33333333-3333-4333-8333-333333333333';
const id = (n: number) => `66666666-6666-4666-8666-66666666666${n}`;

function call(change: Partial<AIDraftLookup> = {}): AIDraftLookup {
  return { id: id(1), server_label: 'Billing', tool: 'get_subscription', title: 'Get subscription', any_customer: false, filled_by_colliedesk: 'email', chosen_by_ai: [],
    input: { email: 'anna@example.com' }, status: 'ok', error_code: null, result: '{"plan":"Pro","seats":8}', result_cut: false, started_at: '2026-12-24T10:00:00Z', ...change };
}
const failed = (code: AIDraftLookup['error_code'], change: Partial<AIDraftLookup> = {}) => call({ status: 'error', error_code: code, result: null, ...change });

function draft(change: Partial<AIDraft> = {}): AIDraft {
  return { id: '55555555-5555-4555-8555-555555555555', conversation_id: conversation, status: 'ready', source: 'ai', cc: null, written_by: null, files: [], error_code: null, prompt: '', text: 'Hi Anna.',
    missing_info: null, sources: [], lookups: [call()], warnings: [], model: 'claude-sonnet-5-5', outcome: null, similarity: null, sent_message_id: null,
    requested_by_agent_id: agent, automatic: false, answers_message_id: null, reply_needed: null, created_at: '2026-12-24T10:00:00Z', ready_at: '2026-12-24T10:00:05Z', decided_at: null, decided_by_name: null, restored_at: null,
    auto_send_candidate: null, would_auto_send: null, auto_send_excluded: null, gate_snapshot: null, auto_send_at: null, auto_send_stopped_at: null, auto_send_stopped_reason: null, auto_send_stopped_by_name: null, procedure: null, procedure_pick: null, procedure_chosen_by: null, ...change };
}

const wrap = (node: React.ReactNode) => <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>{node}</QueryClientProvider>;
const serve = (answer: (url: string) => unknown) => vi.stubGlobal('fetch', vi.fn(async (url: string) =>
  new Response(JSON.stringify(answer(url)), { status: 200, headers: { 'Content-Type': 'application/json' } })));

afterEach(() => vi.unstubAllGlobals());

test('a lookup says who filled in each value, and what was answered without its JSON wrapping', () => {
  const { container } = render(wrap(<AILookups canManage draft={draft({ lookups: [call({ chosen_by_ai: ['order_id'], input: { email: 'anna@example.com', order_id: 4417 } })] })} />));
  expect(screen.getByRole('heading', { name: 'Looked up' })).toBeInTheDocument();
  const inputs = [...container.querySelectorAll('.ai-looked-inputs > div')].map((row) => row.textContent);
  expect(inputs).toEqual(['Filled in by Colliedesk: email = anna@example.com', 'Chosen by AI: order_id = 4417']);
  expect(screen.getByText('plan: Pro · seats: 8')).toBeInTheDocument();
  expect(screen.queryByRole('status')).toBeNull();
});

test('an answer with HTML and a link stays text', () => {
  const { container } = render(wrap(<AILookups canManage draft={draft({ lookups: [call({ result: '<img src=x onerror=alert(1)> see https://evil.example' })] })} />));
  expect(screen.getByText('<img src=x onerror=alert(1)> see https://evil.example')).toBeInTheDocument();
  expect(container.querySelector('img, a')).toBeNull();
});

test('every way a lookup fails reads as a sentence, and the summary counts them', () => {
  const reasons: Array<[NonNullable<AIDraftLookup['error_code']>, string]> = [
    ['timeout', 'no answer in 10 seconds.'], ['unreachable', 'the server could not be reached.'], ['blocked_address', 'its address is on a private network.'],
    ['auth', 'the server refused the key.'], ['invalid_response', 'the answer could not be read.'], ['too_large', 'the answer was too long (over 1 MB).'],
    ['tool_error', 'the tool answered with an error.'], ['changed', 'the tool changed since an admin allowed it.'], ['other_customer', 'AI tried another customer’s email, so nothing was sent.'],
    ['budget_reached', 'today’s lookups are used.'], ['limit_reached', 'this draft reached its limit of lookups.'],
  ];
  const { container } = render(wrap(<AILookups canManage={false} draft={draft({ lookups: reasons.map(([code], index) => failed(code, { id: id(index) })) })} />));
  const lines = [...container.querySelectorAll('.ai-looked-failed')].map((line) => line.textContent);
  reasons.forEach(([, why], index) => expect(lines[index]).toContain(`Could not look up Get subscription in Billing: ${why}`));
  expect(lines[3]).toContain('Ask an admin to check it.');
  expect(screen.getByRole('heading', { name: 'Looked up · 11 lookups · 11 failed' })).toBeInTheDocument();
  expect(screen.getByText('Check what failed yourself if the reply needs it.')).toBeInTheDocument();
});

test('a provider that refuses the tools is said as such, with the way to the tab', () => {
  render(wrap(<AILookups canManage draft={draft({ lookups: [failed('tools_refused', { server_label: '', tool: '', title: null, input: null, filled_by_colliedesk: null })] })} />));
  expect(screen.getByText('AI drafted without lookups:')).toBeInTheDocument();
  expect(screen.getByRole('link', { name: 'Open Lookups' })).toHaveAttribute('href', '/settings/ai#lookups');
});

test('a long answer is read whole from the draft when asked for', async () => {
  const cut = call({ result: 'x'.repeat(300), result_cut: true });
  serve(() => draft({ lookups: [{ ...cut, result: '{"end":"all of it"}', result_cut: false }] }));
  render(wrap(<AILookups canManage draft={draft({ lookups: [cut] })} />));
  fireEvent.click(screen.getByRole('button', { name: 'Show all of the answer from Get subscription' }));
  expect(await screen.findByLabelText('Answer from Get subscription')).toHaveTextContent('"end": "all of it"');
});

test('who wrote has its own box, stays out of the list to check, and goes to the reply box as a sentence', async () => {
  const unproven = draft({ warnings: [{ kind: 'number', value: '4417' }, { kind: 'unverified_customer', value: 'bob@other.example' }] });
  serve((url) => (url.endsWith('/ai-drafts') ? { next_before: null, items: [unproven] } : unproven));
  const onUse = vi.fn();
  render(wrap(<AIDraftPanel conversationId={conversation} agentId={agent} hasText={false} onUse={onUse} onClose={vi.fn()} />));
  expect(await screen.findByText('Someone else wrote last.')).toBeInTheDocument();
  const [list, who] = screen.getAllByRole('alert');
  expect(list).toHaveTextContent('4417');
  expect(list).not.toHaveTextContent('bob@other.example');
  expect(who).toHaveTextContent('bob@other.example sent the newest message, but this draft uses data about anna@example.com.');
  fireEvent.click(screen.getByRole('button', { name: 'Use draft' }));
  expect(onUse).toHaveBeenCalledWith('Hi Anna.', 'replace', unproven.id, ['4417', 'the newest message came from bob@other.example']);
  expect(warningTexts(draft({ warnings: [{ kind: 'unverified_customer', value: '' }] }))).toEqual(['the newest message has no sender address']);
});

test.each([
  ['who wrote is not proven', { warnings: [{ kind: 'unverified_customer' as const, value: 'anna@example.com' }] }, 'Check who wrote the newest message first.', false],
  ['a tool is not limited to the customer', { lookups: [call({ any_customer: true })] }, 'It looked up data not limited to this customer.', false],
  ['a lookup failed', { lookups: [failed('timeout')] }, 'A lookup failed.', true],
])('a folded draft where %s says so on its row', async (_name, change, words, usable) => {
  vi.stubGlobal('matchMedia', () => ({ matches: true }));
  const automatic = draft({ automatic: true, requested_by_agent_id: null, ...change });
  serve(() => ({ next_before: null, items: [automatic] }));
  render(wrap(<AutoDraftCard conversationId={conversation} timezone="UTC" hasText={false} onUse={vi.fn()} />));
  expect(await screen.findByText(words)).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Show draft' })).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Use draft' }) !== null).toBe(usable);
});

test('a short answer the two lines cut can be shown whole', () => {
  const height = (name: 'scrollHeight' | 'clientHeight', value: number) => vi.spyOn(HTMLElement.prototype, name, 'get').mockReturnValue(value);
  const spies = [height('scrollHeight', 70), height('clientHeight', 35)];
  render(wrap(<AILookups canManage draft={draft({ lookups: [call({ result: 'Plan: Pro\nSeats: 8\nStatus: past due\nBalance: 420 EUR' })] })} />));
  expect(screen.getByRole('button', { name: 'Show all of the answer from Get subscription' })).toBeInTheDocument();
  spies.forEach((spy) => spy.mockRestore());
});

test('a lookup not limited to the customer says so on its call', () => {
  render(wrap(<AILookups canManage draft={draft({ lookups: [call({ any_customer: true })] })} />));
  expect(screen.getByText('Not limited to this customer')).toBeInTheDocument();
});

test('the automatic card, open, warns who wrote and shows what was looked up', async () => {
  vi.stubGlobal('matchMedia', () => ({ matches: false }));
  const automatic = draft({ automatic: true, requested_by_agent_id: null, warnings: [{ kind: 'unverified_customer', value: 'anna@example.com' }] });
  serve(() => ({ next_before: null, items: [automatic] }));
  render(wrap(<AutoDraftCard conversationId={conversation} timezone="UTC" hasText={false} onUse={vi.fn()} />));
  expect(await screen.findByRole('heading', { name: 'Looked up' })).toBeInTheDocument();
  expect(screen.getByRole('alert')).toHaveTextContent('The sender is not confirmed. The newest message says it is from anna@example.com, but nothing proves it.');
});

test('while a draft is written, the panel lists what was looked up and says what is being asked now', async () => {
  const asking = call({ id: id(2), server_label: 'Shop', tool: 'get_order', title: 'Get order', status: 'started', result: null, chosen_by_ai: ['order_id'], input: { order_id: '4812' }, filled_by_colliedesk: null });
  const steps = [
    draft({ status: 'running', text: null, lookups: [] }),
    draft({ status: 'running', text: null, lookups: [call(), asking] }),
    // Asked at the same time as another one.
    draft({ status: 'running', text: null, lookups: [call(), asking, { ...asking, id: id(3), title: 'Get invoice', tool: 'get_invoice' }] }),
    draft({ status: 'running', text: null, lookups: [call(), { ...asking, status: 'ok', result: '{"charges":2}' }] }),
  ];
  const waits: string[] = [];
  let step = 0;
  let next: () => void = () => {};
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    if (url.endsWith('/ai-drafts')) return Response.json({ next_before: null, items: [steps[0]] });
    waits.push(url);
    await new Promise<void>((resolve) => { next = resolve; });
    return Response.json(steps[step]);
  }));
  const show = async (n: number) => {
    const asked = waits.length;
    step = n;
    next();
    await waitFor(() => expect(waits.length).toBeGreaterThan(asked));
  };
  render(wrap(<AIDraftPanel conversationId={conversation} agentId={agent} hasText={false} onUse={vi.fn()} onClose={vi.fn()} />));
  expect(await screen.findByRole('status')).toHaveTextContent('Drafting a reply');
  expect(screen.queryByRole('list')).toBeNull();
  await waitFor(() => expect(waits.length).toBe(1));
  // Asked again every two seconds, so a lookup shows while the draft is still being written.
  expect(waits[0]).toMatch(/\?wait=2$/);

  await show(1);
  const list = await screen.findByRole('list', { name: 'Looked up' });
  expect(within(list).getAllByRole('listitem')).toHaveLength(2);
  expect(list).toHaveTextContent('plan: Pro · seats: 8');
  expect(within(list).getByText('Get order')).toBeInTheDocument();
  expect(list).not.toHaveTextContent('Could not look up');
  expect(screen.getByRole('status')).toHaveTextContent('Looking up Get order in Shop');
  expect(screen.getByRole('button', { name: 'Stop' })).toBeInTheDocument();

  await show(2);
  await waitFor(() => expect(screen.getByRole('status')).toHaveTextContent('Looking up Get order in Shop and 1 more'));

  await show(3);
  await waitFor(() => expect(screen.getByRole('list', { name: 'Looked up' })).toHaveTextContent('charges: 2'));
  expect(screen.getByRole('status')).toHaveTextContent('Drafting a reply');
});
