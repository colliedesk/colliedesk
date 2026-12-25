import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { ConflictError } from '../../api/client';
import { BulkStop } from './fields/bulk-stop';
import { lift, stopOf } from './fields/field-store';

// A bulk resolve held back by an empty needed field (#443) changes nothing and says which conversations are in the way.
const uuid = (n: number) => `00000000-0000-4000-8000-${String(n).padStart(12, '0')}`;
const order = { id: uuid(100), name: 'Order number', type: 'text' as const };
const product = { id: uuid(101), name: 'Product', type: 'dropdown' as const };
const refusal = (blocked: number[], fields = [[order], [product]]) => new ConflictError('Fill in the fields.', {
  code: 'required_fields_missing', missing: blocked.map((n, at) => ({ conversation_id: uuid(n), ref: `#${n}`, fields: fields[at % fields.length] })),
});
const ids = [1, 2, 3, 4].map(uuid);
const run = vi.fn();
const select = vi.fn();
const open = vi.fn();
const card = () => document.querySelector<HTMLElement>('.cf-stop')!;
const draw = (error: unknown, changes: { status: 'resolved' | 'closed'; notify?: boolean } = { status: 'resolved' }, list = ids) =>
  render(<BulkStop error={error} ids={list} changes={changes} run={run} select={select} open={open} />);

beforeEach(() => { run.mockReset().mockResolvedValue({}); select.mockReset(); open.mockReset(); });
afterEach(() => { lift(uuid(1)); lift(uuid(2)); });

test('it says how many are in the way and why, and resolves the others with the same choice', async () => {
  draw(refusal([1, 2]), { status: 'resolved', notify: false });
  expect(card()).toHaveTextContent('Nothing changed. 2 of 4 need Order number or Product before you resolve them.');
  fireEvent.click(screen.getByRole('button', { name: 'Resolve the other 2' }));
  await waitFor(() => expect(run).toHaveBeenCalledWith([uuid(3), uuid(4)], { status: 'resolved', notify: false }));
  await waitFor(() => expect(card()).toHaveTextContent('2 resolved. 2 still open and selected: they need Order number or Product.'));
  expect(select).toHaveBeenLastCalledWith(new Set([uuid(1), uuid(2)]));
});

test('Show the N keeps only those selected and says to open them one by one', () => {
  draw(refusal([1, 2]));
  fireEvent.click(screen.getByRole('button', { name: 'Show the 2' }));
  expect(select).toHaveBeenCalledWith(new Set([uuid(1), uuid(2)]));
  expect(card()).toHaveTextContent('These 2 need Order number or Product. Open each one to fill it in.');
  fireEvent.click(screen.getByRole('button', { name: 'Open the first' }));
  expect(open).toHaveBeenCalledWith(uuid(1));
  expect(stopOf(uuid(1))).toMatchObject({ details: true, label: 'Resolve', verb: 'resolve' });
});

test('when every one of them is in the way there is nothing to resolve: only Open the first', () => {
  draw(refusal([1, 2, 3, 4], [[order]]), { status: 'closed' });
  expect(card()).toHaveTextContent('Nothing changed. All 4 need Order number first. Open each one to fill it in.');
  expect(screen.getAllByRole('button')).toHaveLength(1);
  fireEvent.click(screen.getByRole('button', { name: 'Open the first' }));
  expect(stopOf(uuid(1))).toMatchObject({ verb: 'close', label: 'Close' });
});

test('one in the way reads as one, with its own words', () => {
  draw(refusal([1]), { status: 'resolved' }, ids.slice(0, 2));
  expect(card()).toHaveTextContent('Nothing changed. 1 of 2 needs Order number before you resolve them.');
  expect(screen.getByRole('button', { name: 'Show it' })).toBeInTheDocument();
});

test('one resolved another way meanwhile is no longer counted', async () => {
  const client = new QueryClient();
  render(<QueryClientProvider client={client}><BulkStop error={refusal([1, 2], [[order]])} ids={ids.slice(0, 2)} changes={{ status: 'resolved' }} run={run} select={select} open={open} /></QueryClientProvider>);
  expect(card()).toHaveTextContent('All 2 need Order number first.');
  await act(async () => {
    await client.getMutationCache().build(client, { mutationFn: async () => ({}) }).execute({ conversationId: uuid(1), changes: { status: 'resolved' } });
  });
  expect(card()).toHaveTextContent('Nothing changed. It needs Order number first.');
});

test('the first one opened keeps the choice not to tell', () => {
  draw(refusal([1, 2]), { status: 'resolved', notify: false });
  fireEvent.click(screen.getByRole('button', { name: 'Show the 2' }));
  fireEvent.click(screen.getByRole('button', { name: 'Open the first' }));
  const update = vi.fn();
  stopOf(uuid(1))!.run(update);
  expect(update).toHaveBeenCalledWith(uuid(1), { status: 'resolved', notify: false });
});
