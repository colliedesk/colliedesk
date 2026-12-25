import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeAll, beforeEach, expect, test, vi } from 'vitest';
import type { SavedReply } from '../../api/schemas';
import { noActions } from '../../lib/on-send';
import { ConflictError } from '../../api/client';
import { json, serve } from '../kb/kb.test.fixture';
import { ReplyComposer, replyPickersPart } from './reply-composer';
import { lift, setEdit, setFlight, stopOf } from './fields/field-store';

// Send and resolve with a needed field still empty (#443): nothing leaves, the box keeps its text and the card says
// which field, with the way to fill it or to send without resolving.
beforeAll(async () => {
  replyPickersPart.preload();
  await import('./reply-pickers');
  await new Promise((resolve) => setTimeout(resolve, 0));
});
beforeEach(() => localStorage.clear());
afterEach(() => vi.unstubAllGlobals());

const uuid = (n: number) => `00000000-0000-4000-8000-${String(n).padStart(12, '0')}`;
let number = 0;
let conversation = '';
beforeEach(() => { conversation = `30000000-0000-4000-8000-${String(++number).padStart(12, '0')}`; });
afterEach(() => lift(conversation));

const order = { id: uuid(1), name: 'Order number', type: 'text' };
const definitions = (required = true) => ({ items: [{ ...order, required_on_close: required, position: 0, archived_at: null, options: [], conversations: null, imported_from: null, updated_at: '2026-12-01T00:00:00Z' }], limit: 100 });
const values = (empty: boolean) => ({
  items: [{ field: { ...order, required_on_close: true, archived: false }, value: empty ? null : 'A-1', option_id: null, source: null, updated_at: null, updated_by_name: null }],
  missing_to_close: empty ? [order] : [],
});

const draw = (props: Partial<Parameters<typeof ReplyComposer>[0]> = {}, routes: Parameters<typeof serve>[0] = {}) => {
  const calls = serve({
    'GET /api/v1/conversation-fields': () => json(200, definitions()),
    [`GET /api/v1/conversations/${conversation}/fields`]: () => json(200, values(true)),
    ...routes,
  });
  const onSubmit = vi.fn().mockResolvedValue({ id: uuid(9) });
  const onResolve = vi.fn().mockResolvedValue(undefined);
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}><ReplyComposer macroFor={conversation} onSubmit={onSubmit} onResolve={onResolve} {...props} /></QueryClientProvider>);
  return { calls, onSubmit, onResolve, client };
};
const box = () => screen.getByLabelText('Message body') as HTMLTextAreaElement;
const type = (text: string) => fireEvent.change(box(), { target: { value: text } });
const sendAndResolve = () => fireEvent.click(screen.getByRole('button', { name: 'Send and resolve' }));
const card = () => document.querySelector<HTMLElement>('.composer .cf-stop')!;
const settle = () => act(async () => { await new Promise((resolve) => setTimeout(resolve, 20)); });

test('with an empty needed field nothing is sent: the card says which and the text stays', async () => {
  const { onSubmit, onResolve } = draw();
  await settle();
  type('Done');
  sendAndResolve();
  await waitFor(() => expect(card()).toHaveTextContent('Not sent yet. To resolve, fill in Order number first.'));
  expect(within(card()).getByRole('alert')).toBeInTheDocument();
  expect(onSubmit).not.toHaveBeenCalled();
  expect(onResolve).not.toHaveBeenCalled();
  expect(box()).toHaveValue('Done');
  expect(within(card()).getByRole('button', { name: 'Fill it in' })).toBeInTheDocument();
});

test('Send without resolving sends the reply and leaves the conversation open', async () => {
  const { onSubmit, onResolve } = draw();
  await settle();
  type('Done');
  sendAndResolve();
  await waitFor(() => expect(card()).toBeInTheDocument());
  fireEvent.click(within(card()).getByRole('button', { name: 'Send without resolving' }));
  await waitFor(() => expect(onSubmit).toHaveBeenCalledWith('outgoing', 'Done'));
  expect(onResolve).not.toHaveBeenCalled();
  expect(document.querySelector('.cf-stop')).toBeNull();
});

test('with every needed field filled it sends and resolves as before', async () => {
  const { onSubmit, onResolve } = draw({}, { [`GET /api/v1/conversations/${conversation}/fields`]: () => json(200, values(false)) });
  await settle();
  type('Done');
  sendAndResolve();
  await waitFor(() => expect(onResolve).toHaveBeenCalled());
  expect(onSubmit).toHaveBeenCalledWith('outgoing', 'Done');
  expect(document.querySelector('.cf-stop')).toBeNull();
});

test('a workspace with no needed field asks nothing and sends at once', async () => {
  const { onSubmit, calls, client } = draw({}, { 'GET /api/v1/conversation-fields': () => json(200, definitions(false)) });
  await client.fetchQuery({ queryKey: ['conversation-fields'], queryFn: async () => definitions(false) });
  type('Done');
  sendAndResolve();
  expect(onSubmit).toHaveBeenCalledWith('outgoing', 'Done');
  expect(calls.some((call) => call.path.endsWith('/fields'))).toBe(false);
});

test('when the fields cannot be read nothing is sent and the draft stays', async () => {
  const { onSubmit } = draw({}, { [`GET /api/v1/conversations/${conversation}/fields`]: () => json(500) });
  await settle();
  type('Done');
  sendAndResolve();
  await waitFor(() => expect(card()).toHaveTextContent('Not sent yet. Could not check which fields this conversation still needs.'));
  expect(within(card()).getByRole('button', { name: 'Try again' })).toBeInTheDocument();
  expect(onSubmit).not.toHaveBeenCalled();
  expect(box()).toHaveValue('Done');
});

test('a refusal after the reply left offers no second send and the box is empty', async () => {
  const { onSubmit, onResolve } = draw({}, { [`GET /api/v1/conversations/${conversation}/fields`]: () => json(200, values(false)) });
  onResolve.mockRejectedValueOnce(new ConflictError('Fill in Order number before you resolve this conversation.', { code: 'required_fields_missing', missing: [] }));
  await settle();
  type('Done');
  sendAndResolve();
  await waitFor(() => expect(onResolve).toHaveBeenCalled());
  await settle();
  expect(onSubmit).toHaveBeenCalledTimes(1);
  expect(box()).toHaveValue('');
  // The words above the box come from the details block, which watches the resolve; the composer adds no other line.
  expect(screen.queryByText(/could not be resolved|Reply sent, but/i)).toBeNull();
});

const refund: SavedReply = {
  id: '11111111-1111-4111-8111-111111111111', title: 'Refund done', body: 'Refunded.', actions: { ...noActions, status: 'resolved' },
  created_by_agent_id: null, created_at: '2026-10-15T00:00:00Z', updated_at: '2026-10-15T00:00:00Z', last_change: null,
};

test('a saved reply that resolves is held back by the same card, and can be taken off', async () => {
  const { onSubmit } = draw({ savedReplies: [refund] });
  await settle();
  fireEvent.click(screen.getByRole('button', { name: 'Saved replies' }));
  fireEvent.click(screen.getByRole('option', { name: 'Refund done' }));
  fireEvent.click(screen.getByRole('button', { name: 'Send reply' }));
  await waitFor(() => expect(card()).toHaveTextContent('“Refund done” resolves the conversation, so fill in Order number first.'));
  expect(onSubmit).not.toHaveBeenCalled();
  fireEvent.click(within(card()).getByRole('button', { name: 'Remove “Refund done”' }));
  expect(document.querySelector('.cf-stop')).toBeNull();
  expect(box()).toHaveValue('Refunded.');
  fireEvent.click(screen.getByRole('button', { name: 'Send reply' }));
  await waitFor(() => expect(onSubmit).toHaveBeenCalledWith('outgoing', 'Refunded.'));
  expect(stopOf(conversation)).toBeUndefined();
});

// A field still on its way when Send and resolve is pressed (#443): nothing leaves until the server took it.
const saving = () => {
  let answer!: (taken: boolean) => void;
  const promise = new Promise<boolean>((resolve) => { answer = resolve; });
  setFlight(conversation, order.id, { text: 'A-1', done: promise });
  setEdit(conversation, order.id, { text: 'A-1', saving: promise });
  return (taken: boolean) => act(async () => {
    setEdit(conversation, order.id, taken ? undefined : { text: 'A-1', failed: true });
    answer(taken);
    await new Promise((resolve) => setTimeout(resolve, 20));
  });
};

test.each([true, false])('Send and resolve waits for the save, then sends once (a needed field in the workspace: %s)', async (required) => {
  const { onSubmit, onResolve, client } = draw({}, { 'GET /api/v1/conversation-fields': () => json(200, definitions(required)), [`GET /api/v1/conversations/${conversation}/fields`]: () => json(200, values(false)) });
  await client.fetchQuery({ queryKey: ['conversation-fields'], queryFn: async () => definitions(required) });
  await settle();
  type('Done');
  const answer = saving();
  sendAndResolve();
  sendAndResolve();
  await settle();
  expect(onSubmit).not.toHaveBeenCalled();
  await answer(true);
  await waitFor(() => expect(onResolve).toHaveBeenCalled());
  expect(onSubmit).toHaveBeenCalledTimes(1);
  expect(onResolve).toHaveBeenCalledTimes(1);
});

test('a refused save sends nothing and closes nothing, and the text stays', async () => {
  const { onSubmit, onResolve } = draw({}, { [`GET /api/v1/conversations/${conversation}/fields`]: () => json(200, values(false)) });
  await settle();
  type('Done');
  const answer = saving();
  sendAndResolve();
  await answer(false);
  expect(onSubmit).not.toHaveBeenCalled();
  expect(onResolve).not.toHaveBeenCalled();
  expect(box()).toHaveValue('Done');
  expect(document.querySelector('.cf-stop')).toBeNull();
});

// The send as the inbox runs it, so the card can tell that a reply left or did not.
const through = (client: () => QueryClient, result: () => Promise<unknown>) => vi.fn((kind: string, body: string) => {
  const cache = client().getMutationCache();
  return cache.build(client(), { mutationFn: result }).execute({ conversationId: conversation, kind, body });
});

test('a plain Send reply after the stop takes the card away', async () => {
  let cache!: QueryClient;
  const onSubmit = through(() => cache, async () => ({ id: uuid(9) }));
  const { client } = draw({ onSubmit });
  cache = client;
  await settle();
  type('Done');
  sendAndResolve();
  await waitFor(() => expect(card()).toBeInTheDocument());
  fireEvent.click(screen.getByRole('button', { name: 'Send reply' }));
  await waitFor(() => expect(box()).toHaveValue(''));
  await settle();
  expect(document.querySelector('.composer .cf-stop')).toBeNull();
});

test('a plain Send reply while the fields are being checked leaves no card behind and nothing is sent twice', async () => {
  let cache!: QueryClient;
  const onSubmit = through(() => cache, async () => ({ id: uuid(9) }));
  const { client, onResolve } = draw({ onSubmit });
  cache = client;
  await settle();
  type('Done');
  const answer = saving();
  sendAndResolve();
  fireEvent.click(screen.getByRole('button', { name: 'Send reply' }));
  await waitFor(() => expect(box()).toHaveValue(''));
  await answer(true);
  await settle();
  expect(onSubmit).toHaveBeenCalledTimes(1);
  expect(onResolve).not.toHaveBeenCalled();
  expect(document.querySelector('.composer .cf-stop')).toBeNull();
});

test('a reply that did not leave is not later said as sent', async () => {
  let cache!: QueryClient;
  const onSubmit = through(() => cache, async () => { throw new Error('net'); });
  const { client } = draw({ onSubmit }, { [`GET /api/v1/conversations/${conversation}/fields`]: () => json(200, values(false)) });
  cache = client;
  await settle();
  type('Done');
  sendAndResolve();
  await waitFor(() => expect(onSubmit).toHaveBeenCalled());
  await settle();
  expect((await import('./fields/field-store')).sendingFor).toBeUndefined();
});

test('once the box is gone while the fields are checked, nothing is sent from it', async () => {
  const onSubmit = vi.fn().mockResolvedValue({ id: uuid(9) });
  draw({ onSubmit }, { [`GET /api/v1/conversations/${conversation}/fields`]: () => json(200, values(false)) });
  await settle();
  type('Done');
  const answer = saving();
  sendAndResolve();
  cleanup();
  await answer(true);
  await settle();
  expect(onSubmit).not.toHaveBeenCalled();
});

test('pressed twice while the fields are checked, they are read once', async () => {
  const { calls, onSubmit } = draw({}, { [`GET /api/v1/conversations/${conversation}/fields`]: () => json(200, values(false)) });
  await settle();
  type('Done');
  const answer = saving();
  sendAndResolve();
  sendAndResolve();
  await answer(true);
  await waitFor(() => expect(onSubmit).toHaveBeenCalled());
  await settle();
  expect(onSubmit).toHaveBeenCalledTimes(1);
  expect(calls.filter((call) => call.path === `/api/v1/conversations/${conversation}/fields`)).toHaveLength(1);
});
