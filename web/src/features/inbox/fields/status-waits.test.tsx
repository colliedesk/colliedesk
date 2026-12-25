import { QueryClient, QueryClientProvider, useMutation } from '@tanstack/react-query';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { useState } from 'react';
import { beforeEach, expect, test, vi } from 'vitest';
import { ConversationFields } from './conversation-fields';
import { needsFields } from './needs-fields';

// Resolve pressed while a field is still on its way (#443): the status waits for the save, then goes once; a save
// that fails is shown at its field and nothing is closed.
const calls = vi.hoisted(() => ({ list: vi.fn(), values: vi.fn() }));
vi.mock('../../../api/conversation-fields', async (original) => ({ ...await original<typeof import('../../../api/conversation-fields')>(), fieldsApi: calls }));

const fieldId = '00000000-0000-4000-8000-000000000001';
let number = 0;
let conversationId = '';
const save = vi.fn();
const status = vi.fn();
let answer: { take: () => void; refuse: () => void };

const update = (_id: string, changes: { fields?: unknown; status?: string }) => {
  if (!changes.fields) return Promise.resolve(status(changes));
  save(changes);
  return new Promise<void>((resolve, reject) => { answer = { take: resolve, refuse: () => reject(new Error('refused')) }; });
};

// The header's Resolve as the inbox runs it: its own mutation, silent about an error that names fields.
function Resolve() {
  const mutation = useMutation({ mutationFn: (value: { conversationId: string; changes: { status: 'resolved' } }) => update(value.conversationId, value.changes) });
  const [failed, setFailed] = useState(false);
  return <>
    <button type="button" onClick={() => { void mutation.mutateAsync({ conversationId, changes: { status: 'resolved' } }).catch((error) => setFailed(!needsFields(error))); }}>Resolve</button>
    {failed && <p>Could not change status</p>}
  </>;
}

beforeEach(() => {
  conversationId = `40000000-0000-4000-8000-${String(++number).padStart(12, '0')}`;
  save.mockReset();
  status.mockReset();
  const field = { id: fieldId, name: 'Order number', type: 'text' as const, required_on_close: false, archived: false };
  calls.values.mockResolvedValue({ items: [{ field, value: null, option_id: null, source: null, updated_at: null, updated_by_name: null }], missing_to_close: [] });
  calls.list.mockResolvedValue({ items: [{ ...field, position: 0, archived_at: null, options: [], conversations: null, imported_from: null, updated_at: '2026-12-01T00:00:00Z' }], limit: 100 });
});

const typeThenResolve = async (presses = 1) => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}>
    <ConversationFields conversation={{ id: conversationId, status: 'open' }} onUpdate={update} />
    <Resolve />
  </QueryClientProvider>);
  const input = await screen.findByRole('textbox', { name: 'Order number' });
  fireEvent.change(input, { target: { value: 'A-1' } });
  fireEvent.blur(input);
  for (let press = 0; press < presses; press++) fireEvent.click(screen.getByRole('button', { name: 'Resolve' }));
  await act(async () => { await new Promise((resolve) => setTimeout(resolve, 20)); });
  return input;
};

test('the status waits for the field on its way, then goes', async () => {
  await typeThenResolve();
  expect(save).toHaveBeenCalledTimes(1);
  expect(status).not.toHaveBeenCalled();
  await act(async () => { answer.take(); });
  await waitFor(() => expect(status).toHaveBeenCalledWith({ status: 'resolved' }));
  expect(screen.queryByText('Could not change status')).toBeNull();
});

test('a refused save closes nothing: the field says why and takes the focus', async () => {
  const input = await typeThenResolve();
  await act(async () => { answer.refuse(); });
  await waitFor(() => expect(input).toHaveFocus());
  expect(input).toHaveAttribute('aria-invalid', 'true');
  expect(status).not.toHaveBeenCalled();
  expect(document.querySelector('.cf-stop')).toBeNull();
  expect(screen.queryByText('Could not change status')).toBeNull();
});

test('pressed three times while saving, the status goes once', async () => {
  await typeThenResolve(3);
  await act(async () => { answer.take(); });
  await waitFor(() => expect(status).toHaveBeenCalled());
  await act(async () => { await new Promise((resolve) => setTimeout(resolve, 20)); });
  expect(status).toHaveBeenCalledTimes(1);
  expect(save).toHaveBeenCalledTimes(1);
});
