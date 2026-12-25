import { QueryClient, QueryClientProvider, useMutation } from '@tanstack/react-query';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { ConflictError } from '../../../api/client';
import type { FieldValue } from '../../../api/conversation-fields';
import { ConversationFields } from './conversation-fields';
import { flushSaves, raise, setFlight, stopOf } from './field-store';

// What a person typed or picked is never lost or changed behind their back (#443), and the stop card keeps to what is true.
const calls = vi.hoisted(() => ({ list: vi.fn(), values: vi.fn() }));
vi.mock('../../../api/conversation-fields', async (original) => ({ ...await original<typeof import('../../../api/conversation-fields')>(), fieldsApi: calls }));

const uuid = (n: number) => `00000000-0000-4000-8000-${String(n).padStart(12, '0')}`;
let number = 0;
let conversationId = '';
const update = vi.fn();
type Extra = Partial<{ name: string; type: 'text' | 'number' | 'dropdown' | 'date'; required_on_close: boolean; value: string | null; option_id: string | null }>;
const field = (n: number, extra: Extra = {}): FieldValue => ({
  field: { id: uuid(n), name: extra.name ?? `Field ${n}`, type: extra.type ?? 'text', required_on_close: extra.required_on_close ?? false, archived: false },
  value: extra.value ?? null, option_id: extra.option_id ?? null, source: null, updated_at: null, updated_by_name: null,
});
const serve = (items: FieldValue[], options: Record<string, { id: string; label: string; archived?: boolean }[]> = {}) => {
  calls.values.mockResolvedValue({ items, missing_to_close: [] });
  calls.list.mockResolvedValue({ items: items.map((item) => ({ ...item.field, position: 0, archived_at: null, options: (options[item.field.id] ?? []).map((option) => ({ archived: false, ...option })), conversations: null, imported_from: null, updated_at: '2026-12-01T00:00:00Z' })), limit: 100 });
};
const wait = () => act(async () => { await new Promise((resolve) => setTimeout(resolve, 20)); });
const newClient = () => new QueryClient({ defaultOptions: { queries: { retry: false } } });

function Outside({ status = 'resolved' }: { status?: 'resolved' }) {
  const mutation = useMutation({ mutationFn: (value: { conversationId: string; changes: { status: 'resolved' } }) => update(value.conversationId, value.changes) });
  return <button type="button" onClick={() => mutation.mutate({ conversationId, changes: { status } })}>Outside resolve</button>;
}
const tree = (client: QueryClient, status: 'open' | 'resolved' = 'open') => <QueryClientProvider client={client}>
  <ConversationFields conversation={{ id: conversationId, status }} onUpdate={update} /><Outside />
</QueryClientProvider>;
const draw = (client = newClient()) => ({ client, ...render(tree(client)) });
const sent = () => update.mock.calls.filter((call) => call[1].fields).map((call) => call[1].fields[0].value);
const refusal = (missing: FieldValue) => new ConflictError('no', { code: 'required_fields_missing', missing: [{ conversation_id: conversationId, ref: '#1', fields: [{ id: missing.field.id, name: missing.field.name, type: missing.field.type }] }] });

beforeEach(() => {
  conversationId = `50000000-0000-4000-8000-${String(++number).padStart(12, '0')}`;
  for (const call of [calls.list, calls.values, update]) call.mockReset();
  update.mockResolvedValue(undefined);
});
afterEach(() => { vi.unstubAllGlobals(); vi.unstubAllEnvs(); vi.useRealTimers(); document.querySelectorAll('.inbox-shell').forEach((node) => node.remove()); });

test('a date left half typed sends nothing and the saved date comes back, also when a resolve waits for the fields', async () => {
  serve([field(1, { name: 'Delivered', type: 'date', value: '2026-12-18' })]);
  draw();
  const input = await screen.findByLabelText('Delivered') as HTMLInputElement;
  Object.defineProperty(input, 'validity', { value: { badInput: true } });
  fireEvent.change(input, { target: { value: '' } });
  await act(async () => { await flushSaves(conversationId); });
  fireEvent.blur(input);
  expect(input).toHaveValue('2026-12-18');
  expect(update).not.toHaveBeenCalled();
});

test('a date whose year is still being typed is not sent', async () => {
  serve([field(1, { name: 'Delivered', type: 'date' })]);
  draw();
  const input = await screen.findByLabelText('Delivered');
  fireEvent.change(input, { target: { value: '0002-03-04' } });
  expect(update).not.toHaveBeenCalled();
  fireEvent.change(input, { target: { value: '2026-03-04' } });
  await waitFor(() => expect(sent()).toEqual(['2026-03-04']));
});

test('leaving without a blur (the browser Back) saves what was typed', async () => {
  serve([field(1, { name: 'Order number' })]);
  const view = draw();
  fireEvent.change(await screen.findByRole('textbox', { name: 'Order number' }), { target: { value: 'typed' } });
  view.unmount();
  await wait();
  expect(sent()).toEqual(['typed']);
});

test('a number that was wrong when the conversation was left says so on return', async () => {
  serve([field(1, { name: 'Refund', type: 'number' })]);
  const view = draw();
  fireEvent.change(await screen.findByRole('textbox', { name: 'Refund' }), { target: { value: '1,5' } });
  view.unmount();
  draw(view.client);
  expect(await screen.findByRole('textbox', { name: 'Refund' })).toHaveAttribute('aria-invalid', 'true');
  expect(update).not.toHaveBeenCalled();
});

test('typing the old value back while a save is on its way sends it after that save', async () => {
  serve([field(1, { name: 'Order number', value: 'A' })]);
  let done!: () => void;
  update.mockImplementationOnce(() => new Promise<void>((resolve) => { done = resolve; }));
  draw();
  const input = await screen.findByRole('textbox', { name: 'Order number' });
  fireEvent.change(input, { target: { value: 'B' } });
  fireEvent.blur(input);
  fireEvent.change(input, { target: { value: 'A' } });
  fireEvent.blur(input);
  await wait();
  // One after the other, never side by side.
  expect(sent()).toEqual(['B']);
  await act(async () => { done(); });
  await wait();
  expect(sent()).toEqual(['B', 'A']);
});

test('what is typed over a save on its way and equals it still waits for that save', async () => {
  serve([field(1, { name: 'Order number' })]);
  let done!: () => void;
  update.mockImplementationOnce(() => new Promise<void>((resolve) => { done = resolve; }));
  draw();
  const input = await screen.findByRole('textbox', { name: 'Order number' });
  fireEvent.change(input, { target: { value: 'B' } });
  fireEvent.blur(input);
  fireEvent.change(input, { target: { value: 'B ' } });
  let answered = false;
  const flushed = flushSaves(conversationId).then(() => { answered = true; });
  await wait();
  expect(answered).toBe(false);
  await act(async () => { done(); await flushed; });
  expect(sent()).toEqual(['B']);
});

test('a save still on its way after ten seconds counts as not taken', async () => {
  vi.useFakeTimers();
  setFlight(conversationId, uuid(1), { text: 'x', done: new Promise<boolean>(() => {}) });
  const answer = flushSaves(conversationId);
  await vi.advanceTimersByTimeAsync(10_000);
  await expect(answer).resolves.toBe('');
});

test('the card saves what is typed first, and a refused save keeps the conversation open', async () => {
  const order = field(1, { name: 'Order number', required_on_close: true });
  serve([order]);
  const run = vi.fn();
  raise({ conversationId, missing: [{ id: uuid(1), name: 'Order number', type: 'text' }], details: true, verb: 'resolve', label: 'Resolve', run });
  update.mockRejectedValueOnce(new Error('refused'));
  draw();
  fireEvent.change(await screen.findByRole('textbox', { name: 'Order number' }), { target: { value: 'A-1' } });
  fireEvent.click(within(document.querySelector<HTMLElement>('.cf-stop')!).getByRole('button', { name: 'Resolve' }));
  await wait();
  expect(sent()).toEqual(['A-1']);
  expect(run).not.toHaveBeenCalled();
});

test('a stop raised from the list goes once the conversation is resolved another way', async () => {
  serve([field(1, { name: 'Order number', required_on_close: true })]);
  raise({ conversationId, missing: [{ id: uuid(1), name: 'Order number', type: 'text' }], details: true, verb: 'resolve', label: 'Resolve', run: () => {} });
  const view = draw();
  await waitFor(() => expect(document.querySelector('.cf-stop')).not.toBeNull());
  view.rerender(tree(view.client, 'resolved'));
  await wait();
  expect(document.querySelector('.cf-stop')).toBeNull();
  expect(stopOf(conversationId)).toBeUndefined();
});

test('a refusal opens the drawer of a narrow window, and its button says Resolve and tell where the customer is told', async () => {
  const order = field(1, { name: 'Order number', required_on_close: true });
  serve([order]);
  const shell = document.createElement('div');
  shell.className = 'inbox-shell';
  shell.innerHTML = '<button type="button" class="details-toggle">Show details</button>';
  document.body.append(shell);
  const opened = vi.fn();
  shell.querySelector('button')!.addEventListener('click', opened);
  const client = newClient();
  client.setQueryData(['conversations', 'one', conversationId], { id: conversationId, status: 'open', status_notices: ['resolved'] });
  update.mockRejectedValueOnce(refusal(order));
  draw(client);
  await screen.findByRole('textbox', { name: 'Order number' });
  fireEvent.click(screen.getByRole('button', { name: 'Outside resolve' }));
  await waitFor(() => expect(opened).toHaveBeenCalled());
  expect(within(document.querySelector<HTMLElement>('.cf-stop')!).getByRole('button', { name: 'Resolve and tell' })).toBeInTheDocument();
});

test('the values are read again when someone else changes the conversation', async () => {
  serve([field(1)]);
  const client = newClient();
  const key = ['conversations', 'one', conversationId];
  client.setQueryData(key, { updated_at: '1' });
  draw(client);
  await screen.findByRole('textbox', { name: 'Field 1' });
  calls.values.mockClear();
  act(() => { client.setQueryData(key, { updated_at: '2' }); });
  await waitFor(() => expect(calls.values).toHaveBeenCalled());
});

test('an archived option that is chosen stays listed, and a phone keyboard Enter makes a new line in a text', async () => {
  vi.stubGlobal('matchMedia', (query: string) => ({ matches: query === '(pointer: coarse)' }));
  const plan = field(1, { name: 'Plan', type: 'dropdown', value: 'Old', option_id: uuid(7) });
  serve([plan, field(2, { name: 'Note' })], { [plan.field.id]: [{ id: uuid(7), label: 'Old', archived: true }, { id: uuid(8), label: 'New' }] });
  draw();
  const select = await screen.findByRole('combobox', { name: 'Plan' });
  expect(within(select).getByRole('option', { name: 'Old (archived)' })).toBeInTheDocument();
  const note = screen.getByRole('textbox', { name: 'Note' });
  fireEvent.change(note, { target: { value: 'line' } });
  fireEvent.keyDown(note, { key: 'Enter' });
  expect(update).not.toHaveBeenCalled();
});

test('a saved date reads as that day west of Greenwich too', async () => {
  vi.stubEnv('TZ', 'America/New_York');
  const { dayText } = await import('./field-messages');
  expect(dayText('2026-12-18')).toContain('18');
});

test('actions applied with no reply say apply, not send', async () => {
  serve([field(1, { name: 'Order number', required_on_close: true })]);
  raise({ conversationId, missing: [{ id: uuid(1), name: 'Order number', type: 'text' }], details: true, verb: 'send', label: 'Apply actions', composer: { kind: 'apply', title: 'Close it' }, run: () => {} });
  draw();
  await waitFor(() => expect(document.querySelector('.cf-stop')).toHaveTextContent('Fill in Order number, then apply the actions.'));
});

test('a refusal after the reply left is said above the box, with no card in the details', async () => {
  const order = field(1, { name: 'Order number', required_on_close: true });
  serve([order]);
  const { markSending } = await import('./field-store');
  update.mockRejectedValueOnce(refusal(order));
  draw();
  await screen.findByRole('textbox', { name: 'Order number' });
  markSending(conversationId);
  fireEvent.click(screen.getByRole('button', { name: 'Outside resolve' }));
  await waitFor(() => expect(stopOf(conversationId)).toMatchObject({ details: false, composer: { kind: 'sent-open' } }));
  expect(document.querySelector('.cf-stop')).toBeNull();
});

test('a long saved number is stacked under its name and named whole in a title; typing changes no layout', async () => {
  serve([field(1, { name: 'Serial', type: 'number', value: '123456789012345678' }), field(2, { name: 'Units', type: 'number', value: '12345678901' })]);
  draw();
  const serial = await screen.findByRole('textbox', { name: 'Serial' });
  expect(serial.closest('.cf-row')).toHaveAttribute('data-stack');
  expect(serial).toHaveAttribute('title', '123456789012345678');
  const units = screen.getByRole('textbox', { name: 'Units' });
  expect(units.closest('.cf-row')).not.toHaveAttribute('data-stack');
  expect(units).not.toHaveAttribute('title');
  fireEvent.change(units, { target: { value: '123456789012345' } });
  expect(units.closest('.cf-row')).not.toHaveAttribute('data-stack');
});
